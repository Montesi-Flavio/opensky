// Typed views over the sidecar's JSON-RPC payloads.
//
// Mirrors desktop/src/shared/rpc.ts. Event objects keep the raw map so that
// unknown event types and fields still reach the timeline unchanged.

enum SidecarState {
  idle,
  planning,
  executing,
  reviewing,
  done,
  stopped,
  error;

  static SidecarState? parse(Object? value) {
    for (final state in values) {
      if (state.name == value) {
        return state;
      }
    }
    return null;
  }
}

enum VoiceState {
  idle,
  listening,
  processing;

  static VoiceState? parse(Object? value) {
    for (final state in values) {
      if (state.name == value) {
        return state;
      }
    }
    return null;
  }
}

Map<String, dynamic> asJsonMap(Object? value) {
  if (value is Map<String, dynamic>) {
    return value;
  }
  if (value is Map) {
    return value.map((key, item) => MapEntry('$key', item));
  }
  return const {};
}

String? _string(Map<String, dynamic> data, String key) {
  final value = data[key];
  return value is String ? value : null;
}

int? _int(Map<String, dynamic> data, String key) {
  final value = data[key];
  return value is num ? value.toInt() : null;
}

class RunEvent {
  const RunEvent(this.data);

  final Map<String, dynamic> data;

  String get type => _string(data, 'type') ?? '';
  String? get taskId => _string(data, 'taskId');
  String? get toolCallId => _string(data, 'toolCallId');
  String? get timestamp => _string(data, 'timestamp');
  String? get stateName => _string(data, 'state');
  SidecarState? get state => SidecarState.parse(data['state']);
  String? get requestId => _string(data, 'requestId');
  String? get name => _string(data, 'name');
  Object? get input => data['input'];
  bool? get ok => data['ok'] is bool ? data['ok'] as bool : null;
  bool? get allowed => data['allowed'] is bool ? data['allowed'] as bool : null;
  String? get reason => _string(data, 'reason');
  String? get text => _string(data, 'text');
  String? get error => _string(data, 'error');
  String? get frameId => _string(data, 'frameId');
  String? get path => _string(data, 'path');
  int? get width => _int(data, 'width');
  int? get height => _int(data, 'height');
  num? get x => data['x'] is num ? data['x'] as num : null;
  num? get y => data['y'] is num ? data['y'] as num : null;
  String? get label => _string(data, 'label');
  String? get finishReason => _string(data, 'finishReason');
  String? get summary => _string(data, 'summary');
  int? get droppedMessages => _int(data, 'droppedMessages');
  int? get estimatedTokens => _int(data, 'estimatedTokens');

  /// Set on events of a dry-run preview (UI-4.2).
  bool get dryRun => data['dryRun'] == true;

  /// A tool call the model planned but that was not executed.
  bool get planned => data['planned'] == true;
  int? get plannedCount => _int(data, 'plannedCount');

  List<String>? get items {
    final value = data['items'];
    if (value is! List) {
      return null;
    }
    return [for (final item in value) '$item'];
  }
}

class ConfigView {
  const ConfigView({
    required this.version,
    required this.mode,
    required this.model,
    this.baseUrl,
    this.bridge,
    this.policy,
    this.sttProvider,
    this.sttModel,
    this.sttBaseUrl,
  });

  factory ConfigView.fromJson(Map<String, dynamic> json) => ConfigView(
        version: _string(json, 'version') ?? '',
        mode: _string(json, 'mode') ?? '',
        model: _string(json, 'model') ?? '',
        baseUrl: _string(json, 'baseUrl'),
        bridge: _string(json, 'bridge'),
        policy: _string(json, 'policy'),
        sttProvider: _string(json, 'sttProvider'),
        sttModel: _string(json, 'sttModel'),
        sttBaseUrl: _string(json, 'sttBaseUrl'),
      );

  final String version;
  final String mode;
  final String model;
  final String? baseUrl;
  final String? bridge;
  final String? policy;
  final String? sttProvider;
  final String? sttModel;
  final String? sttBaseUrl;
}

class VoiceEvent {
  const VoiceEvent(this.data);

  final Map<String, dynamic> data;

  String get type => _string(data, 'type') ?? '';
  String? get sessionId => _string(data, 'sessionId');
  VoiceState? get state => VoiceState.parse(data['state']);
  String? get text => _string(data, 'text');
  bool get isFinal => data['final'] == true;
  String? get code => _string(data, 'code');
  String? get message => _string(data, 'message');
}

class PttEvent {
  const PttEvent(this.data);

  final Map<String, dynamic> data;

  /// `pressed`, `released` or `stop`.
  String get action => _string(data, 'action') ?? '';
}

/// `window.active` result. The rect is in physical screen pixels.
class WindowInfo {
  const WindowInfo({
    required this.id,
    this.title,
    this.x = 0,
    this.y = 0,
    this.width = 0,
    this.height = 0,
    this.dpiScale,
  });

  static WindowInfo? tryParse(Object? raw) {
    if (raw is! Map) return null;
    final json = asJsonMap(raw);
    final id = _string(json, 'id')?.trim() ?? '';
    if (id.isEmpty) return null;
    final rect = json['rect'] is Map ? asJsonMap(json['rect']) : const <String, dynamic>{};
    num n(String key) => rect[key] is num && (rect[key] as num).isFinite ? rect[key] as num : 0;
    final scale = json['dpiScale'];
    return WindowInfo(
      id: id,
      title: _string(json, 'title'),
      x: n('x').toDouble(),
      y: n('y').toDouble(),
      width: n('width').toDouble(),
      height: n('height').toDouble(),
      dpiScale: scale is num ? scale.toDouble() : null,
    );
  }

