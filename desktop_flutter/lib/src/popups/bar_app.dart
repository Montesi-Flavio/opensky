import 'dart:async';
import 'dart:io' show File;
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart' show RenderRepaintBoundary;
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../shell/popup_channel.dart';
import '../shell/protocol.dart';
import 'pill_app.dart' show PillButton, PillButtonKind;
import 'popup_common.dart';

// Port of desktop/src/renderer/BarApp.tsx and bar.css. Electron's Bar owns the
// realtime LiveController; here the main engine does (it owns the sidecar and
// the microphone), so the Bar sends `liveMic`/`liveText`/`liveStop`/
// `liveInterrupt` requests and renders the `live` events it is sent.

const _surface = Color(0xF50B1322);
const _border = Color(0xFF223352);
const _text = Color(0xFFE8EEF8);
const _muted = Color(0xFF8EA2C0);
const _accent = Color(0xFF5EEAD4);
const _blue = Color(0xFF7DD3FC);
const _amber = Color(0xFFFBBF24);
const _red = Color(0xFFF87171);

/// The card's look (the `phase-*` classes in bar.css).
enum BarPhase { offline, idle, listening, working, reviewing }

const _activeLiveStates = {'connecting', 'ready', 'listening', 'speaking', 'thinking', 'acting', 'closing'};

String liveStateLabel(String state, Translator t) => switch (state) {
      'connecting' => t('live.state.connecting'),
      'ready' => t('live.state.ready'),
      'thinking' => t('live.state.thinking'),
      'acting' => t('live.state.acting'),
      'speaking' => t('live.state.speaking'),
      'closing' => t('live.state.closing'),
      _ => t('live.state.listening'),
    };

/// An approval the realtime model is waiting for.
class BarLiveApproval {
  const BarLiveApproval({required this.requestId, required this.name, this.callId, this.reason});

  final String requestId;
  final String? callId;
  final String name;
  final String? reason;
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
  String _liveTranscript = '';
  String _liveReply = '';
  String? _liveToolStatus;
  BarLiveApproval? _liveApproval;
  String _liveInput = '';
  final _captureKey = GlobalKey();
  StreamSubscription<Map<String, dynamic>>? _subscription;

  BarState? get state => _state;
  String get liveState => _state?.liveState ?? 'idle';
  bool get liveActive => _activeLiveStates.contains(liveState);
  String get liveTranscript => _liveTranscript;
  String get liveReply => _liveReply;
  String? get liveToolStatus => _liveToolStatus;
  BarLiveApproval? get liveApproval => _liveApproval;
  String? get localError => _localError;

  /// The popup's current translator (English without a DiveI18n ancestor).
  Translator get _t => context.t;

