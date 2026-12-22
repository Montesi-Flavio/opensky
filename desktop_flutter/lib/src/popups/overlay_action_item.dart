import 'dart:math' as math;

import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/scheduler.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/i18n.dart';
import '../shell/protocol.dart';
import 'popup_common.dart';

// Port of desktop/src/renderer/OverlayActionItem.tsx and the `action-*` rules
// of overlay.css: the AI action layer drawn around the real system cursor
// (halo + trail along the cursor glide/drag, click ripples, drag path,
// keyboard/typing HUD, scroll widget, label and result mark).
//
// Everything is a function of the time since the action arrived, driven by
// one ticker, so there are no per-effect timers to keep in step.

const _keycapNames = {
  'control': 'Ctrl',
  'ctrl': 'Ctrl',
  'shift': 'Shift',
  'alt': 'Alt',
  'option': 'Alt',
  'escape': 'Esc',
  'esc': 'Esc',
  'return': 'Enter',
  'enter': 'Enter',
  'tab': 'Tab',
  'space': 'Space',
  'backspace': 'Backspace',
  'delete': 'Delete',
  'del': 'Delete',
  'up': '↑',
  'down': '↓',
  'left': '←',
  'right': '→',
  'command': 'Cmd',
  'cmd': 'Cmd',
  'meta': 'Meta',
  'win': 'Win',
  'primary': 'Ctrl',
};

/// Formats a normalized key name for the keyboard HUD keycap
/// (formatKeycap in desktop/src/shared/actionVisuals.ts).
String formatKeycap(String key) {
  final normalized = key.trim().toLowerCase();
  if (normalized.isEmpty) return '';
  final named = _keycapNames[normalized];
  if (named != null) return named;
  if (normalized.length == 1) return normalized.toUpperCase();
  return normalized[0].toUpperCase() + normalized.substring(1);
}

/// Visual motion of the action layer: `full` animates, `subtle` shows the
/// same information without motion.
enum OverlayMotion { full, subtle }

enum _Tone { cyan, amber, red, green }

class _ToneColors {
  const _ToneColors(this.color, this.glow, this.border, this.soft, this.label);

  final Color color;
  final Color glow;
  final Color border;
  final Color soft;
  final Color label;
}

const _tones = {
  _Tone.cyan: _ToneColors(
      Color(0xFF38BDF8), Color(0x8038BDF8), Color(0x527DD3FC), Color(0x1F38BDF8), Color(0xFFE8EEF8)),
  _Tone.amber: _ToneColors(
      Color(0xFFFBBF24), Color(0x80FBBF24), Color(0x73FBBF24), Color(0x1FFBBF24), Color(0xFFFDE68A)),
  _Tone.red: _ToneColors(
      Color(0xFFF87171), Color(0x80F87171), Color(0x73F87171), Color(0x1FF87171), Color(0xFFFECACA)),
  _Tone.green: _ToneColors(
      Color(0xFF34D399), Color(0x8034D399), Color(0x6B34D399), Color(0x1F34D399), Color(0xFFBBF7D0)),
};

const _panel = Color(0xF5080F1C);
const _labelBg = Color(0xF2080F1C);
const _hudText = Color(0xFFE8EEF8);
const _typeAccent = Color(0xFF5EEAD4);
const _trailMs = 320.0;
const _rippleMs = 560.0;
const _rippleCurve = Cubic(0.2, 0.7, 0.3, 1);
const _popCurve = Cubic(0.2, 0.8, 0.2, 1);

_Tone _resultTone(OverlayActionResult? result) => switch (result?.outcome) {
      null => _Tone.amber,
      OverlayActionOutcome.success => _Tone.green,
      OverlayActionOutcome.warning || OverlayActionOutcome.takeover => _Tone.amber,
      _ => _Tone.red,
    };

int _dragGlideMs(OverlayAction action) {
  if (action.kind != OverlayActionKind.drag || action.cursorX == null || action.cursorY == null) {
    return 0;
  }
  return math.max(0, action.glideMs ?? 0);
}

num _baseResultDelay(OverlayAction action) => switch (action.kind) {
      OverlayActionKind.click => 480,
      OverlayActionKind.scroll => 600,
      OverlayActionKind.drag => _dragGlideMs(action) + math.max(120, action.durationMs ?? 400) + 180,
      OverlayActionKind.type => 0,
      OverlayActionKind.press => math.max(320, action.durationMs ?? 600),
      OverlayActionKind.open => 320,
      OverlayActionKind.approval => 0,
    };

