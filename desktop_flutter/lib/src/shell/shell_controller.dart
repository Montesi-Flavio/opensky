import 'dart:async';
import 'dart:io' show File, stderr, stdout;
import 'dart:math' as math;

import 'package:flutter/foundation.dart';

import '../app_controller.dart';
import '../console/title_bar.dart';
import '../models.dart';
import '../onboarding/onboarding_host.dart';
import '../run_model.dart';
import '../settings.dart';
import '../sidecar_client.dart';
import 'confirm_pill_manager.dart';
import 'displays.dart';
import 'native_shell.dart';
import 'overlay_manager.dart';
import 'protocol.dart';

/// A request for the Console window.
sealed class ConsoleCommand {
  const ConsoleCommand();
}

class ConsoleNavigate extends ConsoleCommand {
  const ConsoleNavigate(this.section);

  final ConsoleSection section;
}

class ConsoleTaskStarted extends ConsoleCommand {
  const ConsoleTaskStarted(this.taskId, this.text);

  final String taskId;
  final String text;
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

/// Window management and the Dive Bar runtime: the parts of
/// desktop/src/main/main.ts that are not sidecar wiring.
///
/// Every screen coordinate here is in physical pixels. Bar and pill sizes are
/// logical pixels scaled by their display.
class ShellController with AppHooks implements OnboardingHost, WindowControls {
  ShellController({
    required this.app,
    required this.shell,
    Map<String, String>? environment,
  }) : _env = environment ?? app.env {
    displays = Displays();
    overlays = OverlayManager(shell: shell, displays: displays);
    pill = ConfirmPillManager(shell: shell, displays: displays);
  }

  static const barId = 'bar';
  static const barWidth = 560.0;
  static const barInitialHeight = 120.0;
  static const barMinHeight = 64.0;
  static const barMaxHeight = 260.0;
  static const barResultHold = Duration(milliseconds: 6000);
  static const barSuppressFor = Duration(milliseconds: 6000);
  static const activeWindowPoll = Duration(milliseconds: 180);
  static const showBarHotkeyId = 1;
  static const _modControl = 0x0002;
  static const _modAlt = 0x0001;
  static const _vkSpace = 0x20;
  static const pttShortcut = 'Ctrl+Shift+Space';
  static const consoleWidth = 1080.0;
  static const consoleHeight = 800.0;
  static const onboardingWidth = 520.0;
  static const onboardingHeight = 600.0;
  static const _previewWindowTitles = {'iCode Dive Setup', 'iCode Dive'};
  static const _runningStates = {
    SidecarState.planning,
    SidecarState.executing,
    SidecarState.reviewing,
  };

  @override
  final AppController app;
  final DesktopShell shell;
  final Map<String, String> _env;
  late final Displays displays;
  late final OverlayManager overlays;
  late final ConfirmPillManager pill;

  final _console = StreamController<ConsoleCommand>.broadcast();
  StreamSubscription<Map<Object?, Object?>>? _events;

  /// Commands for the Console (navigate, live task started).
  Stream<ConsoleCommand> get consoleCommands => _console.stream;

  final _onboardingSignals = StreamController<OnboardingSignal>.broadcast();

  @override
  Stream<OnboardingSignal> get onboardingSignals => _onboardingSignals.stream;

  /// The open setup guide, if any.
  final onboarding = ValueNotifier<OnboardingSession?>(null);
  int _onboardingCounter = 0;
  bool get onboardingActive => onboarding.value != null;

  final _maximized = ValueNotifier<bool>(false);

  @override
  ValueListenable<bool> get maximized => _maximized;

  // Dry-run preview (UI-4.2).
  bool _previewFromOnboarding = false;
  WindowInfo? _previewWindowInfo;
  String? _previewOverlayMarkId;
  String? _activePreviewId;
  int _previewEpoch = 0;
  bool _desktopUiStarted = false;

  // Runtime state (RuntimeState in main.ts).
  SidecarState taskState = SidecarState.idle;
  String? currentStep;
  int approvalPending = 0;
  String? approvalName;
  BarApproval? approval;
  String? runtimeError;
  bool sidecarAlive = false;
  String? sidecarMessage = 'starting sidecar…';
  int? taskStartedAt;
  BarResult? result;
  String? transcript;

