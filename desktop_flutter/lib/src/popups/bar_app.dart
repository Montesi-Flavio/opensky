import 'dart:async';
import 'dart:io' show File;
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart' show RenderProxyBox, RenderRepaintBoundary;
import 'package:flutter/scheduler.dart' show Ticker;
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart' show HarnessChoice, HarnessTarget, asJsonMap;
import '../shell/popup_channel.dart';
import '../shell/protocol.dart';
import 'handoff_card.dart';
import 'popup_common.dart';

// Port of desktop/src/renderer/BarApp.tsx and bar.css: the one-orb Dive Bar.
// Electron's Bar owns the LiveController; here the main engine does (it owns the
// sidecar and the microphone), so the Bar sends requests (`liveMic`, `liveText`,
// `agentRecord`, `agentCommit`, …; see protocol.dart) and renders the `live`
// events it is sent.
//
// In Agent mode the orb is push-to-talk: a click records, the next one sends the
// utterance, and a click while the agent works interrupts it.
//
// The window is sized to the orb stage and anchored to a screen corner, so the
// orb stays put while captions and the menu grow towards the screen's center.
// Electron shows the hover hint in a separate window to keep the bar's bounds
// fixed while the pointer is over the orb; here the stage keeps room for the
// hint while idle, and everything but the orb and the open menu lets clicks
// through to the windows below (hit regions).
//
// Fork addition: the orb menu has "Type a message", a small text field for
// typed turns (the Claude provider is turn-based and has no voice input
// without a local whisper.cpp).

const _text = Color(0xFFE6EDF7);
const _muted = Color(0xFF8EA2C0);
const _panelBorder = Color(0xFF223352);
const _blue = Color(0xFF7DD3FC);
const _danger = Color(0xFFFCA5A5);
const _captionSurface = Color(0xF70B1322);
const _menuSurface = Color(0xFB0B1322);

/// The stage padding around the orb (bar.css `.orb-stage`).
const _stagePadding = EdgeInsets.fromLTRB(32, 28, 32, 26);
const _orbSize = 68.0;
const _slotGap = 12.0;
const _captionMaxWidth = 288.0;
const _menuWidth = 228.0;

const _activeLiveStates = {
  'connecting', 'ready', 'listening', 'transcribing', 'speaking', 'thinking', 'acting', 'closing', //
};

String liveStateLabel(String state, Translator t) => switch (state) {
      'connecting' => t('live.state.connecting'),
      'ready' => t('live.state.ready'),
      'transcribing' => t('live.state.transcribing'),
      'thinking' => t('live.state.thinking'),
      'acting' => t('live.state.acting'),
      'speaking' => t('live.state.speaking'),
      'closing' => t('live.state.closing'),
      _ => t('live.state.listening'),
    };

/// The shortcut that toggles listening (shortcuts.ts).
const listeningToggleLabel = 'Ctrl+Shift+Space';

/// The orb's look (`data-state` in bar.css).
enum OrbVisualState { idle, listening, thinking, acting, speaking, approval, error, offline }

class _OrbStyle {
  const _OrbStyle(this.color, this.border, this.mark, this.glow);

  final Color color;
  final Color border;
  final List<Color> mark;
  final Color glow;

  static _OrbStyle of(OrbVisualState state) => switch (state) {
        OrbVisualState.listening =>
          const _OrbStyle(Color(0xFF5EEAD4), Color(0x9E5EEAD4), [Color(0xFF2DD4BF), Color(0xFF0D9488)], Color(0x612DD4BF)),
        OrbVisualState.speaking =>
          const _OrbStyle(Color(0xFF5EEAD4), Color(0x9E5EEAD4), [Color(0xFF2DD4BF), Color(0xFF0D9488)], Color(0x662DD4BF)),
        OrbVisualState.thinking =>
          const _OrbStyle(Color(0xFF7DD3FC), Color(0x947DD3FC), [Color(0xFF38BDF8), Color(0xFF2563EB)], Color(0x5C38BDF8)),
        OrbVisualState.acting =>
          const _OrbStyle(Color(0xFFFBBF24), Color(0xB3FBBF24), [Color(0xFFFBBF24), Color(0xFFD97706)], Color(0x61F59E0B)),
        OrbVisualState.approval =>
          const _OrbStyle(Color(0xFFFBBF24), Color(0xBDFBBF24), [Color(0xFFFBBF24), Color(0xFFD97706)], Color(0x6BF59E0B)),
        OrbVisualState.error =>
          const _OrbStyle(Color(0xFFF87171), Color(0xB3F87171), [Color(0xFFF87171), Color(0xFFDC2626)], Color(0x61DC2626)),
        OrbVisualState.offline =>
          const _OrbStyle(Color(0xFF8EA2C0), Color(0xFF2A3D5F), [Color(0xFF475569), Color(0xFF334155)], Color(0x59334155)),
        OrbVisualState.idle =>
          const _OrbStyle(Color(0xFF8EA2C0), Color(0xFF2A3D5F), [Color(0xFF3B82F6), Color(0xFF22D3EE)], Color(0x592563EB)),
      };
}

/// An approval the model is waiting for.
class BarLiveApproval {
  const BarLiveApproval({required this.requestId, required this.name, this.callId, this.reason});

  final String requestId;
  final String? callId;
  final String name;
  final String? reason;
}

/// What the slot next to the orb shows.
class BarCaption {
  const BarCaption({
    required this.title,
    this.text = '',
    this.sub = '',
    this.dots = false,
    this.wave = false,
    this.plain = false,
  });

  final String title;
  final String text;
  final String sub;
  final bool dots;
  final bool wave;
  final bool plain;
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
  String? _localError;
  String _liveTranscript = '';
  String _liveReply = '';
  String? _liveToolStatus;
  BarLiveApproval? _liveApproval;
  String _liveInput = '';

  /// A coding handoff waiting for the user, and what the card has selected.
  HarnessChoice? _handoff;
  String _handoffWorkspace = '';
  String _handoffHarness = '';
  bool _handoffBusy = false;
  String? _handoffError;
  final _handoffPrompt = TextEditingController();

  /// `workspace · agent` of the coding session the voice session is bound to.
  String _harnessLabel = '';
  bool _menuOpen = false;
  bool _typing = false;
  bool _submitting = false;
  bool _hovered = false;
  bool _pressed = false;
  DateTime _lastToggle = DateTime.fromMillisecondsSinceEpoch(0);
  bool _toggleInFlight = false;

