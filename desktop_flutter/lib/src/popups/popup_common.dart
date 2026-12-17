import 'dart:async';
import 'dart:io' show Platform;

import 'package:flutter/rendering.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/i18n.dart';
import '../theme.dart';

/// App root for a transparent popup window. It follows the UI locale the
/// Console engine sends as a `locale` message (LOCALE_CHANGED in main.ts).
class PopupRoot extends StatefulWidget {
  const PopupRoot({super.key, required this.title, required this.child, this.messages});

  final String title;
  final Widget child;

  /// The popup channel's messages; null keeps the OS locale.
  final Stream<Map<String, dynamic>>? messages;

  @override
  State<PopupRoot> createState() => _PopupRootState();
}

class _PopupRootState extends State<PopupRoot> {
  final _locale = ValueNotifier(resolveLocale('system', Platform.localeName));
  StreamSubscription<Map<String, dynamic>>? _subscription;

  @override
  void initState() {
    super.initState();
    _subscription = widget.messages?.listen((message) {
      if (message['type'] != 'locale') return;
      final next = normalizeLocale(message['locale']);
      if (next != null) _locale.value = next;
    });
  }

  @override
  void dispose() {
    unawaited(_subscription?.cancel());
    _locale.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = buildDiveTheme();
    return DiveI18nScope(
      locale: _locale,
      child: MaterialApp(
        title: widget.title,
        debugShowCheckedModeBanner: false,
        color: Colors.transparent,
        theme: theme.copyWith(
          scaffoldBackgroundColor: Colors.transparent,
          canvasColor: Colors.transparent,
        ),
        home: Material(type: MaterialType.transparency, child: widget.child),
      ),
    );
  }
}

/// Lays [child] out at its natural height and reports it, so the window can
/// be sized to the content (like the ResizeObserver in the Electron popups).
class NaturalHeight extends StatelessWidget {
  const NaturalHeight({super.key, required this.onHeight, required this.child, this.boundaryKey});

  final ValueChanged<double> onHeight;
  final Widget child;

  /// When set, the content is wrapped in a RepaintBoundary with this key, so
  /// it can be rendered to an image at its natural size.
  final GlobalKey? boundaryKey;

  @override
  Widget build(BuildContext context) {
    return OverflowBox(
      alignment: Alignment.topCenter,
      minHeight: 0,
      maxHeight: double.infinity,
      child: _SizeReporter(
        onHeight: onHeight,
        child: boundaryKey == null ? child : RepaintBoundary(key: boundaryKey, child: child),
      ),
    );
  }
}

class _SizeReporter extends SingleChildRenderObjectWidget {
  const _SizeReporter({required this.onHeight, super.child});

  final ValueChanged<double> onHeight;

  @override
  RenderObject createRenderObject(BuildContext context) => _RenderSizeReporter(onHeight);

  @override
  void updateRenderObject(BuildContext context, _RenderSizeReporter renderObject) {
    renderObject.onHeight = onHeight;
  }
}

class _RenderSizeReporter extends RenderProxyBox {
  _RenderSizeReporter(this.onHeight);

  ValueChanged<double> onHeight;
  double? _last;

  @override
  void performLayout() {
    super.performLayout();
    final height = size.height.ceilToDouble();
    if (height > 0 && height != _last) {
      _last = height;
      WidgetsBinding.instance.addPostFrameCallback((_) => onHeight(height));
    }
  }
}

/// A dot that fades in and out.
class PulsingDot extends StatefulWidget {
  const PulsingDot({
    super.key,
    required this.color,
    this.size = 7,
    this.pulse = false,
    this.period = const Duration(milliseconds: 1000),
    this.glow,
  });

  final Color color;
  final double size;
  final bool pulse;
  final Duration period;
  final Color? glow;

  @override
  State<PulsingDot> createState() => _PulsingDotState();
}

class _PulsingDotState extends State<PulsingDot> with SingleTickerProviderStateMixin {
  late final AnimationController _controller =
      AnimationController(vsync: this, duration: widget.period);

  @override
  void initState() {
    super.initState();
    _sync();
  }

  @override
  void didUpdateWidget(PulsingDot oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.period != widget.period) _controller.duration = widget.period;
    _sync();
  }

  void _sync() {
    if (widget.pulse && !_controller.isAnimating) {
      _controller.repeat();
    } else if (!widget.pulse && _controller.isAnimating) {
      _controller.stop();
      _controller.value = 0;
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final dot = Container(
      width: widget.size,
      height: widget.size,
      decoration: BoxDecoration(
        color: widget.color,
        shape: BoxShape.circle,
        boxShadow: widget.glow == null ? null : [BoxShadow(color: widget.glow!, blurRadius: 8)],
      ),
    );
    if (!widget.pulse) return dot;
    return AnimatedBuilder(
      animation: _controller,
      builder: (context, child) {
        // 1 → 0.4 → 1, like the CSS keyframes.
        final t = _controller.value;
        final opacity = 1 - 0.6 * (t < 0.5 ? t * 2 : (1 - t) * 2);
        return Opacity(opacity: opacity, child: child);
      },
      child: dot,
    );
  }
}

/// The popups' UI fonts, then the CJK faces (font-family in bar.css/pill.css).
const popupFontFallback = ['Segoe UI', 'Inter', ...cjkFontFallback];