  // Windows.
  bool consoleVisible = false;
  bool barCreated = false;
  bool barVisible = false;
  bool barFocused = false;
  bool barReady = false;
  ScreenRect? barBounds;
  bool barClickThrough = false;
  bool _barSuppressedForAction = false;
  bool _barSuppressedWasVisible = false;
  Timer? _barSuppressTimer;
  Timer? _resultTimer;
  Timer? _pollTimer;
  bool _pollInFlight = false;
  String? previousWindowId;
  WindowInfo? activeWindowInfo;
  int _overlayMarkCounter = 0;
  final Map<String, String> _toolOverlayMarks = {};
  final Map<String, Timer> _overlayClearTimers = {};
  final Map<String, Future<void>> _confirmRequests = {};
  bool _trayHintShown = false;
  bool quitting = false;
  String? _lastBarStateJson;
  String _lastTrayKey = '';

  bool get isTaskActive => _runningStates.contains(taskState);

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
    showBarFocus();
    startActiveWindowPolling();
    if (_desktopUiStarted) return;
    _desktopUiStarted = true;
    await shell.registerHotkey(showBarHotkeyId, modifiers: _modControl | _modAlt, key: _vkSpace);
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
    _cancelPreviewFromClosedOnboarding();
    if (app.voiceState != VoiceState.idle) unawaited(app.cancelVoice());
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
      _cancelPreviewFromClosedOnboarding();
      if (app.voiceState != VoiceState.idle) unawaited(app.cancelVoice());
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

  // ---------------------------------------------------------------------------
  // Dry-run preview (UI-4.2)

  void _clearPreviewOverlay() {
    final id = _previewOverlayMarkId;
    if (id != null) {
      overlays.clearMark(id);
      _previewOverlayMarkId = null;
    }
  }

  @override
  Future<PreviewStartResult> startDryRunPreview(String text) async {
    final trimmed = text.trim();
    if (trimmed.isEmpty) throw SidecarException('text is required');
    if (_previewFromOnboarding || _activePreviewId != null) {
      throw SidecarException('A dry run is already running');
    }
    app.requireClient();
    final fromOnboarding = onboardingActive;
    final epoch = _previewEpoch;
    if (fromOnboarding) {
      _previewFromOnboarding = true;
      consoleVisible = false;
      await shell.hideMain();
      await Future<void>.delayed(const Duration(milliseconds: 300));
      // The window the user left in front once the setup window is gone.
      final deadline = DateTime.now().add(const Duration(milliseconds: 1500));
      WindowInfo? candidate;
      while (DateTime.now().isBefore(deadline)) {
        final window = await _queryActiveWindow();
        if (window != null && !_previewWindowTitles.contains(window.title)) {
          candidate = window;
          break;
        }
        await Future<void>.delayed(const Duration(milliseconds: 120));
      }
      _previewWindowInfo = candidate;
      _clearPreviewOverlay();
    }
    try {
      final result = await app.startPreview(trimmed);
      if (epoch == _previewEpoch) _activePreviewId = result.previewId;
      return result;
    } on Object {
      if (fromOnboarding && _previewFromOnboarding) {
        _previewFromOnboarding = false;
        _previewWindowInfo = null;
        _activePreviewId = null;
        _revealOnboarding();
      }
      rethrow;
    }
  }

  void _revealOnboarding() {
    if (!onboardingActive) return;
    consoleVisible = true;
    unawaited(shell.showMain());
  }

  void _showPreviewOverlay(RunEvent event) {
    final window = _previewWindowInfo;
    if (window == null || !window.hasRect) return;
    final name = (event.name ?? '').trim().toLowerCase();
    if (name != 'click' && name != 'scroll' && name != 'drag') return;
    final target = _targetIn(window, event);
    if (target == null) return;
    final toolCallId = (event.toolCallId ?? '').trim();
    final markId = 'preview:${toolCallId.isNotEmpty ? toolCallId : ++_overlayMarkCounter}';
    _clearPreviewOverlay();
    overlays.showMark(OverlayMarkSpec(
      id: markId,
      kind: OverlayMarkKind.values.byName(name),
      screenX: target.start.x,
      screenY: target.start.y,
      toScreenX: target.end?.x,
      toScreenY: target.end?.y,
      label: describePlannedTool(name, event.input),
      tone: OverlayTone.review,
      ttl: const Duration(milliseconds: 15000),
    ));
    _previewOverlayMarkId = markId;
  }

