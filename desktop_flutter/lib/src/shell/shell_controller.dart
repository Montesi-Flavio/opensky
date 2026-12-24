import 'dart:async';
import 'dart:io' show File, stderr, stdout;
import 'dart:math' as math;
import 'dart:ui' show Size;

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;

import '../app_controller.dart';
import '../approval_voice.dart';
import '../console/title_bar.dart';
import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../onboarding/onboarding_host.dart';
import '../paths.dart';
import '../run_model.dart';
import '../settings.dart';
import '../sidecar_client.dart';
import 'action_visuals.dart';
import 'confirm_pill_manager.dart';
import 'displays.dart';
import 'geometry.dart';
import 'native_shell.dart';
import 'overlay_manager.dart';
import 'protocol.dart';
import 'ui_state.dart';

/// A request for the Console window.
sealed class ConsoleCommand {
  const ConsoleCommand();
}

class ConsoleNavigate extends ConsoleCommand {
  const ConsoleNavigate(this.section);

  final ConsoleSection section;
}

/// The setup guide shown in the main window (Electron opens a separate
/// window; here it takes over the frameless main window).
class OnboardingSession {
  const OnboardingSession({required this.id, required this.firstRun, required this.returnToConsole});

  final int id;

  /// Closing a first-run guide quits the app.
  final bool firstRun;

  /// Opened from Settings: closing or finishing goes back to the Console.
  final bool returnToConsole;
}

/// Window management and the voice session's desktop side (overlay marks,
/// Confirm Pill, Dive Bar): the parts of desktop/src/main/main.ts that are not
/// sidecar wiring.
///
/// Every screen coordinate here is in physical pixels. Bar and pill sizes are
/// logical pixels scaled by their display.
class ShellController with AppHooks implements OnboardingHost, WindowControls {
  ShellController({
    required this.app,
    required this.shell,
    Map<String, String>? environment,
    String? uiStatePath,
  })  : _env = environment ?? app.env,
        uiStatePath = uiStatePath ??
            (app.settingsPath == null ? null : p.join(p.dirname(app.settingsPath!), 'ui-state.json')) {
    displays = Displays();
    overlays = OverlayManager(
      shell: shell,
      displays: displays,
      locale: () => app.locale.value,
      actionFeedback: app.settings.actionFeedback,
    );
    pill = ConfirmPillManager(shell: shell, displays: displays, locale: () => app.locale.value);
    final path = this.uiStatePath;
    final placement = path == null ? null : loadBarPlacement(path);
    if (placement != null) {
      barAnchor = placement.anchor;
      savedPlacement = placement;
    }
  }

  static const barId = 'bar';
  // The Dive orb's window, in logical pixels (windowManager.ts).
  static const barInitialWidth = 132.0;
  static const barInitialHeight = 122.0;
  static const barMinWidth = 120.0;
  static const barMinHeight = 64.0;
  static const barMaxWidth = 560.0;
  static const barMaxHeight = 820.0;
  static const activeWindowPoll = Duration(milliseconds: 180);
  static const showBarHotkeyId = 1;
  static const listenHotkeyId = 2;
  static const _modControl = 0x0002;
  static const _modAlt = 0x0001;
  static const _modShift = 0x0004;
  static const _vkSpace = 0x20;
  static const consoleWidth = 1080.0;
  static const consoleHeight = 800.0;
  static const onboardingWidth = 520.0;
  static const onboardingHeight = 600.0;

  @override
  final AppController app;
  final DesktopShell shell;
  final Map<String, String> _env;

  /// ui-state.json (the orb's placement); null keeps it in memory only.
  final String? uiStatePath;
  late final Displays displays;
  late final OverlayManager overlays;
  late final ConfirmPillManager pill;

  final _console = StreamController<ConsoleCommand>.broadcast();
  StreamSubscription<Map<Object?, Object?>>? _events;

  /// Commands for the Console (navigate).
  Stream<ConsoleCommand> get consoleCommands => _console.stream;

  /// The open setup guide, if any.
  final onboarding = ValueNotifier<OnboardingSession?>(null);
  int _onboardingCounter = 0;
  bool get onboardingActive => onboarding.value != null;

  final _maximized = ValueNotifier<bool>(false);

  @override
  ValueListenable<bool> get maximized => _maximized;

  bool _desktopUiStarted = false;

  // Runtime state (RuntimeState in main.ts). The session itself lives in
  // [AppController.live].
  bool sidecarAlive = false;
  String? sidecarMessage = 'starting sidecar…';
  String? approvalRequestId;
  String? approvalCallId;

  /// The approval a spoken "approve"/"deny" already answered.
  String? voiceApprovalRequestId;

  // Windows.
  bool consoleVisible = false;
  bool barCreated = false;
  bool barVisible = false;
  bool barFocused = false;
  bool barReady = false;
  ScreenRect? barBounds;
  BarAnchor barAnchor = BarAnchor.bottomRight;
  BarPlacement? savedPlacement;

  /// The orb stage's last reported size in logical pixels.
  Size? _barLogicalSize;

  /// The bar is being moved by the native move loop; resizes wait for the drop.
  bool _barDragging = false;
  bool _pendingListeningToggle = false;
  bool barClickThrough = false;
  Timer? _pollTimer;
  Timer? _hotkeyRetry;
  bool _pollInFlight = false;
  String? previousWindowId;
  WindowInfo? activeWindowInfo;
  int _overlayActionCounter = 0;

  /// The overlay's "waiting for approval" action and the tool call it is for.
  ({String id, String? callId})? _approvalOverlay;
  final Map<String, Future<void>> _confirmRequests = {};
  bool _trayHintShown = false;
  bool quitting = false;
  String? _lastBarStateJson;
  String _lastTrayKey = '';

  bool get liveActive => app.liveActive;

  bool get contentProtectionEnabled => settingsContentProtection(app.settings, _env);

  /// `ICODE_DIVE_SMOKE=1`: start, check the runtime and the Dive Bar, quit.
  bool get smokeMode => _env['ICODE_DIVE_SMOKE'] == '1';

  /// First run, unless a launch switch skips it.
  bool get shouldShowOnboarding {
    if (smokeMode || _env['ICODE_DIVE_SKIP_ONBOARDING'] == '1') return false;
    return !app.settings.onboardingComplete;
  }

  int get confirmCountdownMs {
    final parsed = num.tryParse(_env['ICODE_DIVE_CONFIRM_TIMEOUT_MS'] ?? '');
    if (parsed != null && parsed.isFinite && parsed > 0) {
      return math.min(math.max(parsed.round(), 1000), 300000);
    }
    return confirmPillDefaultMs;
  }

  // ---------------------------------------------------------------------------
  // Startup and shutdown

