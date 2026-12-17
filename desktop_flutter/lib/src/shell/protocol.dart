import 'dart:convert';

// Messages between the main engine and the popup engines (Dive Bar, Confirm
// Pill, overlays). Port of desktop/src/shared/bar.ts, pill.ts and overlay.ts.
// Messages are JSON objects with a `type`; requests also carry a `reqId` and
// get a `{type: 'reply', reqId, ok, error?}` back.
//
// Main → Bar: `state` {state}, `live` {event} (live events without audio),
// `error` {message}, `focusInput`, `capture` {path}.
// Bar → Main: `ready`, `resize` {height}, `hide`, `focus`, `openConsole`
// {section}, `setClickThrough` {enabled, regions}, `captured`, and the requests
// `liveMic`, `liveText` {text}, `liveStop`, `liveInterrupt`, `confirm`
// {requestId, allow}.

enum ConsoleSection { task, history, settings }

/// What the Dive Bar needs from the main engine besides the realtime session's
/// events (BarState in desktop/src/shared/bar.ts).
class BarState {
  const BarState({
    required this.sidecarAlive,
    this.sidecarMessage,
    this.model,
    this.policy,
    this.liveState = 'idle',
  });

  factory BarState.fromJson(Map<String, dynamic> json) => BarState(
        sidecarAlive: json['sidecarAlive'] == true,
        sidecarMessage: json['sidecarMessage'] as String?,
        model: json['model'] as String?,
        policy: json['policy'] as String?,
        liveState: json['liveState'] as String? ?? 'idle',
      );

  final bool sidecarAlive;
  final String? sidecarMessage;
  final String? model;
  final String? policy;

  /// The session's state (a LiveState name). Electron's Bar owns the
  /// LiveController; here the main engine does and reports its state.
  final String liveState;

  Map<String, Object?> toJson() => {
        'sidecarAlive': sidecarAlive,
        'sidecarMessage': ?sidecarMessage,
        'model': ?model,
        'policy': ?policy,
        'liveState': liveState,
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
