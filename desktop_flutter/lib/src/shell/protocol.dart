import 'dart:convert';

// Messages between the main engine and the popup engines (Dive Bar, Confirm
// Pill, overlays). Port of desktop/src/shared/bar.ts, pill.ts and overlay.ts.
// Messages are JSON objects with a `type`; requests also carry a `reqId` and
// get a `{type: 'reply', reqId, ok, error?}` back.
//
// Main → Bar: `state` {state}, `live` {event} (live events without audio),
// `error` {message}, `focusInput`, `toggleListening`, `capture` {path}.
// Bar → Main: `ready`, `resize` {width, height}, `dragStart`, `hide`, `focus`,
// `openConsole` {section}, `quit`, `setClickThrough` {enabled, regions},
// `captured`, and the requests `liveMic`, `liveNew`, `liveText` {text}, `liveStart`,
// `liveStop`, `liveInterrupt`, `agentRecord`, `agentCommit`, `confirm` {requestId,
// allow}, `harnessResolve` {pendingId, action, workspaceId?, harness?, prompt?} and
// `harnessChooseFolder` {pendingId, prompt?}. The last two reply with the handoff's
// new status (null when the folder picker was cancelled).

enum ConsoleSection { task, history, settings }

/// The screen corner the Dive orb is anchored to; captions and the menu open
/// towards the screen's center (BarAnchor in desktop/src/shared/bar.ts).
enum BarAnchor {
  bottomRight('bottom-right'),
  bottomLeft('bottom-left'),
  topRight('top-right'),
  topLeft('top-left');

  const BarAnchor(this.wire);

  final String wire;

  bool get right => this == bottomRight || this == topRight;
  bool get bottom => this == bottomRight || this == bottomLeft;

  static BarAnchor? parse(Object? value) => values.where((a) => a.wire == value).firstOrNull;

  static BarAnchor of({required bool bottom, required bool right}) => bottom
      ? (right ? bottomRight : bottomLeft)
      : (right ? topRight : topLeft);
}

/// What the Dive Bar needs from the main engine besides the realtime session's
/// events (BarState in desktop/src/shared/bar.ts).
class BarState {
  const BarState({
    required this.sidecarAlive,
    this.sidecarMessage,
    this.model,
    this.policy,
    this.liveState = 'idle',
    this.anchor = BarAnchor.bottomRight,
    this.agentMode = false,
    this.recording = false,
    this.maxHeight,
  });

  factory BarState.fromJson(Map<String, dynamic> json) => BarState(
        sidecarAlive: json['sidecarAlive'] == true,
        sidecarMessage: json['sidecarMessage'] as String?,
        model: json['model'] as String?,
        policy: json['policy'] as String?,
        liveState: json['liveState'] as String? ?? 'idle',
        anchor: BarAnchor.parse(json['anchor']) ?? BarAnchor.bottomRight,
        agentMode: json['agentMode'] == true,
        recording: json['recording'] == true,
        maxHeight: (json['maxHeight'] as num?)?.toDouble(),
      );

  final bool sidecarAlive;
  final String? sidecarMessage;
  final String? model;
  final String? policy;

  /// The session's state (a LiveState name). Electron's Bar owns the
  /// LiveController; here the main engine does and reports its state.
  final String liveState;

  /// Which corner the orb sits in; captions and the menu open away from it.
  final BarAnchor anchor;

  /// The session (or the next one) is turn-based with push-to-talk.
  final bool agentMode;

  /// Agent mode: an utterance is being recorded.
  final bool recording;

  /// The tallest the stage may get on this display, in logical pixels.
  final double? maxHeight;

  Map<String, Object?> toJson() => {
        'sidecarAlive': sidecarAlive,
        'sidecarMessage': ?sidecarMessage,
        'model': ?model,
        'policy': ?policy,
        'liveState': liveState,
        'anchor': anchor.wire,
        'agentMode': agentMode,
        'recording': recording,
        'maxHeight': ?maxHeight,
      };
}

const confirmPillDefaultMs = 30000;

class PillApproval {
  const PillApproval({
    required this.requestId,
    required this.action,
    required this.countdownMs,
    this.reason,
    this.always,
  });

  factory PillApproval.fromJson(Map<String, dynamic> json) => PillApproval(
        requestId: json['requestId'] as String? ?? '',
        action: json['action'] as String? ?? '',
        reason: json['reason'] as String?,
        countdownMs: (json['countdownMs'] as num?)?.toInt() ?? confirmPillDefaultMs,
        always: json['always'] as String?,
      );

  final String requestId;
  final String action;
  final String? reason;
  final int countdownMs;

  /// Set when the request is grantable: what "Always" would allow, e.g.
  /// `Clicks in DG Presenze`. Null hides the Always button.
  final String? always;