/// 0 → 1 → 0 over [period] ms, eased like a two-keyframe CSS ease-in-out loop.
double _pingPong(double elapsed, double period) {
  if (elapsed < 0) return 0;
  final p = (elapsed % period) / period;
  return Curves.easeInOut.transform(p < 0.5 ? p * 2 : (1 - p) * 2);
}

double _lerp(double a, double b, double t) => a + (b - a) * t;

double _linear(double t) => t;

double _easeOutCubic(double t) => 1 - math.pow(1 - t, 3).toDouble();

double _easeInOutCubic(double t) =>
    t < 0.5 ? 4 * t * t * t : 1 - math.pow(-2 * t + 2, 3).toDouble() / 2;

class _Segment {
  const _Segment(this.from, this.to, this.start, this.duration, this.easing);

  final Offset from;
  final Offset to;
  final double start;
  final double duration;
  final double Function(double) easing;
}

class _Ripple {
  const _Ripple(this.center, this.delay, this.size);

  final Offset center;
  final double delay;
  final double size;
}

class _TrailPoint {
  const _TrailPoint(this.point, this.t);

  final Offset point;
  final double t;
}

class OverlayActionItem extends StatefulWidget {
  const OverlayActionItem({
    super.key,
    required this.action,
    required this.viewport,
    this.result,
    this.motion = OverlayMotion.full,
  });

  final OverlayAction action;
  final OverlayActionResult? result;
  final Size viewport;
  final OverlayMotion motion;

  @override
  State<OverlayActionItem> createState() => _OverlayActionItemState();
}

class _OverlayActionItemState extends State<OverlayActionItem> with SingleTickerProviderStateMixin {
  late final Ticker _ticker = createTicker(_tick);

  /// Milliseconds since the current action arrived.
  double _e = 0;
  List<_Segment> _segments = const [];
  double _totalDuration = 0;
  bool _movementDone = true;
  final List<_TrailPoint> _trail = [];

  OverlayActionResult? _pendingResult;
  double _resultAt = double.infinity;
  bool _fastForwardTyping = false;

  OverlayAction get _action => widget.action;
  bool get _full => widget.motion == OverlayMotion.full;

  @override
  void initState() {
    super.initState();
    _reset();
    _ticker.start();
  }

