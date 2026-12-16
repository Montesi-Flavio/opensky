import 'dart:async';
import 'dart:io' show File;
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/gestures.dart' show kPrimaryMouseButton;
import 'package:flutter/rendering.dart' show RenderRepaintBoundary;
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../shell/native_shell.dart' show ScreenRect;
import '../shell/popup_channel.dart';
import '../shell/protocol.dart';
import 'pill_app.dart' show PillButton, PillButtonKind;
import 'popup_common.dart';

// Port of desktop/src/renderer/BarApp.tsx and bar.css.

const _surface = Color(0xF50B1322);
const _border = Color(0xFF223352);
const _text = Color(0xFFE8EEF8);
const _muted = Color(0xFF8EA2C0);
const _accent = Color(0xFF5EEAD4);
const _blue = Color(0xFF7DD3FC);
const _amber = Color(0xFFFBBF24);
const _red = Color(0xFFF87171);
const _green = Color(0xFF34D399);

String formatBarDuration(int? ms) {
  if (ms == null || ms < 0) return '';
  if (ms < 60000) return '${(ms / 1000).toStringAsFixed(1)}s';
  final totalSeconds = ms ~/ 1000;
  return '${totalSeconds ~/ 60}:${(totalSeconds % 60).toString().padLeft(2, '0')}';
}

String formatElapsed(int ms) {
  final totalSeconds = math.max(0, ms ~/ 1000);
  return '${totalSeconds ~/ 60}:${(totalSeconds % 60).toString().padLeft(2, '0')}';
}

String sidecarLabel(String? message) {
  final normalized = (message ?? '').toLowerCase();
  if (normalized.contains('restarting')) return 'Restarting runtime…';
  if (normalized.contains('starting')) return 'Starting runtime…';
  return 'Runtime offline · ${(message ?? '').isEmpty ? 'sidecar unavailable' : message}';
}

class BarApp extends StatefulWidget {
  const BarApp({super.key, required this.channel});

  final PopupChannel channel;

  @override
  State<BarApp> createState() => BarAppState();
}

@visibleForTesting
class BarAppState extends State<BarApp> {
  BarState? _state;
  final _input = TextEditingController();
  final _inputFocus = FocusNode();
  bool _submitting = false;
  bool _confirmingApproval = false;
  String? _localError;
  bool _micHeld = false;
  bool _focusInputOnIdle = false;
  bool _clickThrough = false;
  Timer? _ticker;
  final _stageKey = GlobalKey();
  final _detailsKey = GlobalKey();
  final _stopKey = GlobalKey();
  final _captureKey = GlobalKey();
  StreamSubscription<Map<String, dynamic>>? _subscription;

  BarState? get state => _state;

  BarPhase get phase {
    final state = _state;
    if (state == null || !state.sidecarAlive) return BarPhase.offline;
    return state.phase;
  }

  @override
  void initState() {
    super.initState();
    _input.addListener(() => setState(() {}));
    _subscription = widget.channel.messages.listen(_onMessage);
    widget.channel.send('ready');
  }