  void _handlePreviewEnd(PreviewEnd end) {
    _previewEpoch++;
    _clearPreviewOverlay();
    _previewWindowInfo = null;
    _activePreviewId = null;
    _previewFromOnboarding = false;
    _onboardingSignals.add(OnboardingPreviewEnd(end));
    if (onboardingActive && !consoleVisible) _revealOnboarding();
  }

  void _cancelPreviewFromClosedOnboarding() {
    final previewId = _activePreviewId;
    final wasOnboarding = _previewFromOnboarding;
    _previewEpoch++;
    _clearPreviewOverlay();
    _previewWindowInfo = null;
    _activePreviewId = null;
    _previewFromOnboarding = false;
    if (wasOnboarding && previewId != null) {
      unawaited(app.cancelPreview(previewId).catchError((Object _) {}));
    }
  }

  @override
  void onPreviewEvent(PreviewEvent event) {
    _onboardingSignals.add(OnboardingPreviewEvent(event));
    if (event.event.type == 'tool_call' && event.event.planned) _showPreviewOverlay(event.event);
  }

  @override
  void onPreviewEnd(PreviewEnd end) => _handlePreviewEnd(end);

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
  /// tool/smoke.ps1 on a release build: the runtime answers, the Dive Bar
  /// exists and renders, whisper is bundled. Prints ICODE_DIVE_SMOKE_OK or
  /// ICODE_DIVE_SMOKE_FAILED and quits with exit code 0 or 1.
  Future<void> runSmokeTest() async {
    final screenshotPath = (_env['ICODE_DIVE_SMOKE_SCREENSHOT'] ?? '').trim();
    String? failure;
    try {
      await app.waitForRuntime(timeout: const Duration(seconds: 15));
      if (!barCreated) throw StateError('Dive Bar window was not created');
      if (app.settingsSnapshot.whisper == null) {
        throw StateError('bundled whisper.cpp assets were not found');
      }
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
    _clearResultTimer();
    _clearBarSuppressTimer();
    _pollTimer?.cancel();
    _pollTimer = null;
    app.removeListener(sendBarState);
    await app.shutdown();
    clearOverlayMarks(immediate: true);
    overlays.dispose();
    _confirmRequests.clear();
    pill.dispose();
    _cancelPreviewFromClosedOnboarding();
    if (barCreated) {
      await shell.destroyPopup(barId);
      barCreated = false;
    }
    await _events?.cancel();
    await shell.quit(exitCode: exitCode);
  }

  // ---------------------------------------------------------------------------
  // Dive Bar state

  BarPhase deriveBarPhase() {
    if (!sidecarAlive) return BarPhase.offline;
    if (app.voiceState == VoiceState.listening) return BarPhase.listening;
    if (app.voiceState == VoiceState.processing) return BarPhase.transcribing;
    if (taskState == SidecarState.planning || taskState == SidecarState.executing) {
      return BarPhase.working;
    }
    if (taskState == SidecarState.reviewing || approvalPending > 0) return BarPhase.reviewing;
    final result = this.result;
    if (result != null) return result.kind;
    return BarPhase.idle;
  }

  BarState buildBarState() {
    final config = app.config;
    final settings = app.settings;
    String? nonEmpty(String? value) => (value ?? '').trim().isEmpty ? null : value!.trim();
    return BarState(
      phase: deriveBarPhase(),
      sidecarAlive: sidecarAlive,
      sidecarMessage: sidecarMessage,
      voiceState: app.voiceState.name,
      transcript: transcript,
      currentStep: currentStep,
      startedAt: taskStartedAt,
      approvalName: approvalName,
      approval: approval,
      model: nonEmpty(config?.model) ?? nonEmpty(settings.model) ?? settings.provider,
      policy: nonEmpty(config?.policy) ?? settings.policy,
      shortcut: pttShortcut,
      autoSubmitVoice: settings.autoSubmitVoice,
      result: result,
    );
  }

  void sendBarState({bool force = false}) {
    if (!barCreated) return;
    final state = buildBarState();
    if (state.phase != BarPhase.working && barClickThrough) {
      setBarClickThrough(false);
    }
    final json = encodeMessage('state', {'state': state.toJson()});
    if (!force && json == _lastBarStateJson) return;
    _lastBarStateJson = json;
    if (barReady) unawaited(shell.sendToPopup(barId, json));
  }

  void _sendToBar(String type, [Map<String, Object?> fields = const {}]) {
    if (barCreated && barReady) unawaited(shell.sendToPopup(barId, encodeMessage(type, fields)));
  }

  void _clearResultTimer() {
    _resultTimer?.cancel();
    _resultTimer = null;
  }

  void _scheduleResultClear() {
    _clearResultTimer();
    _resultTimer = Timer(barResultHold, () {
      _resultTimer = null;
      final result = this.result;
      if (result == null || result.kind == BarPhase.error) return;
      this.result = null;
      runtimeError = null;
      taskStartedAt = null;
      taskState = SidecarState.idle;
      sendBarState();
      updateTrayMenu();
    });
  }

  void dismissResult() {
    _clearResultTimer();
    result = null;
    runtimeError = null;
    taskStartedAt = null;
    if (taskState == SidecarState.done ||
        taskState == SidecarState.stopped ||
        taskState == SidecarState.error) {
      taskState = SidecarState.idle;
    }
    sendBarState();
    updateTrayMenu();
  }

  // ---------------------------------------------------------------------------
  // Dive Bar window

  Future<void> createBarWindow() async {
    if (barCreated) return;
    final display = displays.primary;
    final scale = display?.scale ?? 1;
    final area = display?.workArea ?? const ScreenRect(0, 0, 1280, 720);
    final width = (barWidth * scale).roundToDouble();
    final bounds = ScreenRect(
      (area.x + (area.width - width) / 2).roundToDouble(),
      area.y + (12 * scale).roundToDouble(),
      width,
      (barInitialHeight * scale).roundToDouble(),
    );
    barCreated = await shell.createPopup(id: barId, entrypoint: 'barMain', bounds: bounds);
    if (barCreated) barBounds = bounds;
  }

  double _scaleFor(ScreenRect rect) => displays.matching(rect)?.scale ?? 1;

  ScreenRect _clampToWorkArea(ScreenRect bounds) {
    final area = displays.matching(bounds)?.workArea;
    if (area == null) return bounds;
    final maxX = math.max(area.x, area.right - bounds.width);
    final maxY = math.max(area.y, area.bottom - bounds.height);
    return ScreenRect(
      clampDouble(bounds.x, area.x, maxX),
      clampDouble(bounds.y, area.y, maxY),
      bounds.width,
      bounds.height,
    );
  }

  void clampBarToDisplays() {
    final bounds = barBounds;
    if (!barCreated || bounds == null) return;
    final next = _clampToWorkArea(bounds);
    if (next != bounds) {
      barBounds = next;
      unawaited(shell.setPopupBounds(barId, next));
    }
  }

  /// [logicalHeight] is the bar's content height in logical pixels.
  void resizeBar(double logicalHeight) {
    final bounds = barBounds;
    if (!barCreated || bounds == null || !logicalHeight.isFinite) return;
    final scale = _scaleFor(bounds);
    final height = (clampDouble(logicalHeight.ceilToDouble(), barMinHeight, barMaxHeight) * scale)
        .roundToDouble();
    final width = (barWidth * scale).roundToDouble();
    if (bounds.height == height && bounds.width == width) return;
    final next = _clampToWorkArea(ScreenRect(bounds.x, bounds.y, width, height));
    barBounds = next;
    unawaited(shell.setPopupBounds(barId, next));
  }

  Future<void> _onBarMoved() async {
    final info = await shell.popupInfo(barId);
    if (info == null) return;
    barBounds = info.bounds;
    // Keep the logical width when the bar lands on a display with another scale.
    final width = (barWidth * _scaleFor(info.bounds)).roundToDouble();
    if (width != info.bounds.width) {
      final next = _clampToWorkArea(
        ScreenRect(info.bounds.x, info.bounds.y, width, info.bounds.height),
      );
      barBounds = next;
      unawaited(shell.setPopupBounds(barId, next));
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
    if (_barSuppressedForAction || !barCreated) return;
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

  void _clearBarSuppressTimer() {
    _barSuppressTimer?.cancel();
    _barSuppressTimer = null;
  }

  void restoreBarAfterSuppressedAction() {
    _clearBarSuppressTimer();
    if (!_barSuppressedForAction) return;
    _barSuppressedForAction = false;
    final wasVisible = _barSuppressedWasVisible;
    _barSuppressedWasVisible = false;
    if (wasVisible && !consoleVisible && sidecarAlive) showBarInactive();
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

  static Map<String, dynamic>? _inputOf(RunEvent event) {
    final input = event.input;
    return input is Map ? asJsonMap(input) : null;
  }

  /// The click/scroll point or both drag ends of a tool call.
  ({ScreenPoint start, ScreenPoint? end})? targetOf(RunEvent event) {
    final window = activeWindowInfo;
    return window == null ? null : _targetIn(window, event);
  }

  ({ScreenPoint start, ScreenPoint? end})? _targetIn(WindowInfo window, RunEvent event) {
    final input = _inputOf(event);
    if (!window.hasRect || input == null) return null;
    final name = (event.name ?? '').trim().toLowerCase();
    if (name == 'click' || name == 'scroll') {
      final x = _num(input['x']);
      final y = _num(input['y']);
      if (x == null || y == null) return null;
      final point = normalizedPoint(window, x, y);
      return point == null ? null : (start: point, end: null);
    }
    if (name == 'drag') {
      final fromX = _num(input['from_x']);
      final fromY = _num(input['from_y']);
      final toX = _num(input['to_x']);
      final toY = _num(input['to_y']);
      if (fromX == null || fromY == null || toX == null || toY == null) return null;
      final start = normalizedPoint(window, fromX, fromY);
      final end = normalizedPoint(window, toX, toY);
      if (start == null || end == null) return null;
      return (start: start, end: end);
    }
    return null;
  }

  ScreenPoint? approvalAnchorFor(RunEvent event) {
    final target = targetOf(event);
    if (target == null) return null;
    final end = target.end;
    if (end == null) return target.start;
    return (x: (target.start.x + end.x) / 2, y: (target.start.y + end.y) / 2);
  }

  bool actionTouchesBar(RunEvent event) {
    final bounds = barBounds;
    if (!barCreated || !barVisible || bounds == null) return false;
    final target = targetOf(event);
    if (target == null) return false;
    final barRect = bounds.inflate(8 * _scaleFor(bounds));
    final end = target.end;
    if (end == null) {
      final p = target.start;
      return p.x >= barRect.x && p.x <= barRect.right && p.y >= barRect.y && p.y <= barRect.bottom;
    }
    final rect = ScreenRect(
      math.min(target.start.x, end.x),
      math.min(target.start.y, end.y),
      (target.start.x - end.x).abs(),
      (target.start.y - end.y).abs(),
    );
    return rect.overlaps(barRect);
  }

  void _maybeSuppressBarForAction(RunEvent event) {
    if (!actionTouchesBar(event)) return;
    _barSuppressedForAction = true;
    _barSuppressedWasVisible = true;
    hideBarWindow();
    _clearBarSuppressTimer();
    _barSuppressTimer = Timer(barSuppressFor, restoreBarAfterSuppressedAction);
  }

  // ---------------------------------------------------------------------------
  // Overlay marks

  void clearOverlayMarks({bool immediate = false}) {
    for (final timer in _overlayClearTimers.values) {
      timer.cancel();
    }
    _overlayClearTimers.clear();
    _toolOverlayMarks.clear();
    overlays.clearAll(immediate: immediate);
  }

  void _showOverlayForToolCall(RunEvent event) {
    final name = (event.name ?? '').trim().toLowerCase();
    if (name != 'click' && name != 'scroll' && name != 'drag') return;
    final target = targetOf(event);
    if (target == null) return;
    final toolCallId = (event.toolCallId ?? '').trim();
    final toolKey = toolCallId.isNotEmpty ? toolCallId : 'overlay-${++_overlayMarkCounter}';
    final markId = 'tool:$toolKey';
    overlays.showMark(OverlayMarkSpec(
      id: markId,
      kind: OverlayMarkKind.values.byName(name),
      screenX: target.start.x,
      screenY: target.start.y,
      toScreenX: target.end?.x,
      toScreenY: target.end?.y,
      label: describeApprovalAction(name, event.input),
      tone: OverlayTone.action,
      ttl: const Duration(milliseconds: 15000),
    ));
    _toolOverlayMarks[toolKey] = markId;
  }

  void _scheduleOverlayClearForTool(RunEvent event) {
    final key = (event.toolCallId ?? '').trim();
    if (key.isEmpty) return;
    final markId = _toolOverlayMarks.remove(key);
    if (markId == null) return;
    _overlayClearTimers.remove(key)?.cancel();
    _overlayClearTimers[key] = Timer(const Duration(milliseconds: 650), () {
      _overlayClearTimers.remove(key);
      overlays.clearMark(markId);
    });
  }

  void _showOverlayForMarkEvent(RunEvent event) {
    final window = activeWindowInfo;
    final x = event.x?.toDouble();
    final y = event.y?.toDouble();
    if (window == null || x == null || y == null) return;
    final point = normalizedPoint(window, x, y);
    if (point == null) return;
    final label = (event.label ?? '').trim();
    overlays.showMark(OverlayMarkSpec(
      id: 'mark:${++_overlayMarkCounter}',
      kind: OverlayMarkKind.mark,
      screenX: point.x,
      screenY: point.y,
      label: label.isEmpty ? 'Mark' : label,
      tone: OverlayTone.note,
      ttl: const Duration(milliseconds: 4000),
    ));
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
      if (!barVisible && !isTaskActive) return;
      _pollInFlight = true;
      unawaited(_queryActiveWindow().then((window) {
        if (window == null) return;
        if (barCreated &&
            !barFocused &&
            !consoleVisible &&
            !pill.isFocused &&
            (barVisible || isTaskActive)) {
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
    if (onboardingActive) {
      // Hidden for a dry run: let the overlay mark the target, keep the bar away.
      if (!visible) overlays.resume();
      return;
    }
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
        'iCode Dive',
        'Still running in the system tray. Use Quit in the tray menu to exit.',
      ));
    }
  }

  // ---------------------------------------------------------------------------
  // Tray

  void updateTrayMenu() {
    if (quitting) return;
    final active = isTaskActive;
    final key = 'tray:$active';
    if (key == _lastTrayKey) return;
    _lastTrayKey = key;
    unawaited(shell.setTray(tooltip: 'iCode Dive', items: [
      const TrayItem(id: 'bar', label: 'Show Dive Bar'),
      const TrayItem(id: 'console', label: 'Open Console'),
      TrayItem(id: 'stop', label: 'Stop current task', enabled: active),
      const TrayItem.separator(),
      const TrayItem(id: 'quit', label: 'Quit'),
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
        showMainWindow(ConsoleSection.task);
      case 'menu':
        switch (event['item']) {
          case 'bar':
            showBarFocus();
          case 'console':
            showMainWindow(ConsoleSection.task);
          case 'stop':
            unawaited(app.stopTask().catchError((Object err) {
              runtimeError = '$err';
              sendBarState();
            }));
          case 'quit':
            unawaited(shutdownAndQuit());
        }
    }
  }

  // ---------------------------------------------------------------------------
  // Actions shared by the Bar, the Pill and the Console

  /// Submits a task typed or spoken into the Dive Bar.
  Future<void> submitFromBar(String text) async {
    // Give the foreground back to the target app before the harness observes.
    await releaseBarFocus();
    final taskId = await app.submitTaskText(text);
    _clearResultTimer();
    clearOverlayMarks();
    pill.hide();
    _confirmRequests.clear();
    result = null;
    runtimeError = null;
    currentStep = 'Planning next step…';
    approvalPending = 0;
    approvalName = null;
    approval = null;
    if (!isTaskActive) taskState = SidecarState.planning;
    taskStartedAt ??= DateTime.now().millisecondsSinceEpoch;
    _console.add(ConsoleTaskStarted(taskId, text.trim()));
    sendBarState();
    updateTrayMenu();
  }

  /// Answers an approval once, from the Bar, the Pill or the Console.
  Future<void> confirm(String requestId, bool allow) {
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
      await app.requireClient().confirm(id, allow);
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
    if (isTaskActive || app.voiceState != VoiceState.idle) {
      throw SettingsException('Cannot change settings while a task or voice session is active');
    }
    await app.saveSettings(next, secret: secret, onProgress: onProgress);
    await shell.setContentProtection(contentProtectionEnabled);
  }

  // ---------------------------------------------------------------------------
  // AppHooks

  void _resetRuntimeState([String? message]) {
    _clearResultTimer();
    clearOverlayMarks(immediate: true);
    pill.hide();
    _confirmRequests.clear();
    _clearBarSuppressTimer();
    _barSuppressedForAction = false;
    _barSuppressedWasVisible = false;
    transcript = null;
    taskState = SidecarState.idle;
    currentStep = null;
    approvalPending = 0;
    approvalName = null;
    approval = null;
    runtimeError = null;
    taskStartedAt = null;
    result = null;
    if (message != null) sidecarMessage = message;
    sendBarState();
    updateTrayMenu();
  }

  @override
  void onRuntimeReset() => _resetRuntimeState('restarting sidecar…');

  @override
  void onConfigChanged() => sendBarState();

  @override
  void onSidecarStatus(SidecarStatus status) {
    sidecarAlive = status.alive;
    sidecarMessage = status.message;
    if (!status.alive) {
      clearOverlayMarks(immediate: true);
      pill.hide();
      _confirmRequests.clear();
      if (_previewFromOnboarding || _activePreviewId != null) {
        _handlePreviewEnd(PreviewEnd(
          previewId: _activePreviewId ?? '',
          error: (status.message ?? '').isNotEmpty
              ? status.message
              : 'Runtime went offline during the dry run.',
          finishReason: 'error',
        ));
      }
    }
    updateTrayMenu();
    sendBarState();
  }

  @override
  void onRunEvent(RunEvent event) {
    switch (event.type) {
      case 'state':
        final state = event.state;
        if (state != null) {
          taskState = state;
          if (state == SidecarState.planning) {
            runtimeError = null;
            currentStep = 'Planning next step…';
            if (result != null) {
              _clearResultTimer();
              result = null;
            }
            taskStartedAt ??= DateTime.now().millisecondsSinceEpoch;
          }
        }
        sendBarState();
        updateTrayMenu();
      case 'tool_call':
        currentStep = describeToolCall(event.name ?? '', event.input, active: true);
        _maybeSuppressBarForAction(event);
        _showOverlayForToolCall(event);
        sendBarState();
      case 'tool_result':
        currentStep = null;
        restoreBarAfterSuppressedAction();
        _scheduleOverlayClearForTool(event);
        sendBarState();
      case 'mark':
        _showOverlayForMarkEvent(event);
      case 'approval_request':
        approvalPending += 1;
        approvalName = event.name;
        currentStep = 'Waiting for your approval…';
        final requestId = (event.requestId ?? '').trim();
        final next = BarApproval(
          requestId: requestId.isNotEmpty
              ? requestId
              : 'approval-${DateTime.now().millisecondsSinceEpoch}',
          toolCallId: event.toolCallId,
          name: (event.name ?? '').isEmpty ? 'action' : event.name!,
          action: describeApprovalAction(event.name ?? '', event.input),
          reason: event.reason,
        );
        approval = next;
        // An approval pauses before execution: bring the Bar back even if the
        // upcoming action had hidden it.
        restoreBarAfterSuppressedAction();
        sendBarState();
        if (!consoleVisible) {
          showBarInactive();
          final anchor = approvalAnchorFor(event);
          if (anchor != null) {
            pill.show(
              PillApproval(
                requestId: next.requestId,
                action: next.action,
                reason: next.reason,
                countdownMs: confirmCountdownMs,
              ),
              anchor,
            );
          } else {
            pill.hide();
          }
        } else {
          pill.hide();
          unawaited(shell.flashMain(true));
        }
      case 'approval_resolved':
        final resolvedId = (event.requestId ?? '').trim();
        if (resolvedId.isNotEmpty) {
          pill.hideForRequest(resolvedId);
          _confirmRequests.remove(resolvedId);
        }
        approvalPending = math.max(0, approvalPending - 1);
        if (resolvedId.isNotEmpty && approval?.requestId == resolvedId) approval = null;
        if (approvalPending == 0) {
          approvalName = null;
          approval = null;
          pill.hide();
          _confirmRequests.clear();
          unawaited(shell.flashMain(false));
        }
        sendBarState();
      case 'run_end':
        final reason = event.finishReason;
        final kind = reason == 'done'
            ? BarPhase.done
            : (reason == 'stopped' ? BarPhase.stopped : BarPhase.error);
        final started = taskStartedAt;
        final durationMs =
            started != null ? math.max(0, DateTime.now().millisecondsSinceEpoch - started) : null;
        final error = (event.error ?? '').isNotEmpty ? event.error! : null;
        final message =
            kind == BarPhase.error ? (error ?? 'Task finished: ${reason ?? 'error'}') : null;
        _clearResultTimer();
        restoreBarAfterSuppressedAction();
        clearOverlayMarks();
        pill.hide();
        _confirmRequests.clear();
        taskState = kind == BarPhase.done
            ? SidecarState.done
            : (kind == BarPhase.stopped ? SidecarState.stopped : SidecarState.error);
        result = BarResult(kind: kind, message: message, durationMs: durationMs);
        runtimeError = kind == BarPhase.error ? message : null;
        approvalPending = 0;
        approvalName = null;
        approval = null;
        currentStep = null;
        if (kind != BarPhase.error) _scheduleResultClear();
        unawaited(shell.flashMain(false));
        sendBarState();
        updateTrayMenu();
    }
  }

  @override
  void onVoiceEvent(VoiceEvent event) {
    switch (event.type) {
      case 'voice_state':
        if (event.state == VoiceState.listening) runtimeError = null;
        sendBarState();
      case 'voice_transcript':
        final text = (event.text ?? '').trim();
        if (text.isNotEmpty && !onboardingActive) {
          transcript = text;
          sendBarState();
        }
    }
  }

  @override
  bool onPttEvent(PttEvent event) {
    if (onboardingActive) {
      _onboardingSignals.add(OnboardingPtt(event.action));
      return true;
    }
    if (consoleVisible) return true;
    switch (event.action) {
      case 'pressed':
        if (barCreated && !barVisible) {
          barVisible = true;
          unawaited(shell.showPopup(barId));
        }
        unawaited(_startVoice());
      case 'released':
        unawaited(app.stopVoice());
      case 'stop':
        unawaited(app.cancelVoice());
    }
    return true;
  }

  Future<void> _startVoice() async {
    final phase = deriveBarPhase();
    if (phase == BarPhase.working || phase == BarPhase.reviewing) {
      onVoiceError('A task is already running');
      return;
    }
    try {
      await app.startVoice();
    } on Object catch (err) {
      onVoiceError('$err');
    }
  }

  @override
  bool onTranscript(String text, [VoiceEvent? event]) {
    if (onboardingActive) {
      int? ms(String key) {
        final value = event?.data[key];
        return value is num ? value.round() : null;
      }

      _onboardingSignals.add(OnboardingTranscript(
        text,
        durationMs: ms('durationMs'),
        processingMs: ms('processingMs'),
      ));
      return true;
    }
    _sendToBar('transcript', {'text': text});
    return true;
  }

  @override
  void onVoiceError(String message) {
    if (onboardingActive) {
      _onboardingSignals.add(OnboardingVoiceError(message));
      return;
    }
    _sendToBar('error', {'message': message});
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
        if (id == barId) {
          barFocused = focused;
          if (!focused) {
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
        if (event['id'] == showBarHotkeyId && !consoleVisible) showBarFocus();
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
        sendBarState(force: true);
      case 'captured':
        final capture = _barCapture;
        if (capture != null && !capture.isCompleted) capture.complete(message);
      case 'resize':
        final height = message['height'];
        if (height is num) resizeBar(height.toDouble());
      case 'hide':
        hideBarWindow();
      case 'focus':
        showBarFocus();
      case 'openConsole':
        final section =
            ConsoleSection.values.where((s) => s.name == message['section']).firstOrNull;
        if (section != null) showMainWindow(section);
      case 'dismissResult':
        dismissResult();
      case 'setClickThrough':
        final regions = message['regions'];
        setBarClickThrough(message['enabled'] == true, [
          if (regions is List)
            for (final region in regions)
              if (region is Map) ScreenRect.fromMap(region),
        ]);
      case 'submit':
        await _reply(message, () async {
          await submitFromBar(message['text'] as String? ?? '');
          return null;
        });
      case 'stop':
        await _reply(message, () async {
          await app.stopTask();
          return null;
        });
      case 'confirm':
        await _reply(message, () async {
          await confirm(message['requestId'] as String? ?? '', message['allow'] == true);
          return null;
        });
      case 'voiceStart':
        unawaited(_startVoice());
      case 'voiceStop':
        unawaited(app.stopVoice());
      case 'voiceCancel':
        unawaited(app.cancelVoice());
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
        await confirm(message['requestId'] as String? ?? '', message['allow'] == true);
        reply({'ok': true});
      } on Object catch (err) {
        reply({'ok': false, 'error': '$err'});
      }
      return;
    }
    pill.handlePopupMessage(message);
  }
}