  Future<void> start() async {
    _events = shell.events.listen(_onShellEvent);
    displays.list = await shell.displays();
    pill.init();
    app.hooks = this;
    app.addListener(sendBarState);
    sidecarAlive = app.sidecarAlive;
    sidecarMessage = app.sidecarMessage;
    await shell.setCloseToTray(true);
    await shell.setContentProtection(contentProtectionEnabled);
    await createBarWindow();
    if (shouldShowOnboarding) {
      await openOnboarding(firstRun: true);
    } else {
      await _layoutConsole();
      await startDesktopUi();
    }
    if (smokeMode) unawaited(runSmokeTest());
  }

  /// Tray, Dive Bar, active-window tracking and the global shortcut; held back
  /// until the first-run guide is finished.
  Future<void> startDesktopUi() async {
    updateTrayMenu();
    if (!barCreated) await createBarWindow();
    showBarInactive();
    startActiveWindowPolling();
    if (_desktopUiStarted) return;
    _desktopUiStarted = true;
    await _registerHotkeys();
  }

  final Set<int> _hotkeysRegistered = {};

  /// Registers Ctrl+Shift+Space (toggle listening) and Ctrl+Alt+Space (show
  /// the Dive Bar). Windows refuses a shortcut while another program (or a
  /// second copy of iCode Dive) holds it, and upstream then leaves it dead for
  /// the whole session: keep retrying until it is free.
  Future<void> _registerHotkeys() async {
    _hotkeyRetry?.cancel();
    _hotkeyRetry = null;
    if (quitting) return;
    for (final (id, modifiers) in [(listenHotkeyId, _modControl | _modShift), (showBarHotkeyId, _modControl | _modAlt)]) {
      if (_hotkeysRegistered.contains(id)) continue;
      if (await shell.registerHotkey(id, modifiers: modifiers, key: _vkSpace)) _hotkeysRegistered.add(id);
      if (quitting) return;
    }
    if (_hotkeysRegistered.length == 2) return;
    _hotkeyRetry = Timer(const Duration(seconds: 5), () => unawaited(_registerHotkeys()));
  }

  /// The global Ctrl+Shift+Space: the Bar starts or stops listening without
  /// taking the focus from the target window (toggleListeningFromShortcut).
  void toggleListeningFromShortcut() {
    if (!barCreated || !barReady) {
      _pendingListeningToggle = true;
      if (!barCreated) unawaited(createBarWindow());
      return;
    }
    _sendListeningToggle();
  }

  void _flushPendingListeningToggle() {
    if (!_pendingListeningToggle || !barCreated || !barReady) return;
    _pendingListeningToggle = false;
    _sendListeningToggle();
  }

  void _sendListeningToggle() {
    if (!consoleVisible) showBarInactive();
    _sendToBar('toggleListening');
  }

  Future<void> _layoutConsole() => shell.layoutMain(
        width: consoleWidth,
        height: consoleHeight,
        minWidth: 840,
        minHeight: 600,
      );

  // ---------------------------------------------------------------------------
  // Setup guide (UI-4.1)

  /// Shows the setup guide in the main window.
  Future<void> openOnboarding({bool firstRun = false}) async {
    if (onboardingActive) {
      await shell.showMain();
      return;
    }
    final returnToConsole = !firstRun && consoleVisible;
    onboarding.value = OnboardingSession(
      id: ++_onboardingCounter,
      firstRun: firstRun,
      returnToConsole: returnToConsole,
    );
    pill.hide();
    overlays.suppress();
    hideBarWindow();
    await shell.layoutMain(width: onboardingWidth, height: onboardingHeight, resizable: false);
    consoleVisible = true;
    await shell.showMain();
  }

  Future<void> _leaveOnboarding() async {
    onboarding.value = null;
    await _layoutConsole();
  }

  @override
  void finishOnboarding() {
    final session = onboarding.value;
    if (session == null) return;
    unawaited(() async {
      await _leaveOnboarding();
      if (session.returnToConsole) {
        updateTrayMenu();
        await shell.showMain();
      } else {
        consoleVisible = false;
        await shell.hideMain();
        await startDesktopUi();
      }
    }());
  }

  @override
  void closeOnboarding() {
    final session = onboarding.value;
    if (session == null) return;
    if (session.firstRun) {
      unawaited(shutdownAndQuit());
      return;
    }
    unawaited(() async {
      await _leaveOnboarding();
      if (session.returnToConsole) {
        await shell.showMain();
      } else {
        consoleVisible = false;
        await shell.hideMain();
        showBarFocus();
      }
    }());
  }

  void _revealOnboarding() {
    if (!onboardingActive) return;
    consoleVisible = true;
    unawaited(shell.showMain());
  }

  // ---------------------------------------------------------------------------
  // WindowControls (the Console's title bar)

  @override
  void minimize() => unawaited(shell.minimizeMain());

  @override
  void toggleMaximize() => unawaited(shell.toggleMaximizeMain());

  @override
  void close() => unawaited(shell.closeMain());

  @override
  void startDrag() => unawaited(shell.startDragMain());

  Completer<Map<String, dynamic>>? _barCapture;

  /// Asks the Dive Bar to save a PNG of itself at [path]. The bar renders it,
  /// so it works with capture protection on (Electron: `capturePage`).
  Future<void> captureBar(String path) async {
    if (!barCreated || !barReady) throw StateError('Dive Bar UI did not render');
    final capture = _barCapture = Completer<Map<String, dynamic>>();
    _sendToBar('capture', {'path': path});
    try {
      final reply = await capture.future.timeout(
        const Duration(seconds: 5),
        onTimeout: () => {'ok': false, 'error': 'Dive Bar screenshot timed out'},
      );
      if (reply['ok'] != true) throw StateError('${reply['error'] ?? 'Dive Bar screenshot failed'}');
    } finally {
      if (identical(_barCapture, capture)) _barCapture = null;
    }
  }