  @override
  void dispose() {
    _ticker?.cancel();
    unawaited(_subscription?.cancel());
    _input.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  void _onMessage(Map<String, dynamic> message) {
    switch (message['type']) {
      case 'state':
        final raw = message['state'];
        if (raw is Map) _applyState(BarState.fromJson(raw.cast<String, dynamic>()));
      case 'focusInput':
        _focusInput();
      case 'transcript':
        _handleTranscript(message['text'] as String? ?? '');
      case 'error':
        setState(() => _localError = message['message'] as String?);
      case 'capture':
        unawaited(_capture(message['path'] as String? ?? ''));
    }
  }

  /// Saves a PNG of the bar for the smoke test (Electron: capturePage).
  Future<void> _capture(String path) async {
    try {
      if (path.isEmpty) throw ArgumentError('path is required');
      final boundary = _captureKey.currentContext?.findRenderObject();
      if (boundary is! RenderRepaintBoundary) throw StateError('Dive Bar UI did not render');
      final image = await boundary.toImage(pixelRatio: View.of(context).devicePixelRatio);
      final data = await image.toByteData(format: ui.ImageByteFormat.png);
      image.dispose();
      if (data == null || data.lengthInBytes == 0) throw StateError('Dive Bar screenshot was empty');
      final file = File(path);
      await file.parent.create(recursive: true);
      await file.writeAsBytes(data.buffer.asUint8List(), flush: true);
      widget.channel.send('captured', {'ok': true, 'bytes': data.lengthInBytes});
    } on Object catch (err) {
      widget.channel.send('captured', {'ok': false, 'error': err is StateError ? err.message : '$err'});
    }
  }

  void _applyState(BarState next) {
    final previous = _state;
    final approvalChanged = previous?.approval?.requestId != next.approval?.requestId;
    setState(() {
      _state = next;
      if (approvalChanged) {
        _confirmingApproval = false;
        if (next.approval != null) _localError = null;
      }
      if (next.voiceState == 'listening') _localError = null;
      if (!next.sidecarAlive) _focusInputOnIdle = false;
    });
    final phase = this.phase;
    if (phase == BarPhase.idle && _focusInputOnIdle) {
      _focusInputOnIdle = false;
      _focusInput();
    }
    final ticking = phase == BarPhase.working || phase == BarPhase.reviewing;
    if (ticking && _ticker == null) {
      _ticker = Timer.periodic(const Duration(milliseconds: 500), (_) => setState(() {}));
    } else if (!ticking) {
      _ticker?.cancel();
      _ticker = null;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) => _syncClickThrough());
  }

  /// While working, only the Details and Stop controls take clicks; the rest
  /// of the bar lets them through to the app underneath.
  void _syncClickThrough() {
    if (!mounted) return;
    final working = phase == BarPhase.working;
    if (!working) {
      if (_clickThrough) {
        _clickThrough = false;
        widget.channel.send('setClickThrough', {'enabled': false});
      }
      return;
    }
    final regions = <Map<String, Object>>[];
    for (final key in [_detailsKey, _stopKey]) {
      final box = key.currentContext?.findRenderObject() as RenderBox?;
      if (box == null || !box.hasSize) continue;
      final origin = box.localToGlobal(Offset.zero);
      regions.add(ScreenRect(origin.dx, origin.dy, box.size.width, box.size.height).toMap());
    }
    _clickThrough = true;
    widget.channel.send('setClickThrough', {'enabled': true, 'regions': regions});
  }

