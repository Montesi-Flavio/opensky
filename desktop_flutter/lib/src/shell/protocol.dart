import 'dart:convert';

// Messages between the main engine and the popup engines (Dive Bar, Confirm
// Pill, overlays). Port of desktop/src/shared/bar.ts, pill.ts and overlay.ts.
// Messages are JSON objects with a `type`; requests also carry a `reqId` and
// get a `{type: 'reply', reqId, ok, error?}` back.

enum BarPhase { offline, idle, listening, transcribing, working, reviewing, done, stopped, error }

enum ConsoleSection { task, history, settings }

BarPhase _phase(Object? value) =>
    BarPhase.values.where((phase) => phase.name == value).firstOrNull ?? BarPhase.offline;

class BarResult {
  const BarResult({required this.kind, this.message, this.durationMs});

  factory BarResult.fromJson(Map<String, dynamic> json) => BarResult(
        kind: _phase(json['kind']),
        message: json['message'] as String?,
        durationMs: (json['durationMs'] as num?)?.toInt(),
      );

  /// [BarPhase.done], [BarPhase.stopped] or [BarPhase.error].
  final BarPhase kind;
  final String? message;
  final int? durationMs;

  Map<String, Object?> toJson() =>
      {'kind': kind.name, 'message': ?message, 'durationMs': ?durationMs};
}

class BarApproval {
  const BarApproval({
    required this.requestId,
    required this.name,
    required this.action,
    this.toolCallId,
    this.reason,
  });

  factory BarApproval.fromJson(Map<String, dynamic> json) => BarApproval(
        requestId: json['requestId'] as String? ?? '',
        name: json['name'] as String? ?? 'action',
        action: json['action'] as String? ?? '',
        toolCallId: json['toolCallId'] as String?,
        reason: json['reason'] as String?,
      );

  final String requestId;
  final String? toolCallId;
  final String name;
  final String action;
  final String? reason;

  Map<String, Object?> toJson() => {
        'requestId': requestId,
        'toolCallId': ?toolCallId,
        'name': name,
        'action': action,
        'reason': ?reason,
      };
}

/// What the Dive Bar shows.
class BarState {
  const BarState({
    required this.phase,
    required this.sidecarAlive,
    this.sidecarMessage,
    this.voiceState = 'idle',
    this.transcript,
    this.currentStep,
    this.startedAt,
    this.approvalName,
    this.approval,
    this.model,
    this.policy,
    this.shortcut,
    this.autoSubmitVoice = true,
    this.result,
  });

  factory BarState.fromJson(Map<String, dynamic> json) => BarState(
        phase: _phase(json['phase']),
        sidecarAlive: json['sidecarAlive'] == true,
        sidecarMessage: json['sidecarMessage'] as String?,
        voiceState: json['voiceState'] as String? ?? 'idle',
        transcript: json['transcript'] as String?,
        currentStep: json['currentStep'] as String?,
        startedAt: (json['startedAt'] as num?)?.toInt(),
        approvalName: json['approvalName'] as String?,
        approval: json['approval'] is Map
            ? BarApproval.fromJson((json['approval'] as Map).cast<String, dynamic>())
            : null,
        model: json['model'] as String?,
        policy: json['policy'] as String?,
        shortcut: json['shortcut'] as String?,
        autoSubmitVoice: json['autoSubmitVoice'] != false,
        result: json['result'] is Map
            ? BarResult.fromJson((json['result'] as Map).cast<String, dynamic>())
            : null,
      );

  final BarPhase phase;
  final bool sidecarAlive;
  final String? sidecarMessage;

  /// `idle`, `listening` or `processing`.
  final String voiceState;
  final String? transcript;
  final String? currentStep;

  /// Milliseconds since epoch.
  final int? startedAt;
  final String? approvalName;
  final BarApproval? approval;
  final String? model;
  final String? policy;
  final String? shortcut;
  final bool autoSubmitVoice;
  final BarResult? result;

  Map<String, Object?> toJson() => {
        'phase': phase.name,
        'sidecarAlive': sidecarAlive,
        'sidecarMessage': ?sidecarMessage,
        'voiceState': voiceState,
        'transcript': ?transcript,
        'currentStep': ?currentStep,
        'startedAt': ?startedAt,
        'approvalName': ?approvalName,
        'approval': ?approval?.toJson(),
        'model': ?model,
        'policy': ?policy,
        'shortcut': ?shortcut,
        'autoSubmitVoice': autoSubmitVoice,
        'result': ?result?.toJson(),
      };
}

const confirmPillDefaultMs = 30000;

class PillApproval {
  const PillApproval({
    required this.requestId,
    required this.action,
    required this.countdownMs,
    this.reason,
  });

  factory PillApproval.fromJson(Map<String, dynamic> json) => PillApproval(
        requestId: json['requestId'] as String? ?? '',
        action: json['action'] as String? ?? '',
        reason: json['reason'] as String?,
        countdownMs: (json['countdownMs'] as num?)?.toInt() ?? confirmPillDefaultMs,
      );

  final String requestId;
  final String action;
  final String? reason;
  final int countdownMs;

  Map<String, Object?> toJson() => {
        'requestId': requestId,
        'action': action,
        'reason': ?reason,
        'countdownMs': countdownMs,
      };
}

enum OverlayMarkKind { click, scroll, drag, mark }

enum OverlayTone { action, note, review }

/// A marker in overlay-local logical pixels.
class OverlayMark {
  const OverlayMark({
    required this.id,
    required this.kind,
    required this.x,
    required this.y,
    this.toX,
    this.toY,
    this.label,
    this.tone = OverlayTone.action,
  });

  factory OverlayMark.fromJson(Map<String, dynamic> json) => OverlayMark(
        id: json['id'] as String? ?? '',
        kind: OverlayMarkKind.values.where((k) => k.name == json['kind']).firstOrNull ??
            OverlayMarkKind.mark,
        x: (json['x'] as num?)?.toDouble() ?? 0,
        y: (json['y'] as num?)?.toDouble() ?? 0,
        toX: (json['toX'] as num?)?.toDouble(),
        toY: (json['toY'] as num?)?.toDouble(),
        label: json['label'] as String?,
        tone: OverlayTone.values.where((t) => t.name == json['tone']).firstOrNull ??
            OverlayTone.action,
      );

  final String id;
  final OverlayMarkKind kind;
  final double x;
  final double y;
  final double? toX;
  final double? toY;
  final String? label;
  final OverlayTone tone;

  Map<String, Object?> toJson() => {
        'id': id,
        'kind': kind.name,
        'x': x,
        'y': y,
        'toX': ?toX,
        'toY': ?toY,
        'label': ?label,
        'tone': tone.name,
      };
}

String encodeMessage(String type, [Map<String, Object?> fields = const {}]) =>
    jsonEncode({'type': type, ...fields});

Map<String, dynamic>? decodeMessage(String raw) {
  try {
    final value = jsonDecode(raw);
    return value is Map ? value.cast<String, dynamic>() : null;
  } on FormatException {
    return null;
  }
}