  final _captureKey = GlobalKey();
  final _orbKey = GlobalKey();
  final _slotKey = GlobalKey();
  final _orbFocus = FocusNode(debugLabel: 'orb');
  final _input = TextEditingController();
  final _inputFocus = FocusNode(debugLabel: 'bar-input');
  final List<FocusNode> _menuFocus = List.generate(6, (i) => FocusNode(debugLabel: 'orb-menu-$i'));
  String _lastRegions = '';
  StreamSubscription<Map<String, dynamic>>? _subscription;

  BarState? get state => _state;
  String get liveState => _state?.liveState ?? 'idle';
  bool get liveActive => _activeLiveStates.contains(liveState);
  String get liveTranscript => _liveTranscript;
  String get liveReply => _liveReply;
  String? get liveToolStatus => _liveToolStatus;
  BarLiveApproval? get liveApproval => _liveApproval;
  String? get localError => _localError;
  HarnessChoice? get handoff => _handoff;
  bool get agentMode => _state?.agentMode ?? false;
  bool get recording => _state?.recording ?? false;
  bool get menuOpen => _menuOpen;
  bool get typing => _typing;
  BarAnchor get anchor => _state?.anchor ?? BarAnchor.bottomRight;

  /// The popup's current translator (English without a DiveI18n ancestor).
  Translator get _t => context.t;

  bool get _offline => _state != null && !_state!.sidecarAlive;

  OrbVisualState get visualState {
    if (_offline) return OrbVisualState.offline;
    // A spoken answer to an approval is being recorded: show that it is.
    if (_liveApproval != null && !recording) return OrbVisualState.approval;
    if (_handoff != null && !recording) return OrbVisualState.approval;
    if (liveActive) {
      return switch (liveState) {
        'listening' => OrbVisualState.listening,
        'ready' => OrbVisualState.idle,
        'speaking' => OrbVisualState.speaking,
        'acting' => OrbVisualState.acting,
        _ => OrbVisualState.thinking,
      };
    }
    if (_localError != null) return OrbVisualState.error;
    return OrbVisualState.idle;
  }

  /// The transient caption next to the orb, or null (BarApp.tsx).
  BarCaption? get caption {
    final t = _t;
    if (_offline) {
      final message = _state?.sidecarMessage ?? '';
      return BarCaption(
        title: t('bar.orb.state.offline'),
        text: message.isEmpty ? '' : localizeStatusMessage(message, t.locale),
        sub: t('bar.orb.offlineHint'),
      );
    }
    final approval = _liveApproval;
    if (approval != null) {
      return BarCaption(
        title: t(recording ? 'bar.caption.listening' : 'bar.orb.state.approval'),
        dots: recording,
        wave: recording,
        text: approval.reason ?? t('bar.approval.title', {'name': approval.name}),
        sub: t(agentMode && !recording ? 'bar.approval.voiceHintPress' : 'bar.approval.voiceHint'),
      );
    }
    if (liveActive) {
      final status = _liveToolStatus ?? '';
      String first(List<String> values) => values.firstWhere((v) => v.isNotEmpty, orElse: () => '');
      return switch (liveState) {
        'speaking' => BarCaption(
            title: t('bar.role.dive'),
            plain: true,
            wave: true,
            text: first([_liveReply, t('bar.orb.hint.speaking')]),
          ),
        'acting' => BarCaption(title: t('bar.caption.acting'), text: first([status, t('bar.orb.hint.acting')])),
        'thinking' => BarCaption(
            title: t('bar.caption.thinking'),
            dots: true,
            text: first([status, _liveTranscript, t('bar.orb.hint.thinking')]),
          ),
        'ready' => BarCaption(
            title: t('bar.caption.ready'),
            text: first([
              _liveReply,
              _liveTranscript,
              t(agentMode ? 'bar.orb.hint.ready' : 'bar.orb.hint.realtimeReady'),
            ]),
          ),
        'listening' => BarCaption(
            title: t('bar.caption.listening'),
            dots: true,
            wave: true,
            text: first([_liveTranscript, t('bar.orb.hint.listening')]),
          ),
        _ => BarCaption(title: liveStateLabel(liveState, t), text: first([_liveTranscript, status])),
      };
    }
    final error = _localError;
    if (error != null) return BarCaption(title: t('bar.orb.state.error'), text: error);
    return null;
  }

  @override
  void initState() {
    super.initState();
    _subscription = widget.channel.messages.listen(_onMessage);
    widget.channel.send('ready');
  }

  @override
  void dispose() {
    unawaited(_subscription?.cancel());
    _orbFocus.dispose();
    _input.dispose();
    _inputFocus.dispose();
    _handoffPrompt.dispose();
    for (final node in _menuFocus) {
      node.dispose();
    }
    super.dispose();
  }

