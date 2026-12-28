// Typed views over the sidecar's JSON-RPC payloads.
//
// Mirrors desktop/src/shared/rpc.ts. Event objects keep the raw map so that
// unknown event types and fields still reach the timeline unchanged.

import 'dart:convert';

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
  const ConfigView({required this.version, this.bridge, this.policy});

  factory ConfigView.fromJson(Map<String, dynamic> json) => ConfigView(
        version: _string(json, 'version') ?? '',
        bridge: _string(json, 'bridge'),
        policy: _string(json, 'policy'),
      );

  final String version;
  final String? bridge;
  final String? policy;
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

/// A standing "always allow" for one kind of action ([tool]) in one
/// application ([app], its process name).
class ApprovalGrant {
  const ApprovalGrant(this.data);

  final Map<String, dynamic> data;

  String get id => _string(data, 'id') ?? '';
  String get tool => _string(data, 'tool') ?? '';
  String get app => _string(data, 'app') ?? '';
  String? get title => _string(data, 'title');
  String? get createdAt => _string(data, 'createdAt');
  String? get lastUsedAt => _string(data, 'lastUsedAt');
  int get uses => _int(data, 'uses') ?? 0;
}

/// "hrclient.exe" or "C:\\x\\HRClient.exe" -> "HRClient".
String appDisplayName(String app) {
  var name = app.trim();
  final slash = name.lastIndexOf(RegExp(r'[\\/]'));
  if (slash >= 0) name = name.substring(slash + 1);
  if (name.toLowerCase().endsWith('.exe')) name = name.substring(0, name.length - 4);
  return name;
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

// ---------------------------------------------------------------------------
// Realtime (live) sessions: the only model path since upstream v0.3.0.

enum LiveState {
  connecting,
  ready,
  listening,

  /// Agent mode: the utterance is being turned into text.
  transcribing,
  speaking,
  thinking,
  acting,
  idle,
  closing,
  closed;

  static LiveState? parse(Object? value) {
    for (final state in values) {
      if (state.name == value) {
        return state;
      }
    }
    return null;
  }

  /// A session is open (or being opened or closed).
  bool get isActive => this != idle && this != closed;
}

class LiveCapabilities {
  const LiveCapabilities(this.data);

  final Map<String, dynamic> data;

  bool get audioOut => data['audioOut'] == true;

  /// `frames`, `image_items` or `none`.
  String? get videoMode => _string(data, 'videoMode');
  bool get toolCalling => data['toolCalling'] == true;
  int? get maxFps => _int(data, 'maxFps');
}

class LiveModelInfo {
  const LiveModelInfo({required this.id, this.label, this.isDefault = false});

  factory LiveModelInfo.fromJson(Map<String, dynamic> json) => LiveModelInfo(
        id: _string(json, 'id') ?? '',
        label: _string(json, 'label'),
        isDefault: json['default'] == true,
      );

  final String id;
  final String? label;
  final bool isDefault;
}

class LiveProviderInfo {
  const LiveProviderInfo({
    required this.id,
    required this.name,
    this.region,
    this.models = const [],
    this.capabilities = const LiveCapabilities({}),
    this.docsUrl,
    this.consoleUrl,
    this.experimental = false,
  });

  factory LiveProviderInfo.fromJson(Map<String, dynamic> json) {
    final models = json['models'];
    return LiveProviderInfo(
      id: _string(json, 'id') ?? '',
      name: _string(json, 'name') ?? _string(json, 'id') ?? '',
      region: _string(json, 'region'),
      models: [
        if (models is List)
          for (final model in models)
            if (model is Map) LiveModelInfo.fromJson(asJsonMap(model)),
      ],
      capabilities: LiveCapabilities(asJsonMap(json['capabilities'])),
      docsUrl: _string(json, 'docsUrl'),
      consoleUrl: _string(json, 'consoleUrl'),
      experimental: json['experimental'] == true,
    );
  }

  final String id;
  final String name;
  final String? region;
  final List<LiveModelInfo> models;
  final LiveCapabilities capabilities;
  final String? docsUrl;
  final String? consoleUrl;
  final bool experimental;

  /// The model marked default, else the first one, else ''.
  String get defaultModel {
    for (final model in models) {
      if (model.isDefault) return model.id;
    }
    return models.isEmpty ? '' : models.first.id;
  }
}

class LiveVideoConfig {
  const LiveVideoConfig({this.enabled, this.fps, this.maxWidth, this.quality});

  final bool? enabled;
  final int? fps;
  final int? maxWidth;
  final int? quality;

  Map<String, Object> toJson() => {
        'enabled': ?enabled,
        'fps': ?fps,
        'maxWidth': ?maxWidth,
        'quality': ?quality,
      };
}

class LiveStartParams {
  const LiveStartParams({
    required this.provider,
    this.model,
    this.region,
    this.workspaceId,
    this.instructions,
    this.vadMode,
    this.outputAudio = false,
    this.fileSearch = false,
    this.saveTranscript = false,
    this.continueRunId,
    this.continueRecent = false,
    this.video,
  });

  final String provider;
  final String? model;
  final String? region;
  final String? workspaceId;
  final String? instructions;

  /// `manual` for typed sessions that share the screen.
  final String? vadMode;
  final bool outputAudio;

  /// Enables the sidecar's `find_files` tool for this session.
  final bool fileSearch;

  /// Saves what is said in the run's journal.
  final bool saveTranscript;

  /// Gives the model the conversation of this saved run or, with
  /// [continueRecent], of the latest one if it just ended.
  final String? continueRunId;
  final bool continueRecent;
  final LiveVideoConfig? video;

  /// Like the Electron LIVE_START handler: strings trimmed, empty values left out.
  Map<String, Object> toJson() {
    String? trimmed(String? value) {
      final text = value?.trim() ?? '';
      return text.isEmpty ? null : text;
    }

    return {
      'provider': provider.trim(),
      'model': ?trimmed(model),
      'region': ?trimmed(region),
      'workspaceId': ?trimmed(workspaceId),
      'instructions': ?instructions,
      'vadMode': ?vadMode,
      'outputAudio': outputAudio,
      if (fileSearch) 'fileSearch': true,
      if (saveTranscript) 'saveTranscript': true,
      'continueRunId': ?trimmed(continueRunId),
      if (continueRecent) 'continueRecent': true,
      'video': ?video?.toJson(),
    };
  }
}

class LiveStartResult {
  const LiveStartResult({
    required this.sessionId,
    required this.provider,
    required this.state,
    this.model,
    this.capabilities = const LiveCapabilities({}),
  });

  factory LiveStartResult.fromJson(Map<String, dynamic> json) => LiveStartResult(
        sessionId: _string(json, 'sessionId') ?? '',
        provider: _string(json, 'provider') ?? '',
        model: _string(json, 'model'),
        state: LiveState.parse(json['state']) ?? LiveState.ready,
        capabilities: LiveCapabilities(asJsonMap(json['capabilities'])),
      );

  final String sessionId;
  final String provider;
  final String? model;
  final LiveState state;
  final LiveCapabilities capabilities;
}

/// `agent.start`: a turn-based session with push-to-talk audio. The planner's
/// API key never crosses the RPC; the sidecar has it in its environment.
class AgentStartParams {
  const AgentStartParams({
    this.planner = 'minimax',
    this.model,
    this.fileSearch = false,
    this.saveTranscript = false,
    this.continueRunId,
    this.continueRecent = false,
  });

  /// The provider preset the sidecar was started with, and its planner model
  /// (null or empty: the sidecar's).
  final String planner;
  final String? model;

  /// The fork's options, the same as in [LiveStartParams].
  final bool fileSearch;
  final bool saveTranscript;
  final String? continueRunId;
  final bool continueRecent;

  Map<String, Object> toJson() {
    final runId = continueRunId?.trim() ?? '';
    final model = this.model?.trim() ?? '';
    return {
      'planner': planner.trim(),
      if (model.isNotEmpty) 'model': model,
      if (fileSearch) 'fileSearch': true,
      if (saveTranscript) 'saveTranscript': true,
      if (runId.isNotEmpty) 'continueRunId': runId,
      if (continueRecent) 'continueRecent': true,
    };
  }
}

class AgentStartResult {
  const AgentStartResult({required this.sessionId, required this.state, this.model});

  factory AgentStartResult.fromJson(Map<String, dynamic> json) => AgentStartResult(
        sessionId: _string(json, 'sessionId') ?? '',
        state: LiveState.parse(json['state']) ?? LiveState.ready,
        model: _string(json, 'model'),
      );

  final String sessionId;
  final LiveState state;
  final String? model;
}

// ---------------------------------------------------------------------------
// Coding handoff: what a `harness_choice` event asks the user to confirm.

/// A project or a coding agent the handoff can go to.
class HarnessTarget {
  const HarnessTarget({required this.id, required this.label, this.available = true});

  final String id;
  final String label;
  final bool available;

  static List<HarnessTarget> _list(Object? raw, String labelKey) => [
        if (raw is List)
          for (final item in raw)
            if (item is Map)
              if (asJsonMap(item) case final json when (_string(json, 'id') ?? '').isNotEmpty)
                HarnessTarget(
                  id: _string(json, 'id')!,
                  label: _string(json, labelKey) ?? _string(json, 'id')!,
                  available: json['available'] != false,
                ),
      ];
}

/// The active window the handoff was asked from.
class HarnessVisualContext {
  const HarnessVisualContext({
    this.windowTitle = '',
    this.processName = '',
    this.framePath = '',
    this.hasFrame = false,
    this.elements = const [],
  });

  factory HarnessVisualContext.fromJson(Map<String, dynamic> json) {
    final elements = json['elements'];
    final framePath = _string(json, 'framePath') ?? '';
    return HarnessVisualContext(
      windowTitle: (_string(json, 'windowTitle') ?? '').trim(),
      processName: (_string(json, 'processName') ?? '').trim(),
      framePath: framePath,
      hasFrame: framePath.isNotEmpty || (_string(json, 'frameId') ?? '').isNotEmpty,
      elements: [
        if (elements is List)
          for (final item in elements)
            if (item is Map)
              if (asJsonMap(item) case final element)
                (name: _string(element, 'name') ?? '', role: _string(element, 'role') ?? ''),
      ],
    );
  }

  final String windowTitle;
  final String processName;

  /// The screenshot in the data folder; empty when there is none.
  final String framePath;
  final bool hasFrame;
  final List<({String name, String role})> elements;

  /// The window title, with the program when the title does not name it.
  String get windowLabel {
    final title = windowTitle.isNotEmpty ? windowTitle : processName;
    return processName.isNotEmpty && !title.toLowerCase().contains(processName.toLowerCase())
        ? '$title · $processName'
        : title;
  }

  bool get isEmpty => windowLabel.isEmpty && elements.isEmpty && !hasFrame;
}

class HarnessChoice {
  const HarnessChoice({
    required this.status,
    this.pendingId = '',
    this.question = '',
    this.originalText = '',
    this.finalPrompt = '',
    this.visualContext = const HarnessVisualContext(),
    this.defaultWorkspaceId = '',
    this.defaultHarness = '',
    this.workspaces = const [],
    this.harnesses = const [],
    this.message = '',
  });

  factory HarnessChoice.fromJson(Map<String, dynamic> json) => HarnessChoice(
        status: _string(json, 'status') ?? '',
        pendingId: _string(json, 'pendingId') ?? '',
        question: _string(json, 'question') ?? '',
        originalText: _string(json, 'originalText') ?? '',
        finalPrompt: _string(json, 'finalPrompt') ?? '',
        visualContext: HarnessVisualContext.fromJson(asJsonMap(json['visualContext'])),
        defaultWorkspaceId: _string(json, 'defaultWorkspaceId') ?? '',
        defaultHarness: _string(json, 'defaultHarness') ?? '',
        workspaces: HarnessTarget._list(json['workspaces'], 'name'),
        harnesses: HarnessTarget._list(json['harnesses'], 'label'),
        message: _string(json, 'message') ?? '',
      );

  final String status;
  final String pendingId;
  final String question;
  final String originalText;
  final String finalPrompt;
  final HarnessVisualContext visualContext;
  final String defaultWorkspaceId;
  final String defaultHarness;
  final List<HarnessTarget> workspaces;
  final List<HarnessTarget> harnesses;
  final String message;

  /// Nothing was sent yet: the user has to answer.
  bool get isPending => status == 'pending' || status == 'needs_folder';
  bool get needsFolder => status == 'needs_folder';
  List<HarnessTarget> get availableHarnesses => [for (final item in harnesses) if (item.available) item];
}

/// A `live.event` notification. Keeps the raw map like [RunEvent].
class LiveEvent {
  const LiveEvent(this.data);

  final Map<String, dynamic> data;

  String get type => _string(data, 'type') ?? '';
  String? get sessionId => _string(data, 'sessionId');
  String? get timestamp => _string(data, 'timestamp');
  LiveState? get state => LiveState.parse(data['state']);
  String? get itemId => _string(data, 'itemId');
  String? get role => _string(data, 'role');
  String? get text => _string(data, 'text');
  String? get delta => _string(data, 'delta');
  bool get isFinal => data['final'] == true;
  String? get callId => _string(data, 'callId');
  String? get name => _string(data, 'name');
  Object? get arguments => data['arguments'];
  bool get ok => data['ok'] == true;
  String? get output => _string(data, 'output');
  String? get error => _string(data, 'error');

  /// Base64 PCM16 of an `output_audio` event.
  String? get pcm => _string(data, 'pcm');
  int? get sampleRate => _int(data, 'sampleRate');
  String? get code => _string(data, 'code');
  String? get message => _string(data, 'message');
  bool get retryable => data['retryable'] == true;
  String? get reason => _string(data, 'reason');
  String? get requestId => _string(data, 'requestId');

  /// The target application of an approval_request (process name and window
  /// title), and whether the user may allow its tool there always.
  String? get app => _string(data, 'app');
  String? get appTitle => _string(data, 'appTitle');
  bool get grantable => data['grantable'] == true;

  /// The decision of an `approval_resolved` event.
  bool? get allowed => data['allowed'] is bool ? data['allowed'] as bool : null;
  Object? get input => data['input'];

  /// A `tool_result`'s status (`ok`, `failed`, `rejected`, `cancelled`, …).
  String? get status => _string(data, 'status');

  /// The kind of a `tool_result`'s verdict (`confirmed`, `contradicted`, …).
  String? get verdictKind => data['verdict'] is Map ? _string(asJsonMap(data['verdict']), 'kind') : null;

  /// An `action` event's ActionReport (protocol.md): window, normalized
  /// target/to/cursorStart points, bounds and input details.
  Map<String, dynamic>? get action => data['action'] is Map ? asJsonMap(data['action']) : null;

  /// The tool input: `input`, else `arguments`, decoded when it is JSON text.
  Map<String, dynamic>? get toolInput {
    final candidate = input ?? arguments;
    if (candidate is Map) return asJsonMap(candidate);
    if (candidate is String) {
      try {
        final parsed = jsonDecode(candidate);
        return parsed is Map ? asJsonMap(parsed) : null;
      } on FormatException {
        return null;
      }
    }
    return null;
  }

  /// The message an `error` event carries.
  String get errorText {
    final text = (message ?? '').isNotEmpty ? message! : (error ?? '');
    return text;
  }

  /// The event without its audio payload, for the Dive Bar and logs.
  Map<String, dynamic> get withoutAudio =>
      data.containsKey('pcm') ? (Map.of(data)..remove('pcm')) : data;
}