  void _focusInput() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _inputFocus.requestFocus();
      _input.selection = TextSelection(baseOffset: 0, extentOffset: _input.text.length);
    });
  }

  Future<bool> _submitTask(String raw) async {
    final text = raw.trim();
    if (text.isEmpty) return false;
    final state = _state;
    if (state == null || !state.sidecarAlive) {
      setState(() => _localError = 'Runtime is offline');
      return false;
    }
    if (phase == BarPhase.working || phase == BarPhase.reviewing) {
      setState(() => _localError = 'A task is already running');
      return false;
    }
    if (_submitting) return false;
    setState(() {
      _submitting = true;
      _localError = null;
    });
    try {
      await widget.channel.request('submit', {'text': text});
      _input.clear();
      return true;
    } on Object catch (err) {
      if (mounted) setState(() => _localError = '$err');
      return false;
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  void _startVoice() {
    if (_submitting) return;
    final state = _state;
    if (state == null || !state.sidecarAlive) {
      setState(() => _localError = 'Runtime is offline');
      return;
    }
    if (phase == BarPhase.working || phase == BarPhase.reviewing) {
      setState(() => _localError = 'A task is already running');
      return;
    }
    if (state.voiceState != 'idle') return;
    setState(() => _localError = null);
    widget.channel.send('voiceStart');
  }

  void _stopVoice() => widget.channel.send('voiceStop');

  void _cancelVoice() => widget.channel.send('voiceCancel');

  void _handleTranscript(String raw) {
    final text = raw.trim();
    if (text.isEmpty) return;
    setState(() {
      _localError = null;
      _input.text = text;
    });
    final autoSubmit = _state?.autoSubmitVoice ?? true;
    if (!autoSubmit) {
      _focusInputOnIdle = true;
      widget.channel.send('focus');
      if (phase == BarPhase.idle) {
        _focusInputOnIdle = false;
        _focusInput();
      }
      return;
    }
    if (phase == BarPhase.working || phase == BarPhase.reviewing) {
      setState(() => _localError = 'A task is already running; the transcript is in the command bar.');
      _focusInputOnIdle = true;
      return;
    }
    unawaited(_submitTask(text));
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent || event.logicalKey != LogicalKeyboardKey.escape) {
      return KeyEventResult.ignored;
    }
    final phase = this.phase;
    if (phase == BarPhase.listening || phase == BarPhase.transcribing) {
      _cancelVoice();
      return KeyEventResult.handled;
    }
    if (phase == BarPhase.working || phase == BarPhase.reviewing) {
      return KeyEventResult.ignored;
    }
    if (_input.text.isNotEmpty) {
      _input.clear();
      setState(() => _localError = null);
      return KeyEventResult.handled;
    }
    widget.channel.send('hide');
    return KeyEventResult.handled;
  }

  Future<void> _stopTask() async {
    setState(() => _localError = null);
    try {
      await widget.channel.request('stop');
    } on Object catch (err) {
      if (mounted) setState(() => _localError = '$err');
    }
  }

  Future<void> _approve(bool allow) async {
    final approval = _state?.approval;
    if (approval == null || _confirmingApproval) return;
    setState(() {
      _confirmingApproval = true;
      _localError = null;
    });
    try {
      await widget.channel.request('confirm', {'requestId': approval.requestId, 'allow': allow});
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _confirmingApproval = false;
          _localError = '$err';
        });
      }
    }
  }

  void _openConsole(ConsoleSection section) =>
      widget.channel.send('openConsole', {'section': section.name});

  @override
  Widget build(BuildContext context) {
    final phase = this.phase;
    final borderColor = switch (phase) {
      BarPhase.listening => const Color(0x995EEAD4),
      BarPhase.transcribing || BarPhase.working => const Color(0x8C7DD3FC),
      BarPhase.reviewing => const Color(0xB3FBBF24),
      BarPhase.error => const Color(0xA6F87171),
      BarPhase.done => const Color(0x8C34D399),
      _ => _border,
    };
    final composerVisible =
        phase == BarPhase.idle || phase == BarPhase.listening || phase == BarPhase.transcribing;
    final resultVisible =
        phase == BarPhase.done || phase == BarPhase.stopped || phase == BarPhase.error;

    return NaturalHeight(
      boundaryKey: _captureKey,
      onHeight: (height) => widget.channel.send('resize', {'height': height}),
      child: Focus(
        onKeyEvent: _onKey,
        child: DefaultTextStyle(
          style: const TextStyle(color: _text, fontFamilyFallback: popupFontFallback),
          child: Padding(
            key: _stageKey,
            padding: const EdgeInsets.fromLTRB(10, 6, 10, 16),
            child: GestureDetector(
              behavior: HitTestBehavior.translucent,
              onPanStart: (_) => widget.channel.startDrag(),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                decoration: BoxDecoration(
                  color: _surface,
                  border: Border.all(color: borderColor),
                  borderRadius: BorderRadius.circular(18),
                  boxShadow: const [
                    BoxShadow(color: Color(0x73000000), blurRadius: 36, offset: Offset(0, 14)),
                    BoxShadow(color: Color(0x40000000), blurRadius: 8, offset: Offset(0, 2)),
                  ],
                ),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: _gap([
                    if (composerVisible) _composer(phase),
                    if (composerVisible) _identity(phase),
                    if (phase == BarPhase.working) _working(),
                    if (phase == BarPhase.reviewing) _reviewing(),
                    if (phase == BarPhase.offline) _offline(),
                    if (resultVisible) _result(phase),
                    if (_localError != null) _error(_localError!),
                  ]),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  static List<Widget> _gap(List<Widget> children) => [
        for (var i = 0; i < children.length; i++) ...[
          if (i > 0) const SizedBox(height: 8),
          children[i],
        ],
      ];

  Widget _composer(BarPhase phase) {
    final state = _state;
    final hasText = _input.text.trim().isNotEmpty;
    final placeholder = switch (phase) {
      BarPhase.listening => 'Listening… release to finish',
      BarPhase.transcribing => 'Transcribing…',
      _ => 'Ask iCode Dive to do something…',
    };
    final shortcut = state?.shortcut;
    final goTooltip = switch (phase) {
      BarPhase.listening => 'Listening',
      BarPhase.transcribing => 'Transcribing',
      _ => hasText ? 'Run command' : (shortcut != null ? 'Hold to talk ($shortcut)' : 'Hold to talk'),
    };
    final goEnabled =
        phase != BarPhase.transcribing && (state?.sidecarAlive ?? false) && !_submitting;
    return ConstrainedBox(
      constraints: const BoxConstraints(minHeight: 40),
      child: Row(
        children: [
          Container(
            width: 30,
            height: 30,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              gradient: const LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [Color(0xFF3B82F6), Color(0xFF22D3EE)],
              ),
              borderRadius: BorderRadius.circular(9),
            ),
            child: const Text(
              '↗',
              style: TextStyle(color: Colors.white, fontSize: 16, fontWeight: FontWeight.w700),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: TextField(
              controller: _input,
              focusNode: _inputFocus,
              autofocus: true,
              enabled: phase == BarPhase.idle && (state?.sidecarAlive ?? false),
              onChanged: (_) => setState(() => _localError = null),
              onSubmitted: (value) {
                if (value.trim().isNotEmpty && !_submitting) unawaited(_submitTask(value));
              },
              cursorColor: _accent,
              style: const TextStyle(color: _text, fontSize: 14, height: 1.4),
              decoration: InputDecoration(
                isDense: true,
                border: InputBorder.none,
                hintText: placeholder,
                hintStyle: const TextStyle(color: _muted, fontSize: 14, height: 1.4),
                contentPadding: const EdgeInsets.symmetric(vertical: 8),
              ),
            ),
          ),
          const SizedBox(width: 8),
          BarIconButton(
            tooltip: 'History',
            icon: Icons.history_rounded,
            onPressed: phase == BarPhase.idle ? () => _openConsole(ConsoleSection.history) : null,
          ),
          const SizedBox(width: 8),
          BarIconButton(
            tooltip: 'Settings',
            icon: Icons.tune_rounded,
            onPressed: phase == BarPhase.idle ? () => _openConsole(ConsoleSection.settings) : null,
          ),
          const SizedBox(width: 8),
          Tooltip(
            message: goTooltip,
            child: Listener(
              onPointerDown: (event) {
                if (event.buttons != kPrimaryMouseButton ||
                    phase != BarPhase.idle ||
                    hasText ||
                    _submitting ||
                    !goEnabled) {
                  return;
                }
                _micHeld = true;
                _startVoice();
              },
              onPointerUp: (_) {
                if (!_micHeld) return;
                _micHeld = false;
                _stopVoice();
              },
              onPointerCancel: (_) {
                if (!_micHeld) return;
                _micHeld = false;
                _cancelVoice();
              },
              child: GestureDetector(
                onTap: goEnabled && phase == BarPhase.idle && hasText
                    ? () => unawaited(_submitTask(_input.text))
                    : null,
                child: _GoButton(phase: phase, hasText: hasText, enabled: goEnabled),
              ),
            ),
          ),
          if (phase == BarPhase.listening || phase == BarPhase.transcribing) ...[
            const SizedBox(width: 8),
            BarStopButton(tooltip: 'Cancel voice', onPressed: _cancelVoice),
          ],
        ],
      ),
    );
  }

  Widget _identity(BarPhase phase) {
    final state = _state;
    final bits = [state?.model, state?.policy].whereType<String>().where((v) => v.isNotEmpty);
    final identity = bits.isEmpty ? 'Runtime' : bits.join(' · ');
    final right = switch (phase) {
      BarPhase.listening => 'Listening…',
      BarPhase.transcribing => 'Transcribing…',
      _ => state?.shortcut != null ? 'Hold ${state!.shortcut}' : 'Push to talk',
    };
    return Padding(
      padding: const EdgeInsets.fromLTRB(38, 0, 2, 0),
      child: DefaultTextStyle.merge(
        style: const TextStyle(fontSize: 11, height: 1.2, color: _muted),
        child: Row(
          children: [
            BarDot(phase: phase),
            const SizedBox(width: 6),
            Expanded(child: Text(identity, maxLines: 1, overflow: TextOverflow.ellipsis)),
            const SizedBox(width: 12),
            Text(right),
          ],
        ),
      ),
    );
  }

  Widget _working() {
    final state = _state;
    final step = state?.currentStep;
    final startedAt = state?.startedAt;
    final elapsed =
        startedAt == null ? 0 : math.max(0, DateTime.now().millisecondsSinceEpoch - startedAt);
    return _statusRow([
      const BarDot(phase: BarPhase.working),
      const SizedBox(width: 9),
      Expanded(
        child: Text(
          step != null && step.isNotEmpty ? 'Working · $step' : 'Working…',
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontSize: 13),
        ),
      ),
      const SizedBox(width: 9),
      Text(formatElapsed(elapsed), style: _monoMuted),
      const SizedBox(width: 9),
      BarLink(key: _detailsKey, label: 'Details', onPressed: () => _openConsole(ConsoleSection.task)),
      const SizedBox(width: 9),
      BarStopButton(key: _stopKey, tooltip: 'Stop task', label: 'Stop', onPressed: _stopTask),
    ]);
  }

  Widget _reviewing() {
    final state = _state;
    final approval = state?.approval;
    final action = (approval?.action ?? '').isNotEmpty
        ? approval!.action
        : ((state?.approvalName ?? '').isNotEmpty ? state!.approvalName! : 'this action');
    final reason = (approval?.reason ?? '').isNotEmpty
        ? approval!.reason!
        : 'Confirm this side-effect action before it runs.';
    return ConstrainedBox(
      constraints: const BoxConstraints(minHeight: 40),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              const BarDot(phase: BarPhase.reviewing),
              const SizedBox(width: 9),
              Expanded(
                child: Text(
                  'Review required · $action',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 9),
              BarLink(label: 'Details', onPressed: () => _openConsole(ConsoleSection.task)),
            ],
          ),
          const SizedBox(height: 8),
          Padding(
            padding: const EdgeInsets.only(left: 16),
            child: Text(reason, style: const TextStyle(fontSize: 11.5, height: 1.4, color: _muted)),
          ),
          const SizedBox(height: 8),
          Padding(
            padding: const EdgeInsets.only(left: 16),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                PillButton(
                  label: 'Deny',
                  kind: PillButtonKind.deny,
                  onPressed: _confirmingApproval ? null : () => _approve(false),
                ),
                const SizedBox(width: 8),
                PillButton(
                  label: _confirmingApproval ? 'Confirming…' : 'Allow',
                  kind: PillButtonKind.allow,
                  onPressed: _confirmingApproval ? null : () => _approve(true),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _offline() => _statusRow([
        const BarDot(phase: BarPhase.offline),
        const SizedBox(width: 9),
        Expanded(
          child: Text(
            sidecarLabel(_state?.sidecarMessage),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13),
          ),
        ),
        const SizedBox(width: 9),
        BarIconButton(
          tooltip: 'Settings',
          icon: Icons.tune_rounded,
          onPressed: () => _openConsole(ConsoleSection.settings),
        ),
      ]);

  Widget _result(BarPhase phase) {
    final state = _state;
    final label = switch (phase) {
      BarPhase.done => 'Done',
      BarPhase.stopped => 'Stopped',
      _ => 'Error',
    };
    final duration = formatBarDuration(state?.result?.durationMs);
    final message = state?.result?.message;
    return _statusRow([
      BarDot(phase: phase),
      const SizedBox(width: 9),
      Text(label, style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
      if (duration.isNotEmpty) ...[const SizedBox(width: 9), Text(duration, style: _monoMuted)],
      if (phase == BarPhase.error && (message ?? '').isNotEmpty) ...[
        const SizedBox(width: 9),
        Expanded(
          child: Tooltip(
            message: message,
            child: Text(
              message!,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 12, color: Color(0xFFFECACA)),
            ),
          ),
        ),
      ] else
        const Spacer(),
      const SizedBox(width: 9),
      BarLink(label: 'View details', onPressed: () => _openConsole(ConsoleSection.task)),
      const SizedBox(width: 9),
      BarIconButton(
        tooltip: 'Dismiss',
        text: '×',
        onPressed: () => widget.channel.send('dismissResult'),
      ),
    ]);
  }

  Widget _error(String message) => Container(
        margin: const EdgeInsets.fromLTRB(2, 0, 2, 1),
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
        decoration: BoxDecoration(
          color: const Color(0x1FF87171),
          border: Border.all(color: const Color(0x40F87171)),
          borderRadius: BorderRadius.circular(8),
        ),
        child: Text(
          message,
          style: const TextStyle(fontSize: 11.5, height: 1.4, color: Color(0xFFFECACA)),
        ),
      );

  static Widget _statusRow(List<Widget> children) => ConstrainedBox(
        constraints: const BoxConstraints(minHeight: 40),
        child: Row(children: children),
      );

  static const _monoMuted = TextStyle(
    fontFamily: 'Consolas',
    fontSize: 11,
    height: 1,
    color: _muted,
    fontFeatures: [FontFeature.tabularFigures()],
  );
}

class BarDot extends StatelessWidget {
  const BarDot({super.key, required this.phase});

  final BarPhase phase;

  @override
  Widget build(BuildContext context) {
    final color = switch (phase) {
      BarPhase.listening => _accent,
      BarPhase.transcribing || BarPhase.working => _blue,
      BarPhase.reviewing || BarPhase.stopped => _amber,
      BarPhase.done => _green,
      BarPhase.error || BarPhase.offline => _red,
      BarPhase.idle => _muted,
    };
    return PulsingDot(
      color: color,
      pulse: phase == BarPhase.listening || phase == BarPhase.transcribing,
      period: Duration(milliseconds: phase == BarPhase.transcribing ? 1100 : 1000),
      glow: phase == BarPhase.listening ? const Color(0xD95EEAD4) : null,
    );
  }
}

class _Hoverable extends StatefulWidget {
  const _Hoverable({required this.builder, this.onPressed, this.tooltip});

  final Widget Function(bool hovered, bool enabled) builder;
  final VoidCallback? onPressed;
  final String? tooltip;

  @override
  State<_Hoverable> createState() => _HoverableState();
}

class _HoverableState extends State<_Hoverable> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final enabled = widget.onPressed != null;
    Widget child = MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: GestureDetector(onTap: widget.onPressed, child: widget.builder(_hovered, enabled)),
    );
    final tooltip = widget.tooltip;
    if (tooltip != null) child = Tooltip(message: tooltip, child: child);
    return child;
  }
}

class BarIconButton extends StatelessWidget {
  const BarIconButton({super.key, required this.tooltip, this.icon, this.text, this.onPressed});

  final String tooltip;
  final IconData? icon;
  final String? text;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    return _Hoverable(
      tooltip: tooltip,
      onPressed: onPressed,
      builder: (hovered, enabled) {
        final color = hovered && enabled ? _text : _muted;
        return Opacity(
          opacity: enabled ? 1 : 0.4,
          child: Container(
            width: 30,
            height: 30,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: hovered && enabled ? const Color(0x14FFFFFF) : Colors.transparent,
              borderRadius: BorderRadius.circular(9),
            ),
            child: icon != null
                ? Icon(icon, size: 18, color: color)
                : Text(text ?? '', style: TextStyle(fontSize: 18, height: 1, color: color)),
          ),
        );
      },
    );
  }
}