  void _onMessage(Map<String, dynamic> message) {
    switch (message['type']) {
      case 'state':
        final raw = message['state'];
        if (raw is Map) _applyState(BarState.fromJson(raw.cast<String, dynamic>()));
      case 'focusInput':
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) (_typing ? _inputFocus : _orbFocus).requestFocus();
        });
      case 'toggleListening':
        unawaited(toggleListening());
      case 'blur':
        if (_menuOpen) setState(() => _menuOpen = false);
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
        if (next.liveState == 'listening') {
          _localError = null;
          _liveTranscript = '';
          _liveReply = '';
        } else if (previous == 'ready' && _activeLiveStates.contains(next.liveState)) {
          // A typed turn starts without `listening`: the last reply stayed up
          // while the session was ready, and must not get this one appended.
          _liveReply = '';
        }
        if (!_activeLiveStates.contains(next.liveState)) {
          _liveInput = '';
          _liveApproval = null;
          _clearHandoff();
        }
      }
    });
  }

  /// handleLiveEvent in BarApp.tsx.
  @visibleForTesting
  void handleLiveEvent(Map<String, dynamic> event) {
    String? str(String key) => event[key] is String ? event[key] as String : null;
    String named(String fallbackKey) => (str('name') ?? '').isNotEmpty ? str('name')! : _t(fallbackKey);
    final t = _t;
    setState(() {
      switch (str('type')) {
        case 'input_transcript':
          final text = str('text');
          final delta = str('delta');
          final chunk = (text ?? '').isNotEmpty ? text! : (delta ?? '');
          if (event['final'] == true) {
            _liveTranscript = chunk.isNotEmpty ? chunk : _liveInput;
            _liveInput = '';
          } else if (chunk.isNotEmpty) {
            _liveInput = (delta ?? '').isNotEmpty && (text ?? '').isEmpty ? _liveInput + chunk : chunk;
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
          final name = named('bar.approval.actionFallback');
          final reason = str('reason');
          _liveApproval = BarLiveApproval(
            requestId: requestId,
            callId: str('callId'),
            name: name,
            reason: reason == null || reason.isEmpty ? null : localizeSidecarMessage(reason, t.locale),
          );
          _liveToolStatus = t('bar.tool.approvalNeeded', {'name': name});
        case 'approval_resolved':
          // Answered: stop waiting now. The tool_result cannot be relied on for
          // this, since a step of an `act` call ends with the parent's callId.
          final requestId = str('requestId');
          if (requestId == null || requestId.isEmpty || _liveApproval?.requestId != requestId) return;
          _liveApproval = null;
          _liveToolStatus =
              event['allowed'] == true ? t('bar.tool.running', {'name': named('bar.tool.fallback')}) : null;
        case 'tool_call':
          _liveToolStatus = t('bar.tool.running', {'name': named('bar.tool.fallback')});
        case 'tool_result':
          final callId = str('callId');
          final current = _liveApproval;
          if (current == null || callId == null || current.callId == callId) _liveApproval = null;
          if (str('status') == 'cancelled') {
            final takeover = (str('error') ?? '').toLowerCase().contains('user took over');
            _liveToolStatus = takeover ? t('bar.tool.takeover') : null;
          } else {
            _liveToolStatus =
                t(event['ok'] == true ? 'bar.tool.done' : 'bar.tool.failed', {'name': named('bar.tool.fallbackTitle')});
          }
        case 'turn_end':
          // The reply stays readable until the next turn.
          _liveToolStatus = null;
          _liveTranscript = '';
        case 'harness_choice':
          _applyHandoff(HarnessChoice.fromJson(asJsonMap(event['harnessChoice'])));
        case 'harness_status':
          final status = asJsonMap(event['harnessStatus']);
          final workspace = status['workspaceName'], harness = status['harnessLabel'];
          _harnessLabel = workspace is String && workspace.isNotEmpty && harness is String && harness.isNotEmpty
              ? '$workspace · $harness'
              : '';
        case 'closed':
          _clearHandoff();
          _harnessLabel = '';
          _liveApproval = null;
          _liveToolStatus = null;
          _liveTranscript = '';
          _liveReply = '';
        case 'error':
          final message = (str('message') ?? '').isNotEmpty ? str('message') : str('error');
          _localError = localizeLiveEventError(str('code'), message, t.locale);
      }
    });
  }

  void _clearHandoff() {
    _handoff = null;
    _handoffBusy = false;
    _handoffError = null;
    _handoffPrompt.clear();
  }

  /// A `harness_choice` event: opens the card, or closes it once the handoff was
  /// answered (also by voice).
  void _applyHandoff(HarnessChoice choice) {
    if (!choice.isPending) {
      _clearHandoff();
      if (choice.status == 'error' && choice.message.isNotEmpty) {
        _localError = localizeSidecarMessage(choice.message, _t.locale);
      }
      return;
    }
    String pick(String current, String preferred, List<HarnessTarget> targets) {
      if (targets.any((target) => target.id == current)) return current;
      if (preferred.isNotEmpty) return preferred;
      return targets.isEmpty ? '' : targets.first.id;
    }

    _handoff = choice;
    _handoffBusy = false;
    _handoffError = null;
    _handoffPrompt.text = choice.finalPrompt;
    _handoffWorkspace = pick(_handoffWorkspace, choice.defaultWorkspaceId, choice.workspaces);
    _handoffHarness = pick(_handoffHarness, choice.defaultHarness, choice.availableHarnesses);
    _typing = false;
  }

  /// Answers the handoff: `select` sends it, `cancel` drops it and
  /// `select_folder` opens the native folder picker in the main engine.
  Future<void> _resolveHandoff(String action) async {
    final handoff = _handoff;
    if (handoff == null || _handoffBusy) return;
    if (handoff.pendingId.isEmpty) {
      setState(_clearHandoff);
      return;
    }
    setState(() {
      _handoffBusy = true;
      _handoffError = null;
    });
    final prompt = _handoffPrompt.text.trim();
    try {
      final status = action == 'select_folder'
          ? await widget.channel.request('harnessChooseFolder', {'pendingId': handoff.pendingId, 'prompt': prompt})
          : await widget.channel.request('harnessResolve', {
              'pendingId': handoff.pendingId,
              'action': action,
              if (action == 'select') ...{
                'workspaceId': _handoffWorkspace,
                'harness': _handoffHarness,
                'prompt': prompt,
              },
            });
      if (!mounted || _handoff?.pendingId != handoff.pendingId) return;
      setState(() {
        // null: the folder picker was cancelled.
        if (status != null && status != 'needs_choice') {
          _clearHandoff();
        } else {
          _handoffBusy = false;
        }
      });
    } on Object catch (err) {
      if (!mounted || _handoff?.pendingId != handoff.pendingId) return;
      setState(() {
        _handoffBusy = false;
        _handoffError = localizeErrorMessage(err, _t.locale);
      });
    }
  }

  /// The local part of ensureSession: a new session starts with a clean caption.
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

  Future<void> _startSession() async {
    if (liveActive || !_prepareSession()) return;
    await _request('liveMic');
  }

  /// Starts listening without the context of the last session (fork addition).
  Future<void> _startNewConversation() async {
    if (_toggleInFlight || !_prepareSession()) return;
    _toggleInFlight = true;
    try {
      await _request('liveNew');
    } finally {
      _toggleInFlight = false;
    }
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

  Future<void> _record() => _request('agentRecord');

  Future<void> _commit() => _request('agentCommit');

  /// Ctrl+Shift+Space and the global shortcut. Realtime mode: stop a running
  /// session, otherwise start listening. Agent mode: record, send the utterance,
  /// or interrupt the agent while it works.
  @visibleForTesting
  Future<void> toggleListening() async {
    final now = DateTime.now();
    if (now.difference(_lastToggle) < const Duration(milliseconds: 250)) return;
    _lastToggle = now;
    if (_toggleInFlight) return;
    _toggleInFlight = true;
    try {
      if (!liveActive) {
        await _startSession();
      } else if (!agentMode) {
        await _stopLive();
      } else if (recording) {
        await _commit();
      } else if (_liveApproval != null || liveState == 'ready' || liveState == 'listening') {
        await _record();
      } else {
        await _interruptLive();
      }
    } finally {
      _toggleInFlight = false;
    }
  }

  /// A click on the orb: start, stop listening, or interrupt the reply; in agent
  /// mode record or send an utterance, also as the answer to an approval.
  @visibleForTesting
  void handleOrbClick() {
    if (_menuOpen) {
      setState(() => _menuOpen = false);
      return;
    }
    if (_liveApproval != null) {
      if (agentMode) unawaited(recording ? _commit() : _record());
      return;
    }
    if (!liveActive) {
      unawaited(_startSession());
    } else if (agentMode && (recording || liveState == 'listening')) {
      unawaited(_commit());
    } else if (agentMode && liveState == 'ready') {
      unawaited(_record());
    } else if (liveState == 'listening' || liveState == 'ready') {
      unawaited(_stopLive());
    } else if (const {'thinking', 'acting', 'speaking', 'transcribing'}.contains(liveState)) {
      unawaited(_interruptLive());
    } else {
      unawaited(_stopLive());
    }
  }

  @visibleForTesting
  void toggleMenu({bool focusFirst = false}) {
    setState(() {
      _hovered = false;
      _pressed = false;
      _menuOpen = !_menuOpen;
      if (_menuOpen) _typing = false;
    });
    if (_menuOpen && focusFirst) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _menuFocus.first.requestFocus();
      });
    }
  }

  void _closeMenu() => setState(() => _menuOpen = false);

  void _openConsole(ConsoleSection section) {
    _closeMenu();
    widget.channel.send('openConsole', {'section': section.name});
  }

  void _openTyping() {
    setState(() {
      _menuOpen = false;
      _typing = true;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _inputFocus.requestFocus();
    });
  }

  void _closeTyping() {
    setState(() => _typing = false);
    _orbFocus.requestFocus();
  }

  Future<void> _submit() async {
    final text = _input.text.trim();
    if (text.isEmpty || _submitting) return;
    if (!_prepareSession()) return;
    setState(() => _submitting = true);
    try {
      await widget.channel.request('liveText', {'text': text});
      _input.clear();
      if (mounted) setState(() => _typing = false);
    } on Object catch (err) {
      if (mounted) setState(() => _localError = localizeErrorMessage(err, _t.locale));
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    final keys = HardwareKeyboard.instance;
    final key = event.logicalKey;
    if (key == LogicalKeyboardKey.space && keys.isControlPressed && keys.isShiftPressed && !keys.isAltPressed) {
      unawaited(toggleListening());
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.contextMenu || (key == LogicalKeyboardKey.f10 && keys.isShiftPressed)) {
      if (!_menuOpen) toggleMenu(focusFirst: true);
      return KeyEventResult.handled;
    }
    if (_menuOpen) {
      final current = _menuFocus.indexWhere((n) => n.hasFocus);
      final count = _menuFocus.length;
      int? next;
      if (key == LogicalKeyboardKey.arrowDown) next = (current + 1) % count;
      if (key == LogicalKeyboardKey.arrowUp) next = (current - 1 + count) % count;
      if (key == LogicalKeyboardKey.home) next = 0;
      if (key == LogicalKeyboardKey.end) next = count - 1;
      if (next != null) {
        _menuFocus[next].requestFocus();
        return KeyEventResult.handled;
      }
    }
    if (key != LogicalKeyboardKey.escape) return KeyEventResult.ignored;
    if (_menuOpen) {
      _closeMenu();
      _orbFocus.requestFocus();
      return KeyEventResult.handled;
    }
    if (_handoff != null) {
      unawaited(_resolveHandoff('cancel'));
      return KeyEventResult.handled;
    }
    if (_typing) {
      _closeTyping();
      return KeyEventResult.handled;
    }
    if (liveActive) {
      unawaited(_stopLive());
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  // ---------------------------------------------------------------- layout

  void _reportSize(Size size) {
    widget.channel.send('resize', {'width': size.width.ceil(), 'height': size.height.ceil()});
  }

  bool get _showHandoff => _handoff != null && !_offline;

  /// Keeps the orb, the open menu, the handoff card and the text field clickable; the rest of
  /// the window lets clicks through.
  void _reportHitRegions() {
    Map<String, int>? rectOf(GlobalKey key) {
      final box = key.currentContext?.findRenderObject();
      if (box is! RenderBox || !box.hasSize || !box.attached) return null;
      final origin = box.localToGlobal(Offset.zero);
      return {
        'x': origin.dx.floor(),
        'y': origin.dy.floor(),
        'width': box.size.width.ceil(),
        'height': box.size.height.ceil(),
      };
    }

    final regions = [
      rectOf(_orbKey),
      if (_menuOpen || _typing || _showHandoff) rectOf(_slotKey),
    ].whereType<Map<String, int>>().toList();
    final signature = regions.toString();
    if (signature == _lastRegions) return;
    _lastRegions = signature;
    widget.channel.send('setClickThrough', {'enabled': true, 'regions': regions});
  }

  @override
  Widget build(BuildContext context) {
    // The window follows the stage's size and grows towards the screen's
    // center, which moves the orb and the slot inside it. Depend on the
    // window's size so a resize rebuilds and reports the regions again:
    // otherwise they stay where the previous window put them, and clicks on
    // the text field fall through to the app behind (the Bar looked frozen).
    MediaQuery.sizeOf(context);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _reportHitRegions();
    });
    final anchor = this.anchor;
    final alignment = switch (anchor) {
      BarAnchor.bottomRight => Alignment.bottomRight,
      BarAnchor.bottomLeft => Alignment.bottomLeft,
      BarAnchor.topRight => Alignment.topRight,
      BarAnchor.topLeft => Alignment.topLeft,
    };
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    final visual = visualState;
    final style = _OrbStyle.of(visual);
    final slot = _slot(style, reduceMotion);
    final orb = _orb(visual, style, reduceMotion);
    final children = [
      if (slot != null) KeyedSubtree(key: _slotKey, child: slot),
      if (slot != null) const SizedBox(height: _slotGap),
      if (_harnessLabel.isNotEmpty && !_menuOpen && _handoff == null && !_offline) ...[
        IgnorePointer(child: HarnessChip(label: _harnessLabel)),
        const SizedBox(height: _slotGap),
      ],
      orb,
    ];
    return Focus(
      onKeyEvent: _onKey,
      child: DefaultTextStyle(
        style: const TextStyle(color: _text, fontFamilyFallback: popupFontFallback),
        child: OverflowBox(
          alignment: alignment,
          minWidth: 0,
          maxWidth: double.infinity,
          minHeight: 0,
          maxHeight: double.infinity,
          child: _SizeReporter(
            onSize: _reportSize,
            child: RepaintBoundary(
              key: _captureKey,
              child: Padding(
                padding: _stagePadding,
                child: Column(
                  key: const ValueKey('orb-stage'),
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: anchor.right ? CrossAxisAlignment.end : CrossAxisAlignment.start,
                  children: anchor.bottom ? children : children.reversed.toList(),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  /// Menu, handoff card, text field, caption, or the room the hover hint needs.
  Widget? _slot(_OrbStyle style, bool reduceMotion) {
    final fromBelow = anchor.bottom;
    if (_menuOpen) return _PopIn(fromBelow: fromBelow, offset: 6, reduceMotion: reduceMotion, child: _menu());
    if (_showHandoff) {
      return _PopIn(
        key: const ValueKey('handoff'),
        fromBelow: fromBelow,
        offset: 7,
        reduceMotion: reduceMotion,
        child: _handoffCard(_handoff!),
      );
    }
    if (_typing) return _PopIn(fromBelow: fromBelow, offset: 7, reduceMotion: reduceMotion, child: _typingPanel());
    final caption = this.caption;
    if (caption != null) {
      return _PopIn(
        key: ValueKey('caption-${caption.title}'),
        fromBelow: fromBelow,
        offset: 7,
        reduceMotion: reduceMotion,
        child: _Caption(caption: caption, style: style, visual: visualState, reduceMotion: reduceMotion),
      );
    }
    return IgnorePointer(
      child: AnimatedOpacity(
        opacity: _hovered ? 1 : 0,
        duration: Duration(milliseconds: reduceMotion ? 0 : 120),
        child: _Tooltip(text: _t('bar.orb.title')),
      ),
    );
  }

  Widget _handoffCard(HarnessChoice choice) {
    // What the stage needs besides the card: its padding, the gap and the orb.
    final rest = _stagePadding.vertical + _slotGap + _orbSize;
    final available = (_state?.maxHeight ?? 820) - rest;
    return HandoffCard(
      choice: choice,
      prompt: _handoffPrompt,
      workspaceId: _handoffWorkspace,
      harnessId: _handoffHarness,
      busy: _handoffBusy,
      error: _handoffError,
      maxHeight: available.clamp(200.0, HandoffCard.maxCardHeight),
      onWorkspace: (id) => setState(() => _handoffWorkspace = id),
      onHarness: (id) => setState(() => _handoffHarness = id),
      onCancel: () => unawaited(_resolveHandoff('cancel')),
      onChooseFolder: () => unawaited(_resolveHandoff('select_folder')),
      onConfirm: () => unawaited(_resolveHandoff('select')),
    );
  }

  Widget _orb(OrbVisualState visual, _OrbStyle style, bool reduceMotion) {
    return Semantics(
      button: true,
      label: _t('bar.orb.aria'),
      child: Focus(
        focusNode: _orbFocus,
        child: MouseRegion(
          key: _orbKey,
          cursor: _pressed ? SystemMouseCursors.grabbing : SystemMouseCursors.grab,
          onEnter: (_) {
            if (!_menuOpen) setState(() => _hovered = true);
          },
          onExit: (_) => setState(() => _hovered = false),
          child: GestureDetector(
            key: const ValueKey('orb'),
            behavior: HitTestBehavior.opaque,
            onTapDown: (_) => setState(() => _pressed = true),
            onTapCancel: () => setState(() => _pressed = false),
            onTapUp: (_) => setState(() => _pressed = false),
            onTap: handleOrbClick,
            onSecondaryTapUp: (_) => toggleMenu(),
            onPanStart: (_) {
              setState(() {
                _pressed = false;
                _hovered = false;
                _menuOpen = false;
              });
              widget.channel.send('dragStart');
              widget.channel.startDrag();
            },
            child: _Orb(
              visual: visual,
              style: style,
              hovered: _hovered && !_menuOpen,
              pressed: _pressed,
              reduceMotion: reduceMotion,
            ),
          ),
        ),
      ),
    );
  }

  Widget _menu() {
    final t = _t;
    var index = 0;
    _MenuItem item(String key, IconData icon, String label, VoidCallback onPressed, {String? kbd, bool danger = false}) =>
        _MenuItem(
          key: ValueKey(key),
          focusNode: _menuFocus[index++],
          icon: icon,
          label: label,
          kbd: kbd,
          danger: danger,
          onPressed: onPressed,
        );
    return Semantics(
      label: t('bar.menu.aria'),
      child: Container(
        width: _menuWidth,
        padding: const EdgeInsets.all(6),
        decoration: BoxDecoration(
          color: _menuSurface,
          border: Border.all(color: _panelBorder),
          borderRadius: BorderRadius.circular(13),
          boxShadow: const [
            BoxShadow(color: Color(0x80000000), blurRadius: 48, offset: Offset(0, 18)),
            BoxShadow(color: Color(0x40000000), blurRadius: 8, offset: Offset(0, 2)),
          ],
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            item('orb-menu-toggle', Icons.mic_none_rounded, liveActive ? t('bar.menu.stop') : t('bar.menu.start'), () {
              _closeMenu();
              unawaited(liveActive ? _stopLive() : toggleListening());
            }, kbd: listeningToggleLabel),
            item('orb-menu-new', Icons.add_comment_outlined, t('flutter.bar.menu.newConversation'), () {
              _closeMenu();
              unawaited(_startNewConversation());
            }),
            item('orb-menu-type', Icons.keyboard_outlined, t('flutter.bar.menu.type'), _openTyping),
            item('orb-menu-history', Icons.history_rounded, t('bar.button.history'),
                () => _openConsole(ConsoleSection.history)),
            item('orb-menu-settings', Icons.settings_outlined, t('bar.button.settings'),
                () => _openConsole(ConsoleSection.settings)),
            Container(
              height: 1,
              margin: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
              color: const Color(0xD9223352),
            ),
            item('orb-menu-quit', Icons.logout_rounded, t('bar.menu.quit'), () {
              _closeMenu();
              widget.channel.send('quit');
            }, danger: true),
          ],
        ),
      ),
    );
  }

  Widget _typingPanel() {
    final t = _t;
    return Container(
      width: _captionMaxWidth,
      padding: const EdgeInsets.fromLTRB(12, 4, 6, 4),
      decoration: BoxDecoration(
        color: _captionSurface,
        border: Border.all(color: _panelBorder),
        borderRadius: BorderRadius.circular(16),
        boxShadow: const [
          BoxShadow(color: Color(0x75000000), blurRadius: 40, offset: Offset(0, 16)),
          BoxShadow(color: Color(0x40000000), blurRadius: 8, offset: Offset(0, 2)),
        ],
      ),
      child: Row(
        children: [
          Expanded(
            child: Semantics(
              label: t('bar.aria.ask'),
              child: TextField(
                key: const ValueKey('bar-input'),
                controller: _input,
                focusNode: _inputFocus,
                enabled: !_submitting,
                onSubmitted: (_) => unawaited(_submit()),
                cursorColor: const Color(0xFF5EEAD4),
                style: const TextStyle(color: _text, fontSize: 12.5, height: 1.4),
                decoration: InputDecoration(
                  isDense: true,
                  border: InputBorder.none,
                  hintText: liveActive ? t('bar.placeholder.live') : t('bar.placeholder.idle'),
                  hintStyle: const TextStyle(color: _muted, fontSize: 12.5, height: 1.4),
                  contentPadding: const EdgeInsets.symmetric(vertical: 8),
                ),
              ),
            ),
          ),
          Tooltip(
            message: t('bar.button.send'),
            child: IconButton(
              key: const ValueKey('bar-send'),
              iconSize: 16,
              visualDensity: VisualDensity.compact,
              color: _blue,
              onPressed: _submitting ? null : () => unawaited(_submit()),
              icon: const Icon(Icons.arrow_upward_rounded),
            ),
          ),
        ],
      ),
    );
  }
}

/// Reports the stage's natural size so the window can follow it (the
/// ResizeObserver in BarApp.tsx).
class _SizeReporter extends SingleChildRenderObjectWidget {
  const _SizeReporter({required this.onSize, super.child});

  final ValueChanged<Size> onSize;

  @override
  RenderObject createRenderObject(BuildContext context) => _RenderSizeReporter(onSize);

  @override
  void updateRenderObject(BuildContext context, _RenderSizeReporter renderObject) {
    renderObject.onSize = onSize;
  }
}

class _RenderSizeReporter extends RenderProxyBox {
  _RenderSizeReporter(this.onSize);

  ValueChanged<Size> onSize;
  Size? _last;

  @override
  void performLayout() {
    super.performLayout();
    final next = Size(size.width.ceilToDouble(), size.height.ceilToDouble());
    if (next.width > 0 && next.height > 0 && next != _last) {
      _last = next;
      WidgetsBinding.instance.addPostFrameCallback((_) => onSize(next));
    }
  }
}

/// Elapsed seconds for the CSS keyframe animations; frozen at 0 with reduced
/// motion.
class _Clock extends StatefulWidget {
  const _Clock({required this.builder, this.running = true});

  final Widget Function(BuildContext context, double seconds) builder;
  final bool running;

  @override
  State<_Clock> createState() => _ClockState();
}

class _ClockState extends State<_Clock> with SingleTickerProviderStateMixin {
  late final Ticker _ticker = createTicker((elapsed) {
    setState(() => _seconds = elapsed.inMicroseconds / 1e6);
  });
  double _seconds = 0;

  @override
  void initState() {
    super.initState();
    if (widget.running) unawaited(_ticker.start());
  }

  @override
  void didUpdateWidget(_Clock oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.running && !_ticker.isActive) unawaited(_ticker.start());
    if (!widget.running && _ticker.isActive) {
      _ticker.stop();
      _seconds = 0;
    }
  }

  @override
  void dispose() {
    _ticker.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _seconds);
}

/// 0 → 1 → 0 over two [period]s with ease-in-out (`animation-direction:
/// alternate`), shifted by [delay] seconds.
double _alternate(double seconds, double period, double delay) {
  final phase = ((seconds - delay) / period) % 2.0;
  final x = phase < 1 ? phase : 2 - phase;
  return Curves.easeInOut.transform(x.clamp(0.0, 1.0));
}

/// Slides and fades its child in once (orb-pop-in / orb-menu-in).
class _PopIn extends StatelessWidget {
  const _PopIn({super.key, required this.fromBelow, required this.offset, required this.reduceMotion, required this.child});

  final bool fromBelow;
  final double offset;
  final bool reduceMotion;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    if (reduceMotion) return child;
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: 0, end: 1),
      duration: const Duration(milliseconds: 170),
      curve: const Cubic(0.2, 0.8, 0.2, 1),
      builder: (context, t, child) => Opacity(
        opacity: t,
        child: Transform.translate(offset: Offset(0, (1 - t) * (fromBelow ? offset : -offset)), child: child),
      ),
      child: child,
    );
  }
}

class _Tooltip extends StatelessWidget {
  const _Tooltip({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) => Container(
        key: const ValueKey('orb-tooltip'),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
        decoration: BoxDecoration(
          color: _captionSurface,
          border: Border.all(color: _panelBorder),
          borderRadius: BorderRadius.circular(999),
          boxShadow: const [BoxShadow(color: Color(0x73000000), blurRadius: 24, offset: Offset(0, 8))],
        ),
        child: Text(
          text,
          maxLines: 1,
          softWrap: false,
          style: const TextStyle(color: Color(0xFFCBD5E1), fontSize: 11, height: 1.2),
        ),
      );
}

class _Caption extends StatelessWidget {
  const _Caption({required this.caption, required this.style, required this.visual, required this.reduceMotion});

  final BarCaption caption;
  final _OrbStyle style;
  final OrbVisualState visual;
  final bool reduceMotion;

  @override
  Widget build(BuildContext context) {
    final color = style.color;
    final pulseDot = visual == OrbVisualState.listening || visual == OrbVisualState.speaking;
    return Semantics(
      liveRegion: true,
      child: Container(
        key: const ValueKey('orb-caption'),
        constraints: const BoxConstraints(maxWidth: _captionMaxWidth),
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 11),
        decoration: BoxDecoration(
          color: _captionSurface,
          border: Border.all(color: _panelBorder),
          borderRadius: BorderRadius.circular(16),
          boxShadow: const [
            BoxShadow(color: Color(0x75000000), blurRadius: 40, offset: Offset(0, 16)),
            BoxShadow(color: Color(0x40000000), blurRadius: 8, offset: Offset(0, 2)),
          ],
        ),
        child: IntrinsicWidth(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _Clock(
                running: !reduceMotion && (pulseDot || caption.dots || caption.wave),
                builder: (context, s) => Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Opacity(
                      opacity: pulseDot && !reduceMotion ? 0.55 + 0.45 * _alternate(s, 0.65, 0) : 1,
                      child: Container(
                        width: 7,
                        height: 7,
                        decoration: BoxDecoration(color: color, shape: BoxShape.circle),
                      ),
                    ),
                    const SizedBox(width: 7),
                    Flexible(
                      child: Text(
                        caption.title,
                        maxLines: 1,
                        softWrap: false,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w600,
                          color: caption.plain ? _text : color,
                        ),
                      ),
                    ),
                    if (caption.dots) ...[
                      const SizedBox(width: 8),
                      for (var i = 0; i < 3; i++) ...[
                        if (i > 0) const SizedBox(width: 3),
                        _bounceDot(s - i * 0.15, color),
                      ],
                    ],
                    if (caption.wave) ...[
                      const SizedBox(width: 10),
                      SizedBox(
                        height: 12,
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            for (final (i, (h, delay)) in const [(4.0, 0.0), (9.0, -0.25), (6.0, -0.1), (10.0, -0.4)].indexed) ...[
                              if (i > 0) const SizedBox(width: 2),
                              Container(
                                width: 2,
                                height: h * (reduceMotion ? 1 : 0.35 + 0.65 * _alternate(s, 0.7, delay)),
                                decoration: BoxDecoration(color: color, borderRadius: BorderRadius.circular(2)),
                              ),
                            ],
                          ],
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              if (caption.text.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 5),
                  child: Text(caption.text, style: const TextStyle(fontSize: 12.5, height: 1.45, color: _text)),
                ),
              if (caption.sub.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 4),
                  child: Text(caption.sub, style: const TextStyle(fontSize: 10.5, height: 1.4, color: _muted)),
                ),
            ],
          ),
        ),
      ),
    );
  }

  /// orb-dot-bounce: up 3 px at 30 % of 1.1 s.
  Widget _bounceDot(double s, Color color) {
    final phase = (s / 1.1) % 1.0;
    final t = phase < 0.3 ? phase / 0.3 : (phase < 0.6 ? (0.6 - phase) / 0.3 : 0.0);
    final eased = reduceMotion ? 0.0 : Curves.easeInOut.transform(t.clamp(0.0, 1.0));
    return Transform.translate(
      offset: Offset(0, -3 * eased),
      child: Opacity(
        opacity: reduceMotion ? 1 : 0.4 + 0.6 * eased,
        child: Container(width: 3, height: 3, decoration: BoxDecoration(color: color, shape: BoxShape.circle)),
      ),
    );
  }
}

