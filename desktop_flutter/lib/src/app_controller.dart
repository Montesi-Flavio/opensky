import 'dart:async';
import 'dart:io';

import 'package:flutter/widgets.dart';

import 'keep_awake.dart';
import 'models.dart';
import 'secrets.dart';
import 'settings.dart';
import 'sidecar_client.dart';
import 'voice_controller.dart';

/// Starts a sidecar with [args] and the whole [environment] it runs with.
typedef SidecarFactory = SidecarClient Function(
  List<String> args,
  Map<String, String> environment,
);

class TimelineEntry {
  const TimelineEntry(this.id, this.event, this.time, this.receivedAt);

  final int id;
  final RunEvent event;
  final String time;

  /// Milliseconds since epoch.
  final int receivedAt;
}

/// Lets the desktop shell (Dive Bar, pill, overlays, tray) follow the
/// sidecar. Port of the event fan-out in desktop/src/main/main.ts.
mixin AppHooks {
  void onRunEvent(RunEvent event) {}
  void onSidecarStatus(SidecarStatus status) {}
  void onVoiceEvent(VoiceEvent event) {}

  /// Returns true when the shell handled the push-to-talk event.
  bool onPttEvent(PttEvent event) => false;

  /// Returns true when the shell handled the transcript. [event] carries the
  /// audio duration and processing time when the sidecar reported them.
  bool onTranscript(String text, [VoiceEvent? event]) => false;
  void onVoiceError(String message) {}

  /// The sidecar was restarted and the run state cleared.
  void onRuntimeReset() {}
  void onConfigChanged() {}

  /// A `preview.event` / `preview.end` notification of a dry-run preview.
  void onPreviewEvent(PreviewEvent event) {}
  void onPreviewEnd(PreviewEnd end) {}
}

/// Sidecar wiring and the Console's live-task state.
///
/// Port of the state in desktop/src/renderer/App.tsx plus the sidecar wiring
/// in desktop/src/main/main.ts. Window management lives in
/// [ShellController](shell/shell_controller.dart).
class AppController extends ChangeNotifier {
  AppController({
    required this._sidecarFactory,
    required this.dataDir,
    this.settingsPath,
    this.secrets,
    AppSettings? settings,
    Map<String, String>? environment,
    WhisperPaths? Function()? whisperResolver,
    bool? isWindows,
    KeepAwake? keepAwake,
  })  : env = environment ?? Platform.environment,
        _whisperResolver = whisperResolver ?? (() => null),
        _isWindows = isWindows ?? Platform.isWindows,
        _keepAwake = keepAwake ?? KeepAwake() {
    this.settings = settings ??
        (settingsPath != null ? loadSettingsFile(settingsPath!) : const AppSettings());
    voice = VoiceController(
      client: requireClient,
      onState: _onVoiceState,
      onTranscript: _onTranscript,
      onError: (message, [_]) => _onVoiceError(message),
    );
  }

  static const maxTimelineEntries = 200;
  static const _runningStates = {
    SidecarState.planning,
    SidecarState.executing,
    SidecarState.reviewing,
  };
  static const _errorFinishReasons = {'error', 'failed', 'guard', 'timeout', 'max_steps'};

  final SidecarFactory _sidecarFactory;
  final String dataDir;

  /// Where settings are saved; null keeps them in memory only.
  final String? settingsPath;

  /// The process environment (launch switches such as ICODE_DIVE_BRIDGE).
  final Map<String, String> env;

  /// Where the provider API key is kept; null keeps no key.
  final SecretStore? secrets;
  final WhisperPaths? Function() _whisperResolver;
  final bool _isWindows;
  final KeepAwake _keepAwake;
  late final VoiceController voice;
  final _subscriptions = <StreamSubscription<Object?>>[];
  SidecarClient? _client;

  /// Set by the desktop shell.
  AppHooks? hooks;

  /// Saved settings (settings.json); the sidecar runs with them.
  late AppSettings settings;
  int? _sidecarPid;
  bool restarting = false;

  bool sidecarAlive = false;
  String sidecarMessage = 'starting sidecar…';
  ConfigView? config;
  SidecarState taskState = SidecarState.idle;
  String? activeTaskId;

  /// The prompt of the live task.
  String taskPrompt = '';
  final List<TimelineEntry> timeline = [];
  final Map<String, RunEvent> approvals = {};
  bool submitting = false;
  VoiceState voiceState = VoiceState.idle;

  int _nextEntryId = 1;
  bool _taskBusy = false;
  bool _disposed = false;
  bool _shuttingDown = false;

  bool get isRunning =>
      _runningStates.contains(taskState) ||
      (activeTaskId != null && taskState == SidecarState.idle);

