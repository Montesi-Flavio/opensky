import 'dart:convert';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../app_controller.dart';
import '../models.dart';
import '../theme.dart';
import 'event_body.dart';
import 'history_dialog.dart';
import 'settings_dialog.dart';
import 'widgets.dart';

/// Main window. Port of the layout in desktop/src/renderer/App.tsx.
class HomePage extends StatefulWidget {
  const HomePage({super.key, required this.controller});

  final AppController controller;

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  final _timelineScroll = ScrollController();
  int? _lastEntryId;

  AppController get _c => widget.controller;

  @override
  void initState() {
    super.initState();
    _c.addListener(_onControllerChanged);
  }

  @override
  void dispose() {
    _c.removeListener(_onControllerChanged);
    _timelineScroll.dispose();
    super.dispose();
  }

  void _onControllerChanged() {
    final lastId = _c.timeline.isEmpty ? null : _c.timeline.last.id;
    if (lastId == _lastEntryId) {
      return;
    }
    _lastEntryId = lastId;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_timelineScroll.hasClients) {
        _timelineScroll.animateTo(
          _timelineScroll.position.maxScrollExtent,
          duration: const Duration(milliseconds: 200),
          curve: Curves.easeOut,
        );
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Stack(
        children: [
          const Positioned.fill(child: _Backdrop()),
          ListenableBuilder(
            listenable: _c,
            builder: (context, _) => Padding(
              padding: const EdgeInsets.fromLTRB(20, 18, 20, 20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  _TopBar(controller: _c),
                  const SizedBox(height: 16),
                  Expanded(
                    child: LayoutBuilder(builder: (context, constraints) {
                      const gap = 16.0;
                      final rightWidth = math.max(300.0, (constraints.maxWidth - gap) * 0.85 / 2.2);
                      return Row(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Expanded(child: _leftColumn()),
                          const SizedBox(width: gap),
                          SizedBox(width: rightWidth, child: _rightColumn()),
                        ],
                      );
                    }),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _leftColumn() {
    final approvals = _c.approvals.values.toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _CommandCard(controller: _c),
        if (approvals.isNotEmpty) ...[
          const SizedBox(height: 14),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 340),
            child: SingleChildScrollView(
              child: Column(
                children: [
                  for (final approval in approvals)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 10),
                      child: _ApprovalCard(controller: _c, approval: approval),
                    ),
                ],
              ),
            ),
          ),
        ],
        const SizedBox(height: 14),
        Expanded(
          child: Panel(
            title: 'Timeline',
            count: '${_c.timeline.length} events',
            child: _c.timeline.isEmpty
                ? const Align(
                    alignment: Alignment.topCenter,
                    child: EmptyState(
                      'Submit a task to watch the harness plan, observe, act, and review.',
                    ),
                  )
                : Scrollbar(
                    controller: _timelineScroll,
                    child: ListView.separated(
                      controller: _timelineScroll,
                      padding: const EdgeInsets.all(10),
                      itemCount: _c.timeline.length,
                      separatorBuilder: (_, _) => const SizedBox(height: 6),
                      itemBuilder: (context, index) => EventRow(time: _c.timeline[index].time, event: _c.timeline[index].event),
                    ),
                  ),
          ),
        ),
      ],
    );
  }

