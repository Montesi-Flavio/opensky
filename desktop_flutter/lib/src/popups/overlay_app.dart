import 'dart:async';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../shell/popup_channel.dart';
import '../shell/protocol.dart';
import 'overlay_action_item.dart';
import 'popup_common.dart';

// Port of desktop/src/renderer/OverlayApp.tsx and overlay.css.

const _actionFeedbackModes = {'auto', 'full', 'subtle', 'off'};

const _toneColors = {
  OverlayTone.action: Color(0xFF7DD3FC),
  OverlayTone.note: Color(0xFF5EEAD4),
  OverlayTone.review: Color(0xFFFBBF24),
};

class OverlayApp extends StatefulWidget {
  const OverlayApp({super.key, required this.channel});

  final PopupChannel channel;

  @override
  State<OverlayApp> createState() => _OverlayAppState();
}

class _OverlayAppState extends State<OverlayApp> {
  final List<OverlayMark> _marks = [];
  final Set<String> _leaving = {};
  final Map<String, Timer> _removalTimers = {};
  final List<OverlayAction> _actions = [];
  final Map<String, OverlayActionResult> _results = {};

  /// The `actionFeedback` setting: auto, full, subtle or off.
  String _feedback = 'auto';
  StreamSubscription<Map<String, dynamic>>? _subscription;

  @override
  void initState() {
    super.initState();
    _subscription = widget.channel.messages.listen(_onMessage);
    widget.channel.send('ready');
  }

  void _onMessage(Map<String, dynamic> message) {
    switch (message['type']) {
      case 'mark':
        final raw = message['mark'];
        if (raw is! Map) return;
        final mark = OverlayMark.fromJson(raw.cast<String, dynamic>());
        _removalTimers.remove(mark.id)?.cancel();
        setState(() {
          _leaving.remove(mark.id);
          _marks
            ..removeWhere((item) => item.id == mark.id)
            ..add(mark);
        });
      case 'clear':
        final ids = message['all'] == true
            ? _marks.map((mark) => mark.id).toList()
            : [
                for (final id in (message['ids'] as List?) ?? const [])
                  if (id is String) id,
              ];
        _scheduleRemove(ids);
      case 'action':
        final raw = message['action'];
        if (raw is! Map) return;
        final action = OverlayAction.fromJson(raw.cast<String, dynamic>());
        setState(() {
          _actions
            ..removeWhere((item) => item.id == action.id)
            ..add(action);
          _results.remove(action.id);
        });
      case 'actionResult':
        final raw = message['result'];
        if (raw is! Map) return;
        final result = OverlayActionResult.fromJson(raw.cast<String, dynamic>());
        setState(() => _results[result.id] = result);
      case 'actionClear':
        if (message['all'] == true) {
          setState(() {
            _actions.clear();
            _results.clear();
          });
          return;
        }
        final ids = {
          for (final id in (message['ids'] as List?) ?? const [])
            if (id is String) id,
        };
        if (ids.isEmpty) return;
        setState(() {
          _actions.removeWhere((action) => ids.contains(action.id));
          _results.removeWhere((id, _) => ids.contains(id));
        });
      case 'actionFeedback':
        final mode = message['mode'];
        if (mode is String && _actionFeedbackModes.contains(mode)) {
          setState(() => _feedback = mode);
        }
    }
  }

  /// The motion the action layer uses; null hides it (`off`). `auto` follows
  /// the OS animation setting like prefers-reduced-motion.
  OverlayMotion? _motion(BuildContext context) => switch (_feedback) {
        'off' => null,
        'full' => OverlayMotion.full,
        'subtle' => OverlayMotion.subtle,
        _ => (MediaQuery.maybeDisableAnimationsOf(context) ?? false)
            ? OverlayMotion.subtle
            : OverlayMotion.full,
      };