class _Orb extends StatelessWidget {
  const _Orb({
    required this.visual,
    required this.style,
    required this.hovered,
    required this.pressed,
    required this.reduceMotion,
  });

  final OrbVisualState visual;
  final _OrbStyle style;
  final bool hovered;
  final bool pressed;
  final bool reduceMotion;

  bool get _rings =>
      visual == OrbVisualState.listening || visual == OrbVisualState.speaking || visual == OrbVisualState.approval;

  bool get _animated =>
      !reduceMotion && (_rings || visual == OrbVisualState.thinking);

  @override
  Widget build(BuildContext context) {
    final haloColor = switch (visual) {
      OrbVisualState.listening || OrbVisualState.speaking => const Color(0x1A5EEAD4),
      OrbVisualState.approval => const Color(0x24FBBF24),
      OrbVisualState.error => const Color(0x1FF87171),
      _ => null,
    };
    return SizedBox(
      width: _orbSize,
      height: _orbSize,
      child: _Clock(
        running: _animated,
        builder: (context, s) => Stack(
          clipBehavior: Clip.none,
          children: [
            if (_rings && !reduceMotion) ...[
              _ring(s),
              _ring(s - 0.6),
            ],
            Positioned.fill(
              child: AnimatedScale(
                scale: pressed ? 0.97 : 1,
                duration: const Duration(milliseconds: 90),
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 140),
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(color: style.border),
                    gradient: const LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: [Color(0xFC132036), Color(0xFB0A1221)],
                    ),
                    boxShadow: [
                      const BoxShadow(color: Color(0x80000000), blurRadius: 40, offset: Offset(0, 16)),
                      const BoxShadow(color: Color(0x47000000), blurRadius: 8, offset: Offset(0, 2)),
                      if (haloColor != null) BoxShadow(color: haloColor, spreadRadius: 4),
                    ],
                  ),
                  foregroundDecoration: BoxDecoration(
                    shape: BoxShape.circle,
                    gradient: const LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      stops: [0, 0.46],
                      colors: [Color(0x0EFFFFFF), Color(0x00FFFFFF)],
                    ),
                    border: hovered ? Border.all(color: style.color.withValues(alpha: 0.6)) : null,
                  ),
                  alignment: Alignment.center,
                  child: _mark(s),
                ),
              ),
            ),
            if (visual == OrbVisualState.approval)
              Positioned(
                top: -2,
                right: -2,
                child: Container(
                  key: const ValueKey('orb-badge'),
                  constraints: const BoxConstraints(minWidth: 19),
                  height: 19,
                  padding: const EdgeInsets.symmetric(horizontal: 5),
                  alignment: Alignment.center,
                  decoration: BoxDecoration(
                    gradient: const LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: [Color(0xFFFDE68A), Color(0xFFF59E0B)],
                    ),
                    border: Border.all(color: const Color(0xFF09101D), width: 2),
                    borderRadius: BorderRadius.circular(999),
                    boxShadow: const [BoxShadow(color: Color(0x66000000), blurRadius: 12, offset: Offset(0, 4))],
                  ),
                  child: const Text(
                    '1',
                    style: TextStyle(color: Color(0xFF261703), fontSize: 10, fontWeight: FontWeight.w800, height: 1),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  /// orb-ring-pulse: scale 0.96 → 1.42 while fading out, every 1.7 s.
  Widget _ring(double s) {
    if (s < 0) return const SizedBox.shrink();
    final t = const Cubic(0.2, 0.7, 0.3, 1).transform((s / 1.7) % 1.0);
    return Positioned(
      left: -2,
      top: -2,
      right: -2,
      bottom: -2,
      child: IgnorePointer(
        child: Transform.scale(
          scale: 0.96 + (1.42 - 0.96) * t,
          child: Opacity(
            opacity: (0.62 * (1 - t)).clamp(0.0, 1.0),
            child: DecoratedBox(
              decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: style.color)),
            ),
          ),
        ),
      ),
    );
  }

