import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../shell/popup_channel.dart';
import '../shell/protocol.dart';
import 'popup_common.dart';

// Port of desktop/src/renderer/PillApp.tsx and pill.css.

const _amber = Color(0xFFFBBF24);
const _red = Color(0xFFF87171);
const _text = Color(0xFFEEF4FF);
const _muted = Color(0xFF91A5C3);
const _pausedColor = Color(0xFF94A3B8);

class PillApp extends StatefulWidget {
  const PillApp({super.key, required this.channel});

  final PopupChannel channel;

  @override
  State<PillApp> createState() => PillAppState();
}

@visibleForTesting
class PillAppState extends State<PillApp> {
  static const tick = Duration(milliseconds: 100);
  static const urgentMs = 5000;

  PillApproval? _approval;
  double _remainingMs = 0;
  bool _paused = false;
  bool? _pendingAllow;
  bool _pendingAlways = false;
  String? _error;
  bool _timeoutFired = false;
  Timer? _timer;
  final Stopwatch _clock = Stopwatch();
  final FocusNode _focus = FocusNode();
  StreamSubscription<Map<String, dynamic>>? _subscription;

  @override
  void initState() {
    super.initState();
    _subscription = widget.channel.messages.listen(_onMessage);
    widget.channel.send('ready');
  }

  void _onMessage(Map<String, dynamic> message) {
    switch (message['type']) {
      case 'show':
        final raw = message['approval'];
        if (raw is! Map) return;
        final next = PillApproval.fromJson(raw.cast<String, dynamic>());
        final total = next.countdownMs > 0 ? next.countdownMs : confirmPillDefaultMs;
        setState(() {
          _approval = PillApproval(
            requestId: next.requestId,
            action: next.action,
            reason: next.reason,
            countdownMs: total,
            always: next.always,
          );
          _remainingMs = total.toDouble();
          _paused = false;
          _pendingAllow = null;
          _error = null;
          _timeoutFired = false;
        });
        _startTimer();
        _focus.requestFocus();
      case 'hide':
        _timer?.cancel();
        setState(() {
          _approval = null;
          _pendingAllow = null;
          _paused = false;
        });
    }
  }

  void _startTimer() {
    _timer?.cancel();
    _clock
      ..reset()
      ..start();
    var last = Duration.zero;
    _timer = Timer.periodic(tick, (_) {
      if (_approval == null || _pendingAllow != null) return;
      final now = _clock.elapsed;
      final delta = (now - last).inMicroseconds / 1000;
      last = now;
      if (_paused) return;
      final next = math.max(0.0, _remainingMs - delta);
      setState(() => _remainingMs = next);
      if (next <= 0 && !_timeoutFired) {
        _timeoutFired = true;
        unawaited(_settle(false));
      }
    });
  }

