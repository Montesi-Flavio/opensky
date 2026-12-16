import 'package:material_ui/material_ui.dart';

import '../theme.dart';

/// Color of a status class (`done`, `error`, `stopped`, `reviewing`,
/// `working`, `idle`).
Color statusColor(String cls, {bool dot = false}) => switch (cls) {
      'done' => DiveColors.green,
      'error' => DiveColors.red,
      'stopped' || 'reviewing' => DiveColors.amber,
      'working' => const Color(0xFF7DD3FC),
      'idle' => dot ? DiveColors.amber : DiveColors.muted,
      _ => DiveColors.muted,
    };

class StatusDot extends StatelessWidget {
  const StatusDot(this.cls, {super.key, this.size = 7, this.glow = false});

  final String cls;
  final double size;
  final bool glow;

  @override
  Widget build(BuildContext context) {
    final color = statusColor(cls, dot: true);
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        color: color,
        shape: BoxShape.circle,
        boxShadow: glow ? [BoxShadow(color: color.withAlpha(0x24), spreadRadius: 3)] : null,
      ),
    );
  }
}

/// `.task-meta-label`: small uppercase caption.
class MetaLabel extends StatelessWidget {
  const MetaLabel(this.text, {super.key, this.color = DiveColors.dim});

  final String text;
  final Color color;

  @override
  Widget build(BuildContext context) => Text(
        text.toUpperCase(),
        style: TextStyle(
          fontSize: 9,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.72,
          color: color,
        ),
      );
}

/// Keyboard key chip (`kbd`).
class Kbd extends StatelessWidget {
  const Kbd(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
        decoration: BoxDecoration(
          color: const Color(0xFF0F1E35),
          border: Border.all(color: DiveColors.inputBorder),
          borderRadius: BorderRadius.circular(5),
        ),
        child: Text(text, style: mono(size: 10, color: DiveColors.value)),
      );
}

enum ConsoleButtonKind { primary, danger }

/// `.primary-button` / `.stop-button`, compact.
class ConsoleButton extends StatefulWidget {
  const ConsoleButton({
    super.key,
    required this.label,
    required this.kind,
    this.onPressed,
    this.height = 32,
  });

  final String label;
  final ConsoleButtonKind kind;
  final VoidCallback? onPressed;
  final double height;

  @override
  State<ConsoleButton> createState() => _ConsoleButtonState();
}

class _ConsoleButtonState extends State<ConsoleButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final enabled = widget.onPressed != null;
    final primary = widget.kind == ConsoleButtonKind.primary;
    return MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: GestureDetector(
        onTap: widget.onPressed,
        child: AnimatedSlide(
          offset: Offset(0, _hovered && enabled ? -1 / widget.height : 0),
          duration: const Duration(milliseconds: 120),
          child: Opacity(
            opacity: enabled ? 1 : 0.4,
            child: Container(
              height: widget.height,
              padding: const EdgeInsets.symmetric(horizontal: 13),
              alignment: Alignment.center,
              decoration: BoxDecoration(
                gradient: primary
                    ? const LinearGradient(
                        begin: Alignment.topLeft,
                        end: Alignment.bottomRight,
                        colors: [DiveColors.accent, Color(0xFF7DD3FC)],
                      )
                    : null,
                color: primary ? null : const Color(0xFF3F1D24),
                border: primary ? null : Border.all(color: const Color(0xFF7F1D1D)),
                borderRadius: BorderRadius.circular(9),
              ),
              child: Text(
                widget.label,
                maxLines: 1,
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: primary ? const Color(0xFF042F2E) : const Color(0xFFFEE2E2),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Clickable row with hover state, used across the sidebar.
class HoverBox extends StatefulWidget {
  const HoverBox({super.key, required this.builder, this.onTap});

  final Widget Function(bool hovered) builder;
  final VoidCallback? onTap;

  @override
  State<HoverBox> createState() => _HoverBoxState();
}

class _HoverBoxState extends State<HoverBox> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) => MouseRegion(
        cursor: widget.onTap != null ? SystemMouseCursors.click : SystemMouseCursors.basic,
        onEnter: (_) => setState(() => _hovered = true),
        onExit: (_) => setState(() => _hovered = false),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onTap,
          child: widget.builder(_hovered),
        ),
      );
}