  Widget _mark(double s) {
    final Widget glyph = switch (visual) {
      OrbVisualState.listening => _equalizer(s, 0.78),
      OrbVisualState.speaking => _equalizer(s, 0.62),
      OrbVisualState.thinking => _orbit(s),
      _ => CustomPaint(size: const Size.square(19), painter: _GlyphPainter(visual)),
    };
    return AnimatedContainer(
      duration: const Duration(milliseconds: 180),
      width: 36,
      height: 36,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: style.mark),
        boxShadow: [BoxShadow(color: style.glow, blurRadius: 12, offset: const Offset(0, 4))],
      ),
      foregroundDecoration: hovered
          ? const BoxDecoration(shape: BoxShape.circle, color: Color(0x0FFFFFFF))
          : null,
      child: glyph,
    );
  }

  Widget _equalizer(double s, double period) {
    const bars = [(6.0, -0.4), (12.0, -0.15), (16.0, -0.55), (10.0, -0.3), (7.0, -0.05)];
    return SizedBox(
      height: 18,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (final (i, (h, delay)) in bars.indexed) ...[
            if (i > 0) const SizedBox(width: 2),
            Container(
              width: 2.2,
              height: h * (reduceMotion ? 1 : 0.35 + 0.65 * _alternate(s, period, delay)),
              decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(999)),
            ),
          ],
        ],
      ),
    );
  }

  /// Three dots circling (orb-orbit, one turn per 1.9 s).
  Widget _orbit(double s) {
    Widget dot(double opacity) => Opacity(
          opacity: opacity,
          child: Container(width: 3.5, height: 3.5, decoration: const BoxDecoration(color: Colors.white, shape: BoxShape.circle)),
        );
    return Transform.rotate(
      angle: reduceMotion ? 0 : (s / 1.9) * 2 * math.pi,
      child: SizedBox(
        width: 18,
        height: 18,
        child: Stack(
          children: [
            Positioned(left: 7, top: 0, child: dot(1)),
            Positioned(right: 1, bottom: 2, child: dot(0.78)),
            Positioned(left: 1, bottom: 2, child: dot(0.45)),
          ],
        ),
      ),
    );
  }
}

