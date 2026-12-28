import 'dart:async';
import 'dart:io';

import 'package:flutter/widgets.dart';
import 'package:record/record.dart' show AudioRecorder, InputDevice;

import 'i18n/errors.dart';
import 'i18n/i18n.dart';
import 'keep_awake.dart';
import 'live_controller.dart';
import 'models.dart';
import 'secrets.dart';
import 'settings.dart';
import 'sidecar_client.dart';

/// Starts a sidecar with [args] and the whole [environment] it runs with.
typedef SidecarFactory = SidecarClient Function(
  List<String> args,
  Map<String, String> environment,
);

/// Lets the desktop shell (Dive Bar, pill, overlays, tray) follow the
/// sidecar and the voice session. Port of the event fan-out in
/// desktop/src/main/main.ts.
mixin AppHooks {
  void onSidecarStatus(SidecarStatus status) {}

  /// A `live.event` of the current session (audio included), or the synthetic
  /// `closed` event sent when the runtime goes offline.
  void onLiveEvent(LiveEvent event) {}

  /// The session's state changed (also for local changes such as `connecting`).
  void onLiveState(LiveState state) {}

  /// A session error meant for the Dive Bar.
  void onLiveError(String message) {}

  /// The sidecar was restarted and the runtime state cleared.
  void onRuntimeReset() {}
  void onConfigChanged() {}

  /// The UI locale changed (language setting saved, or the OS language
  /// changed while the setting is `system`).
  void onLocaleChanged(DiveLocale locale) {}
}

/// Sidecar wiring and the voice session (agent or realtime mode).
///
/// Port of the sidecar wiring and runtime state in desktop/src/main/main.ts,
/// plus the LiveController that Electron keeps in the Dive Bar's renderer.
/// Window management lives in [ShellController](shell/shell_controller.dart).
class AppController extends ChangeNotifier {
  AppController({
    required this._sidecarFactory,
    required this.dataDir,
    this.settingsPath,
    this.secrets,
    AppSettings? settings,
    Map<String, String>? environment,
    KeepAwake? keepAwake,
    LiveController Function(AppController app)? liveFactory,
    String Function()? systemLocale,
    Future<List<InputDevice>> Function({bool requestAccess})? inputDevices,
  })  : _inputDevices = inputDevices ?? listMicrophones,
        env = environment ?? Platform.environment,
        _keepAwake = keepAwake ?? KeepAwake(),
        _systemLocale = systemLocale ?? (() => Platform.localeName) {
    this.settings = settings ??
        (settingsPath != null ? loadSettingsFile(settingsPath!) : const AppSettings());
    locale = ValueNotifier(resolveLocale(this.settings.language, _systemLocale()));
    live = liveFactory?.call(this) ??
        LiveController(
          client: requireClient,
          onState: _onLiveState,
          onEvent: _onLiveEvent,
          onError: _onLiveError,
          locale: () => locale.value,
        );
  }

  final SidecarFactory _sidecarFactory;
  final String dataDir;

  /// Where settings are saved; null keeps them in memory only.
  final String? settingsPath;

  /// The process environment (launch switches such as ICODE_DIVE_BRIDGE).
  final Map<String, String> env;

  /// Where the API keys are kept; null keeps no key.
  final SecretStore? secrets;
  final KeepAwake _keepAwake;
  final String Function() _systemLocale;
  late final LiveController live;

  /// The effective UI locale (port of `currentLocale` in main.ts).
  late final ValueNotifier<DiveLocale> locale;

  /// Translates into the current UI locale.
  Translator get t => Translator(locale.value);
  final _subscriptions = <StreamSubscription<Object?>>[];
  SidecarClient? _client;

  /// Set by the desktop shell.
  AppHooks? hooks;

  /// Re-reads the OS language when the setting is `system` (refreshSystemLocale
  /// in main.ts).
  void refreshSystemLocale() {
    if (settings.language != 'system') return;
    _applyLocale(resolveLocale('system', _systemLocale()));
  }

  void _applyLocale(DiveLocale next) {
    if (next == locale.value) return;
    locale.value = next;
    hooks?.onLocaleChanged(next);
  }

  /// Saved settings (settings.json); the sidecar runs with them.
  late AppSettings settings;
  int? _sidecarPid;
  bool restarting = false;

  bool sidecarAlive = false;
  String sidecarMessage = 'starting sidecar…';
  ConfigView? config;

  /// The realtime session's state (`idle` when there is none).
  LiveState liveState = LiveState.idle;

  bool _disposed = false;
  bool _shuttingDown = false;

  /// A realtime session is open, opening or closing.
  bool get liveActive => liveState.isActive;

  /// [sidecarMessage] in the UI locale.
  String get sidecarMessageText => localizeStatusMessage(sidecarMessage, locale.value);

