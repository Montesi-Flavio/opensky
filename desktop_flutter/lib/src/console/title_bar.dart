import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/i18n.dart';
import '../theme.dart';

// Port of desktop/src/renderer/TitleBar.tsx: the frameless Console window's
// title bar, drawn by the app.

/// Native window actions for a frameless window.
abstract interface class WindowControls {
  /// Whether the window is maximized; the title bar shows Restore then.
  ValueListenable<bool> get maximized;
  void minimize();
  void toggleMaximize();
  void close();

  /// Starts moving the window with the pressed mouse button.
  void startDrag();
}

class DiveMark extends StatelessWidget {
  const DiveMark({super.key, this.size = 24});

  final double size;

  @override
  Widget build(BuildContext context) => Container(
    width: size,
    height: size,
    alignment: Alignment.center,
    decoration: BoxDecoration(
      gradient: const LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: [DiveColors.accent, Color(0xFFA7F3D0)],
      ),
      borderRadius: BorderRadius.circular(size * 0.3),
    ),
    child: Text(
      '↗',
      style: TextStyle(
        color: const Color(0xFF052E2B),
        fontSize: size * 0.55,
        fontWeight: FontWeight.w700,
        height: 1,
      ),
    ),
  );
}

/// Lets the user drag the window by [child]; a double click toggles maximize.
class WindowDragArea extends StatelessWidget {
  const WindowDragArea({super.key, required this.controls, required this.child, this.maximizable = true});

  final WindowControls? controls;
  final Widget child;
  final bool maximizable;

  @override
  Widget build(BuildContext context) {
    final controls = this.controls;
    if (controls == null) return child;
    return GestureDetector(
      behavior: HitTestBehavior.translucent,
      onPanStart: (_) => controls.startDrag(),
      onDoubleTap: maximizable ? controls.toggleMaximize : null,
      child: child,
    );
  }
}

class TitleBar extends StatelessWidget {
  const TitleBar({super.key, required this.controls});

  final WindowControls? controls;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final controls = this.controls;
    return Container(
      height: 40,
      decoration: const BoxDecoration(
        color: Color(0xFF070D19),
        border: Border(bottom: BorderSide(color: DiveColors.panelBorder)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Expanded(
            child: WindowDragArea(
              controls: controls,
              child: Padding(
                padding: const EdgeInsets.only(left: 12),
                child: Row(
                  children: [
                    const DiveMark(),
                    const SizedBox(width: 8),
                    const Text(
                      'iCode Dive',
                      style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: Color(0xFFE6EDF7)),
                    ),
                    const SizedBox(width: 10),
                    Flexible(
                      child: Text(
                        t('titlebar.subtitle').toUpperCase(),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 9,
                          fontWeight: FontWeight.w600,
                          letterSpacing: 0.9,
                          color: DiveColors.muted,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          if (controls != null)
            ValueListenableBuilder<bool>(
              valueListenable: controls.maximized,
              builder: (context, maximized, _) => Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  TitleBarButton(
                    tooltip: t('common.minimize'),
                    icon: Icons.remove_rounded,
                    onPressed: controls.minimize,
                  ),
                  TitleBarButton(
                    tooltip: maximized ? t('common.restore') : t('common.maximize'),
                    icon: maximized ? Icons.filter_none_rounded : Icons.crop_square_rounded,
                    iconSize: maximized ? 11 : 13,
                    onPressed: controls.toggleMaximize,
                  ),
                  TitleBarButton(
                    tooltip: t('common.close'),
                    icon: Icons.close_rounded,
                    close: true,
                    onPressed: controls.close,
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

class TitleBarButton extends StatefulWidget {
  const TitleBarButton({
    super.key,
    required this.tooltip,
    required this.icon,
    required this.onPressed,
    this.close = false,
    this.iconSize = 14,
    this.width = 44,
  });

  final String tooltip;
  final IconData icon;
  final VoidCallback onPressed;
  final bool close;
  final double iconSize;
  final double width;

  @override
  State<TitleBarButton> createState() => _TitleBarButtonState();
}

class _TitleBarButtonState extends State<TitleBarButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final background = !_hovered
        ? Colors.transparent
        : widget.close
        ? const Color(0xFFC42B1C)
        : const Color(0x0FFFFFFF);
    final color = _hovered ? (widget.close ? Colors.white : const Color(0xFFE6EDF7)) : DiveColors.muted;
    return Semantics(
      button: true,
      label: widget.tooltip,
      child: Tooltip(
        message: widget.tooltip,
        waitDuration: const Duration(milliseconds: 600),
        child: MouseRegion(
          onEnter: (_) => setState(() => _hovered = true),
          onExit: (_) => setState(() => _hovered = false),
          child: GestureDetector(
            onTap: widget.onPressed,
            child: Container(
              width: widget.width,
              color: background,
              alignment: Alignment.center,
              child: Icon(widget.icon, size: widget.iconSize, color: color),
            ),
          ),
        ),
      ),
    );
  }
}