  BarPhase get phase {
    final state = _state;
    if (state == null || !state.sidecarAlive) return BarPhase.offline;
    if (_liveApproval != null) return BarPhase.reviewing;
    if (liveActive) {
      return liveState == 'listening' || liveState == 'ready' ? BarPhase.listening : BarPhase.working;
    }
    return BarPhase.idle;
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
      case 'live':
        final raw = message['event'];
        if (raw is Map) handleLiveEvent(raw.cast<String, dynamic>());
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

  /// The LiveController's onState callback in BarApp.tsx.
  void _applyState(BarState next) {
    final previous = _state?.liveState;
    setState(() {
      _state = next;
      if (next.liveState != previous) {
        if (next.liveState == 'listening') _localError = null;
        if (!_activeLiveStates.contains(next.liveState)) {
          _liveInput = '';
          _liveApproval = null;
        }
      }
    });
  }

  /// handleLiveEvent in BarApp.tsx.
  @visibleForTesting
  void handleLiveEvent(Map<String, dynamic> event) {
    String? str(String key) => event[key] is String ? event[key] as String : null;
    final type = str('type');
    final t = _t;
    setState(() {
      switch (type) {
        case 'input_transcript':
          final text = str('text');
          final delta = str('delta');
          final chunk = text ?? delta ?? '';
          if (event['final'] == true) {
            _liveTranscript = chunk.isNotEmpty ? chunk : _liveInput;
            _liveInput = '';
          } else if (chunk.isNotEmpty) {
            _liveInput = delta != null && text == null ? _liveInput + chunk : chunk;
            _liveTranscript = _liveInput;
          }
        case 'output_text':
          final delta = str('delta');
          final text = str('text');
          if (delta != null && delta.isNotEmpty) _liveReply += delta;
          if (event['final'] == true && text != null && text.isNotEmpty) _liveReply = text;
        case 'approval_request':
          final requestId = str('requestId');
          if (requestId == null || requestId.isEmpty) return;
          final name = (str('name') ?? '').isNotEmpty ? str('name')! : t('bar.approval.actionFallback');
          final reason = str('reason');
          _liveApproval = BarLiveApproval(
            requestId: requestId,
            callId: str('callId'),
            name: name,
            reason: reason == null || reason.isEmpty ? null : localizeSidecarMessage(reason, t.locale),
          );
          _confirmingApproval = false;
          _liveToolStatus = t('bar.tool.approvalNeeded', {'name': name});
        case 'tool_call':
          final name = (str('name') ?? '').isNotEmpty ? str('name')! : t('bar.tool.fallback');
          _liveToolStatus = t('bar.tool.running', {'name': name});
        case 'tool_result':
          final callId = str('callId');
          final current = _liveApproval;
          if (current == null || callId == null || current.callId == callId) _liveApproval = null;
          final name = (str('name') ?? '').isNotEmpty ? str('name')! : t('bar.tool.fallbackTitle');
          _liveToolStatus = t(event['ok'] == true ? 'bar.tool.done' : 'bar.tool.failed', {'name': name});
        case 'turn_end':
          _liveToolStatus = null;
        case 'closed':
          _liveApproval = null;
          _liveToolStatus = null;
        case 'error':
          final message = (str('message') ?? '').isNotEmpty ? str('message') : str('error');
          _localError = localizeLiveEventError(str('code'), message, t.locale);
      }
    });
  }

  void _focusInput() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _inputFocus.requestFocus();
      _input.selection = TextSelection(baseOffset: 0, extentOffset: _input.text.length);
    });
  }

  /// The local part of ensureSession: a new session starts with a clean panel.
  bool _prepareSession() {
    final state = _state;
    if (state == null || !state.sidecarAlive) {
      setState(() => _localError = _t('bar.error.runtimeOffline'));
      return false;
    }
    if (!liveActive) {
      setState(() {
        _localError = null;
        _liveTranscript = '';
        _liveReply = '';
        _liveToolStatus = null;
        _liveApproval = null;
        _liveInput = '';
      });
    }
    return true;
  }

  Future<void> _request(String type, [Map<String, Object?> fields = const {}]) async {
    try {
      await widget.channel.request(type, fields);
    } on Object catch (err) {
      if (mounted) setState(() => _localError = localizeErrorMessage(err, _t.locale));
    }
  }

  /// The mic: interrupts a running session, otherwise starts one.
  Future<void> _startVoice() async {
    if (!liveActive && !_prepareSession()) return;
    await _request('liveMic');
  }

  Future<void> _stopLive() async {
    setState(() {
      _localError = null;
      _liveToolStatus = null;
      _liveApproval = null;
    });
    await _request('liveStop');
  }

  Future<void> _interruptLive() => _request('liveInterrupt');

  Future<void> _submit() async {
    final text = _input.text.trim();
    if (text.isEmpty || _submitting) return;
    setState(() {
      _submitting = true;
      _localError = null;
    });
    try {
      if (!_prepareSession()) return;
      await widget.channel.request('liveText', {'text': text});
      _input.clear();
    } on Object catch (err) {
      if (mounted) setState(() => _localError = localizeErrorMessage(err, _t.locale));
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  Future<void> _approve(bool allow) async {
    final approval = _liveApproval;
    if (approval == null || _confirmingApproval) return;
    setState(() {
      _confirmingApproval = true;
      _localError = null;
    });
    try {
      await widget.channel.request('confirm', {'requestId': approval.requestId, 'allow': allow});
      if (mounted) {
        setState(() {
          _liveApproval = null;
          _liveToolStatus = _t(allow ? 'bar.tool.approved' : 'bar.tool.denied', {'name': approval.name});
        });
      }
    } on Object catch (err) {
      if (mounted) setState(() => _localError = localizeErrorMessage(err, _t.locale));
    } finally {
      if (mounted) setState(() => _confirmingApproval = false);
    }
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent || event.logicalKey != LogicalKeyboardKey.escape) {
      return KeyEventResult.ignored;
    }
    if (liveActive) {
      unawaited(_stopLive());
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _openConsole(ConsoleSection section) =>
      widget.channel.send('openConsole', {'section': section.name});

  @override
  Widget build(BuildContext context) {
    final phase = this.phase;
    final borderColor = switch (phase) {
      BarPhase.listening => const Color(0x995EEAD4),
      BarPhase.working => const Color(0x8C7DD3FC),
      BarPhase.reviewing => const Color(0xB3FBBF24),
      _ => _border,
    };

    return NaturalHeight(
      boundaryKey: _captureKey,
      onHeight: (height) => widget.channel.send('resize', {'height': height}),
      child: Focus(
        onKeyEvent: _onKey,
        child: DefaultTextStyle(
          style: const TextStyle(color: _text, fontFamilyFallback: popupFontFallback),
          child: Padding(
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
                    _composer(),
                    _identity(phase),
                    if (liveActive) _livePanel(),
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

  Widget _composer() {
    final state = _state;
    final alive = state?.sidecarAlive ?? false;
    final t = _t;
    final hasText = _input.text.trim().isNotEmpty;
    final placeholder = !alive
        ? ((state?.sidecarMessage ?? '').isNotEmpty
            ? localizeStatusMessage(state!.sidecarMessage, t.locale)
            : t('bar.placeholder.starting'))
        : liveActive
            ? t('bar.placeholder.live')
            : t('bar.placeholder.idle');
    final goTooltip = hasText
        ? t('bar.button.send')
        : liveActive
            ? t('bar.button.interrupt')
            : t('bar.button.startSession');
    final controlsEnabled = alive && !_submitting;
    final goEnabled = controlsEnabled && !(liveState == 'connecting' && !hasText);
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
            child: Semantics(
              label: t('bar.aria.ask'),
              child: TextField(
                key: const ValueKey('bar-input'),
                controller: _input,
                focusNode: _inputFocus,
                autofocus: true,
                enabled: controlsEnabled,
                onChanged: (_) => setState(() => _localError = null),
                onSubmitted: (_) => unawaited(_submit()),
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
          ),
          const SizedBox(width: 8),
          BarIconButton(
            tooltip: t('bar.button.history'),
            icon: Icons.history_rounded,
            onPressed: controlsEnabled ? () => _openConsole(ConsoleSection.history) : null,
          ),
          const SizedBox(width: 8),
          BarIconButton(
            tooltip: t('bar.button.settings'),
            icon: Icons.tune_rounded,
            onPressed: controlsEnabled ? () => _openConsole(ConsoleSection.settings) : null,
          ),
          const SizedBox(width: 8),
          Tooltip(
            message: goTooltip,
            child: GestureDetector(
              key: const ValueKey('bar-go'),
              onTap: !goEnabled
                  ? null
                  : hasText
                      ? () => unawaited(_submit())
                      : () => unawaited(_startVoice()),
              child: _GoButton(
                listening: liveState == 'listening',
                hasText: hasText,
                enabled: goEnabled,
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _identity(BarPhase phase) {
    final state = _state;
    final bits = [state?.model, state?.policy].whereType<String>().where((v) => v.isNotEmpty);
    final t = _t;
    final identity = bits.isEmpty ? t('bar.identity.fallback') : bits.join(' · ');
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
            Text(liveActive ? liveStateLabel(liveState, t) : t('bar.identity.realtime')),
          ],
        ),
      ),
    );
  }

  Widget _livePanel() {
    final t = _t;
    final approval = _liveApproval;
    final dotPhase =
        liveState == 'listening' || liveState == 'ready' ? BarPhase.listening : BarPhase.working;
    return Padding(
      padding: const EdgeInsets.fromLTRB(2, 2, 2, 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: _gap([
          ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 40),
            child: Row(
              children: [
                BarDot(phase: dotPhase),
                const SizedBox(width: 9),
                Expanded(
                  child: Text(
                    liveStateLabel(liveState, t),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontSize: 13),
                  ),
                ),
                const SizedBox(width: 9),
                BarLink(
                  key: const ValueKey('bar-interrupt'),
                  label: t('bar.link.interrupt'),
                  onPressed: (_state?.sidecarAlive ?? false) ? () => unawaited(_interruptLive()) : null,
                ),
                const SizedBox(width: 9),
                BarStopButton(
                  key: const ValueKey('bar-stop'),
                  tooltip: t('bar.button.stopSession'),
                  label: t('bar.button.stop'),
                  onPressed: () => unawaited(_stopLive()),
                ),
              ],
            ),
          ),
          if (_liveTranscript.isNotEmpty) _liveLine(t('bar.role.you'), _liveTranscript),
          if (_liveReply.isNotEmpty) _liveLine(t('bar.role.dive'), _liveReply),
          if (_liveToolStatus != null) _liveLine(t('bar.role.tool'), _liveToolStatus!),
          if (approval != null) _approval(approval),
        ]),
      ),
    );
  }

  static Widget _liveLine(String role, String text) => Padding(
        padding: const EdgeInsets.fromLTRB(16, 0, 2, 0),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Padding(
              padding: const EdgeInsets.only(top: 1),
              child: Text(
                role.toUpperCase(),
                style: const TextStyle(fontSize: 10, letterSpacing: 0.4, color: _muted),
              ),
            ),
            const SizedBox(width: 8),
            Expanded(child: Text(text, style: const TextStyle(fontSize: 12, height: 1.35))),
          ],
        ),
      );

  Widget _approval(BarLiveApproval approval) {
    final t = _t;
    final reason = approval.reason ?? '';
    return Padding(
      padding: const EdgeInsets.only(top: 2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: _gap([
          Row(
            children: [
              const BarDot(phase: BarPhase.reviewing),
              const SizedBox(width: 9),
              Expanded(
                child: Text(
                  t('bar.approval.title', {'name': approval.name}),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ),
          if (reason.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(left: 16),
              child: Text(reason, style: const TextStyle(fontSize: 11.5, height: 1.4, color: _muted)),
            ),
          Padding(
            padding: const EdgeInsets.only(left: 16),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                PillButton(
                  key: const ValueKey('bar-deny'),
                  label: t('bar.approval.deny'),
                  kind: PillButtonKind.deny,
                  onPressed: _confirmingApproval ? null : () => _approve(false),
                ),
                const SizedBox(width: 8),
                PillButton(
                  key: const ValueKey('bar-allow'),
                  label: _confirmingApproval ? t('bar.approval.confirming') : t('bar.approval.allow'),
                  kind: PillButtonKind.allow,
                  onPressed: _confirmingApproval ? null : () => _approve(true),
                ),
              ],
            ),
          ),
        ]),
      ),
    );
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
}

class BarDot extends StatelessWidget {
  const BarDot({super.key, required this.phase});

  final BarPhase phase;

  @override
  Widget build(BuildContext context) {
    final color = switch (phase) {
      BarPhase.listening => _accent,
      BarPhase.working => _blue,
      BarPhase.reviewing => _amber,
      BarPhase.offline => _red,
      BarPhase.idle => _muted,
    };
    return PulsingDot(
      color: color,
      pulse: phase == BarPhase.listening || phase == BarPhase.working,
      period: Duration(milliseconds: phase == BarPhase.working ? 1100 : 1000),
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
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    return _Hoverable(
      onPressed: onPressed,
      builder: (hovered, enabled) => Opacity(
        opacity: enabled ? 1 : 0.45,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 7),
          decoration: BoxDecoration(
            color: hovered && enabled ? const Color(0x1A7DD3FC) : Colors.transparent,
            borderRadius: BorderRadius.circular(8),
          ),
          child: Text(
            label,
            style: const TextStyle(color: _blue, fontSize: 11, fontWeight: FontWeight.w600, height: 1),
          ),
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
  const _GoButton({required this.listening, required this.hasText, required this.enabled});

  final bool listening;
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
    final listening = widget.listening && !widget.hasText;
    final Widget content = listening
        ? AnimatedBuilder(animation: _anim, builder: (context, _) => _wave(_anim.value))
        : Icon(
            widget.hasText ? Icons.arrow_upward_rounded : Icons.mic_none_rounded,
            size: 18,
            color: Colors.white,
          );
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