  Future<void> _settle(bool allow, {bool always = false}) async {
    final current = _approval;
    if (current == null || _pendingAllow != null) return;
    setState(() {
      _paused = false;
      _pendingAllow = allow;
      _pendingAlways = always && allow;
      _error = null;
    });
    try {
      await widget.channel.request('confirm', {
        'requestId': current.requestId,
        'allow': allow,
        if (always && allow) 'always': true,
      });
    } on Object catch (err) {
      if (!mounted || _approval?.requestId != current.requestId) return;
      final t = context.t;
      setState(() {
        _pendingAllow = null;
        final message = localizeErrorMessage(err, t.locale);
        _error = message.isEmpty ? t('pill.error.runtimeUnreachable') : message;
      });
    }
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (_approval == null || event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey == LogicalKeyboardKey.escape) {
      unawaited(_settle(false));
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.enter ||
        event.logicalKey == LogicalKeyboardKey.numpadEnter) {
      unawaited(_settle(true));
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  void dispose() {
    _timer?.cancel();
    unawaited(_subscription?.cancel());
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final approval = _approval;
    if (approval == null) return const SizedBox.shrink();
    final t = context.t;
    final total = math.max(1, approval.countdownMs);
    final fraction = (_remainingMs / total).clamp(0.0, 1.0);
    final secondsLeft = math.max(0, (_remainingMs / 1000).ceil());
    final urgent = _remainingMs > 0 && _remainingMs <= urgentMs;
    final reason = (approval.reason ?? '').isNotEmpty
        ? approval.reason!
        : t('pill.defaultReason');
    final ringColor = _paused ? _pausedColor : (urgent ? _red : _amber);
    final border = _paused
        ? const Color(0x8094A3B8)
        : (urgent ? const Color(0xADF87171) : const Color(0x9EFBBF24));
    final valueColor =
        _paused ? const Color(0xFFCBD5E1) : (urgent ? const Color(0xFFFECACA) : const Color(0xFFFDE68A));

    return NaturalHeight(
      onHeight: (height) => widget.channel.send('resize', {'height': height}),
      child: Focus(
        focusNode: _focus,
        autofocus: true,
        onKeyEvent: _onKey,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(10, 8, 10, 12),
          child: TweenAnimationBuilder<double>(
            key: ValueKey(approval.requestId),
            tween: Tween(begin: 0, end: 1),
            duration: const Duration(milliseconds: 150),
            curve: Curves.easeOut,
            builder: (context, value, child) => Semantics(
              container: true,
              label: t('pill.aria.required'),
              child: Opacity(
                opacity: value,
                child: Transform.translate(offset: Offset(0, 4 * (1 - value)), child: child),
              ),
            ),
            child: MouseRegion(
              onEnter: (_) {
                if (_pendingAllow == null) setState(() => _paused = true);
              },
              onExit: (_) => setState(() => _paused = false),
              child: Opacity(
                opacity: _pendingAllow != null ? 0.92 : 1,
                child: Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: const Color(0xF70B1322),
                    border: Border.all(color: border),
                    borderRadius: BorderRadius.circular(16),
                    boxShadow: const [
                      BoxShadow(color: Color(0x80000000), blurRadius: 34, offset: Offset(0, 14)),
                      BoxShadow(color: Color(0x4D000000), blurRadius: 8, offset: Offset(0, 2)),
                    ],
                  ),
                  child: DefaultTextStyle(
                    style: const TextStyle(
                      color: _text,
                      fontFamilyFallback: popupFontFallback,
                    ),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Semantics(
                              label: secondsLeft == 1
                                  ? t('pill.aria.secondsOne')
                                  : t('pill.aria.secondsMany', {'seconds': secondsLeft}),
                              excludeSemantics: true,
                              child: SizedBox(
                                width: 36,
                                height: 36,
                                child: CustomPaint(
                                  painter: _RingPainter(fraction: fraction, color: ringColor),
                                  child: Center(
                                    child: Text(
                                      '$secondsLeft',
                                      style: TextStyle(
                                        fontSize: 12,
                                        fontWeight: FontWeight.w700,
                                        color: valueColor,
                                        fontFeatures: const [FontFeature.tabularFigures()],
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                            const SizedBox(width: 11),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Row(
                                    children: [
                                      Text(
                                        t('pill.kicker').toUpperCase(),
                                        style: TextStyle(
                                          fontSize: 9.5,
                                          fontWeight: FontWeight.w700,
                                          letterSpacing: 0.76,
                                          height: 1.3,
                                          color: _paused ? const Color(0xFFCBD5E1) : _amber,
                                        ),
                                      ),
                                      if (_paused) ...[
                                        const SizedBox(width: 7),
                                        Container(
                                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                                          decoration: BoxDecoration(
                                            color: const Color(0x2494A3B8),
                                            border: Border.all(color: const Color(0x5994A3B8)),
                                            borderRadius: BorderRadius.circular(999),
                                          ),
                                          child: Text(
                                            t('pill.paused').toUpperCase(),
                                            style: const TextStyle(
                                              fontSize: 9.5,
                                              fontWeight: FontWeight.w700,
                                              letterSpacing: 0.38,
                                              color: Color(0xFFCBD5E1),
                                            ),
                                          ),
                                        ),
                                      ],
                                    ],
                                  ),
                                  const SizedBox(height: 2),
                                  Tooltip(
                                    message: approval.action,
                                    child: Text(
                                      approval.action,
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontSize: 13.5,
                                        fontWeight: FontWeight.w600,
                                        height: 1.35,
                                      ),
                                    ),
                                  ),
                                  const SizedBox(height: 2),
                                  Text(
                                    reason,
                                    maxLines: 3,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(fontSize: 11.5, height: 1.42, color: _muted),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 10),
                        Padding(
                          padding: const EdgeInsets.only(left: 47),
                          child: Row(
                            children: [
                              Expanded(
                                child: Opacity(
                                  opacity: 0.85,
                                  child: Text(
                                    approval.always == null
                                        ? t('pill.hint')
                                        : t('pill.alwaysHint', {'what': approval.always!}),
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(fontSize: 10, height: 1.2, color: _muted),
                                  ),
                                ),
                              ),
                              const SizedBox(width: 8),
                              PillButton(
                                label: _pendingAllow == false ? t('pill.denying') : t('pill.deny'),
                                kind: PillButtonKind.deny,
                                onPressed: _pendingAllow == null ? () => _settle(false) : null,
                              ),
                              if (approval.always != null) ...[
                                const SizedBox(width: 8),
                                PillButton(
                                  key: const ValueKey('pill-always'),
                                  label: _pendingAllow == true && _pendingAlways
                                      ? t('pill.allowing')
                                      : t('pill.always'),
                                  kind: PillButtonKind.always,
                                  onPressed: _pendingAllow == null ? () => _settle(true, always: true) : null,
                                ),
                              ],
                              const SizedBox(width: 8),
                              PillButton(
                                label: _pendingAllow == true && !_pendingAlways ? t('pill.allowing') : t('pill.allow'),
                                kind: PillButtonKind.allow,
                                onPressed: _pendingAllow == null ? () => _settle(true) : null,
                              ),
                            ],
                          ),
                        ),
                        if (_error != null) ...[
                          const SizedBox(height: 10),
                          Padding(
                            padding: const EdgeInsets.only(left: 47),
                            child: Text(
                              _error!,
                              style: const TextStyle(fontSize: 11, height: 1.35, color: Color(0xFFFCA5A5)),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}


class _RingPainter extends CustomPainter {
  _RingPainter({required this.fraction, required this.color});

  final double fraction;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    const radius = 15.0;
    canvas.drawCircle(
      center,
      radius,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.5
        ..color = const Color(0x4094A3B8),
    );
    if (fraction > 0) {
      canvas.drawArc(
        Rect.fromCircle(center: center, radius: radius),
        -math.pi / 2,
        2 * math.pi * fraction,
        false,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2.5
          ..strokeCap = StrokeCap.round
          ..color = color,
      );
    }
  }

  @override
  bool shouldRepaint(_RingPainter old) => old.fraction != fraction || old.color != color;
}

enum PillButtonKind { deny, always, allow }

/// Deny / Allow buttons shared by the pill and the Dive Bar review row.
class PillButton extends StatefulWidget {
  const PillButton({super.key, required this.label, required this.kind, this.onPressed});

  final String label;
  final PillButtonKind kind;
  final VoidCallback? onPressed;

  @override
  State<PillButton> createState() => _PillButtonState();
}

class _PillButtonState extends State<PillButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final enabled = widget.onPressed != null;
    final allow = widget.kind == PillButtonKind.allow;
    final always = widget.kind == PillButtonKind.always;
    final decoration = always
        ? BoxDecoration(
            color: _hovered && enabled ? const Color(0x33FBBF24) : const Color(0x1AFBBF24),
            border: Border.all(color: const Color(0x99FBBF24)),
            borderRadius: BorderRadius.circular(9),
          )
        : allow
        ? BoxDecoration(
            gradient: const LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [Color(0xFFFBBF24), Color(0xFFF59E0B)],
            ),
            borderRadius: BorderRadius.circular(9),
          )
        : BoxDecoration(
            color: _hovered && enabled ? const Color(0x2EF87171) : const Color(0x1AF87171),
            border: Border.all(color: const Color(0x66F87171)),
            borderRadius: BorderRadius.circular(9),
          );
    return MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: GestureDetector(
        onTap: widget.onPressed,
        child: Opacity(
          opacity: enabled ? 1 : 0.5,
          child: Container(
            height: 30,
            padding: const EdgeInsets.symmetric(horizontal: 14),
            alignment: Alignment.center,
            decoration: decoration,
            foregroundDecoration: allow && _hovered && enabled
                ? BoxDecoration(
                    color: const Color(0x0FFFFFFF),
                    borderRadius: BorderRadius.circular(9),
                  )
                : null,
            child: Text(
              widget.label,
              style: TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w600,
                color: allow
                    ? const Color(0xFF3B2503)
                    : always
                        ? const Color(0xFFFDE68A)
                        : const Color(0xFFFECACA),
                fontFamilyFallback: popupFontFallback,
              ),
            ),
          ),
        ),
      ),
    );
  }
}