  void _scheduleRemove(List<String> ids) {
    if (ids.isEmpty) return;
    setState(() => _leaving.addAll(ids));
    for (final id in ids) {
      if (_removalTimers.containsKey(id)) continue;
      _removalTimers[id] = Timer(const Duration(milliseconds: 190), () {
        _removalTimers.remove(id);
        if (!mounted) return;
        setState(() {
          _marks.removeWhere((mark) => mark.id == id);
          _leaving.remove(id);
        });
      });
    }
  }

  @override
  void dispose() {
    unawaited(_subscription?.cancel());
    for (final timer in _removalTimers.values) {
      timer.cancel();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return IgnorePointer(
      child: LayoutBuilder(
        builder: (context, constraints) {
          final viewport = constraints.biggest;
          final motion = _motion(context);
          return Stack(
            clipBehavior: Clip.hardEdge,
            children: [
              for (final mark in _marks)
                _FadeInOut(
                  key: ValueKey(mark.id),
                  leaving: _leaving.contains(mark.id),
                  child: mark.kind == OverlayMarkKind.drag && mark.toX != null && mark.toY != null
                      ? _DragMark(mark: mark, viewport: viewport)
                      : _PointMark(mark: mark, viewport: viewport),
                ),
              if (motion != null)
                for (final action in _actions)
                  Positioned.fill(
                    key: ValueKey('action:${action.id}'),
                    child: OverlayActionItem(
                      action: action,
                      result: _results[action.id],
                      viewport: viewport,
                      motion: motion,
                    ),
                  ),
            ],
          );
        },
      ),
    );
  }
}

class _FadeInOut extends StatelessWidget {
  const _FadeInOut({super.key, required this.leaving, required this.child});

  final bool leaving;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Positioned.fill(
      child: TweenAnimationBuilder<double>(
        tween: Tween(begin: 0, end: 1),
        duration: const Duration(milliseconds: 140),
        builder: (context, value, child) => AnimatedOpacity(
          opacity: leaving ? 0 : value,
          duration: Duration(milliseconds: leaving ? 160 : 0),
          child: child,
        ),
        child: child,
      ),
    );
  }
}

Color _colorOf(OverlayMark mark) => _toneColors[mark.tone] ?? _toneColors[OverlayTone.action]!;

class _Label extends StatelessWidget {
  const _Label(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    return Container(
      constraints: const BoxConstraints(maxWidth: 280),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: const Color(0xEB080F1C),
        border: Border.all(color: const Color(0x29FFFFFF)),
        borderRadius: BorderRadius.circular(999),
        boxShadow: const [BoxShadow(color: Color(0x59000000), blurRadius: 18, offset: Offset(0, 6))],
      ),
      child: Text(
        text,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: const TextStyle(
          color: Color(0xFFE8EEF8),
          fontSize: 12,
          fontWeight: FontWeight.w600,
          height: 1.2,
          fontFamilyFallback: popupFontFallback,
        ),
      ),
    );
  }
}

class _PointMark extends StatefulWidget {
  const _PointMark({required this.mark, required this.viewport});

  final OverlayMark mark;
  final Size viewport;

  @override
  State<_PointMark> createState() => _PointMarkState();
}

class _PointMarkState extends State<_PointMark> with SingleTickerProviderStateMixin {
  late final AnimationController _rings = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1250),
  )..repeat();

  @override
  void dispose() {
    _rings.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final mark = widget.mark;
    final color = _colorOf(mark);
    final label = (mark.label ?? '').trim();
    final flipLeft = mark.x > widget.viewport.width - 280;
    final below = mark.y < 64;
    return Stack(
      clipBehavior: Clip.none,
      children: [
        Positioned(
          left: mark.x - 30,
          top: mark.y - 30,
          width: 60,
          height: 60,
          child: AnimatedBuilder(
            animation: _rings,
            builder: (context, _) => CustomPaint(
              painter: _RingsPainter(
                color: color,
                progress: _rings.value,
                secondRing: mark.kind != OverlayMarkKind.mark,
              ),
            ),
          ),
        ),
        if (label.isNotEmpty)
          Positioned(
            left: flipLeft ? null : mark.x + 18,
            right: flipLeft ? widget.viewport.width - (mark.x - 18) : null,
            top: below ? mark.y + 16 : mark.y - 28,
            child: _Label(label),
          ),
      ],
    );
  }
}