  Widget _rightColumn() {
    final meta = _c.frameMeta;
    final frameFile = _c.latestFrameFile;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Panel(
          title: 'Latest frame',
          count: meta?.frameId != null
              ? '${meta!.frameId} · ${meta.width ?? '?'}×${meta.height ?? '?'}'
              : 'none',
          child: AspectRatio(
            aspectRatio: 16 / 10,
            child: ColoredBox(
              color: DiveColors.frameBg,
              child: Center(
                child: frameFile == null
                    ? EmptyState(
                        _c.latestFramePath == null
                            ? 'No observation frame yet.'
                            : 'Frame is outside the data directory.',
                      )
                    : Image.file(
                        frameFile,
                        key: ValueKey(frameFile.path),
                        fit: BoxFit.contain,
                        width: double.infinity,
                        height: double.infinity,
                        gaplessPlayback: true,
                        semanticLabel: 'latest observation frame',
                        frameBuilder: (context, child, frame, loadedSync) =>
                            frame == null && !loadedSync ? const EmptyState('Loading frame…') : child,
                        errorBuilder: (context, _, _) => const EmptyState('Frame unavailable.'),
                      ),
              ),
            ),
          ),
        ),
        const SizedBox(height: 14),
        Flexible(
          child: Panel(
            title: 'Plan',
            count: '${_c.plan.length} steps',
            child: _c.plan.isEmpty
                ? const EmptyState('The agent has not published a plan.')
                : ListView.separated(
                    shrinkWrap: true,
                    padding: const EdgeInsets.fromLTRB(14, 12, 14, 14),
                    itemCount: _c.plan.length,
                    separatorBuilder: (_, _) => const SizedBox(height: 7),
                    itemBuilder: (context, index) => Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        SizedBox(
                          width: 22,
                          child: Text('${index + 1}.', style: mono(size: 12, color: DiveColors.accent)),
                        ),
                        Expanded(
                          child: Text(
                            _c.plan[index],
                            style: const TextStyle(color: DiveColors.body, fontSize: 12),
                          ),
                        ),
                      ],
                    ),
                  ),
          ),
        ),
        const SizedBox(height: 14),
        Panel(
          title: 'Runtime',
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
            child: Column(
              children: [
                _infoRow('task', _c.activeTaskId ?? '—'),
                _infoRow('state', _c.taskState.name),
                _infoRow('voice', _c.voiceState.name),
                _infoRow('sidecar', _c.sidecarAlive ? 'online' : 'offline'),
                _infoRow('version', _c.config?.version ?? '—'),
                _modelCheckRow(),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _modelCheckRow() {
    final check = _c.modelCheck;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SizedBox(
          width: 102,
          child: Text('model', style: TextStyle(color: DiveColors.muted, fontSize: 12)),
        ),
        Expanded(
          child: Wrap(
            spacing: 8,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              SmallButton(
                label: _c.checkingModel ? 'Checking…' : 'Check model',
                onPressed: _c.sidecarAlive && !_c.checkingModel ? _c.checkModel : null,
              ),
              if (check != null)
                Tooltip(
                  message: check.detail ?? '',
                  child: Text(
                    check.label,
                    style: mono(size: 10, color: check.healthy ? DiveColors.green : DiveColors.red),
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _infoRow(String label, String value, {bool last = false}) {
    return Padding(
      padding: EdgeInsets.only(bottom: last ? 0 : 8),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 102,
            child: Text(label, style: const TextStyle(color: DiveColors.muted, fontSize: 12)),
          ),
          Expanded(child: SelectableText(value, style: mono(color: DiveColors.value))),
        ],
      ),
    );
  }
}

class _Backdrop extends StatelessWidget {
  const _Backdrop();

  @override
  Widget build(BuildContext context) {
    return const DecoratedBox(
      decoration: BoxDecoration(color: DiveColors.bg),
      child: Stack(
        fit: StackFit.expand,
        children: [
          DecoratedBox(
            decoration: BoxDecoration(
              gradient: RadialGradient(
                center: Alignment(-0.76, -1),
                radius: 0.5,
                colors: [Color(0x292DD4BF), Color(0x002DD4BF)],
              ),
            ),
          ),
          DecoratedBox(
            decoration: BoxDecoration(
              gradient: RadialGradient(
                center: Alignment(0.9, -0.9),
                radius: 0.48,
                colors: [Color(0x246366F1), Color(0x006366F1)],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.controller});

  final AppController controller;

  @override
  Widget build(BuildContext context) {
    final c = controller;
    final (Color stateColor, Color stateBorder) = switch (c.taskState) {
      SidecarState.planning || SidecarState.executing => (DiveColors.accent, const Color(0x665EEAD4)),
      SidecarState.reviewing => (DiveColors.amber, const Color(0x73FBBF24)),
      SidecarState.done => (DiveColors.green, const Color(0x6634D399)),
      SidecarState.error => (DiveColors.red, const Color(0x73F87171)),
      _ => (DiveColors.muted, DiveColors.panelBorder),
    };
    return Row(
      children: [
        Container(
          width: 38,
          height: 38,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            gradient: const LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [DiveColors.accent, Color(0xFFA7F3D0)],
            ),
            boxShadow: const [
              BoxShadow(color: Color(0x402DD4BF), blurRadius: 24, offset: Offset(0, 8)),
            ],
          ),
          child: const Text(
            '↗',
            style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700, color: Color(0xFF052E2B)),
          ),
        ),
        const SizedBox(width: 12),
        const Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              'iCode Dive',
              style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700, letterSpacing: 0.18),
            ),
            Text(
              'COMPUTER-USE RUNTIME',
              style: TextStyle(fontSize: 11, color: DiveColors.muted, letterSpacing: 1.3),
            ),
          ],
        ),
        const SizedBox(width: 16),
        const Spacer(),
        SmallButton(
          label: 'History',
          onPressed: c.sidecarAlive ? () => showHistoryDialog(context, c) : null,
        ),
        const SizedBox(width: 10),
        SmallButton(label: 'Settings', onPressed: () => showSettingsDialog(context, c)),
        const SizedBox(width: 10),
        if (c.voiceState != VoiceState.idle) ...[
          c.voiceState == VoiceState.processing
              ? const Pill(
                  label: 'transcribing',
                  color: DiveColors.amber,
                  border: Color(0x73FBBF24),
                  uppercase: true,
                )
              : const Pill(
                  label: 'listening',
                  color: DiveColors.accent,
                  border: Color(0x665EEAD4),
                  uppercase: true,
                ),
          const SizedBox(width: 10),
        ],
        Pill(label: c.taskState.name, color: stateColor, border: stateBorder, uppercase: true),
        const SizedBox(width: 10),
        Flexible(
          child: Pill(
            label: c.sidecarMessage,
            leading: Container(
              width: 7,
              height: 7,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: c.sidecarAlive ? DiveColors.green : DiveColors.red,
                boxShadow: c.sidecarAlive
                    ? const [BoxShadow(color: Color(0xCC34D399), blurRadius: 8)]
                    : null,
              ),
            ),
          ),
        ),
      ],
    );
  }
}

class _CommandCard extends StatelessWidget {
  const _CommandCard({required this.controller});

  final AppController controller;

  @override
  Widget build(BuildContext context) {
    final c = controller;
    final config = c.config;
    final inputEnabled = c.sidecarAlive && !c.isRunning;
    final micKind = switch (c.voiceState) {
      VoiceState.listening => DiveButtonKind.micListening,
      VoiceState.processing => DiveButtonKind.micProcessing,
      VoiceState.idle => DiveButtonKind.mic,
    };
    final micLabel = switch (c.voiceState) {
      VoiceState.processing => 'Transcribing…',
      VoiceState.listening => '● Listening…',
      VoiceState.idle => 'Hold to talk',
    };

    return Container(
      padding: const EdgeInsets.all(14),
      decoration: cardDecoration(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Opacity(
                  opacity: inputEnabled ? 1 : 0.55,
                  child: TextField(
                    controller: c.inputController,
                    enabled: inputEnabled,
                    autofocus: true,
                    onSubmitted: (_) => c.submitInput(),
                    style: const TextStyle(color: DiveColors.text, fontSize: 14),
                    decoration: InputDecoration(
                      isDense: true,
                      hintText: 'Tell iCode Dive what to do on your desktop…',
                      hintStyle: const TextStyle(color: DiveColors.dim, fontSize: 14),
                      filled: true,
                      fillColor: DiveColors.inputBg,
                      contentPadding: const EdgeInsets.symmetric(horizontal: 13, vertical: 13),
                      border: _inputBorder(DiveColors.inputBorder),
                      enabledBorder: _inputBorder(DiveColors.inputBorder),
                      disabledBorder: _inputBorder(DiveColors.inputBorder),
                      focusedBorder: _inputBorder(DiveColors.accentStrong),
                    ),
                  ),
                ),
              ),
              const SizedBox(width: 8),
              DiveButton(
                label: micLabel,
                kind: micKind,
                tooltip: 'Hold to talk (Ctrl+Shift+Space)',
                enabled: c.sidecarAlive &&
                    !c.isRunning &&
                    !c.submitting &&
                    c.voiceState != VoiceState.processing,
                onPressStart: c.micPressed,
                onPressEnd: c.micReleased,
                onPressCancel: c.micCanceled,
              ),
              const SizedBox(width: 8),
              ValueListenableBuilder(
                valueListenable: c.inputController,
                builder: (context, value, _) => DiveButton(
                  label: c.submitting ? 'Sending…' : 'Run',
                  kind: DiveButtonKind.primary,
                  enabled: c.sidecarAlive &&
                      !c.isRunning &&
                      !c.submitting &&
                      value.text.trim().isNotEmpty,
                  onPressed: c.submitInput,
                ),
              ),
              const SizedBox(width: 8),
              DiveButton(
                label: 'Stop',
                kind: DiveButtonKind.stop,
                enabled: c.sidecarAlive && c.isRunning,
                onPressed: c.stopTask,
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 12,
            runSpacing: 4,
            children: [
              for (final item in config == null
                  ? const ['waiting for sidecar config…']
                  : [
                      'model: ${config.model}',
                      'mode: ${config.mode}',
                      'policy: ${config.policy ?? 'review'}',
                      'bridge: ${config.bridge ?? 'auto'}',
                      'stt: ${config.sttProvider ?? 'mock'}'
                          '${config.sttModel != null && config.sttModel!.isNotEmpty ? ' / ${config.sttModel}' : ''}',
                    ])
                Text(item, style: mono(color: DiveColors.muted)),
            ],
          ),
          if (c.error != null) ...[
            const SizedBox(height: 10),
            ErrorBanner(c.error!),
          ],
          if (!c.sidecarAlive) ...[
            const SizedBox(height: 10),
            ErrorBanner(
              '${c.sidecarMessage}. Ensure the sidecar binary exists at '
              'sidecar/bin/icode-dive-sidecar.exe.',
            ),
          ],
        ],
      ),
    );
  }

  static OutlineInputBorder _inputBorder(Color color) => OutlineInputBorder(
        borderRadius: BorderRadius.circular(11),
        borderSide: BorderSide(color: color),
      );
}