  /// Process id of the running sidecar, if it reported one.
  int? get sidecarPid => sidecarAlive ? _sidecarPid : null;

  /// Pings the sidecar until it answers or [timeout] passes.
  Future<void> waitForRuntime({Duration timeout = const Duration(seconds: 8)}) async {
    // Counted in attempts rather than wall-clock time, so tests can drive it.
    final attempts = (timeout.inMilliseconds / 250).ceil();
    Object? lastError;
    for (var attempt = 0; attempt < attempts; attempt++) {
      try {
        await requireClient().ping().timeout(const Duration(seconds: 1));
        return;
      } on Object catch (err) {
        lastError = err;
        await Future<void>.delayed(const Duration(milliseconds: 250));
      }
    }
    throw SidecarException(
      lastError == null ? t('onboarding.runtimeDidNotRespond') : localizeErrorMessage(lastError, locale.value),
    );
  }

  /// The running sidecar. Throws when there is none, like Electron's
  /// `requireClient`.
  SidecarClient requireClient() {
    final client = _client;
    if (client == null) {
      throw SidecarException(t('main.error.sidecarNotAvailable'));
    }
    return client;
  }

  SettingsSnapshot get settingsSnapshot => SettingsSnapshot(
        settings: settings,
        configuredKeys: secrets?.stored ?? const {},
        dataDir: dataDir,
      );

  Future<void> init() async {
    final client = await _startSidecar();
    await client.start();
    if (!identical(client, _client)) {
      return;
    }
    // The status stream delivers asynchronously; apply the result now.
    _applyStatus(client.lastStatus);
    if (!client.isRunning) {
      return;
    }
    unawaited(client.ping().then((_) {
      if (!sidecarAlive) {
        sidecarAlive = true;
        sidecarMessage = 'connected';
        _notify();
      }
    }, onError: (_) {
      // Status comes from the process manager.
    }));
  }

  // ---------------------------------------------------------------------------
  // Voice session (ensureSession, stopLive, … in BarApp.tsx)

  /// What the next session continues when the user chose: a saved run, or
  /// nothing ([_newConversation]). Kept until a session really opens.
  String? _continueRunId;
  bool _newConversation = false;

  /// Starts listening in a new conversation or, with [continueRunId], in that
  /// of a saved run (fork addition). A running session ends first.
  Future<void> startConversation({String? continueRunId}) async {
    if (liveActive) await stopLive();
    _continueRunId = continueRunId;
    _newConversation = continueRunId == null;
    await ensureLiveSession();
  }

  /// The open session is a turn-based agent session.
  bool get liveAgentMode => live.isAgentMode;

  /// Agent mode: an utterance is being recorded.
  bool get liveRecording => live.isRecording;

  /// Opens a session in the saved voice mode unless one is open. In agent mode
  /// it starts recording the first utterance at once; in realtime mode it uses
  /// the saved provider. [captureAudio] false opens it for typed turns: no
  /// microphone, and manual turn detection when the screen is shared. Throws
  /// [SidecarException] with a message for the Dive Bar.
  Future<void> ensureLiveSession({bool captureAudio = true}) async {
    if (!sidecarAlive) {
      throw SidecarException(t('bar.error.runtimeOffline'));
    }
    if (liveActive) {
      return;
    }
    final s = settings;
    final provider = s.liveProvider.trim();
    if (!s.agentMode && provider.isEmpty) {
      throw SidecarException(t('bar.error.noProvider'));
    }
    String? error;
    final previousOnError = _liveErrorSink;
    _liveErrorSink = (message) => error ??= message;
    final continueRecent = s.rememberConversations && !_newConversation && _continueRunId == null;
    try {
      if (s.agentMode) {
        await live.startAgent(
          AgentStartParams(
            planner: s.agentProvider,
            model: s.agentModel,
            fileSearch: s.fileSearch,
            saveTranscript: s.rememberConversations,
            continueRunId: _continueRunId,
            continueRecent: continueRecent,
          ),
          inputDeviceId: s.liveInputDeviceId,
        );
        if (captureAudio) await live.startRecording();
      } else {
        await live.start(
        LiveStartParams(
          provider: provider,
          model: s.liveModel,
          region: s.liveRegion,
          workspaceId: s.liveWorkspaceId,
          vadMode: !captureAudio && s.liveVideoEnabled ? 'manual' : null,
          outputAudio: s.liveSpeakReplies,
          fileSearch: s.fileSearch,
          saveTranscript: s.rememberConversations,
          continueRunId: _continueRunId,
          continueRecent: continueRecent,
          video: LiveVideoConfig(enabled: s.liveVideoEnabled, fps: s.liveFps),
        ),
        captureAudio: captureAudio,
        inputDeviceId: s.liveInputDeviceId,
        );
      }
    } finally {
      _liveErrorSink = previousOnError;
    }
    final failure = error;
    if (failure != null && !liveActive) {
      if (failure.contains(t('errors.sidecar.runNotFound')) || failure.contains(t('errors.sidecar.runUnreadable'))) {
        // The picked run is gone: do not fail on it again.
        _continueRunId = null;
      }
      throw SidecarException(failure);
    }
    if (failure != null) {
      _onLiveError(failure);
    }
  }