/// The orb's static glyphs, drawn from the 24×24 SVG paths in BarApp.tsx.
class _GlyphPainter extends CustomPainter {
  const _GlyphPainter(this.visual);

  final OrbVisualState visual;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 24, size.height / 24);
    final stroke = Paint()
      ..color = Colors.white
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    switch (visual) {
      case OrbVisualState.acting:
        canvas.drawPath(
          Path()
            ..moveTo(6.2, 4.6)
            ..lineTo(18.6, 10.8)
            ..relativeLineTo(-5.3, 1.6)
            ..relativeLineTo(-2.2, 5.2)
            ..close(),
          stroke,
        );
        canvas.drawPath(
          Path()
            ..moveTo(15.5, 15.5)
            ..relativeCubicTo(1.3, 0.4, 2.2, 1.3, 2.6, 2.6),
          Paint.from(stroke)..color = Colors.white.withValues(alpha: 0.55),
        );
      case OrbVisualState.approval:
      case OrbVisualState.error:
        canvas.drawLine(const Offset(12, 7.2), const Offset(12, 13.2), stroke);
        canvas.drawCircle(const Offset(12, 16.6), 1, Paint()..color = Colors.white);
      case OrbVisualState.offline:
        canvas.drawLine(const Offset(5, 5), const Offset(19, 19), stroke);
        canvas.drawPath(
          Path()
            ..moveTo(8.5, 8.5)
            ..arcToPoint(const Offset(8.5, 15.5), radius: const Radius.circular(5), clockwise: false)
            ..moveTo(15.5, 8.5)
            ..arcToPoint(const Offset(15.5, 15.5), radius: const Radius.circular(5)),
          stroke,
        );
      default:
        canvas.drawPath(
          Path()
            ..moveTo(7.5, 16.5)
            ..lineTo(16.5, 7.5)
            ..moveTo(9.5, 7.5)
            ..lineTo(16.5, 7.5)
            ..lineTo(16.5, 14.5),
          stroke,
        );
    }
  }

  @override
  bool shouldRepaint(_GlyphPainter oldDelegate) => oldDelegate.visual != visual;
}