  /// Whether the Console has a live task to show.
  bool get hasLive =>
      activeTaskId != null || timeline.isNotEmpty || _runningStates.contains(taskState);

  bool get voiceBusy => voiceState != VoiceState.idle;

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
    throw SidecarException(lastError == null ? 'runtime did not respond' : '$lastError');
  }

  /// The running sidecar. Throws when there is none, like Electron's
  /// `requireClient`.
  SidecarClient requireClient() {
    final client = _client;
    if (client == null) {
      throw SidecarException('sidecar is not available');
    }
    return client;
  }

  SettingsSnapshot get settingsSnapshot => SettingsSnapshot(
        settings: settings,
        whisper: _whisperResolver(),
        apiKeyConfigured: secrets?.hasApiKey() ?? false,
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

  @visibleForTesting
  void handleEvent(RunEvent event) {
    final now = DateTime.now();
    timeline.add(TimelineEntry(_nextEntryId++, event, _clock(now), now.millisecondsSinceEpoch));
    if (timeline.length > maxTimelineEntries) {
      timeline.removeRange(0, timeline.length - maxTimelineEntries);
    }

    switch (event.type) {
      case 'state':
        final state = event.state;
        if (state != null) {
          taskState = state;
        }
      case 'approval_request':
        final requestId = event.requestId;
        if (requestId != null) {
          approvals[requestId] = event;
        }
      case 'approval_resolved':
        final requestId = event.requestId;
        if (requestId != null) {
          approvals.remove(requestId);
        }
      case 'run_end':
        _taskBusy = false;
        approvals.clear();
        final reason = event.finishReason;
        if (reason == 'done') {
          taskState = SidecarState.done;
        } else if (reason == 'stopped') {
          taskState = SidecarState.stopped;
        } else if (_errorFinishReasons.contains(reason)) {
          taskState = SidecarState.error;
        }
    }
    _notify();
    hooks?.onRunEvent(event);
  }

  /// Submits a task. Throws [SidecarException] when it was not accepted.
  Future<String> submitTaskText(String rawText) async {
    final text = rawText.trim();
    if (text.isEmpty) {
      throw SidecarException('Task is empty');
    }
    if (isRunning || submitting || _taskBusy) {
      throw SidecarException('A task is already running');
    }
    submitting = true;
    _taskBusy = true;
    _notify();
    try {
      final result = await requireClient().submitTask(text);
      if (!result.accepted) {
        _taskBusy = false;
        throw SidecarException('Task was not accepted');
      }
      // Like the Console's CONSOLE_TASK handler: keep only this task's events.
      activeTaskId = result.taskId;
      taskPrompt = text;
      timeline.removeWhere((entry) => entry.event.taskId != result.taskId);
      approvals.clear();
      taskState = SidecarState.idle;
      return result.taskId;
    } on SidecarException {
      _taskBusy = false;
      rethrow;
    } on Object catch (err) {
      _taskBusy = false;
      throw SidecarException('$err');
    } finally {
      submitting = false;
      _notify();
    }
  }

  Future<void> stopTask() => requireClient().stopTask();

  /// Starts a voice session. Throws [SidecarException] when it cannot.
  Future<void> startVoice() async {
    if (!sidecarAlive) {
      throw SidecarException('Runtime is offline');
    }
    if (_taskBusy || isRunning || submitting) {
      throw SidecarException('A task is already running');
    }
    if (voiceState != VoiceState.idle) {
      return;
    }
    await voice.start();
  }

  Future<void> stopVoice() async {
    if (voiceState == VoiceState.listening) {
      await voice.stop();
    }
  }

  Future<void> cancelVoice() => voice.cancel();

  Future<List<RunMeta>> listRuns({int limit = 100}) => requireClient().listRuns(limit: limit);

  Future<RunDetail> getRun(String runId) => requireClient().getRun(runId);

  Future<void> clearRuns() => requireClient().clearRuns();

  Future<ModelCheckResult> checkModel() => requireClient().checkModel();

  /// Starts a dry-run preview of [text]; see [SidecarClient.startPreview].
  Future<PreviewStartResult> startPreview(String text) => requireClient().startPreview(text);

  Future<void> cancelPreview(String previewId) => requireClient().cancelPreview(previewId);

  /// Validates and saves [next] and the API key change in [secret], then
  /// restarts the sidecar with them. Throws [SettingsException],
  /// [SecretStoreException] or [SidecarException] with a message for the UI.
  /// [onProgress] gets `saving`, `restarting`, `ready` or `error`.
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  }) async {
    final invalid = next.validate();
    if (invalid != null) {
      throw SettingsException(invalid);
    }
    if (isRunning || submitting || _taskBusy || voiceBusy) {
      throw SettingsException('Cannot change settings while a task or voice session is active');
    }
    onProgress?.call('saving');
    try {
      if (secret != null) {
        final store = secrets;
        if (store == null) {
          throw const SecretStoreException('secure storage is not initialized');
        }
        final key = secret.apiKey?.trim() ?? '';
        if (secret.clear) {
          await store.clearApiKey();
        } else if (key.isNotEmpty) {
          await store.setApiKey(key);
        }
      }
      final path = settingsPath;
      if (path != null) {
        await saveSettingsFile(path, next);
      }
      settings = next;
      onProgress?.call('restarting');
      await _restartSidecar();
      onProgress?.call('ready');
    } on Object catch (err) {
      onProgress?.call('error', '$err');
      rethrow;
    }
  }

  /// Releases the microphone and stops the sidecar. Safe to call twice.
  Future<void> shutdown() async {
    if (_shuttingDown) {
      return;
    }
    _shuttingDown = true;
    _keepAwake.set(false);
    await voice.dispose();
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
    final apiKey = await secrets?.getApiKey();
    final client = _sidecarFactory(
      buildSidecarArgs(
        settings: settings,
        env: env,
        dataDir: dataDir,
        whisper: _whisperResolver(),
        isWindows: _isWindows,
      ),
      buildSidecarEnvironment(env, apiKey),
    );
    _client = client;
    _subscriptions
      ..add(client.events.listen(handleEvent))
      ..add(client.status.listen(_applyStatus))
      ..add(client.voiceEvents.listen(_onVoiceEvent))
      ..add(client.pttEvents.listen(_onPttEvent))
      ..add(client.previewEvents.listen((event) => hooks?.onPreviewEvent(event)))
      ..add(client.previewEnds.listen((end) => hooks?.onPreviewEnd(end)));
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
      _resetRunState();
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
      lastError == null ? 'sidecar did not become ready' : 'sidecar did not become ready: $lastError',
    );
  }

  void _resetRunState() {
    _taskBusy = false;
    timeline.clear();
    approvals.clear();
    taskState = SidecarState.idle;
    activeTaskId = null;
    taskPrompt = '';
  }

  @override
  void dispose() {
    _disposed = true;
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    _keepAwake.set(false);
    super.dispose();
  }

  void _applyStatus(SidecarStatus status) {
    if (restarting && !status.alive) {
      return;
    }
    // Task ids start again at task_1 in a new engine process, so the previous
    // process's live events would show under the next task.
    if (status.alive && status.pid != null) {
      if (_sidecarPid != null && _sidecarPid != status.pid) {
        _resetRunState();
      }
      _sidecarPid = status.pid;
    }
    sidecarAlive = status.alive;
    if (status.alive) {
      sidecarMessage = status.pid != null ? 'connected · pid ${status.pid}' : 'connected';
    } else {
      sidecarMessage = status.message ?? 'sidecar disconnected';
      _keepAwake.set(false);
      _taskBusy = false;
      unawaited(voice.cancel());
    }
    _notify();
    hooks?.onSidecarStatus(status);
    if (status.alive && config == null) {
      unawaited(refreshConfig());
    }
  }

  void _onVoiceEvent(VoiceEvent event) {
    if (event.type == 'voice_state') {
      if (event.state == VoiceState.listening) {
        _keepAwake.set(true);
      } else if (event.state == VoiceState.idle) {
        _keepAwake.set(false);
      }
    }
    voice.handleEvent(event);
    hooks?.onVoiceEvent(event);
  }

  void _onPttEvent(PttEvent event) {
    if (event.action == 'stop') {
      _keepAwake.set(false);
    }
    if (hooks?.onPttEvent(event) ?? false) {
      return;
    }
    switch (event.action) {
      case 'pressed':
        unawaited(startVoice().catchError((Object err) => _onVoiceError('$err')));
      case 'released':
        unawaited(stopVoice());
      case 'stop':
        unawaited(voice.cancel());
    }
  }

  void _onVoiceState(VoiceState state) {
    voiceState = state;
    _notify();
  }

  void _onTranscript(String text, [VoiceEvent? event]) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) {
      return;
    }
    if (hooks?.onTranscript(trimmed, event) ?? false) {
      return;
    }
    if (settings.autoSubmitVoice && !(_taskBusy || isRunning || submitting)) {
      unawaited(submitTaskText(trimmed).then((_) {}, onError: (Object err) => _onVoiceError('$err')));
    }
  }

  void _onVoiceError(String message) {
    hooks?.onVoiceError(message);
  }

  void _notify() {
    if (!_disposed) {
      notifyListeners();
    }
  }

  static String _clock(DateTime time) {
    String two(int value) => value.toString().padLeft(2, '0');
    return '${two(time.hour)}:${two(time.minute)}:${two(time.second)}';
  }
}
