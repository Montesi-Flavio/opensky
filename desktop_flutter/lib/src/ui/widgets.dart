import 'package:flutter/gestures.dart' show kPrimaryMouseButton;
import 'package:material_ui/material_ui.dart';

import '../theme.dart';

enum DiveButtonKind { primary, mic, micListening, micProcessing, stop }

class DiveButton extends StatefulWidget {
  const DiveButton({
    super.key,
    required this.label,
    required this.kind,
    this.enabled = true,
    this.onPressed,
    this.onPressStart,
    this.onPressEnd,
    this.onPressCancel,
    this.tooltip,
  });

  final String label;
  final DiveButtonKind kind;
  final bool enabled;
  final VoidCallback? onPressed;

  /// Hold-to-talk callbacks, driven by raw pointer events.
  final VoidCallback? onPressStart;
  final VoidCallback? onPressEnd;
  final VoidCallback? onPressCancel;
  final String? tooltip;

  @override
  State<DiveButton> createState() => _DiveButtonState();
}

class _DiveButtonState extends State<DiveButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final enabled = widget.enabled;
    final (Color fg, Color? bg, Gradient? gradient, Color? border) = switch (widget.kind) {
      DiveButtonKind.primary => (
          const Color(0xFF042F2E),
          null,
          const LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [DiveColors.accent, Color(0xFF7DD3FC)],
          ),
          null,
        ),
      DiveButtonKind.mic => (
          DiveColors.value,
          const Color(0xFF0F1E35),
          null,
          _hovered && enabled ? DiveColors.accentStrong : DiveColors.inputBorder,
        ),
      DiveButtonKind.micListening => (
          const Color(0xFFFECACA),
          const Color(0xFF3F1D24),
          null,
          DiveColors.red,
        ),
      DiveButtonKind.micProcessing => (
          const Color(0xFFFDE68A),
          const Color(0xFF3A2C0F),
          null,
          DiveColors.amber,
        ),
      DiveButtonKind.stop => (
          const Color(0xFFFEE2E2),
          const Color(0xFF3F1D24),
          null,
          const Color(0xFF7F1D1D),
        ),
    };

    Widget button = AnimatedContainer(
      duration: const Duration(milliseconds: 120),
      height: 40,
      padding: const EdgeInsets.symmetric(horizontal: 16),
      alignment: Alignment.center,
      transform: Matrix4.translationValues(0, _hovered && enabled ? -1 : 0, 0),
      decoration: BoxDecoration(
        color: bg,
        gradient: gradient,
        borderRadius: BorderRadius.circular(11),
        border: border == null ? null : Border.all(color: border),
        boxShadow: widget.kind == DiveButtonKind.micListening
            ? const [BoxShadow(color: Color(0x1FF87171), spreadRadius: 3)]
            : null,
      ),
      child: Text(
        widget.label,
        maxLines: 1,
        style: TextStyle(color: fg, fontSize: 13, fontWeight: FontWeight.w600),
      ),
    );

    final holdToTalk = widget.onPressStart != null;
    button = Listener(
      onPointerDown: (event) {
        if (enabled && holdToTalk && event.buttons == kPrimaryMouseButton) {
          widget.onPressStart!();
        }
      },
      onPointerUp: (_) {
        if (holdToTalk) {
          widget.onPressEnd?.call();
        }
      },
      onPointerCancel: (_) {
        if (holdToTalk) {
          widget.onPressCancel?.call();
        }
      },
      child: GestureDetector(
        onTap: enabled && !holdToTalk ? widget.onPressed : null,
        child: button,
      ),
    );

    button = MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: AnimatedOpacity(
        duration: const Duration(milliseconds: 120),
        opacity: enabled ? 1 : 0.4,
        child: button,
      ),
    );

    final tooltip = widget.tooltip;
    return tooltip == null ? button : Tooltip(message: tooltip, child: button);
  }
}

class Pill extends StatelessWidget {
  const Pill({
    super.key,
    required this.label,
    this.color = DiveColors.muted,
    this.border = DiveColors.panelBorder,
    this.uppercase = false,
    this.leading,
  });

  final String label;
  final Color color;
  final Color border;
  final bool uppercase;
  final Widget? leading;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
      decoration: BoxDecoration(
        color: DiveColors.pillBg,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (leading != null) ...[leading!, const SizedBox(width: 7)],
          Flexible(
            child: Text(
              uppercase ? label.toUpperCase() : label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: color,
                fontSize: 12,
                fontWeight: uppercase ? FontWeight.w600 : FontWeight.w400,
                letterSpacing: uppercase ? 0.9 : 0,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class Panel extends StatelessWidget {
  const Panel({super.key, required this.title, this.count, required this.child});

  final String title;
  final String? count;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      clipBehavior: Clip.antiAlias,
      decoration: cardDecoration(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
            decoration: const BoxDecoration(
              border: Border(bottom: BorderSide(color: Color(0xCC223352))),
            ),
            child: Row(
              children: [
                Text(
                  title.toUpperCase(),
                  style: const TextStyle(
                    color: DiveColors.header,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 0.72,
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Text(
                    count ?? '',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    textAlign: TextAlign.right,
                    style: mono(color: DiveColors.muted),
                  ),
                ),
              ],
            ),
          ),
          Flexible(child: child),
        ],
      ),
    );
  }
}

class ErrorBanner extends StatelessWidget {
  const ErrorBanner(this.message, {super.key});