class _MenuItem extends StatefulWidget {
  const _MenuItem({
    super.key,
    required this.focusNode,
    required this.icon,
    required this.label,
    required this.onPressed,
    this.kbd,
    this.danger = false,
  });

  final FocusNode focusNode;
  final IconData icon;
  final String label;
  final String? kbd;
  final bool danger;
  final VoidCallback onPressed;

  @override
  State<_MenuItem> createState() => _MenuItemState();
}

class _MenuItemState extends State<_MenuItem> {
  bool _hovered = false;
  bool _focused = false;

  @override
  Widget build(BuildContext context) {
    final active = _hovered || _focused;
    final foreground = widget.danger ? _danger : _text;
    final iconColor = widget.danger ? _danger : (active ? _blue : _muted);
    final background = active
        ? (widget.danger ? const Color(0x1AF87171) : const Color(0x1A7DD3FC))
        : Colors.transparent;
    return Semantics(
      button: true,
      label: widget.label,
      child: FocusableActionDetector(
        focusNode: widget.focusNode,
        mouseCursor: SystemMouseCursors.click,
        onShowHoverHighlight: (value) => setState(() => _hovered = value),
        onShowFocusHighlight: (value) => setState(() => _focused = value),
        actions: {
          ActivateIntent: CallbackAction<ActivateIntent>(onInvoke: (_) {
            widget.onPressed();
            return null;
          }),
        },
        child: GestureDetector(
          onTap: widget.onPressed,
          child: Container(
            height: 34,
            padding: const EdgeInsets.symmetric(horizontal: 9),
            decoration: BoxDecoration(color: background, borderRadius: BorderRadius.circular(8)),
            child: Row(
              children: [
                Icon(widget.icon, size: 15, color: iconColor),
                const SizedBox(width: 9),
                Expanded(
                  child: Text(
                    widget.label,
                    maxLines: 1,
                    softWrap: false,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12.5, color: foreground),
                  ),
                ),
                if (widget.kbd != null) ...[
                  const SizedBox(width: 8),
                  Text(
                    widget.kbd!,
                    style: const TextStyle(
                      fontSize: 9.5,
                      color: _muted,
                      fontFamily: 'Consolas',
                      fontFamilyFallback: ['Cascadia Mono', 'monospace'],
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