class BarLink extends StatelessWidget {
  const BarLink({super.key, required this.label, required this.onPressed});

  final String label;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return _Hoverable(
      onPressed: onPressed,
      builder: (hovered, _) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 7),
        decoration: BoxDecoration(
          color: hovered ? const Color(0x1A7DD3FC) : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
        ),
        child: Text(
          label,
          style: const TextStyle(color: _blue, fontSize: 11, fontWeight: FontWeight.w600, height: 1),
        ),
      ),
    );
  }
}

class BarStopButton extends StatelessWidget {
  const BarStopButton({super.key, required this.tooltip, this.label, required this.onPressed});

  final String tooltip;
  final String? label;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final pill = label != null;
    return _Hoverable(
      tooltip: tooltip,
      onPressed: onPressed,
      builder: (hovered, _) => Container(
        height: pill ? 28 : 30,
        width: pill ? null : 30,
        padding: pill ? const EdgeInsets.symmetric(horizontal: 10) : null,
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: hovered ? const Color(0x1AFFFFFF) : const Color(0x0DFFFFFF),
          border: Border.all(color: _border),
          borderRadius: BorderRadius.circular(pill ? 999 : 9),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: pill ? 8 : 10,
              height: pill ? 8 : 10,
              decoration: BoxDecoration(color: _text, borderRadius: BorderRadius.circular(2)),
            ),
            if (pill) ...[
              const SizedBox(width: 6),
              Text(label!, style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, height: 1)),
            ],
          ],
        ),
      ),
    );
  }
}