  /// The mic button: interrupts a running session, otherwise opens one.
  Future<void> startOrInterruptLive() async {
    if (liveActive) {
      await live.interrupt();
      return;
    }
    await ensureLiveSession();
  }

  /// Sends a typed turn, opening a session for it when needed.
  Future<void> sendLiveText(String text) async {
    final trimmed = text.trim();
    if (trimmed.isEmpty) {
      return;
    }
    await ensureLiveSession(captureAudio: false);
    await live.sendText(trimmed);
  }

  Future<void> stopLive() => live.stop();

  Future<void> interruptLive() => live.interrupt();

  /// Agent mode: records the next utterance, opening a session when needed.
  Future<void> recordAgentUtterance() async {
    if (!liveActive) return ensureLiveSession();
    await live.startRecording();
  }

  /// Agent mode: ends the utterance and submits it.
  Future<void> commitAgentUtterance() => live.stopRecordingAndCommit();

  /// Answers a coding handoff; returns its new status.
  Future<String> resolveHarnessChoice({
    required String pendingId,
    required String action,
    String? workspaceId,
    String? harness,
    String? prompt,
    String? path,
  }) =>
      requireClient().resolveHarnessChoice(
        pendingId: pendingId,
        action: action,
        workspaceId: workspaceId,
        harness: harness,
        prompt: prompt,
        path: path,
      );

  Future<List<LiveProviderInfo>> listLiveProviders() => requireClient().listLiveProviders();

  final Future<List<InputDevice>> Function({bool requestAccess}) _inputDevices;

  /// The microphones for the Settings picker (`enumerateDevices` in
  /// SettingsView.tsx). [requestAccess] asks for microphone permission first,
  /// like the Refresh button upstream.
  Future<List<InputDevice>> listInputDevices({bool requestAccess = false}) =>
      _inputDevices(requestAccess: requestAccess);

  Future<List<RunMeta>> listRuns({int limit = 100}) => requireClient().listRuns(limit: limit);

  Future<RunDetail> getRun(String runId) => requireClient().getRun(runId);

  Future<void> clearRuns() async {
    await requireClient().clearRuns();
    _continueRunId = null;
  }

  Future<List<ApprovalGrant>> listGrants() => requireClient().listGrants();

  /// Revokes one grant, or all of them when [id] is null.
  Future<void> revokeGrants({String? id}) => requireClient().revokeGrants(id: id);