  final String message;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 9),
      decoration: BoxDecoration(
        color: const Color(0x477F1D1D),
        border: Border.all(color: const Color(0x66F87171)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: SelectableText(
        message,
        style: const TextStyle(color: Color(0xFFFECACA), fontSize: 12),
      ),
    );
  }
}

class EmptyState extends StatelessWidget {
  const EmptyState(this.message, {super.key});

  final String message;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 18),
      child: Text(
        message,
        textAlign: TextAlign.center,
        style: const TextStyle(color: DiveColors.dim, fontSize: 12),
      ),
    );
  }
}

/// Compact secondary button (`.small-button` in the Electron shell).
class SmallButton extends StatefulWidget {
  const SmallButton({
    super.key,
    required this.label,
    this.onPressed,
    this.active = false,
    this.danger = false,
  });

  final String label;

  /// Null disables the button.
  final VoidCallback? onPressed;
  final bool active;
  final bool danger;

  @override
  State<SmallButton> createState() => _SmallButtonState();
}

class _SmallButtonState extends State<SmallButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final enabled = widget.onPressed != null;
    final Color border;
    final Color foreground;
    final Color background;
    if (widget.danger) {
      border = const Color(0xFF7F1D1D);
      foreground = const Color(0xFFFEE2E2);
      background = const Color(0xFF3F1D24);
    } else {
      border = widget.active || (_hovered && enabled) ? DiveColors.accentStrong : DiveColors.inputBorder;
      foreground = widget.active ? DiveColors.accent : DiveColors.value;
      background = const Color(0xFF0F1E35);
    }
    return MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: GestureDetector(
        onTap: widget.onPressed,
        child: Opacity(
          opacity: enabled ? 1 : 0.4,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
            decoration: BoxDecoration(
              color: background,
              border: Border.all(color: border),
              borderRadius: BorderRadius.circular(8),
            ),
            child: Text(
              widget.label,
              maxLines: 1,
              style: TextStyle(color: foreground, fontSize: 11, fontWeight: FontWeight.w600),
            ),
          ),
        ),
      ),
    );
  }
}

class NoticeBanner extends StatelessWidget {
  const NoticeBanner({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 9),
      decoration: BoxDecoration(
        color: const Color(0x800C2B45),
        border: Border.all(color: const Color(0x597DD3FC)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: DefaultTextStyle.merge(
        style: const TextStyle(color: Color(0xFFBAE6FD), fontSize: 12),
        child: child,
      ),
    );
  }
}

/// Modal frame shared by Settings and History (`.modal`).
class DiveDialog extends StatelessWidget {
  const DiveDialog({
    super.key,
    required this.title,
    required this.subtitle,
    required this.actions,
    required this.child,
    required this.maxWidth,
    this.height,
  });

  final String title;
  final String subtitle;
  final List<Widget> actions;
  final Widget child;
  final double maxWidth;
  final double? height;

  @override
  Widget build(BuildContext context) {
    final size = MediaQuery.sizeOf(context);
    final maxHeight = size.height - 48;
    return Dialog(
      backgroundColor: Colors.transparent,
      elevation: 0,
      insetPadding: const EdgeInsets.all(24),
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: maxWidth, maxHeight: maxHeight),
        child: Container(
          height: height == null ? null : (height! < maxHeight ? height : maxHeight),
          clipBehavior: Clip.antiAlias,
          decoration: BoxDecoration(
            gradient: const LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [Color(0xFC132036), Color(0xFC0C1526)],
            ),
            border: Border.all(color: DiveColors.panelBorder),
            borderRadius: BorderRadius.circular(18),
            boxShadow: const [
              BoxShadow(color: Color(0x8C000000), blurRadius: 70, offset: Offset(0, 28)),
            ],
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 16),
                decoration: const BoxDecoration(
                  border: Border(bottom: BorderSide(color: Color(0xCC223352))),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            title,
                            style: const TextStyle(
                              color: DiveColors.text,
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            subtitle,
                            style: const TextStyle(color: DiveColors.muted, fontSize: 11),
                          ),
                        ],
                      ),
                    ),
                    for (final action in actions) ...[const SizedBox(width: 8), action],
                  ],
                ),
              ),
              Flexible(child: child),
            ],
          ),
        ),
      ),
    );
  }
}