class _GoButton extends StatefulWidget {
  const _GoButton({required this.phase, required this.hasText, required this.enabled});

  final BarPhase phase;
  final bool hasText;
  final bool enabled;

  @override
  State<_GoButton> createState() => _GoButtonState();
}

class _GoButtonState extends State<_GoButton> with SingleTickerProviderStateMixin {
  late final AnimationController _anim =
      AnimationController(vsync: this, duration: const Duration(milliseconds: 800))..repeat();
  bool _hovered = false;

  @override
  void dispose() {
    _anim.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final listening = widget.phase == BarPhase.listening;
    final Widget content;
    if (listening) {
      content = AnimatedBuilder(animation: _anim, builder: (context, _) => _wave(_anim.value));
    } else if (widget.phase == BarPhase.transcribing) {
      content = RotationTransition(
        turns: _anim,
        child: const SizedBox(
          width: 16,
          height: 16,
          child: CircularProgressIndicator(
            value: 0.25,
            strokeWidth: 2,
            color: Colors.white,
            backgroundColor: Color(0x59FFFFFF),
          ),
        ),
      );
    } else {
      content = Icon(
        widget.hasText ? Icons.arrow_upward_rounded : Icons.mic_none_rounded,
        size: 18,
        color: Colors.white,
      );
    }
    return MouseRegion(
      cursor: widget.enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: Opacity(
        opacity: widget.enabled ? 1 : 0.5,
        child: Container(
          width: 36,
          height: 36,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: listening
                  ? const [Color(0xFF2DD4BF), Color(0xFF0D9488)]
                  : const [Color(0xFF38BDF8), Color(0xFF2563EB)],
            ),
            boxShadow: [
              BoxShadow(
                color: listening ? const Color(0x4D0D9488) : const Color(0x4D2563EB),
                blurRadius: 10,
                offset: const Offset(0, 3),
              ),
            ],
          ),
          foregroundDecoration: _hovered && widget.enabled
              ? const BoxDecoration(shape: BoxShape.circle, color: Color(0x14FFFFFF))
              : null,
          child: content,
        ),
      ),
    );
  }

  /// Five bars that scale up and down (the `bar-wave` keyframes).
  Widget _wave(double t) {
    const heights = [12.0, 16.0, 9.0, 16.0, 12.0];
    const delays = [0.0, -0.3, -0.5, -0.3, 0.0];
    return SizedBox(
      height: 18,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (var i = 0; i < 5; i++) ...[
            if (i > 0) const SizedBox(width: 2),
            Builder(builder: (context) {
              // 0.65 s alternate: 0.45 → 1 → 0.45.
              final phase = ((t * 0.8 / 0.65) - delays[i] / 0.65) % 2.0;
              final x = phase < 1 ? phase : 2 - phase;
              final scale = 0.45 + 0.55 * Curves.easeInOut.transform(x);
              return Container(
                width: 2,
                height: heights[i] * scale,
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(2),
                ),
              );
            }),
          ],
        ],
      ),
    );
  }
}