  /// Port of runSmokeTest in desktop/src/main/main.ts, used by
  /// tool/smoke.ps1 on a release build: the runtime answers and the Dive Bar
  /// exists and renders. Prints ICODE_DIVE_SMOKE_OK or ICODE_DIVE_SMOKE_FAILED
  /// and quits with exit code 0 or 1.
  Future<void> runSmokeTest() async {
    final screenshotPath = (_env['ICODE_DIVE_SMOKE_SCREENSHOT'] ?? '').trim();
    String? failure;
    try {
      await app.waitForRuntime(timeout: const Duration(seconds: 15));
      if (!barCreated) throw StateError('Dive Bar window was not created');
      for (var i = 0; i < 50 && !barReady; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
      if (!barReady) throw StateError('Dive Bar UI did not render');
      if (screenshotPath.isNotEmpty) {
        await Future<void>.delayed(const Duration(milliseconds: 150));
        await captureBar(screenshotPath);
        final file = File(screenshotPath);
        if (!file.existsSync() || file.lengthSync() == 0) {
          throw StateError('Dive Bar screenshot was empty');
        }
      }
    } on Object catch (err) {
      failure = err is StateError ? err.message : '$err';
    }
    await _report(failure == null ? 'ICODE_DIVE_SMOKE_OK' : 'ICODE_DIVE_SMOKE_FAILED: $failure', failure != null);
    await shutdownAndQuit(exitCode: failure == null ? 0 : 1);
  }

  static Future<void> _report(String line, bool error) async {
    final sink = error ? stderr : stdout;
    try {
      sink.writeln(line);
      await sink.flush().timeout(const Duration(seconds: 1));
    } on Object {
      // A GUI process may have no console; the exit code still tells.
    }
  }

  Future<void> shutdownAndQuit({int exitCode = 0}) async {
    if (quitting) return;
    quitting = true;
    _pollTimer?.cancel();
    _pollTimer = null;
    _hotkeyRetry?.cancel();
    _hotkeyRetry = null;
    app.removeListener(sendBarState);
    await app.shutdown();
    clearOverlayMarks(immediate: true);
    overlays.dispose();
    _confirmRequests.clear();
    pill.dispose();
    if (barCreated) {
      await shell.destroyPopup(barId);
      barCreated = false;
    }
    await _events?.cancel();
    await shell.quit(exitCode: exitCode);
  }

  // ---------------------------------------------------------------------------
  // Dive Bar state

  BarState buildBarState() {
    final config = app.config;
    final settings = app.settings;
    String? nonEmpty(String? value) => (value ?? '').trim().isEmpty ? null : value!.trim();
    final agentMode = liveActive ? app.liveAgentMode : settings.agentMode;
    return BarState(
      sidecarAlive: sidecarAlive,
      sidecarMessage: sidecarMessage,
      model: agentMode
          ? nonEmpty(settings.plannerModel) ?? 'agent'
          : nonEmpty(settings.liveModel) ?? nonEmpty(settings.liveProvider) ?? 'realtime',
      policy: nonEmpty(config?.policy) ?? settings.policy,
      liveState: app.liveState.name,
      anchor: barAnchor,
      agentMode: agentMode,
      recording: app.liveRecording,
      maxHeight: _barHeightLimit(),
    );
  }

  void sendBarState({bool force = false}) {
    if (!barCreated) return;
    final state = buildBarState();
    final json = encodeMessage('state', {'state': state.toJson()});
    if (!force && json == _lastBarStateJson) return;
    _lastBarStateJson = json;
    if (barReady) unawaited(shell.sendToPopup(barId, json));
  }

  void _sendToBar(String type, [Map<String, Object?> fields = const {}]) {
    if (barCreated && barReady) unawaited(shell.sendToPopup(barId, encodeMessage(type, fields)));
  }

  // ---------------------------------------------------------------------------
  // Dive Bar window

  Future<void> createBarWindow() async {
    if (barCreated) return;
    final ScreenRect bounds;
    final saved = savedPlacement;
    if (saved != null) {
      final display = displays.nearestPoint(saved.x, saved.y);
      final scale = display?.scale ?? 1;
      bounds = boundsForOrbCenter(
        display?.workArea ?? const ScreenRect(0, 0, 1280, 720),
        saved.anchor,
        (barInitialWidth * scale).roundToDouble(),
        (barInitialHeight * scale).roundToDouble(),
        (x: saved.x, y: saved.y),
        scale,
      );
    } else {
      final display = displays.primary;
      final scale = display?.scale ?? 1;
      bounds = cornerBounds(
        display?.workArea ?? const ScreenRect(0, 0, 1280, 720),
        barAnchor,
        (barInitialWidth * scale).roundToDouble(),
        (barInitialHeight * scale).roundToDouble(),
      );
    }
    barCreated = await shell.createPopup(id: barId, entrypoint: 'barMain', bounds: bounds);
    if (barCreated) barBounds = bounds;
  }

  double _scaleFor(ScreenRect rect) => displays.matching(rect)?.scale ?? 1;

  ScreenRect? _workAreaFor(ScreenRect rect) => displays.matching(rect)?.workArea;

  /// The bar's physical size for its logical stage size on a display with
  /// [scale].
  (double, double) _barPhysicalSize(Size logical, double scale) => (
        (clampDouble(logical.width.ceilToDouble(), barMinWidth, barMaxWidth) * scale).roundToDouble(),
        (clampDouble(logical.height.ceilToDouble(), barMinHeight, barMaxHeight) * scale).roundToDouble(),
      );

  /// How tall the bar can get on its display, in logical pixels.
  double _barHeightLimit() {
    final bounds = barBounds;
    final display = bounds == null ? null : displays.matching(bounds);
    if (display == null || display.scale <= 0) return barMaxHeight;
    return clampDouble((display.workArea.height / display.scale).floorToDouble(), barMinHeight, barMaxHeight);
  }

  void _setBarBounds(ScreenRect next) {
    if (next == barBounds) return;
    barBounds = next;
    unawaited(shell.setPopupBounds(barId, next));
  }

  void clampBarToDisplays() {
    final bounds = barBounds;
    if (!barCreated || bounds == null) return;
    final area = _workAreaFor(bounds);
    if (area == null) return;
    final next = resizeBoundsKeepingAnchor(area, bounds, barAnchor, bounds.width, bounds.height);
    if (next != bounds) {
      _setBarBounds(next);
      _persistBarPlacement(next);
    }
  }

  /// The orb stage's size in logical pixels; the window grows or shrinks
  /// towards the screen's center so the orb stays where it is.
  void resizeBar(double logicalWidth, double logicalHeight) {
    final bounds = barBounds;
    if (!barCreated || bounds == null || !logicalWidth.isFinite || !logicalHeight.isFinite) return;
    _barLogicalSize = Size(logicalWidth, logicalHeight);
    if (_barDragging) return;
    final (width, height) = _barPhysicalSize(_barLogicalSize!, _scaleFor(bounds));
    if (bounds.width == width && bounds.height == height) return;
    final area = _workAreaFor(bounds);
    if (area == null) return;
    _setBarBounds(resizeBoundsKeepingAnchor(area, bounds, barAnchor, width, height));
  }

  /// The native move loop ended (endBarDrag): keep the drop position, pick the
  /// anchor from the screen quadrant the orb is in, apply any deferred resize
  /// and remember the placement.
  Future<void> _onBarMoved() async {
    _barDragging = false;
    final info = await shell.popupInfo(barId);
    if (info == null) return;
    final bounds = info.bounds;
    final oldScale = info.scale > 0 ? info.scale : _scaleFor(bounds);
    final center = orbCenterForBounds(bounds, barAnchor, oldScale);
    final display = displays.nearestPoint(center.x, center.y);
    final area = display?.workArea ?? _workAreaFor(bounds);
    if (area == null) return;
    final scale = display?.scale ?? oldScale;
    final logical = _barLogicalSize ?? Size(bounds.width / oldScale, bounds.height / oldScale);
    final (width, height) = _barPhysicalSize(logical, scale);
    final anchor = anchorForPoint(area, center);
    barAnchor = anchor;
    barBounds = bounds;
    final next = boundsForOrbCenter(area, anchor, width, height, center, scale);
    _setBarBounds(next);
    _persistBarPlacement(next);
    sendBarState();
  }

  void _persistBarPlacement(ScreenRect bounds) {
    final center = orbCenterForBounds(bounds, barAnchor, _scaleFor(bounds));
    final placement = BarPlacement(anchor: barAnchor, x: center.x.roundToDouble(), y: center.y.roundToDouble());
    savedPlacement = placement;
    final path = uiStatePath;
    if (path == null) return;
    try {
      saveBarPlacement(path, placement);
    } on Object {
      // Best effort; the in-memory placement still applies.
    }
  }

  void setBarClickThrough(bool enabled, [List<ScreenRect>? regions]) {
    if (!barCreated) {
      barClickThrough = false;
      return;
    }
    if (enabled) {
      unawaited(shell.setPopupHitRegions(barId, regions));
    }
    if (barClickThrough == enabled) return;
    barClickThrough = enabled;
    unawaited(shell.setPopupClickThrough(barId, enabled));
    if (!enabled) unawaited(shell.setPopupHitRegions(barId, null));
  }

  void showBarFocus() {
    if (consoleVisible) return;
    void reveal() {
      if (!barCreated || consoleVisible) return;
      barVisible = true;
      unawaited(shell.showPopup(barId, activate: true));
      _sendToBar('focusInput');
    }

    if (!barCreated) {
      unawaited(createBarWindow().then((_) => reveal()));
      return;
    }
    if (barFocused) {
      reveal();
      return;
    }
    // Remember the window the user came from before we take the foreground.
    unawaited(Future.any([
      captureActiveWindow(),
      Future<void>.delayed(const Duration(milliseconds: 160)),
    ]).whenComplete(reveal));
  }

  void showBarInactive() {
    if (!barCreated) return;
    if (!barVisible) {
      barVisible = true;
      unawaited(shell.showPopup(barId));
    }
  }

  void hideBarWindow() {
    if (!barCreated || !barVisible) return;
    barVisible = false;
    unawaited(shell.hidePopup(barId));
  }

  Future<void> releaseBarFocus() async {
    if (!barCreated || !barFocused) return;
    final target = previousWindowId;
    if (target == null) return;
    try {
      await app.requireClient().focusWindow(target);
    } on Object {
      // Best effort; the sidecar reports an active-window error if needed.
    }
  }

  // ---------------------------------------------------------------------------
  // Target geometry

  ScreenPoint? normalizedPoint(WindowInfo window, double normX, double normY) {
    if (!window.hasRect || !normX.isFinite || !normY.isFinite) return null;
    return (
      x: (window.x + normX / 1000 * window.width).roundToDouble(),
      y: (window.y + normY / 1000 * window.height).roundToDouble(),
    );
  }

  static double? _num(Object? value) => value is num && value.isFinite ? value.toDouble() : null;

  static Map<String, dynamic>? _map(Object? value) => value is Map ? value.cast<String, dynamic>() : null;

  /// A grounded target's `bounds` (physical desktop pixels).
  static ScreenRect? _rect(Object? raw) {
    final map = _map(raw);
    if (map == null) return null;
    final x = _num(map['x']), y = _num(map['y']), w = _num(map['width']), h = _num(map['height']);
    if (x == null || y == null || w == null || h == null || w <= 0 || h <= 0) return null;
    return ScreenRect(x, y, w, h);
  }

  /// A grounded tool target (`{point: {x, y}, bounds}`): its normalized point,
  /// else the center of its bounds (inputTargetPoint in liveController.ts).
  ({ScreenPoint? point, ScreenRect? bounds}) _targetPoint(WindowInfo window, Map<String, dynamic>? target) {
    final point = _map(target?['point']);
    final px = _num(point?['x']), py = _num(point?['y']);
    var at = px != null && py != null ? normalizedPoint(window, px, py) : null;
    final bounds = _rect(target?['bounds']);
    if (at == null && bounds != null) {
      at = (x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2);
    }
    return (point: at, bounds: bounds);
  }

  ScreenPoint _primaryCenter() {
    final area = displays.primary?.workArea ?? const ScreenRect(0, 0, 1280, 720);
    return (x: area.x + area.width / 2, y: area.y + area.height / 2);
  }

  /// Where an approval points: the click/scroll target, the middle of a drag,
  /// else the target window's center or the primary screen's center
  /// (liveApprovalAnchor and showApprovalOverlay in liveController.ts).
  ({ScreenPoint point, ScreenRect? bounds}) approvalTargetFor(LiveEvent event) {
    final window = activeWindowInfo;
    final input = event.toolInput;
    final name = (event.name ?? '').trim().toLowerCase();
    if (window != null && window.hasRect && input != null) {
      ScreenPoint? point;
      ScreenRect? bounds;
      if (name == 'click' || name == 'scroll') {
        final target = _targetPoint(window, _map(input['target']));
        point = target.point;
        bounds = target.bounds;
        if (point == null) {
          final x = _num(input['x']), y = _num(input['y']);
          if (x != null && y != null) point = normalizedPoint(window, x, y);
        }
      } else if (name == 'drag') {
        final fromX = _num(input['from_x']), fromY = _num(input['from_y']);
        final toX = _num(input['to_x']), toY = _num(input['to_y']);
        ScreenPoint? start;
        ScreenPoint? end;
        if (fromX != null && fromY != null && toX != null && toY != null) {
          start = normalizedPoint(window, fromX, fromY);
          end = normalizedPoint(window, toX, toY);
        }
        if (start == null || end == null) {
          final from = _targetPoint(window, _map(input['from']));
          final to = _targetPoint(window, _map(input['to']));
          start = from.point;
          end = to.point;
          bounds = from.bounds ?? to.bounds;
        }
        point = start != null && end != null ? (x: (start.x + end.x) / 2, y: (start.y + end.y) / 2) : start ?? end;
      }
      point ??= normalizedPoint(window, 500, 500);
      if (point != null) return (point: point, bounds: bounds);
    }
    return (point: _primaryCenter(), bounds: null);
  }

  /// Where the Confirm Pill points.
  ScreenPoint approvalAnchorFor(LiveEvent event) => approvalTargetFor(event).point;

  // ---------------------------------------------------------------------------
  // Overlay AI action layer

  void clearOverlayMarks({bool immediate = false}) {
    _approvalOverlay = null;
    overlays.clearAll(immediate: immediate);
  }

  void _showApprovalOverlay(LiveEvent event, String requestId, String actionLabel) {
    final pending = _approvalOverlay;
    if (pending != null) {
      overlays.clearAction(pending.id);
      _approvalOverlay = null;
    }
    final target = approvalTargetFor(event);
    final callId = (event.callId ?? '').trim();
    final id = 'approval:${callId.isNotEmpty ? callId : requestId}';
    overlays.showAction(OverlayActionSpec(
      id: id,
      kind: OverlayActionKind.approval,
      label: app.t('overlay.action.waiting', {'action': actionLabel}),
      screenX: target.point.x,
      screenY: target.point.y,
      boundsScreen: target.bounds,
      ttl: const Duration(minutes: 2),
    ));
    _approvalOverlay = (id: id, callId: callId.isEmpty ? null : callId);
  }

  /// An `action` event: the sidecar is about to run a grounded, approved
  /// tool call (showOverlayAction in liveController.ts).
  void _showOverlayAction(LiveEvent event) {
    final report = event.action;
    final name = (event.name ?? report?['name'] as String? ?? '').trim().toLowerCase();
    final kind = overlayActionKindForTool(name);
    if (report == null || kind == null || kind == OverlayActionKind.approval) return;
    final rect = _rect(report['windowRect']);
    final window = rect != null && rect.width > 1 && rect.height > 1
        ? WindowInfo(
            id: report['windowId'] as String? ?? '',
            x: rect.x,
            y: rect.y,
            width: rect.width,
            height: rect.height,
          )
        : activeWindowInfo;
    if (window == null || !window.hasRect) return;
    ScreenPoint? point(Object? raw) {
      final map = _map(raw);
      final x = _num(map?['x']), y = _num(map?['y']);
      return x == null || y == null ? null : normalizedPoint(window, x, y);
    }

    final label = overlayActionLabel(name, event.toolInput ?? const {}, report, app.locale.value);
    final target = point(report['target']);
    final to = point(report['to']);
    final cursor = point(report['cursorStart']);
    final center = normalizedPoint(window, 500, 500);
    final bounds = _rect(report['bounds']);
    final durationMs = _num(report['durationMs'])?.round() ?? 0;
    final callId = (event.callId ?? '').trim();
    final id = callId.isNotEmpty ? callId : 'action-${++_overlayActionCounter}';
    final button = (report['button'] as String? ?? '').isEmpty ? 'left' : (report['button'] as String).toLowerCase();
    final OverlayActionSpec spec;
    switch (kind) {
      case OverlayActionKind.drag:
        if (target == null || to == null) return;
        spec = OverlayActionSpec(
          id: id,
          kind: kind,
          label: label,
          screenX: to.x,
          screenY: to.y,
          fromScreenX: target.x,
          fromScreenY: target.y,
          toScreenX: to.x,
          toScreenY: to.y,
          cursorScreenX: cursor?.x,
          cursorScreenY: cursor?.y,
          button: button,
          durationMs: math.max(50, durationMs > 0 ? durationMs : 400),
          glideMs: _num(report['glideMs'])?.round() ?? 0,
          boundsScreen: bounds,
          pathScreen: switch (report['path']) {
            final List<Object?> raw when raw.isNotEmpty => [
                for (final item in raw)
                  if (point(item) case final p?) (x: p.x, y: p.y),
              ],
            _ => null,
          },
        );
      case OverlayActionKind.click:
        if (target == null) return;
        final count = _num(report['count'])?.round() ?? 0;
        spec = OverlayActionSpec(
          id: id,
          kind: kind,
          label: label,
          screenX: target.x,
          screenY: target.y,
          cursorScreenX: cursor?.x,
          cursorScreenY: cursor?.y,
          button: button,
          count: count > 0 ? count : 1,
          durationMs: cursor != null ? (durationMs > 0 ? durationMs : 180) : 0,
          boundsScreen: bounds,
        );
      case OverlayActionKind.scroll:
        if (target == null) return;
        final amount = _num(report['amount'])?.round() ?? 0;
        final direction = report['direction'] as String? ?? '';
        spec = OverlayActionSpec(
          id: id,
          kind: kind,
          label: label,
          screenX: target.x,
          screenY: target.y,
          cursorScreenX: cursor?.x,
          cursorScreenY: cursor?.y,
          direction: direction.isEmpty ? 'down' : direction.toLowerCase(),
          amount: amount > 0 ? amount : 3,
          durationMs: cursor != null ? (durationMs > 0 ? durationMs : 180) : 0,
          boundsScreen: bounds,
        );
      case OverlayActionKind.type:
        final focus = target ?? cursor ?? center;
        if (focus == null) return;
        final text = report['text'] as String? ?? '';
        spec = OverlayActionSpec(
          id: id,
          kind: kind,
          label: label,
          screenX: focus.x,
          screenY: focus.y,
          text: text,
          durationMs: clampDouble(text.runes.length * 36.0, 450, 1800).round(),
        );
      case OverlayActionKind.press:
        final focus = target ?? cursor ?? center;
        if (focus == null) return;
        final rawKeys = report['keys'];
        final keys = rawKeys is List ? [for (final key in rawKeys) '$key'] : <String>[];
        spec = OverlayActionSpec(
          id: id,
          kind: kind,
          label: label,
          screenX: focus.x,
          screenY: focus.y,
          keys: keys,
          durationMs: clampDouble(keys.length * 170.0, 350, 1400).round(),
        );
      case OverlayActionKind.open:
        final focus = target ?? center;
        if (focus == null) return;
        spec = OverlayActionSpec(id: id, kind: kind, label: label, screenX: focus.x, screenY: focus.y);
      case OverlayActionKind.approval:
        return;
    }
    _clearApprovalOverlay(callId.isEmpty ? null : callId);
    overlays.showAction(spec);
  }

  void _clearApprovalOverlay(String? callId) {
    final pending = _approvalOverlay;
    if (pending == null) return;
    if (callId != null && pending.callId != null && pending.callId != callId) return;
    overlays.clearAction(pending.id);
    _approvalOverlay = null;
  }

  /// A `tool_result`: the action's (and a pending approval's) visual shows how
  /// it ended.
  void _finishOverlayActions(LiveEvent event) {
    final callId = (event.callId ?? '').trim();
    final locale = app.locale.value;
    Duration? hold(OverlayActionResult result) =>
        result.outcome == OverlayActionOutcome.takeover ? const Duration(milliseconds: 2200) : null;
    if (callId.isNotEmpty) {
      final result = classifyOverlayResult(callId, event, locale);
      overlays.finishAction(result, hold: hold(result));
    }
    final pending = _approvalOverlay;
    if (pending == null) return;
    final pendingCallId = pending.callId;
    if (callId.isNotEmpty && pendingCallId != null && !isResultOfCall(callId, pendingCallId)) return;
    final result = classifyOverlayResult(pending.id, event, locale);
    overlays.finishAction(result, hold: hold(result));
    _approvalOverlay = null;
  }

  // ---------------------------------------------------------------------------
  // Active window tracking

  Future<WindowInfo?> _queryActiveWindow() async {
    if (!sidecarAlive) return null;
    try {
      return await app.requireClient().activeWindow();
    } on Object {
      return null;
    }
  }

  Future<void> captureActiveWindow() async {
    if (!barCreated || consoleVisible || barFocused || pill.isFocused) return;
    final window = await _queryActiveWindow();
    if (window == null) return;
    if (barCreated && !barFocused && !consoleVisible && !pill.isFocused) {
      previousWindowId = window.id;
      activeWindowInfo = window;
    }
  }

  void startActiveWindowPolling() {
    _pollTimer ??= Timer.periodic(activeWindowPoll, (_) {
      if (!barCreated || barFocused || pill.isFocused || consoleVisible || _pollInFlight) return;
      if (!barVisible && !liveActive) return;
      _pollInFlight = true;
      unawaited(_queryActiveWindow().then((window) {
        if (window == null) return;
        if (barCreated &&
            !barFocused &&
            !consoleVisible &&
            !pill.isFocused &&
            (barVisible || liveActive)) {
          previousWindowId = window.id;
          activeWindowInfo = window;
        }
      }).whenComplete(() => _pollInFlight = false));
    });
  }

  // ---------------------------------------------------------------------------
  // Console window

  void showMainWindow([ConsoleSection? section]) {
    pill.hide();
    overlays.suppress();
    hideBarWindow();
    consoleVisible = true;
    unawaited(shell.showMain());
    if (section != null) _console.add(ConsoleNavigate(section));
  }

  /// A popup process ended without being asked to (a crash): start it again.
  void _onPopupExited(String id) {
    if (quitting) return;
    if (id == barId) {
      final wasVisible = barVisible;
      barCreated = false;
      barReady = false;
      _barDragging = false;
      barClickThrough = false;
      barVisible = false;
      barFocused = false;
      unawaited(createBarWindow().then((_) {
        if (wasVisible && !consoleVisible) showBarInactive();
      }));
    } else if (id == ConfirmPillManager.id) {
      pill.handlePopupExited();
    } else if (overlays.owns(id)) {
      overlays.handlePopupExited(id);
    }
  }

  void _onMainVisibility(bool visible) {
    consoleVisible = visible;
    if (quitting) return;
    if (onboardingActive) return;
    if (visible) {
      hideBarWindow();
    } else {
      overlays.resume();
      showBarInactive();
    }
  }

  void _onMainClose() {
    if (onboardingActive) {
      closeOnboarding();
      return;
    }
    consoleVisible = false;
    showBarInactive();
    if (!_trayHintShown) {
      _trayHintShown = true;
      unawaited(shell.showBalloon(
        app.t('main.window.mainTitle'),
        app.t('main.tray.balloonContent'),
      ));
    }
  }

  void _hideConsole() {
    if (!consoleVisible) return;
    consoleVisible = false;
    unawaited(shell.flashMain(false));
    unawaited(shell.hideMain());
    overlays.resume();
  }

  /// Continues a saved session from the Console: back to the Bar, listening
  /// (fork addition).
  Future<void> continueConversation(String runId) async {
    _hideConsole();
    showBarInactive();
    try {
      await app.startConversation(continueRunId: runId);
    } on Object catch (err) {
      onLiveError('$err');
    }
  }

  // ---------------------------------------------------------------------------
  // Tray

  void updateTrayMenu() {
    final key = 'tray:${app.locale.value.code}';
    if (quitting || _lastTrayKey == key) return;
    _lastTrayKey = key;
    final t = app.t;
    unawaited(shell.setTray(tooltip: t('main.window.mainTitle'), items: [
      TrayItem(id: 'bar', label: t('main.tray.showBar')),
      TrayItem(id: 'console', label: t('main.tray.openConsole')),
      const TrayItem.separator(),
      TrayItem(id: 'quit', label: t('main.tray.quit')),
    ]));
  }

  void _onTray(Map<Object?, Object?> event) {
    if (onboardingActive && event['item'] != 'quit') {
      _revealOnboarding();
      return;
    }
    switch (event['action']) {
      case 'click':
        if (consoleVisible) {
          unawaited(shell.showMain());
        } else if (barVisible && barFocused) {
          hideBarWindow();
        } else {
          showBarFocus();
        }
      case 'doubleClick':
        showMainWindow(ConsoleSection.history);
      case 'menu':
        switch (event['item']) {
          case 'bar':
            // Upstream ignores this item while the Console is open (the Bar
            // and the Console are never shown together), which looks like a
            // dead menu entry: hide the Console first, then show the Bar.
            _hideConsole();
            showBarFocus();
          case 'console':
            showMainWindow(ConsoleSection.history);
          case 'quit':
            unawaited(shutdownAndQuit());
        }
    }
  }

  // ---------------------------------------------------------------------------
  // Actions shared by the Bar, the Pill and the Console

  /// Answers an approval once, from the Bar, the Pill or the Console.
  Future<void> confirm(String requestId, bool allow, {bool always = false}) {
    final id = requestId.trim();
    if (id.isEmpty) return Future.error(SidecarException('requestId is required'));
    final existing = _confirmRequests[id];
    if (existing != null) return existing;
    Future<void> run() async {
      // A click on the Console, Bar or Pill took the foreground; hand it back
      // to the target window so the harness's active-window check passes.
      final target = previousWindowId;
      if (target != null) {
        try {
          await app.requireClient().focusWindow(target);
        } on Object {
          // Best effort.
        }
      }
      pill.hideForRequest(id);
      if (consoleVisible) {
        unawaited(shell.flashMain(false));
        consoleVisible = false;
        unawaited(shell.hideMain());
        showBarInactive();
      } else {
        showBarInactive();
      }
      await app.requireClient().confirm(id, allow, always: always);
    }

    final pending = run();
    _confirmRequests[id] = pending;
    return pending.catchError((Object err) {
      if (identical(_confirmRequests[id], pending)) _confirmRequests.remove(id);
      throw err;
    });
  }

  /// Saves settings, restarts the sidecar and applies capture protection.
  @override
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  }) async {
    if (liveActive) {
      throw SettingsException(app.t('main.error.settingsWhileLive'));
    }
    await app.saveSettings(next, secret: secret, onProgress: onProgress);
    await shell.setContentProtection(contentProtectionEnabled);
    overlays.setActionFeedback(app.settings.actionFeedback);
  }

  // ---------------------------------------------------------------------------
  // AppHooks

  void _resetRuntimeState([String? message]) {
    clearOverlayMarks(immediate: true);
    pill.hide();
    _confirmRequests.clear();
    approvalRequestId = null;
    approvalCallId = null;
    voiceApprovalRequestId = null;
    if (message != null) sidecarMessage = message;
    sendBarState();
    updateTrayMenu();
  }

  @override
  void onRuntimeReset() => _resetRuntimeState('restarting sidecar…');

  @override
  void onConfigChanged() => sendBarState();

  @override
  void onLocaleChanged(DiveLocale locale) {
    // The tray exists once the desktop UI started (not during the first-run guide).
    if (_lastTrayKey.isNotEmpty) updateTrayMenu();
    _sendToBar('locale', {'locale': locale.code});
    pill.sendLocale();
    overlays.sendLocale();
    sendBarState(force: true);
  }

  @override
  void onSidecarStatus(SidecarStatus status) {
    sidecarAlive = status.alive;
    sidecarMessage = status.message;
    if (!status.alive) {
      clearOverlayMarks(immediate: true);
      pill.hide();
      _confirmRequests.clear();
      approvalRequestId = null;
      approvalCallId = null;
      voiceApprovalRequestId = null;
    }
    updateTrayMenu();
    sendBarState();
  }

  @override
  void onLiveState(LiveState state) => sendBarState();

  @override
  void onLiveError(String message) => _sendToBar('error', {'message': message});

  /// handleLiveEvent in main.ts: the Bar gets every event (audio stays here),
  /// `action` events drive the overlay, approvals show the overlay's waiting
  /// target and the Confirm Pill, and a short spoken "approve"/"deny" answers
  /// a pending approval.
  @override
  void onLiveEvent(LiveEvent event) {
    if (event.type != 'output_audio') {
      _sendToBar('live', {'event': _eventForBar(event)});
    }
    switch (event.type) {
      case 'input_transcript':
        _answerByVoice(event);
      case 'state':
        sendBarState();
      case 'action':
        _showOverlayAction(event);
      case 'tool_result':
        _finishOverlayActions(event);
        final callId = event.callId;
        if (callId != null && callId == approvalCallId) {
          final requestId = approvalRequestId;
          if (requestId != null) pill.hideForRequest(requestId);
          approvalRequestId = null;
          approvalCallId = null;
          voiceApprovalRequestId = null;
          pill.hide();
        }
      case 'approval_request':
        final rawId = (event.requestId ?? '').trim();
        final requestId =
            rawId.isNotEmpty ? rawId : 'approval-${DateTime.now().millisecondsSinceEpoch}';
        approvalRequestId = requestId;
        approvalCallId = event.callId;
        voiceApprovalRequestId = null;
        final action = describeApprovalAction(event.name ?? '', event.toolInput, app.locale.value);
        _showApprovalOverlay(event, requestId, action);
        if (!consoleVisible) {
          showBarInactive();
          unawaited(shell.flashMain(true));
        }
        pill.show(
          PillApproval(
            requestId: requestId,
            action: action,
            reason: event.reason == null ? null : localizeSidecarMessage(event.reason!, app.locale.value),
            countdownMs: confirmCountdownMs,
            always: event.grantable && (event.app ?? '').isNotEmpty
                ? describeGrant(event.name ?? '', event.app!, app.locale.value, title: event.appTitle)
                : null,
          ),
          approvalAnchorFor(event),
        );
      case 'approval_resolved':
        // Answered (or timed out): nothing waits for the user any more.
        final requestId = (event.requestId ?? '').trim();
        if (requestId.isEmpty || requestId != approvalRequestId) return;
        pill.hideForRequest(requestId);
        approvalRequestId = null;
        approvalCallId = null;
        voiceApprovalRequestId = null;
        // A denial stays on the overlay until its tool_result shows the outcome.
        if (event.allowed == true) _clearApprovalOverlay(event.callId);
      case 'harness_choice':
        if (!HarnessChoice.fromJson(_map(event.data['harnessChoice']) ?? const {}).isPending) {
          unawaited(shell.flashMain(false));
        } else if (!consoleVisible) {
          showBarInactive();
          unawaited(shell.flashMain(true));
        }
      case 'error':
        if (!event.retryable) pill.hide();
      case 'closed':
        approvalRequestId = null;
        approvalCallId = null;
        voiceApprovalRequestId = null;
        clearOverlayMarks();
        pill.hide();
        _confirmRequests.clear();
        unawaited(shell.flashMain(false));
        sendBarState();
        updateTrayMenu();
    }
  }

  /// The Bar shows a handoff's screenshot from disk: only pass on a path inside
  /// the data folder.
  Map<String, dynamic> _eventForBar(LiveEvent event) {
    final json = event.withoutAudio;
    final choice = _map(json['harnessChoice']);
    final visual = _map(choice?['visualContext']);
    final framePath = visual?['framePath'];
    if (choice == null || visual == null || framePath == null) return json;
    if (framePath is String && framePath.isNotEmpty && isInsideDir(framePath, app.dataDir)) return json;
    return {
      ...json,
      'harnessChoice': {
        ...choice,
        'visualContext': {...visual}..remove('framePath'),
      },
    };
  }

  /// Lets the user pick the project folder for a coding handoff. The path comes
  /// from the native picker only; the Bar never sends one.
  Future<String?> _chooseHarnessFolder(String pendingId, String? prompt) async {
    final path = await shell.chooseFolderDialog(title: app.t('bar.harness.chooseFolder'));
    if (path == null || path.isEmpty) return null;
    return app.resolveHarnessChoice(pendingId: pendingId, action: 'select_folder', prompt: prompt, path: path);
  }

  /// A final transcript that is only "approve"/"deny" (or the Chinese and
  /// Italian equivalents) answers the pending approval once, through the same
  /// single-use path as the Allow/Deny buttons.
  void _answerByVoice(LiveEvent event) {
    final requestId = approvalRequestId;
    if (!event.isFinal || requestId == null || voiceApprovalRequestId == requestId) return;
    final text = (event.text ?? event.delta ?? '').trim();
    final decision = text.isEmpty ? null : parseVoiceApproval(text);
    if (decision == null) return;
    voiceApprovalRequestId = requestId;
    unawaited(confirm(requestId, decision == VoiceApprovalDecision.allow).catchError((Object _) {
      if (voiceApprovalRequestId == requestId) voiceApprovalRequestId = null;
    }));
  }

  // ---------------------------------------------------------------------------
  // Native events

  void _onShellEvent(Map<Object?, Object?> event) {
    switch (event['type']) {
      case 'popupMessage':
        final id = event['id'] as String? ?? '';
        final message = decodeMessage(event['message'] as String? ?? '');
        if (message == null) return;
        if (id == barId) {
          unawaited(_onBarMessage(message));
        } else if (id == ConfirmPillManager.id) {
          unawaited(_onPillMessage(message));
        } else if (overlays.owns(id)) {
          overlays.handlePopupMessage(id, message);
        }
      case 'popupFocus':
        final id = event['id'];
        final focused = event['focused'] == true;
        // A window got focus: follow an OS language change (browser-window-focus
        // → refreshSystemLocale in main.ts).
        if (focused) app.refreshSystemLocale();
        if (id == barId) {
          barFocused = focused;
          if (!focused) {
            _sendToBar('blur');
            Timer(const Duration(milliseconds: 80), () => unawaited(captureActiveWindow()));
          }
        } else if (id == ConfirmPillManager.id) {
          pill.handleFocus(focused);
        }
      case 'popupMoved':
        if (event['id'] == barId) unawaited(_onBarMoved());
      case 'popupExited':
        _onPopupExited(event['id'] as String? ?? '');
      case 'mainVisibility':
        if (event['visible'] == true) app.refreshSystemLocale();
        _onMainVisibility(event['visible'] == true);
      case 'mainClose':
        _onMainClose();
      case 'mainMaximized':
        _maximized.value = event['maximized'] == true;
      case 'secondInstance':
        if (onboardingActive) {
          _revealOnboarding();
        } else if (consoleVisible) {
          unawaited(shell.showMain());
        } else {
          showBarFocus();
        }
      case 'hotkey':
        if (onboardingActive) return;
        if (event['id'] == listenHotkeyId) {
          toggleListeningFromShortcut();
          return;
        }
        if (event['id'] != showBarHotkeyId) return;
        // Upstream ignores the shortcut while the console is open; a console
        // hidden behind other windows then looks like a dead shortcut, so
        // bring it to the front instead.
        if (consoleVisible) {
          unawaited(shell.showMain());
        } else {
          showBarFocus();
        }
      case 'tray':
        _onTray(event);
      case 'displayChanged':
        unawaited(_onDisplayChanged());
    }
  }

  Future<void> _onDisplayChanged() async {
    displays.list = await shell.displays();
    clampBarToDisplays();
    overlays.handleDisplayChange();
    pill.handleDisplayChange();
  }

  Future<void> _reply(Map<String, dynamic> message, Future<Object?> Function() action) async {
    final reqId = message['reqId'];
    try {
      final data = await action();
      if (reqId != null) _sendToBar('reply', {'reqId': reqId, 'ok': true, 'data': data});
    } on Object catch (err) {
      if (reqId != null) _sendToBar('reply', {'reqId': reqId, 'ok': false, 'error': '$err'});
    }
  }

  Future<void> _onBarMessage(Map<String, dynamic> message) async {
    switch (message['type']) {
      case 'ready':
        barReady = true;
        _sendToBar('locale', {'locale': app.locale.value.code});
        sendBarState(force: true);
        _flushPendingListeningToggle();
      case 'captured':
        final capture = _barCapture;
        if (capture != null && !capture.isCompleted) capture.complete(message);
      case 'resize':
        final width = message['width'];
        final height = message['height'];
        if (width is num && height is num) resizeBar(width.toDouble(), height.toDouble());
      case 'dragStart':
        // The Bar runs the native move loop next; popupMoved ends it.
        _barDragging = true;
      case 'quit':
        unawaited(shutdownAndQuit());
      case 'hide':
        hideBarWindow();
      case 'focus':
        showBarFocus();
      case 'openConsole':
        final section =
            ConsoleSection.values.where((s) => s.name == message['section']).firstOrNull;
        if (section != null) showMainWindow(section);
      case 'setClickThrough':
        final regions = message['regions'];
        setBarClickThrough(message['enabled'] == true, [
          if (regions is List)
            for (final region in regions)
              if (region is Map) ScreenRect.fromMap(region),
        ]);
      case 'liveMic':
        await _reply(message, () async {
          await app.startOrInterruptLive();
          return null;
        });
      case 'liveNew':
        await _reply(message, () async {
          await app.startConversation();
          return null;
        });
      case 'liveText':
        await _reply(message, () async {
          await app.sendLiveText(message['text'] as String? ?? '');
          return null;
        });
      case 'liveStop':
        await _reply(message, () async {
          await app.stopLive();
          return null;
        });
      case 'liveInterrupt':
        await _reply(message, () async {
          await app.interruptLive();
          return null;
        });
      case 'agentRecord':
        await _reply(message, () async {
          await app.recordAgentUtterance();
          return null;
        });
      case 'agentCommit':
        await _reply(message, () async {
          await app.commitAgentUtterance();
          return null;
        });
      case 'harnessResolve':
        await _reply(message, () async {
          final action = message['action'] as String? ?? '';
          // A folder goes through harnessChooseFolder, never by path.
          if (action != 'confirm' && action != 'select' && action != 'cancel') {
            throw ArgumentError.value(action, 'action');
          }
          return app.resolveHarnessChoice(
            pendingId: message['pendingId'] as String? ?? '',
            action: action,
            workspaceId: message['workspaceId'] as String?,
            harness: message['harness'] as String?,
            prompt: message['prompt'] as String?,
          );
        });
      case 'harnessChooseFolder':
        await _reply(
          message,
          () => _chooseHarnessFolder(message['pendingId'] as String? ?? '', message['prompt'] as String?),
        );
      case 'confirm':
        await _reply(message, () async {
          await confirm(message['requestId'] as String? ?? '', message['allow'] == true);
          return null;
        });
    }
  }

  Future<void> _onPillMessage(Map<String, dynamic> message) async {
    if (message['type'] == 'confirm') {
      final reqId = message['reqId'];
      void reply(Map<String, Object?> fields) => unawaited(shell.sendToPopup(
            ConfirmPillManager.id,
            encodeMessage('reply', {'reqId': reqId, ...fields}),
          ));
      try {
        await confirm(
          message['requestId'] as String? ?? '',
          message['allow'] == true,
          always: message['always'] == true,
        );
        reply({'ok': true});
      } on Object catch (err) {
        reply({'ok': false, 'error': '$err'});
      }
      return;
    }
    pill.handlePopupMessage(message);
  }
}
