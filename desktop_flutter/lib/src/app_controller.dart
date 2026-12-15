import 'dart:async';
import 'dart:io';

import 'package:flutter/widgets.dart';

import 'keep_awake.dart';
import 'models.dart';
import 'paths.dart';
import 'sidecar_client.dart';
import 'voice_controller.dart';

class TimelineEntry {
  const TimelineEntry(this.id, this.event, this.time);

  final int id;
  final RunEvent event;
  final String time;
}

/// UI state and actions for the desktop shell.
///
/// Port of the state in desktop/src/renderer/App.tsx plus the sidecar wiring
/// in desktop/src/main/main.ts.
class AppController extends ChangeNotifier {
  AppController({
    required this.client,
    required this.dataDir,
    KeepAwake? keepAwake,
  }) : _keepAwake = keepAwake ?? KeepAwake() {
    voice = VoiceController(
      client: client,
      onState: _onVoiceState,
      onTranscript: (text, _) => _onTranscript(text),
      onError: (message, [_]) => _setError(message),
    );
  }

  static const maxTimelineEntries = 200;
  static const _runningStates = {
    SidecarState.planning,
    SidecarState.executing,
    SidecarState.reviewing,
  };
  static const _errorFinishReasons = {'error', 'failed', 'guard', 'timeout', 'max_steps'};

  final SidecarClient client;
  final String dataDir;
  final KeepAwake _keepAwake;
  late final VoiceController voice;
  final inputController = TextEditingController();
  final _subscriptions = <StreamSubscription<Object?>>[];

  bool sidecarAlive = false;
  String sidecarMessage = 'starting sidecar…';
  ConfigView? config;
  SidecarState taskState = SidecarState.idle;
  String? activeTaskId;
  final List<TimelineEntry> timeline = [];
  List<String> plan = const [];
  final Map<String, RunEvent> approvals = {};
  final Set<String> confirming = {};
  String? latestFramePath;
  RunEvent? frameMeta;
  bool submitting = false;
  String? error;
  VoiceState voiceState = VoiceState.idle;

  int _nextEntryId = 1;
  bool _taskBusy = false;
  bool _micHeld = false;
  bool _disposed = false;
  bool _shuttingDown = false;

  bool get isRunning =>
      _runningStates.contains(taskState) ||
      (activeTaskId != null && taskState == SidecarState.idle);

  /// The latest frame, if it lies inside the sidecar's data directory.
  File? get latestFrameFile {
    final path = latestFramePath;
    if (path == null || !isInsideDir(path, dataDir)) {
      return null;
    }
    return File(path);
  }

  Future<void> init() async {
    _subscriptions
      ..add(client.events.listen(handleEvent))
      ..add(client.status.listen(_applyStatus))
      ..add(client.voiceEvents.listen(_onVoiceEvent))
      ..add(client.pttEvents.listen(_onPttEvent));
    _applyStatus(client.lastStatus);
    await client.start();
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
    unawaited(client.getConfig().then((value) {
      config = value;
      _notify();
    }, onError: (_) {
      // The sidecar may still be starting.
    }));
  }

  @visibleForTesting
  void handleEvent(RunEvent event) {
    timeline.add(TimelineEntry(_nextEntryId++, event, _clock(DateTime.now())));
    if (timeline.length > maxTimelineEntries) {
      timeline.removeRange(0, timeline.length - maxTimelineEntries);
    }

    switch (event.type) {
      case 'state':
        final state = event.state;
        if (state != null) {
          taskState = state;
        }
      case 'plan_updated':
        plan = event.items ?? const [];
      case 'frame':
        final path = event.path;
        if (path != null && path.isNotEmpty) {
          _evictFrame(latestFramePath);
          latestFramePath = path;
          frameMeta = event;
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
  }

  Future<void> submitInput() async {
    if (inputController.text.trim().isEmpty || isRunning || submitting) {
      return;
    }
    await submitTaskText(inputController.text);
  }

  Future<bool> submitTaskText(String rawText) async {
    final text = rawText.trim();
    if (text.isEmpty) {
      return false;
    }
    if (isRunning || submitting || _taskBusy) {
      _setError('A task is already running');
      return false;
    }
    submitting = true;
    _taskBusy = true;
    error = null;
    timeline.clear();
    plan = const [];
    approvals.clear();
    _evictFrame(latestFramePath);
    latestFramePath = null;
    frameMeta = null;
    taskState = SidecarState.idle;
    activeTaskId = null;
    _notify();
    try {
      final result = await client.submitTask(text);
      if (!result.accepted) {
        _taskBusy = false;
        error = 'task was not accepted';
        return false;
      }
      activeTaskId = result.taskId;
      inputController.clear();
      return true;
    } on Object catch (err) {
      _taskBusy = false;
      error = '$err';
      activeTaskId = null;
      taskState = SidecarState.idle;
      return false;
    } finally {
      submitting = false;
      _notify();
    }
  }

  Future<void> stopTask() async {
    _setError(null);
    try {
      await client.stopTask();
    } on Object catch (err) {
      _setError('$err');
    }
  }

  Future<void> confirm(String requestId, bool allow) async {
    confirming.add(requestId);
    error = null;
    _notify();
    try {
      await client.confirm(requestId, allow);
    } on Object catch (err) {
      error = '$err';
    } finally {
      confirming.remove(requestId);
      _notify();
    }
  }

  Future<void> startVoice() async {
    if (!sidecarAlive) {
      _setError('Sidecar is not available');
      return;
    }
    if (_taskBusy || isRunning || submitting) {
      _setError('A task is already running');
      return;
    }
    _setError(null);
    await voice.start();
  }

  void micPressed() {
    if (voiceState != VoiceState.idle) {
      return;
    }
    _micHeld = true;
    unawaited(startVoice());
  }

  void micReleased() {
    if (!_micHeld) {
      return;
    }
    _micHeld = false;
    unawaited(voice.stop());
  }

  void micCanceled() {
    if (!_micHeld) {
      return;
    }
    _micHeld = false;
    unawaited(voice.cancel());
  }

  /// Releases the microphone and stops the sidecar. Safe to call twice.
  Future<void> shutdown() async {
    if (_shuttingDown) {
      return;
    }
    _shuttingDown = true;
    _keepAwake.set(false);
    await voice.dispose();
    await client.shutdown();
  }

  @override
  void dispose() {
    _disposed = true;
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    _keepAwake.set(false);
    inputController.dispose();
    super.dispose();
  }

  void _applyStatus(SidecarStatus status) {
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
  }

  void _onPttEvent(PttEvent event) {
    switch (event.action) {
      case 'pressed':
        unawaited(startVoice());
      case 'released':
        unawaited(voice.stop());
      case 'stop':
        _keepAwake.set(false);
        unawaited(voice.cancel());
    }
  }

  void _onVoiceState(VoiceState state) {
    voiceState = state;
    _notify();
  }

  void _onTranscript(String text) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) {
      return;
    }
    inputController.text = trimmed;
    error = null;
    if (_taskBusy || isRunning || submitting) {
      _setError('A task is already running; the transcript is in the command bar.');
      return;
    }
    _notify();
    unawaited(submitTaskText(trimmed));
  }

  void _setError(String? message) {
    error = message;
    _notify();
  }

  void _notify() {
    if (!_disposed) {
      notifyListeners();
    }
  }

  static void _evictFrame(String? path) {
    if (path != null) {
      unawaited(FileImage(File(path)).evict());
    }
  }

  static String _clock(DateTime time) {
    String two(int value) => value.toString().padLeft(2, '0');
    return '${two(time.hour)}:${two(time.minute)}:${two(time.second)}';
  }
}