class _ApprovalCard extends StatelessWidget {
  const _ApprovalCard({required this.controller, required this.approval});

  final AppController controller;
  final RunEvent approval;

  @override
  Widget build(BuildContext context) {
    final requestId = approval.requestId ?? '';
    final busy = controller.confirming.contains(requestId);
    final reason = approval.reason;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: cardDecoration(
        border: const Color(0x73FBBF24),
        gradient: const LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [Color(0xEB3A2C0F), Color(0xF01C180F)],
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                decoration: BoxDecoration(
                  color: DiveColors.amber,
                  borderRadius: BorderRadius.circular(999),
                ),
                child: const Text(
                  'REVIEW REQUIRED',
                  style: TextStyle(
                    color: Color(0xFF451A03),
                    fontSize: 10,
                    fontWeight: FontWeight.w800,
                    letterSpacing: 1,
                  ),
                ),
              ),
              const SizedBox(width: 10),
              Text(
                approval.name ?? '',
                style: mono(size: 12, color: DiveColors.accent, weight: FontWeight.w600),
              ),
            ],
          ),
          const SizedBox(height: 8),
          if (reason != null && reason.isNotEmpty) ...[
            Text(reason, style: const TextStyle(color: Color(0xFFFDE68A), fontSize: 12)),
            const SizedBox(height: 8),
          ],
          Container(
            constraints: const BoxConstraints(maxHeight: 120),
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: const Color(0x4D000000),
              borderRadius: BorderRadius.circular(10),
            ),
            child: SingleChildScrollView(
              child: SelectableText(
                const JsonEncoder.withIndent('  ').convert(approval.input ?? const {}),
                style: mono(color: const Color(0xFFFEF3C7)),
              ),
            ),
          ),
          const SizedBox(height: 10),
          Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: [
              DiveButton(
                label: 'Allow',
                kind: DiveButtonKind.primary,
                enabled: !busy && requestId.isNotEmpty,
                onPressed: () => controller.confirm(requestId, true),
              ),
              const SizedBox(width: 8),
              DiveButton(
                label: 'Deny',
                kind: DiveButtonKind.stop,
                enabled: !busy && requestId.isNotEmpty,
                onPressed: () => controller.confirm(requestId, false),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