class _RingsPainter extends CustomPainter {
  _RingsPainter({required this.color, required this.progress, required this.secondRing});

  final Color color;
  final double progress;
  final bool secondRing;

  void _ring(Canvas canvas, Offset center, double t) {
    final eased = Curves.easeOut.transform(t);
    final scale = 0.45 + (1.35 - 0.45) * eased;
    final opacity = 0.85 * (1 - eased);
    canvas.drawCircle(
      center,
      18 * scale,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2 * scale
        ..color = color.withValues(alpha: opacity),
    );
  }

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    _ring(canvas, center, progress);
    if (secondRing) {
      // The second ring starts 0.42 s later.
      _ring(canvas, center, (progress - 0.42 / 1.25) % 1.0);
    }
    canvas
      ..drawCircle(center, 4 + 2, Paint()..color = const Color(0x8C080F1C))
      ..drawCircle(
        center,
        4,
        Paint()
          ..color = color
          ..maskFilter = const MaskFilter.blur(BlurStyle.solid, 6),
      );
  }

  @override
  bool shouldRepaint(_RingsPainter old) =>
      old.progress != progress || old.color != color || old.secondRing != secondRing;
}

class _DragMark extends StatelessWidget {
  const _DragMark({required this.mark, required this.viewport});

  final OverlayMark mark;
  final Size viewport;

  @override
  Widget build(BuildContext context) {
    final color = _colorOf(mark);
    final label = (mark.label ?? '').trim();
    final from = Offset(mark.x, mark.y);
    final to = Offset(mark.toX!, mark.toY!);
    final mid = Offset((from.dx + to.dx) / 2, (from.dy + to.dy) / 2);
    return Stack(
      clipBehavior: Clip.none,
      children: [
        Positioned.fill(child: CustomPaint(painter: _DragPainter(color, from, to))),
        if (label.isNotEmpty)
          Positioned(
            left: mid.dx,
            top: mid.dy,
            child: FractionalTranslation(
              translation: const Offset(-0.5, -1),
              child: Padding(
                padding: const EdgeInsets.only(bottom: 12),
                child: _Label(label),
              ),
            ),
          ),
      ],
    );
  }
}

class _DragPainter extends CustomPainter {
  _DragPainter(this.color, this.from, this.to);

  final Color color;
  final Offset from;
  final Offset to;

  @override
  void paint(Canvas canvas, Size size) {
    final glow = Paint()
      ..color = color.withValues(alpha: 0.5)
      ..strokeWidth = 2.5
      ..strokeCap = StrokeCap.round
      ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 3);
    final line = Paint()
      ..color = color
      ..strokeWidth = 2.5
      ..strokeCap = StrokeCap.round;
    final delta = to - from;
    final length = delta.distance;
    if (length > 0) {
      final direction = delta / length;
      // Dashes of 7 with gaps of 5.
      for (var start = 0.0; start < length; start += 12) {
        final end = math.min(start + 7, length);
        final a = from + direction * start;
        final b = from + direction * end;
        canvas
          ..drawLine(a, b, glow)
          ..drawLine(a, b, line);
      }
    }
    final dot = Paint()..color = color;
    final ring = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2
      ..color = const Color(0xA6080F1C);
    for (final point in [from, to]) {
      canvas
        ..drawCircle(point, 5, dot)
        ..drawCircle(point, 5, ring);
    }
  }

  @override
  bool shouldRepaint(_DragPainter old) => old.color != color || old.from != from || old.to != to;
}