  /// Validates and saves [next] and the API key changes in [secret], then
  /// restarts the sidecar with them. Throws [SettingsException],
  /// [SecretStoreException] or [SidecarException] with a message for the UI.
  /// [onProgress] gets `saving`, `restarting`, `ready` or `error`.
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  }) async {
    final invalid = next.validate(locale.value);
    if (invalid != null) {
      throw SettingsException(invalid);
    }
    if (liveActive) {
      throw SettingsException(t('main.error.settingsWhileLive'));
    }
    onProgress?.call('saving');
    try {
      if (secret != null && !secret.isEmpty) {
        final store = secrets;
        if (store == null) {
          throw SecretStoreException(t('main.error.secureStorageNotInitialized'));
        }
        for (final kind in ApiKeyKind.values) {
          final key = secret.keys[kind]?.trim() ?? '';
          if (secret.clear.contains(kind)) {
            await store.clear(kind);
          } else if (key.isNotEmpty) {
            await store.set(kind, key);
          }
        }
      }
      final path = settingsPath;
      if (path != null) {
        await saveSettingsFile(path, next);
      }
      // Agent runs do not record their provider, so the sidecar would continue the
      // last conversation with the new one.
      if (next.agentProvider != settings.agentProvider) _newConversation = true;
      settings = next;
      onProgress?.call('restarting');
      await _restartSidecar();
      _applyLocale(resolveLocale(next.language, _systemLocale()));
      onProgress?.call('ready');
    } on Object catch (err) {
      onProgress?.call('error', '$err');
      rethrow;
    }
  }

  /// Ends the session, releases the microphone and stops the sidecar. Safe to
  /// call twice.
  Future<void> shutdown() async {
    if (_shuttingDown) {
      return;
    }
    _shuttingDown = true;
    _keepAwake.set(false);
    await live.dispose();
    await _stopSidecar();
  }

  Future<void> refreshConfig() async {
    final client = _client;
    if (client == null) return;
    try {
      config = await client.getConfig();
      _notify();
      hooks?.onConfigChanged();
    } on Object {
      // The sidecar may still be starting.
    }
  }

  Future<SidecarClient> _startSidecar() async {
    final store = secrets;
    final keys = {
      if (store != null)
        for (final kind in store.stored) kind: ?await store.get(kind),
    };
    final client = _sidecarFactory(
      buildSidecarArgs(settings: settings, env: env, dataDir: dataDir),
      buildSidecarEnvironment(env, keys),
    );
    client.errorFactory = (info) => SidecarException(localizeSidecarRpcError(locale.value, info));
    _client = client;
    _subscriptions
      ..add(client.status.listen(_applyStatus))
      ..add(client.liveEvents.listen(live.handleEvent));
    _applyStatus(client.lastStatus);
    return client;
  }

  Future<void> _stopSidecar() async {
    final client = _client;
    _client = null;
    for (final subscription in _subscriptions) {
      await subscription.cancel();
    }
    _subscriptions.clear();
    await client?.dispose();
  }

  Future<void> _restartSidecar() async {
    restarting = true;
    sidecarAlive = false;
    sidecarMessage = 'restarting sidecar…';
    _notify();
    hooks?.onSidecarStatus(SidecarStatus(alive: false, message: sidecarMessage));
    try {
      await _stopSidecar();
      config = null;
      hooks?.onRuntimeReset();
      final client = await _startSidecar();
      sidecarMessage = 'restarting sidecar…';
      await client.start();
      if (!client.isRunning) {
        throw SidecarException(client.lastStatus.message ?? 'sidecar did not start');
      }
      _applyStatus(client.lastStatus);
      await _waitForPing(client);
      config = await client.getConfig();
      hooks?.onConfigChanged();
    } finally {
      restarting = false;
      final client = _client;
      if (client != null && !client.isRunning) {
        // Show why the new sidecar is down instead of "restarting".
        _applyStatus(client.lastStatus);
      }
      _notify();
    }
  }

  Future<void> _waitForPing(SidecarClient client) async {
    final deadline = DateTime.now().add(const Duration(seconds: 4));
    Object? lastError;
    while (DateTime.now().isBefore(deadline)) {
      try {
        await client.ping().timeout(const Duration(seconds: 1));
        return;
      } on Object catch (err) {
        lastError = err;
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
    }
    throw SidecarException(
      lastError == null
          ? t('status.sidecarDidNotBecomeReady')
          : t('status.sidecarDidNotBecomeReadyDetail', {'detail': localizeErrorMessage(lastError, locale.value)}),
    );
  }

  @override
  void dispose() {
    _disposed = true;
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    _keepAwake.set(false);
    locale.dispose();
    super.dispose();
  }

  void _applyStatus(SidecarStatus status) {
    if (restarting && !status.alive) {
      return;
    }
    if (status.alive && status.pid != null) {
      _sidecarPid = status.pid;
    }
    sidecarAlive = status.alive;
    if (status.alive) {
      sidecarMessage = status.pid != null ? 'connected · pid ${status.pid}' : 'connected';
    } else {
      sidecarMessage = status.message ?? 'sidecar disconnected';
      config = null;
      _keepAwake.set(false);
      if (live.state != LiveState.idle || live.sessionId != null) {
        unawaited(live.abandon());
        hooks?.onLiveEvent(const LiveEvent({'type': 'closed', 'reason': 'runtime_offline'}));
      }
    }
    _notify();
    hooks?.onSidecarStatus(status);
    if (status.alive && config == null) {
      unawaited(refreshConfig());
    }
  }

  void _onLiveState(LiveState state) {
    liveState = state;
    if (state == LiveState.ready || state == LiveState.listening) {
      _continueRunId = null;
      _newConversation = false;
    }
    _keepAwake.set(state.isActive);
    _notify();
    hooks?.onLiveState(state);
  }

  void _onLiveEvent(LiveEvent event) {
    hooks?.onLiveEvent(event);
  }

  /// Where session errors go; [ensureLiveSession] catches start failures.
  void Function(String message)? _liveErrorSink;

  void _onLiveError(String message) {
    final sink = _liveErrorSink;
    if (sink != null) {
      sink(message);
      return;
    }
    hooks?.onLiveError(message);
  }

  void _notify() {
    if (!_disposed) {
      notifyListeners();
    }
  }
}

/// Lists the audio input devices through a short-lived recorder; empty when
/// the platform cannot list them.
Future<List<InputDevice>> listMicrophones({bool requestAccess = false}) async {
  final recorder = AudioRecorder();
  try {
    if (requestAccess) await recorder.hasPermission();
    final devices = await recorder.listInputDevices();
    return [for (final device in devices) if (device.id.trim().isNotEmpty) device];
  } on Object {
    return const [];
  } finally {
    unawaited(recorder.dispose().catchError((Object _) {}));
  }
}