  @override
  void didUpdateWidget(OverlayActionItem oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.action, widget.action) || oldWidget.motion != widget.motion) {
      _ticker
        ..stop()
        ..start();
      _reset();
    } else if (!identical(oldWidget.result, widget.result)) {
      _acceptResult();
    }
  }

  @override
  void dispose() {
    _ticker.dispose();
    super.dispose();
  }

  void _reset() {
    _e = 0;
    _trail.clear();
    _pendingResult = null;
    _resultAt = double.infinity;
    _fastForwardTyping = false;
    _buildSegments();
    if (_full && _segments.isNotEmpty) {
      _trail.add(_TrailPoint(_segments.first.from, 0));
    }
    _acceptResult();
  }

  /// Holds the result until the action animation has had time to read.
  void _acceptResult() {
    final result = widget.result;
    if (result == null) return;
    _pendingResult = result;
    if (result.outcome == OverlayActionOutcome.takeover) {
      _fastForwardTyping = true;
      _resultAt = _e;
    } else if (_action.kind == OverlayActionKind.type) {
      _fastForwardTyping = true;
      _resultAt = _e + 160;
    } else {
      _resultAt = math.max(_e, _baseResultDelay(_action).toDouble());
    }
  }

  Offset? get _dragStart => _action.kind == OverlayActionKind.drag
      ? Offset(_action.fromX ?? _action.x, _action.fromY ?? _action.y)
      : null;

  Offset? get _dragEnd => _action.kind == OverlayActionKind.drag
      ? Offset(_action.toX ?? _action.x, _action.toY ?? _action.y)
      : null;

  Offset get _focus => _dragEnd ?? Offset(_action.x, _action.y);

  /// The drag's polyline: start, waypoints (freehand strokes), end.
  List<Offset>? get _dragPoints {
    final start = _dragStart, end = _dragEnd;
    if (start == null || end == null) return null;
    return [start, for (final point in _action.path ?? const <({double x, double y})>[]) Offset(point.x, point.y), end];
  }

  void _buildSegments() {
    final action = _action;
    final segments = <_Segment>[];
    var total = 0.0;
    final cursor =
        action.cursorX != null && action.cursorY != null ? Offset(action.cursorX!, action.cursorY!) : null;
    final start = _dragStart;
    final end = _dragEnd;
    if (action.kind == OverlayActionKind.drag && start != null && end != null) {
      final dragDuration = math.max(50, action.durationMs ?? 400).toDouble();
      final glide = _dragGlideMs(action).toDouble();
      if (glide > 0 && cursor != null) {
        segments.add(_Segment(cursor, start, 0, glide, _easeOutCubic));
        total += glide;
      }
      final points = _dragPoints!;
      if (points.length <= 2) {
        segments.add(_Segment(start, end, total, dragDuration, _easeInOutCubic));
      } else {
        // Like the sidecar, a path is followed at constant speed.
        var length = 0.0;
        for (var i = 0; i + 1 < points.length; i++) {
          length += (points[i + 1] - points[i]).distance;
        }
        var at = total;
        for (var i = 0; i + 1 < points.length; i++) {
          final share = length > 0
              ? (points[i + 1] - points[i]).distance / length
              : 1 / (points.length - 1);
          final duration = dragDuration * share;
          if (duration <= 0) continue;
          segments.add(_Segment(points[i], points[i + 1], at, duration, _linear));
          at += duration;
        }
      }
      total += dragDuration;
    } else if ((action.kind == OverlayActionKind.click || action.kind == OverlayActionKind.scroll) &&
        cursor != null) {
      final duration = math.max(0, action.durationMs ?? 180).toDouble();
      if (duration > 0) {
        segments.add(_Segment(cursor, Offset(action.x, action.y), 0, duration, _easeOutCubic));
        total = duration;
      }
    }
    _segments = segments;
    _totalDuration = total;
    _movementDone = !_full || segments.isEmpty || total <= 0;
  }

  Offset _positionAt(double elapsed) {
    if (_segments.isEmpty) return _focus;
    if (elapsed >= _totalDuration) return _segments.last.to;
    for (var i = _segments.length - 1; i >= 0; i--) {
      final segment = _segments[i];
      if (elapsed >= segment.start) {
        final p = ((elapsed - segment.start) / segment.duration).clamp(0.0, 1.0);
        return Offset.lerp(segment.from, segment.to, segment.easing(p))!;
      }
    }
    return _segments.first.from;
  }

  void _tick(Duration elapsed) {
    final e = elapsed.inMicroseconds / 1000;
    setState(() {
      _e = e;
      if (_full && !_movementDone) {
        _trail.add(_TrailPoint(_positionAt(e), e));
        if (e >= _totalDuration) _movementDone = true;
      }
      _trail.removeWhere((point) => point.t < e - _trailMs);
    });
  }

  Offset get _haloPosition {
    if (!_full || _segments.isEmpty) return _focus;
    return _positionAt(_e);
  }

  bool get _pressed {
    if (_action.kind != OverlayActionKind.click) return false;
    final start = math.max(0, _action.durationMs ?? 180);
    final count = _action.count == 2 ? 2 : 1;
    for (var i = 0; i < count; i++) {
      final at = start + i * 160;
      if (_e >= at && _e < at + 90) return true;
    }
    return false;
  }

  bool get _holding {
    if (_action.kind != OverlayActionKind.drag) return false;
    final glide = _dragGlideMs(_action);
    final total = glide + math.max(50, _action.durationMs ?? 400);
    return _e >= glide && _e < total;
  }

  String? _badge(Translator t) {
    final action = _action;
    if (action.kind == OverlayActionKind.click) {
      final start = math.max(0, action.durationMs ?? 180);
      final button = (action.button ?? 'left').toLowerCase();
      if (action.count == 2) {
        return _e >= start && _e < start + 900 ? '2×' : null;
      }
      if (button == 'right' || button == 'middle') {
        return _e >= start && _e < start + 950
            ? t(button == 'right' ? 'overlay.action.badge.right' : 'overlay.action.badge.middle')
            : null;
      }
    } else if (action.kind == OverlayActionKind.drag) {
      final glide = _dragGlideMs(action);
      final total = glide + math.max(50, action.durationMs ?? 400);
      return _e >= glide && _e < math.max(glide + 300, total) ? t('overlay.action.hold') : null;
    }
    return null;
  }

  String get _typed {
    final chars = (_action.text ?? '').runes.map(String.fromCharCode).toList();
    if (chars.isEmpty) return '';
    if (!_full || _fastForwardTyping) return chars.join();
    final total = (_action.durationMs ?? math.max(450, chars.length * 36)).clamp(250, 1800);
    final progress = math.min(1.0, _e / total);
    final count = math.max(1, (chars.length * progress).round());
    return chars.take(count).join();
  }

  int? get _activeKey {
    if (_action.kind != OverlayActionKind.press) return null;
    final keys = _action.keys ?? const [];
    for (var i = 0; i < keys.length; i++) {
      final at = 60 + i * 165;
      if (_e >= at && _e < at + 100) return i;
    }
    return null;
  }

  List<_Ripple> get _ripples {
    final action = _action;
    final ripples = <_Ripple>[];
    final point = Offset(action.x, action.y);
    switch (action.kind) {
      case OverlayActionKind.click:
        final start = math.max(0, action.durationMs ?? 180).toDouble();
        final button = (action.button ?? 'left').toLowerCase();
        final size = action.count == 2 ? 62.0 : (button == 'right' ? 54.0 : 58.0);
        ripples.add(_Ripple(point, start, size));
        if (action.count == 2) ripples.add(_Ripple(point, start + 150, size));
      case OverlayActionKind.drag:
        final start = _dragStart!;
        final end = _dragEnd!;
        final glide = _dragGlideMs(action).toDouble();
        final duration = math.max(50, action.durationMs ?? 400);
        final v = widget.viewport;
        if (start.dx >= 0 && start.dy >= 0 && start.dx <= v.width && start.dy <= v.height) {
          ripples.add(_Ripple(start, glide, 46));
        }
        if (action.primary) ripples.add(_Ripple(end, glide + duration, 66));
      case OverlayActionKind.open:
        ripples.add(_Ripple(point, 80, 52));
      default:
        break;
    }
    return ripples;
  }

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final action = _action;
    final shownResult = _e >= _resultAt ? _pendingResult : null;
    final fading = shownResult != null && _e >= _resultAt + 1500;
    final tone = shownResult != null
        ? _resultTone(shownResult)
        : (action.kind == OverlayActionKind.approval ? _Tone.amber : _Tone.cyan);
    final colors = _tones[tone]!;
    final busy = action.kind == OverlayActionKind.approval && shownResult == null;
    final takeover = shownResult?.outcome == OverlayActionOutcome.takeover;
    final isPrimary = action.primary;
    final dragStart = _dragStart;
    final dragEnd = _dragEnd;
    final dragGlide = _dragGlideMs(action);
    final holding = _holding;

    final labelAnchor = action.kind == OverlayActionKind.approval && action.bounds != null
        ? Offset(action.bounds!.x + action.bounds!.width / 2, action.bounds!.y)
        : _focus;
    final activeLabel = action.kind == OverlayActionKind.type ? '' : action.label;
    final labelText = shownResult != null ? shownResult.label : activeLabel;
    final showLabel = labelText.isNotEmpty && isPrimary;

    final children = <Widget>[
      if (!takeover && _trail.length >= 2)
        Positioned.fill(child: CustomPaint(painter: _TrailPainter(List.of(_trail), _e))),
      if (!takeover && action.kind == OverlayActionKind.approval && action.bounds != null)
        _box(action.bounds!, _approvalBox(colors, pulse: _full && shownResult == null)),
      if (!takeover &&
          (action.kind == OverlayActionKind.click || action.kind == OverlayActionKind.scroll) &&
          action.bounds != null)
        _box(
          action.bounds!,
          DecoratedBox(
            decoration: BoxDecoration(
              color: colors.soft,
              border: Border.all(color: colors.border, width: 1.5),
              borderRadius: BorderRadius.circular(8),
            ),
          ),
        ),
      if (!takeover &&
          action.kind == OverlayActionKind.drag &&
          dragStart != null &&
          dragEnd != null &&
          (holding || dragGlide <= 0))
        Positioned.fill(
          child: CustomPaint(
            painter: _DragPathPainter(
              points: _dragPoints!,
              colors: colors,
              phase: _full ? (_e / 600 * 26) % 13 : 0,
            ),
          ),
        ),
      if (!takeover && _full)
        for (final ripple in _ripples) ?_ripple(ripple, colors),
      if (!takeover) ..._halo(colors, t, busy: busy, holding: holding),
      if (!takeover && action.kind == OverlayActionKind.scroll)
        _hud(
          _hudPlacement(action.x, action.y, 48, 78, 26),
          hidden: shownResult != null,
          child: _scrollWidget(colors),
        ),
      if (!takeover && action.kind == OverlayActionKind.type)
        _hud(
          _hudPlacement(action.x, action.y, 310, 48),
          hidden: shownResult != null,
          child: _typeHud(colors, t),
        ),
      if (!takeover && action.kind == OverlayActionKind.press)
        _hud(
          _hudPlacement(action.x, action.y, 240, 48),
          hidden: shownResult != null,
          child: _keyHud(colors),
        ),
      if (showLabel) _label(labelAnchor, labelText, colors, result: shownResult != null),
      if (shownResult != null && isPrimary) _resultMark(shownResult, colors),
    ];

    return AnimatedOpacity(
      opacity: fading ? 0 : 1,
      duration: Duration(milliseconds: _full ? 320 : 0),
      curve: Curves.ease,
      child: DefaultTextStyle(
        style: const TextStyle(fontFamilyFallback: popupFontFallback, color: _hudText),
        child: Stack(clipBehavior: Clip.hardEdge, children: children),
      ),
    );
  }

  static Widget _box(OverlayRect rect, Widget child) =>
      Positioned(left: rect.x, top: rect.y, width: rect.width, height: rect.height, child: child);

  Widget _approvalBox(_ToneColors colors, {required bool pulse}) {
    final x = pulse ? _pingPong(_e, 1000) : 0.0;
    return DecoratedBox(
      decoration: BoxDecoration(
        border: Border.all(color: colors.color, width: 1.5),
        borderRadius: BorderRadius.circular(10),
        boxShadow: [
          BoxShadow(color: colors.soft, spreadRadius: _lerp(4, 7, x)),
          BoxShadow(color: colors.glow, blurRadius: _lerp(16, 26, x)),
        ],
      ),
    );
  }

  Widget? _ripple(_Ripple ripple, _ToneColors colors) {
    final local = _e - ripple.delay;
    if (local < 0 || local >= _rippleMs) return null;
    final p = _rippleCurve.transform(local / _rippleMs);
    final scale = _lerp(0.32, 1.5, p);
    final opacity = _lerp(0.95, 0, p);
    return Positioned(
      left: ripple.center.dx - ripple.size / 2,
      top: ripple.center.dy - ripple.size / 2,
      width: ripple.size,
      height: ripple.size,
      child: Opacity(
        opacity: opacity.clamp(0.0, 1.0),
        child: Transform.scale(
          scale: scale,
          child: DecoratedBox(
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              border: Border.all(color: colors.color, width: 2),
              boxShadow: [BoxShadow(color: colors.glow, blurRadius: 18)],
            ),
          ),
        ),
      ),
    );
  }

  List<Widget> _halo(_ToneColors colors, Translator t, {required bool busy, required bool holding}) {
    final pos = _haloPosition;
    var scale = 1.0;
    var opacity = 1.0;
    if (_pressed) {
      scale = 0.72;
    } else if (_full) {
      if (busy) {
        final x = _pingPong(_e, 900);
        opacity = _lerp(0.55, 1, x);
        scale = _lerp(0.95, 1.1, x);
      } else if (holding) {
        final x = _pingPong(_e, 1000);
        opacity = _lerp(0.95, 1, x);
        scale = _lerp(0.8, 0.9, x);
      } else {
        final x = _pingPong(_e, 2200);
        opacity = _lerp(0.58, 0.85, x);
        scale = _lerp(0.94, 1.04, x);
      }
    }
    final badge = _badge(t);
    return [
      Positioned(
        left: pos.dx - 21,
        top: pos.dy - 21,
        width: 42,
        height: 42,
        child: Opacity(
          opacity: opacity,
          child: Transform.scale(
            scale: scale,
            child: DecoratedBox(
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                border: Border.all(color: colors.color, width: 1.5),
                gradient: RadialGradient(
                  colors: [colors.glow.withValues(alpha: 0), colors.glow],
                  stops: const [0.42, 1],
                ),
                boxShadow: [BoxShadow(color: colors.glow, blurRadius: 18)],
              ),
            ),
          ),
        ),
      ),
      if (badge != null)
        Positioned(
          left: pos.dx + 16,
          top: pos.dy + 20,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
            decoration: BoxDecoration(
              color: _labelBg,
              border: Border.all(color: colors.color),
              borderRadius: BorderRadius.circular(7),
              boxShadow: const [BoxShadow(color: Color(0x66000000), blurRadius: 14, offset: Offset(0, 4))],
            ),
            child: Text(
              badge,
              style: TextStyle(
                color: colors.color,
                fontSize: 10,
                fontWeight: FontWeight.w700,
                letterSpacing: 0.2,
                height: 1.2,
              ),
            ),
          ),
        ),
    ];
  }

  Offset _hudPlacement(double x, double y, double widthGuess, double heightGuess, [double offset = 22]) {
    final viewport = widget.viewport;
    var left = x + offset;
    if (left + widthGuess > viewport.width - 12) left = x - offset - widthGuess;
    var top = y + 26;
    if (top + heightGuess > viewport.height - 12) top = y - offset - heightGuess;
    return Offset(math.max(10, left), math.max(10, top));
  }

  Widget _hud(Offset at, {required bool hidden, required Widget child}) {
    final duration = Duration(milliseconds: _full ? 180 : 0);
    return Positioned(
      left: at.dx,
      top: at.dy,
      child: AnimatedOpacity(
        opacity: hidden ? 0 : 1,
        duration: duration,
        child: AnimatedSlide(
          offset: hidden ? const Offset(0, 0.1) : Offset.zero,
          duration: duration,
          child: child,
        ),
      ),
    );
  }

  static BoxDecoration _hudDecoration(Color border) => BoxDecoration(
        color: _panel,
        border: Border.all(color: border),
        borderRadius: BorderRadius.circular(12),
        boxShadow: const [
          BoxShadow(color: Color(0x80000000), blurRadius: 34, offset: Offset(0, 14)),
          BoxShadow(color: Color(0x1438BDF8), spreadRadius: 1),
        ],
      );

  Widget _scrollWidget(_ToneColors colors) {
    final direction = (_action.direction ?? 'down').toLowerCase();
    final degrees = switch (direction) {
      'up' => 180.0,
      'left' => 90.0,
      'right' => -90.0,
      _ => 0.0,
    };
    final wheel = _full ? _pingPong(_e, 700) : 0.5;
    const subtleArrows = [0.85, 0.6, 0.4];
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
      decoration: _hudDecoration(colors.border),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 18,
            height: 26,
            decoration: BoxDecoration(
              border: Border.all(color: colors.color, width: 1.6),
              borderRadius: BorderRadius.circular(9),
            ),
            alignment: Alignment.topCenter,
            padding: const EdgeInsets.only(top: 3.4),
            child: Transform.translate(
              offset: Offset(0, _full ? _lerp(0, 4, wheel) : 2),
              child: Opacity(
                opacity: _full ? _lerp(0.5, 1, wheel) : 1,
                child: Container(
                  width: 2.5,
                  height: 5,
                  decoration: BoxDecoration(color: colors.color, borderRadius: BorderRadius.circular(999)),
                ),
              ),
            ),
          ),
          const SizedBox(height: 3),
          Transform.rotate(
            angle: degrees * math.pi / 180,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (var i = 0; i < 3; i++) ...[
                  if (i > 0) const SizedBox(height: 1),
                  Builder(builder: (context) {
                    final local = _e - i * 160;
                    final x = _full && local >= 0 ? _pingPong(local, 850) : 0.0;
                    final opacity = _full ? (local >= 0 ? _lerp(0.18, 1, x) : 0.2) : subtleArrows[i];
                    return Transform.translate(
                      offset: Offset(0, _full && local >= 0 ? _lerp(-2, 1, x) : 0),
                      child: CustomPaint(
                        size: const Size(9, 5),
                        painter: _TrianglePainter(colors.color.withValues(alpha: opacity)),
                      ),
                    );
                  }),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _typeHud(_ToneColors colors, Translator t) {
    final typed = _typed;
    final chars = typed.runes.map(String.fromCharCode).toList();
    final visible = chars.length > 42 ? '…${chars.sublist(chars.length - 41).join()}' : typed;
    final caretOn = !_full || (_e % 800) < 400;
    return Container(
      constraints: const BoxConstraints(maxWidth: 340),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: _hudDecoration(const Color(0x525EEAD4)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          const CustomPaint(size: Size(16, 16), painter: _KeyboardIconPainter(_typeAccent)),
          const SizedBox(width: 8),
          Text(t('approvalAction.type'), style: const TextStyle(fontSize: 10, color: Color(0xFF94A3B8))),
          const SizedBox(width: 8),
          ConstrainedBox(
            constraints: const BoxConstraints(minWidth: 2, maxWidth: 220),
            child: Text(
              visible,
              maxLines: 1,
              softWrap: false,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
                color: _hudText,
                fontFamily: 'Consolas',
                fontFamilyFallback: ['Cascadia Mono', 'Courier New', 'monospace'],
              ),
            ),
          ),
          const SizedBox(width: 8),
          Opacity(opacity: caretOn ? 1 : 0, child: Container(width: 2, height: 14, color: _typeAccent)),
        ],
      ),
    );
  }

  Widget _keyHud(_ToneColors colors) {
    final keys = _action.keys ?? const <String>[];
    final active = _activeKey;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: _hudDecoration(colors.border),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          CustomPaint(size: const Size(16, 16), painter: _KeyboardIconPainter(colors.color)),
          const SizedBox(width: 7),
          for (var i = 0; i < keys.length; i++) ...[
            if (i > 0) ...[
              const SizedBox(width: 4),
              const Text('+', style: TextStyle(color: Color(0xFF64748B), fontSize: 10)),
              const SizedBox(width: 4),
            ],
            _keycap(formatKeycap(keys[i]), down: active == i, colors: colors),
          ],
        ],
      ),
    );
  }

  Widget _keycap(String label, {required bool down, required _ToneColors colors}) {
    return Transform.translate(
      offset: Offset(0, down ? 2 : 0),
      child: Container(
        constraints: const BoxConstraints(minWidth: 27),
        height: 27,
        padding: const EdgeInsets.symmetric(horizontal: 8),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: down
                ? const [Color(0xFF38BDF8), Color(0xFF0EA5E9)]
                : const [Color(0xFF1B2C49), Color(0xFF142239)],
          ),
          border: Border.all(color: down ? const Color(0xFF7DD3FC) : colors.border),
          borderRadius: BorderRadius.circular(7),
          boxShadow: [
            BoxShadow(color: const Color(0xE6030A16), offset: Offset(0, down ? 1 : 3)),
            if (down) const BoxShadow(color: Color(0x8038BDF8), blurRadius: 12),
          ],
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w600,
            color: down ? const Color(0xFF041521) : _hudText,
            height: 1,
          ),
        ),
      ),
    );
  }

  Widget _label(Offset anchor, String text, _ToneColors colors, {required bool result}) {
    final viewport = widget.viewport;
    final flipLeft = anchor.dx > viewport.width - 280;
    final left = flipLeft ? anchor.dx - 18 : anchor.dx + 18;
    var top = anchor.dy - 42;
    if (top < 12) top = anchor.dy + 24;
    final label = Container(
      constraints: const BoxConstraints(maxWidth: 290),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: _labelBg,
        border: Border.all(color: result ? colors.color : colors.border),
        borderRadius: BorderRadius.circular(9),
        boxShadow: const [BoxShadow(color: Color(0x73000000), blurRadius: 26, offset: Offset(0, 10))],
      ),
      child: Text(
        text,
        maxLines: 1,
        softWrap: false,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(color: colors.label, fontSize: 11.5, fontWeight: FontWeight.w600, height: 1.25),
      ),
    );
    return Positioned(
      left: left,
      top: math.max(10, top),
      child: FractionalTranslation(
        translation: Offset(flipLeft ? -1 : 0, 0),
        child: TweenAnimationBuilder<double>(
          key: ValueKey(text),
          tween: Tween(begin: _full ? 0 : 1, end: 1),
          duration: const Duration(milliseconds: 150),
          curve: Curves.ease,
          builder: (context, v, child) => Opacity(
            opacity: v,
            child: Transform.translate(offset: Offset(0, 4 * (1 - v)), child: child),
          ),
          child: label,
        ),
      ),
    );
  }

  Widget _resultMark(OverlayActionResult result, _ToneColors colors) {
    final since = _e - _resultAt;
    final p = _full ? _popCurve.transform((since / 260).clamp(0.0, 1.0)) : 1.0;
    final background = switch (_resultTone(result)) {
      _Tone.red => const Color(0xD1280A0E),
      _Tone.green => const Color(0xD106241C),
      _ => const Color(0xDB080F1C),
    };
    final focus = _focus;
    return Positioned(
      left: focus.dx - 19,
      top: focus.dy - 19,
      width: 38,
      height: 38,
      child: Opacity(
        opacity: p.clamp(0.0, 1.0),
        child: Transform.scale(
          scale: _lerp(0.5, 1, p),
          child: DecoratedBox(
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: background,
              border: Border.all(color: colors.color, width: 2),
              boxShadow: [BoxShadow(color: colors.glow, blurRadius: 24)],
            ),
            child: Center(
              child: CustomPaint(
                size: const Size(20, 20),
                painter: _ResultGlyphPainter(result.outcome, colors.color),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _TrailPainter extends CustomPainter {
  _TrailPainter(this.trail, this.now);

  final List<_TrailPoint> trail;
  final double now;

  @override
  void paint(Canvas canvas, Size size) {
    for (var i = 1; i < trail.length; i++) {
      final a = trail[i - 1];
      final b = trail[i];
      final life = math.max(0.0, 1 - (now - b.t) / _trailMs);
      final width = 1.2 + life * 2.6;
      if (life > 0.05) {
        canvas.drawLine(
          a.point,
          b.point,
          Paint()
            ..color = const Color(0x9938BDF8)
            ..strokeWidth = width
            ..strokeCap = StrokeCap.round
            ..maskFilter = MaskFilter.blur(BlurStyle.normal, 4 * life),
        );
      }
      canvas.drawLine(
        a.point,
        b.point,
        Paint()
          ..color = const Color(0xFF38BDF8).withValues(alpha: 0.12 + life * 0.55)
          ..strokeWidth = width
          ..strokeCap = StrokeCap.round,
      );
    }
  }

  @override
  bool shouldRepaint(_TrailPainter old) => true;
}

class _DragPathPainter extends CustomPainter {
  _DragPathPainter({required this.points, required this.colors, required this.phase});

  /// Start, waypoints and end of the drag.
  final List<Offset> points;
  final _ToneColors colors;

  /// Dash pattern offset along the line (stroke-dashoffset), 0..13.
  final double phase;

  @override
  void paint(Canvas canvas, Size size) {
    final glow = Paint()
      ..color = colors.glow
      ..strokeWidth = 2.5
      ..strokeCap = StrokeCap.round
      ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 3);
    final line = Paint()
      ..color = colors.color
      ..strokeWidth = 2.5
      ..strokeCap = StrokeCap.round;
    // Dashes of 7 with gaps of 6, flowing from start to end along every
    // segment; the pattern continues across corners.
    var offset = 0.0;
    for (var i = 0; i + 1 < points.length; i++) {
      final from = points[i];
      final delta = points[i + 1] - from;
      final length = delta.distance;
      if (length <= 0) continue;
      final direction = delta / length;
      final first = ((offset - phase) / 13).floor() * 13 + phase - offset;
      for (var start = first; start < length; start += 13) {
        final a = math.max(0.0, start);
        final b = math.min(start + 7, length);
        if (b <= a) continue;
        final p = from + direction * a;
        final q = from + direction * b;
        canvas
          ..drawLine(p, q, glow)
          ..drawLine(p, q, line);
      }
      offset += length;
    }
    final from = points.first, to = points.last;
    final dot = Paint()..color = colors.color;
    final ring = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2
      ..color = const Color(0xCC080F1C);
    for (final point in [from, to]) {
      canvas
        ..drawCircle(point, 5, dot)
        ..drawCircle(point, 5, ring);
    }
  }

  @override
  bool shouldRepaint(_DragPathPainter old) =>
      old.phase != phase || !listEquals(old.points, points) || old.colors != colors;
}

class _TrianglePainter extends CustomPainter {
  const _TrianglePainter(this.color);

  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final path = Path()
      ..moveTo(0, 0)
      ..lineTo(size.width, 0)
      ..lineTo(size.width / 2, size.height)
      ..close();
    canvas.drawPath(path, Paint()..color = color);
  }

  @override
  bool shouldRepaint(_TrianglePainter old) => old.color != color;
}

Paint _strokePaint(Color color, double width) => Paint()
  ..color = color
  ..style = PaintingStyle.stroke
  ..strokeWidth = width
  ..strokeCap = StrokeCap.round
  ..strokeJoin = StrokeJoin.round;

class _KeyboardIconPainter extends CustomPainter {
  const _KeyboardIconPainter(this.color);

  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 24, size.height / 24);
    final paint = _strokePaint(color, 1.6);
    canvas.drawRRect(RRect.fromLTRBR(3, 6, 21, 18, const Radius.circular(2.5)), paint);
    for (final x in [7.0, 10.5, 14.0, 17.0]) {
      canvas.drawLine(Offset(x, 10), Offset(x + 0.01, 10), paint);
    }
    canvas.drawLine(const Offset(8, 14), const Offset(16, 14), paint);
  }

  @override
  bool shouldRepaint(_KeyboardIconPainter old) => old.color != color;
}

class _ResultGlyphPainter extends CustomPainter {
  const _ResultGlyphPainter(this.outcome, this.color);

  final OverlayActionOutcome outcome;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 24, size.height / 24);
    final paint = _strokePaint(color, 2.4);
    switch (outcome) {
      case OverlayActionOutcome.success:
        canvas.drawPath(
          Path()
            ..moveTo(5, 12.5)
            ..lineTo(9.5, 17)
            ..lineTo(19, 7.5),
          paint,
        );
      case OverlayActionOutcome.warning:
        canvas
          ..drawLine(const Offset(12, 6), const Offset(12, 14), paint)
          ..drawLine(const Offset(12, 17.5), const Offset(12, 18), paint);
      case OverlayActionOutcome.takeover:
        canvas
          ..drawLine(const Offset(9, 6), const Offset(9, 18), paint)
          ..drawLine(const Offset(15, 6), const Offset(15, 18), paint);
      case OverlayActionOutcome.error || OverlayActionOutcome.cancelled:
        canvas
          ..drawLine(const Offset(7, 7), const Offset(17, 17), paint)
          ..drawLine(const Offset(17, 7), const Offset(7, 17), paint);
    }
  }

  @override
  bool shouldRepaint(_ResultGlyphPainter old) => old.outcome != outcome || old.color != color;
}