  final String id;
  final String? title;
  final double x;
  final double y;
  final double width;
  final double height;
  final double? dpiScale;

  bool get hasRect => width > 0 && height > 0;
}

class SidecarStatus {
  const SidecarStatus({required this.alive, this.pid, this.message});

  final bool alive;
  final int? pid;
  final String? message;
}

class PreviewStartResult {
  const PreviewStartResult({required this.previewId, required this.accepted});

  factory PreviewStartResult.fromJson(Map<String, dynamic> json) => PreviewStartResult(
        previewId: _string(json, 'previewId') ?? '',
        accepted: json['accepted'] == true,
      );

  final String previewId;
  final bool accepted;
}

/// A `preview.event` notification: one event of a dry-run preview.
class PreviewEvent {
  const PreviewEvent({required this.previewId, required this.event});

  factory PreviewEvent.fromJson(Map<String, dynamic> json) {
    final event = json['event'];
    return PreviewEvent(
      previewId: _string(json, 'previewId') ?? '',
      event: RunEvent(event is Map ? asJsonMap(event) : const {}),
    );
  }

  final String previewId;
  final RunEvent event;
}

/// A `preview.end` notification.
class PreviewEnd {
  const PreviewEnd({
    required this.previewId,
    this.dryRun = true,
    this.plannedCount = 0,
    this.summary,
    this.error,
    this.finishReason,
    this.cancelled = false,
  });

  factory PreviewEnd.fromJson(Map<String, dynamic> json) => PreviewEnd(
        previewId: _string(json, 'previewId') ?? '',
        dryRun: json['dryRun'] != false,
        plannedCount: _int(json, 'plannedCount') ?? 0,
        summary: _string(json, 'summary'),
        error: _string(json, 'error'),
        finishReason: _string(json, 'finishReason'),
        cancelled: json['cancelled'] == true,
      );

  final String previewId;
  final bool dryRun;
  final int plannedCount;
  final String? summary;
  final String? error;
  final String? finishReason;
  final bool cancelled;
}

class SubmitResult {
  const SubmitResult({required this.taskId, required this.accepted});

  factory SubmitResult.fromJson(Map<String, dynamic> json) => SubmitResult(
        taskId: _string(json, 'taskId') ?? '',
        accepted: json['accepted'] == true,
      );

  final String taskId;
  final bool accepted;
}

class VoiceStartResult {
  const VoiceStartResult({required this.sessionId, required this.state});

  factory VoiceStartResult.fromJson(Map<String, dynamic> json) => VoiceStartResult(
        sessionId: _string(json, 'sessionId') ?? '',
        state: VoiceState.parse(json['state']) ?? VoiceState.listening,
      );

  final String sessionId;
  final VoiceState state;
}

class ModelCheckResult {
  const ModelCheckResult({
    required this.ok,
    required this.provider,
    required this.model,
    required this.available,
    required this.latencyMs,
    this.baseUrl,
    this.vision,
    this.detail,
  });

  factory ModelCheckResult.fromJson(Map<String, dynamic> json) => ModelCheckResult(
        ok: json['ok'] == true,
        provider: _string(json, 'provider') ?? '',
        model: _string(json, 'model') ?? '',
        available: json['available'] == true,
        latencyMs: _int(json, 'latencyMs') ?? 0,
        baseUrl: _string(json, 'baseUrl'),
        vision: json['vision'] is bool ? json['vision'] as bool : null,
        detail: _string(json, 'detail'),
      );

  final bool ok;
  final String provider;
  final String model;
  final bool available;
  final int latencyMs;
  final String? baseUrl;
  final bool? vision;
  final String? detail;

  bool get healthy => ok && available;

  /// Same wording as the Electron shell.
  String get label {
    if (!ok) {
      return detail != null && detail!.isNotEmpty ? 'check failed · $detail' : 'check failed';
    }
    final visionLabel = switch (vision) {
      true => 'vision',
      false => 'no vision',
      null => 'vision unknown',
    };
    return '${available ? 'available' : 'unavailable'} · $visionLabel · ${latencyMs}ms';
  }
}

class RunMeta {
  const RunMeta(this.data);

  final Map<String, dynamic> data;

  String get runId => _string(data, 'runId') ?? '';
  String get taskId => _string(data, 'taskId') ?? '';
  String get text => _string(data, 'text') ?? '';
  String? get startedAt => _string(data, 'startedAt');
  String? get finishedAt => _string(data, 'finishedAt');
  String? get finishReason => _string(data, 'finishReason');
  String? get summary => _string(data, 'summary');
  String? get error => _string(data, 'error');
  int? get iterations => _int(data, 'iterations');
  String? get policy => _string(data, 'policy');
  String? get mode => _string(data, 'mode');
  String? get model => _string(data, 'model');

  Duration? get duration {
    final start = DateTime.tryParse(startedAt ?? '');
    final end = DateTime.tryParse(finishedAt ?? '');
    if (start == null || end == null || end.isBefore(start)) {
      return null;
    }
    return end.difference(start);
  }
}

class RunDetail {
  const RunDetail({required this.meta, required this.events});

  factory RunDetail.fromJson(Map<String, dynamic> json) {
    final events = json['events'];
    return RunDetail(
      meta: RunMeta(asJsonMap(json['meta'])),
      events: [
        if (events is List)
          for (final event in events) RunEvent(asJsonMap(event)),
      ],
    );
  }

  final RunMeta meta;
  final List<RunEvent> events;
}