  Map<String, Object?> toJson() => {
        'requestId': requestId,
        'action': action,
        'reason': ?reason,
        'countdownMs': countdownMs,
        'always': ?always,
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

// ---------------------------------------------------------------------------
// AI action layer (OverlayAction* in desktop/src/shared/overlay.ts)
//
// Main → Overlay: `action` {action}, `actionResult` {result}, `actionClear`
// {ids?, all?}, `actionFeedback` {mode}.

enum OverlayActionKind { click, scroll, drag, type, press, open, approval }

enum OverlayActionOutcome { success, warning, error, cancelled, takeover }

/// A rectangle in overlay-local logical pixels.
class OverlayRect {
  const OverlayRect(this.x, this.y, this.width, this.height);

  static OverlayRect? tryParse(Object? raw) {
    if (raw is! Map) return null;
    double? n(String key) => raw[key] is num && (raw[key] as num).isFinite ? (raw[key] as num).toDouble() : null;
    final x = n('x'), y = n('y'), w = n('width'), h = n('height');
    if (x == null || y == null || w == null || h == null || w <= 0 || h <= 0) return null;
    return OverlayRect(x, y, w, h);
  }

  final double x;
  final double y;
  final double width;
  final double height;

  Map<String, Object> toJson() => {'x': x, 'y': y, 'width': width, 'height': height};
}

List<({double x, double y})>? _pointList(Object? raw) {
  if (raw is! List) return null;
  final points = <({double x, double y})>[
    for (final item in raw)
      if (item is Map && item['x'] is num && item['y'] is num)
        (x: (item['x'] as num).toDouble(), y: (item['y'] as num).toDouble()),
  ];
  return points.isEmpty ? null : points;
}

/// An in-flight AI action in overlay-local logical pixels. The real system
/// cursor performs the input; the overlay adds the halo, trail, ripples,
/// labels and the keyboard/scroll HUD around it.
class OverlayAction {
  const OverlayAction({
    required this.id,
    required this.kind,
    required this.label,
    required this.x,
    required this.y,
    this.fromX,
    this.fromY,
    this.toX,
    this.toY,
    this.cursorX,
    this.cursorY,
    this.bounds,
    this.button,
    this.count,
    this.direction,
    this.amount,
    this.keys,
    this.text,
    this.durationMs,
    this.glideMs,
    this.path,
    this.primary = true,
    this.createdAt = 0,
  });

  factory OverlayAction.fromJson(Map<String, dynamic> json) {
    double? n(String key) => json[key] is num ? (json[key] as num).toDouble() : null;
    int? i(String key) => json[key] is num ? (json[key] as num).round() : null;
    final keys = json['keys'];
    return OverlayAction(
      id: json['id'] as String? ?? '',
      kind: OverlayActionKind.values.where((k) => k.name == json['kind']).firstOrNull ??
          OverlayActionKind.click,
      label: json['label'] as String? ?? '',
      x: n('x') ?? 0,
      y: n('y') ?? 0,
      fromX: n('fromX'),
      fromY: n('fromY'),
      toX: n('toX'),
      toY: n('toY'),
      cursorX: n('cursorX'),
      cursorY: n('cursorY'),
      bounds: OverlayRect.tryParse(json['bounds']),
      button: json['button'] as String?,
      count: i('count'),
      direction: json['direction'] as String?,
      amount: i('amount'),
      keys: keys is List ? [for (final key in keys) '$key'] : null,
      text: json['text'] as String?,
      durationMs: i('durationMs'),
      glideMs: i('glideMs'),
      path: _pointList(json['path']),
      primary: json['primary'] != false,
      createdAt: i('createdAt') ?? 0,
    );
  }

  final String id;
  final OverlayActionKind kind;
  final String label;
  final double x;
  final double y;
  final double? fromX;
  final double? fromY;
  final double? toX;
  final double? toY;
  final double? cursorX;
  final double? cursorY;
  final OverlayRect? bounds;
  final String? button;
  final int? count;
  final String? direction;
  final int? amount;
  final List<String>? keys;
  final String? text;
  final int? durationMs;
  final int? glideMs;

  /// A drag's waypoints between (fromX, fromY) and (toX, toY): the stroke of a
  /// freehand drawing.
  final List<({double x, double y})>? path;

  /// True on the display that owns the label and result of a split drag.
  final bool primary;
  final int createdAt;

  Map<String, Object?> toJson() => {
        'id': id,
        'kind': kind.name,
        'label': label,
        'x': x,
        'y': y,
        'fromX': ?fromX,
        'fromY': ?fromY,
        'toX': ?toX,
        'toY': ?toY,
        'cursorX': ?cursorX,
        'cursorY': ?cursorY,
        'bounds': ?bounds?.toJson(),
        'button': ?button,
        'count': ?count,
        'direction': ?direction,
        'amount': ?amount,
        'keys': ?keys,
        'text': ?text,
        'durationMs': ?durationMs,
        'glideMs': ?glideMs,
        if (path case final points? when points.isNotEmpty)
          'path': [
            for (final point in points) {'x': point.x, 'y': point.y},
          ],
        'primary': primary,
        'createdAt': createdAt,
      };
}

class OverlayActionResult {
  const OverlayActionResult({required this.id, required this.outcome, required this.label});

  factory OverlayActionResult.fromJson(Map<String, dynamic> json) => OverlayActionResult(
        id: json['id'] as String? ?? '',
        outcome: OverlayActionOutcome.values.where((o) => o.name == json['outcome']).firstOrNull ??
            OverlayActionOutcome.error,
        label: json['label'] as String? ?? '',
      );

  final String id;
  final OverlayActionOutcome outcome;
  final String label;

  Map<String, Object> toJson() => {'id': id, 'outcome': outcome.name, 'label': label};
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
