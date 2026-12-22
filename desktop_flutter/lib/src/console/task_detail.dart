import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../desktop_actions.dart' as actions;
import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../paths.dart';
import '../run_model.dart';
import '../task_log.dart';
import '../theme.dart';
import '../ui/event_body.dart';
import '../ui/run_steps.dart';
import '../ui/widgets.dart';
import 'console_format.dart';
import 'console_widgets.dart';

// Port of desktop/src/renderer/TaskDetail.tsx.

class TaskDetailEvent {
  const TaskDetailEvent(this.event, {this.receivedAt, this.timeLabel});

  final RunEvent event;
  final int? receivedAt;
  final String? timeLabel;
}

class TaskDetailHeader {
  const TaskDetailHeader({
    required this.prompt,
    required this.status,
    required this.statusClass,
    this.duration,
    this.startedAt,
    this.runtime,
    this.policy,
    this.runId,
    this.taskId,
  });

  final String prompt;
  final String status;
  final String statusClass;
  final String? duration;
  final String? startedAt;
  final String? runtime;
  final String? policy;
  final String? runId;
  final String? taskId;
}

/// The frame to preview for the selected step: its own, else the closest
/// earlier one.
({StepFrame? frame, bool fromPrevious}) previewFrameForStep(
  List<RunStep> steps,
  String? selectedStepId,
  List<StepFrame> frames,
) {
  final index = steps.indexWhere((step) => step.id == selectedStepId);
  if (index >= 0) {
    if ((steps[index].frame?.path ?? '').isNotEmpty) {
      return (frame: steps[index].frame, fromPrevious: false);
    }
    for (var i = index - 1; i >= 0; i--) {
      if ((steps[i].frame?.path ?? '').isNotEmpty) {
        return (frame: steps[i].frame, fromPrevious: true);
      }
    }
    return (frame: null, fromPrevious: false);
  }
  return (frame: frames.isEmpty ? null : frames.last, fromPrevious: false);
}

/// Where a replayed click, scroll or drag landed, in the run's normalized
/// 0–1000 coordinates.
class ReplayTarget {
  const ReplayTarget({required this.x, required this.y, required this.label, this.toX, this.toY});

  final double x;
  final double y;
  final double? toX;
  final double? toY;
  final String label;
}

Map<String, dynamic>? _inputRecord(Object? input) {
  if (input is String) {
    try {
      final decoded = jsonDecode(input);
      return decoded is Map ? asJsonMap(decoded) : null;
    } on FormatException {
      return null;
    }
  }
  return input is Map ? asJsonMap(input) : null;
}

ReplayTarget? replayTargetForStep(RunStep? step, [DiveLocale locale = DiveLocale.en]) {
  if (step == null) return null;
  final name = step.toolName.trim().toLowerCase();
  if (name != 'click' && name != 'scroll' && name != 'drag') return null;
  final input = _inputRecord(step.input);
  if (input == null) return null;
  double? number(Object? value) => value is num && value.isFinite ? value.toDouble() : null;
  final label = describePlannedTool(name, step.input, locale);
  if (name == 'click' || name == 'scroll') {
    final x = number(input['x']);
    final y = number(input['y']);
    return x == null || y == null ? null : ReplayTarget(x: x, y: y, label: label);
  }
  final fromX = number(input['from_x']);
  final fromY = number(input['from_y']);
  final toX = number(input['to_x']);
  final toY = number(input['to_y']);
  if (fromX == null || fromY == null || toX == null || toY == null) return null;
  return ReplayTarget(x: fromX, y: fromY, toX: toX, toY: toY, label: label);
}

enum _CopyState { idle, copied, error }

/// Give it a key per task so its selection resets when the task changes.
class TaskDetail extends StatefulWidget {
  const TaskDetail({
    super.key,
    required this.header,
    required this.events,
    required this.dataDir,
    this.savedRunId,
    this.approvals,
    this.loading = false,
    this.emptyStepsText,
    this.autoScrollRaw = false,
    this.canReplay = false,
    this.onContinue,
  });

  final TaskDetailHeader header;
  final List<TaskDetailEvent> events;
  final String dataDir;
  final String? savedRunId;
  final Widget? approvals;
  final bool loading;
  /// Defaults to `task.emptySteps.default`.
  final String? emptyStepsText;
  final bool autoScrollRaw;

  /// Offers a dry-run replay: the steps are walked through on their frames
  /// and nothing is executed.
  final bool canReplay;

  /// Starts a session that carries on this one's conversation (fork addition).
  final VoidCallback? onContinue;

  @override
  State<TaskDetail> createState() => _TaskDetailState();
}

class _TaskDetailState extends State<TaskDetail> {
  String? _selectedStepId;
  String? _pinnedFramePath;
  final Set<String> _expandedSteps = {};
  bool _rawEventsOpen = false;
  bool _followStep = true;
  _CopyState _copy = _CopyState.idle;
  _CopyState _jsonl = _CopyState.idle;
  Timer? _copyTimer;
  Timer? _jsonlTimer;
  String? _actionError;
  final _rawScroll = ScrollController();
  bool _replayActive = false;
  bool _replayPaused = false;
  bool _replayDone = false;
  int _replayIndex = 0;
  Timer? _replayTimer;

  static const replayStepDuration = Duration(milliseconds: 900);

  @override
  void dispose() {
    _replayTimer?.cancel();
    _copyTimer?.cancel();
    _jsonlTimer?.cancel();
    _rawScroll.dispose();
    super.dispose();
  }

  RunProgress _progress() => buildRunProgress(
        [
          for (final item in widget.events)
            RunEventRecord(item.event, receivedAt: item.receivedAt),
        ],
        prompt: widget.header.prompt,
        locale: context.t.locale,
      );

  @override
  void didUpdateWidget(TaskDetail oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.autoScrollRaw &&
        _rawEventsOpen &&
        widget.events.length != oldWidget.events.length) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (_rawScroll.hasClients) _rawScroll.jumpTo(_rawScroll.position.maxScrollExtent);
      });
    }
  }

  void _scheduleReplay() {
    _replayTimer?.cancel();
    _replayTimer = null;
    if (!_replayActive || _replayPaused || _replayDone) return;
    _replayTimer = Timer(replayStepDuration, () {
      if (!mounted) return;
      final steps = _progress().steps;
      setState(() {
        if (_replayIndex + 1 >= steps.length) {
          _replayDone = true;
        } else {
          _replayIndex++;
          _selectStep(steps[_replayIndex].id);
        }
      });
      _scheduleReplay();
    });
  }

  void _selectStep(String id) {
    _followStep = false;
    _pinnedFramePath = null;
    _selectedStepId = id;
  }

  void _startReplay(RunProgress progress) {
    if (progress.steps.isEmpty || !widget.canReplay) return;
    setState(() {
      _replayActive = true;
      _replayPaused = false;
      _replayDone = false;
      _replayIndex = 0;
      _selectStep(progress.steps.first.id);
    });
    _scheduleReplay();
  }

  void _stopReplay() {
    _replayTimer?.cancel();
    _replayTimer = null;
    setState(() {
      _replayActive = false;
      _replayPaused = false;
      _replayDone = false;
      _replayIndex = 0;
    });
  }

  void _toggleReplayPause() {
    setState(() => _replayPaused = !_replayPaused);
    _scheduleReplay();
  }

  /// A replay moves on from the step the user picks.
  void _seekReplay(RunProgress progress, String stepId) {
    final index = progress.steps.indexWhere((step) => step.id == stepId);
    if (!_replayActive || index < 0) return;
    _replayIndex = index;
    _scheduleReplay();
  }

  Future<void> _copyLog(RunProgress progress) async {
    final h = widget.header;
    try {
      await actions.copyText(buildTaskLog(
        prompt: h.prompt,
        status: h.status,
        duration: h.duration,
        startedAt: h.startedAt,
        runtime: h.runtime,
        policy: h.policy,
        runId: h.runId,
        taskId: h.taskId,
        progress: progress,
        locale: context.t.locale,
      ));
      _copyTimer?.cancel();
      _copyTimer = Timer(const Duration(milliseconds: 1600), () {
        if (mounted) setState(() => _copy = _CopyState.idle);
      });
      if (mounted) {
        setState(() {
          _actionError = null;
          _copy = _CopyState.copied;
        });
      }
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _copy = _CopyState.error;
          _actionError = '$err';
        });
      }
    }
  }

  Future<void> _copyJsonl() async {
    try {
      await actions.copyText(buildEventsJsonl([for (final item in widget.events) item.event]));
      _jsonlTimer?.cancel();
      _jsonlTimer = Timer(const Duration(milliseconds: 1600), () {
        if (mounted) setState(() => _jsonl = _CopyState.idle);
      });
      if (mounted) {
        setState(() {
          _actionError = null;
          _jsonl = _CopyState.copied;
        });
      }
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _jsonl = _CopyState.error;
          _actionError = '$err';
        });
      }
    }
  }

  Future<void> _openFolder() async {
    final runId = widget.savedRunId;
    if (runId == null) return;
    try {
      await actions.revealRun(widget.dataDir, runId);
      if (mounted) setState(() => _actionError = null);
    } on Object catch (err) {
      if (mounted) setState(() => _actionError = '$err');
    }
  }

  @override
  Widget build(BuildContext context) {
    if (widget.loading) {
      return Center(child: EmptyState(context.t('taskDetail.loading')));
    }
    final progress = _progress();
    if (_followStep) {
      final preferred = progress.currentStep ?? progress.steps.lastOrNull;
      _selectedStepId = preferred?.id ?? _selectedStepId;
    }
    final selectedStep = progress.steps.where((s) => s.id == _selectedStepId).firstOrNull;
    final fallback = previewFrameForStep(progress.steps, _selectedStepId, progress.frames);
    final pinned = _pinnedFramePath == null
        ? null
        : progress.frames.where((f) => f.path == _pinnedFramePath).firstOrNull;
    final previewFrame = pinned ?? fallback.frame;
    final fromPrevious = pinned == null && fallback.fromPrevious;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _header(progress),
        if (_actionError != null) ...[
          const SizedBox(height: 12),
          ErrorBanner(localizeErrorMessage(_actionError, context.t.locale)),
        ],
        if (widget.approvals != null) ...[const SizedBox(height: 12), widget.approvals!],
        if (_replayActive) ...[const SizedBox(height: 12), _replayBanner(progress)],
        const SizedBox(height: 12),
        Expanded(
          child: LayoutBuilder(builder: (context, constraints) {
            final narrow = constraints.maxWidth < 760;
            final sideWidth = (constraints.maxWidth * 0.85 / 2.2).clamp(narrow ? 240.0 : 280.0, 1000.0);
            return Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Expanded(child: _stepsPanel(progress)),
                      const SizedBox(height: 12),
                      _rawEventsPanel(constraints.maxHeight),
                    ],
                  ),
                ),
                const SizedBox(width: 14),
                SizedBox(
                  width: sideWidth,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _previewPanel(progress, previewFrame, fromPrevious, selectedStep),
                      const SizedBox(height: 12),
                      Expanded(child: _planPanel(progress)),
                    ],
                  ),
                ),
              ],
            );
          }),
        ),
      ],
    );
  }

  Widget _header(RunProgress progress) {
    final t = context.t;
    final h = widget.header;
    final color = statusColor(h.statusClass);
    Widget chip(String label, String value) => Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            MetaLabel(label),
            const SizedBox(width: 5),
            Text(value, style: mono(size: 11, color: const Color(0xFFA9BCD8))),
          ],
        );
    final id = h.runId ?? h.taskId;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Wrap(
                spacing: 10,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  SelectableText(
                    h.prompt.isEmpty ? t('taskDetail.emptyTask') : h.prompt,
                    style: const TextStyle(
                      fontSize: 20,
                      height: 1.25,
                      fontWeight: FontWeight.w700,
                      letterSpacing: -0.2,
                      color: Color(0xFFF0F5FF),
                    ),
                  ),
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3),
                    decoration: BoxDecoration(
                      color: const Color(0xCC121E34),
                      border: Border.all(
                        color: h.statusClass == 'idle' ? DiveColors.panelBorder : color.withAlpha(0x70),
                      ),
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Text(
                      h.status.toUpperCase(),
                      style: TextStyle(
                        fontSize: 10,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 0.8,
                        color: color,
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 7),
              Wrap(
                spacing: 12,
                runSpacing: 6,
                children: [
                  if ((h.duration ?? '').isNotEmpty) chip(t('taskDetail.meta.duration'), h.duration!),
                  if ((h.startedAt ?? '').isNotEmpty) chip(t('taskDetail.meta.started'), h.startedAt!),
                  if ((h.runtime ?? '').isNotEmpty) chip(t('taskDetail.meta.model'), h.runtime!),
                  if ((h.policy ?? '').isNotEmpty) chip(t('taskDetail.meta.policy'), h.policy!),
                  if (id != null && id.isNotEmpty)
                    ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 220),
                      child: Text(
                        id,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: mono(size: 11, color: DiveColors.dim),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(width: 16),
        if (widget.onContinue != null) ...[
          Tooltip(
            message: t('taskDetail.action.continueTitle'),
            child: SmallButton(
              key: const ValueKey('continue-conversation'),
              label: t('taskDetail.action.continue'),
              onPressed: widget.onContinue,
            ),
          ),
          const SizedBox(width: 8),
        ],
        if (widget.canReplay && progress.steps.isNotEmpty && !_replayActive) ...[
          SmallButton(
            key: const ValueKey('replay-dry-run'),
            label: t('taskDetail.action.replayDryRun'),
            onPressed: () => _startReplay(progress),
          ),
          const SizedBox(width: 8),
        ],
        SmallButton(
          label: switch (_copy) {
            _CopyState.copied => t('taskDetail.action.copied'),
            _CopyState.error => t('taskDetail.action.copyFailed'),
            _CopyState.idle => t('taskDetail.action.copyLog'),
          },
          onPressed: () => _copyLog(progress),
        ),
        const SizedBox(width: 8),
        Tooltip(
          message: widget.savedRunId != null
              ? t('taskDetail.action.openFolderTitle')
              : t('taskDetail.action.openFolderDisabledTitle'),
          child: SmallButton(
            label: t('taskDetail.action.openFolder'),
            onPressed: widget.savedRunId != null ? _openFolder : null,
          ),
        ),
      ],
    );
  }

  Widget _stepsPanel(RunProgress progress) {
    final t = context.t;
    final count = progress.steps.length;
    return Panel(
      title: t('taskDetail.steps.title'),
      count: t(count == 1 ? 'taskDetail.steps.countOne' : 'taskDetail.steps.countMany', {'count': count}),
      child: ListView(
        padding: const EdgeInsets.all(10),
        children: [
          RunSteps(
            steps: progress.steps,
            selectedStepId: _selectedStepId,
            onSelectStep: (id) {
              setState(() => _selectStep(id));
              _seekReplay(progress, id);
            },
            expandedSteps: _expandedSteps,
            onToggleStep: (id) => setState(() {
              if (!_expandedSteps.remove(id)) _expandedSteps.add(id);
            }),
            emptyText: widget.emptyStepsText ?? t('task.emptySteps.default'),
          ),
          for (final notice in progress.notices)
            Container(
              margin: const EdgeInsets.only(top: 6),
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 7),
              decoration: BoxDecoration(
                color: const Color(0x593A2C0F),
                border: Border.all(color: const Color(0x4DFBBF24)),
                borderRadius: BorderRadius.circular(8),
              ),
              child: Text(notice.text, style: const TextStyle(fontSize: 11, color: Color(0xFFFDE68A))),
            ),
          if ((progress.summary ?? '').isNotEmpty)
            _outcome(t('taskDetail.summary'), progress.summary!, error: false),
          if ((progress.error ?? '').isNotEmpty)
            _outcome(t('taskDetail.error'), localizeSidecarMessage(progress.error!, t.locale), error: true),
        ],
      ),
    );
  }

  Widget _outcome(String label, String text, {required bool error}) {
    final fg = error ? const Color(0xFFFECACA) : const Color(0xFFD1FAE5);
    return Container(
      margin: const EdgeInsets.only(top: 10),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
      decoration: BoxDecoration(
        color: error ? const Color(0x387F1D1D) : const Color(0x33064E3B),
        border: Border.all(color: error ? const Color(0x59F87171) : const Color(0x4034D399)),
        borderRadius: BorderRadius.circular(9),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          MetaLabel(label, color: fg.withAlpha(0xBF)),
          const SizedBox(height: 3),
          SelectableText(text, style: TextStyle(fontSize: 11.5, height: 1.45, color: fg)),
        ],
      ),
    );
  }

  Widget _rawEventsPanel(double available) {
    final t = context.t;
    final events = widget.events;
    return Container(
      clipBehavior: Clip.antiAlias,
      constraints: BoxConstraints(maxHeight: available * 0.45),
      decoration: cardDecoration(),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          InkWell(
            onTap: () => setState(() => _rawEventsOpen = !_rawEventsOpen),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
              child: Row(
                children: [
                  Text(
                    '${_rawEventsOpen ? '▾' : '▸'}  ${t('taskDetail.rawEvents').toUpperCase()}',
                    style: const TextStyle(
                      color: DiveColors.header,
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                      letterSpacing: 0.72,
                    ),
                  ),
                  const Spacer(),
                  Text('${events.length}', style: mono(color: DiveColors.muted)),
                ],
              ),
            ),
          ),
          if (_rawEventsOpen) ...[
            Padding(
              padding: const EdgeInsets.fromLTRB(10, 0, 10, 0),
              child: Align(
                alignment: Alignment.centerRight,
                child: SmallButton(
                  label: switch (_jsonl) {
                    _CopyState.copied => t('taskDetail.copiedJsonl'),
                    _CopyState.error => t('taskDetail.action.copyFailed'),
                    _CopyState.idle => t('taskDetail.copyJsonl'),
                  },
                  onPressed: _copyJsonl,
                ),
              ),
            ),
            Flexible(
              child: events.isEmpty
                  ? EmptyState(t('taskDetail.rawEmpty'))
                  : ListView.builder(
                      controller: _rawScroll,
                      shrinkWrap: true,
                      padding: const EdgeInsets.all(10),
                      itemCount: events.length,
                      itemBuilder: (context, index) {
                        final item = events[index];
                        return Padding(
                          padding: const EdgeInsets.only(bottom: 6),
                          child: EventRow(
                            time: item.timeLabel ?? formatEventTime(item.event, context.t.locale),
                            event: item.event,
                          ),
                        );
                      },
                    ),
            ),
          ],
        ],
      ),
    );
  }

  Widget _previewPanel(
    RunProgress progress,
    StepFrame? frame,
    bool fromPrevious,
    RunStep? selectedStep,
  ) {
    final t = context.t;
    final count = frame == null
        ? t('taskDetail.preview.none')
        : t('taskDetail.preview.base', {
              'frameId': frame.frameId ?? t('taskDetail.preview.frameFallback'),
              'width': frame.width ?? '?',
              'height': frame.height ?? '?',
            }) +
            (fromPrevious ? t('taskDetail.preview.previousSuffix') : '');
    final recent =
        progress.frames.length > 12 ? progress.frames.sublist(progress.frames.length - 12) : progress.frames;
    final path = frame?.path;
    final Widget image;
    if (path == null) {
      image = EmptyState(
        selectedStep != null ? t('taskDetail.preview.noScreenCaptured') : t('taskDetail.preview.noFrameYet'),
      );
    } else if (!isInsideDir(path, widget.dataDir)) {
      image = EmptyState(t('taskDetail.preview.noImage'));
    } else {
      image = Image.file(
        File(path),
        key: ValueKey(path),
        fit: BoxFit.contain,
        width: double.infinity,
        height: double.infinity,
        gaplessPlayback: true,
        errorBuilder: (context, _, _) => Center(child: EmptyState(t('taskDetail.preview.noImage'))),
      );
    }
    return Panel(
      title: t('taskDetail.preview.title'),
      count: count,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          AspectRatio(
            aspectRatio: 16 / 10,
            child: ColoredBox(
              color: DiveColors.frameBg,
              child: Stack(
                fit: StackFit.expand,
                children: [
                  Center(child: image),
                  if (_replayActive && path != null && frame != null)
                    if (replayTargetForStep(selectedStep, t.locale) case final target?)
                      _ReplayTargetLayer(target: target, frame: frame),
                ],
              ),
            ),
          ),
          if (recent.isNotEmpty)
            Container(
              constraints: const BoxConstraints(maxHeight: 74),
              decoration: const BoxDecoration(
                border: Border(top: BorderSide(color: Color(0x8C223352))),
              ),
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(10, 8, 10, 10),
                child: Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    for (final item in recent)
                      SmallButton(
                        label: item.frameId ?? t('taskDetail.preview.frameFallback'),
                        active: item.path == frame?.path,
                        onPressed: () => setState(() {
                          _followStep = false;
                          _pinnedFramePath = item.path;
                          final step =
                              progress.steps.where((s) => s.frame?.path == item.path).firstOrNull;
                          if (step != null) {
                            _selectedStepId = step.id;
                            _seekReplay(progress, step.id);
                          }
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

  Widget _replayBanner(RunProgress progress) {
    final t = context.t;
    final count = progress.steps.length;
    final done = _replayDone;
    final copy = done
        ? t(count == 1 ? 'taskDetail.replay.doneOne' : 'taskDetail.replay.doneMany', {'count': count})
        : t('taskDetail.replay.progress', {'current': (_replayIndex + 1).clamp(1, count), 'total': count});
    final accent = done ? DiveColors.accent : const Color(0xFFC4B5FD);
    return Container(
      key: const ValueKey('replay-banner'),
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 8),
      decoration: BoxDecoration(
        color: done ? const Color(0x520D3434) : const Color(0x612E2052),
        border: Border.all(color: done ? const Color(0x665EEAD4) : const Color(0x66A78BFA)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Row(
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
            decoration: BoxDecoration(
              border: Border.all(color: accent.withAlpha(0x80)),
              borderRadius: BorderRadius.circular(999),
            ),
            child: Text(
              t('taskDetail.replay.badge').toUpperCase(),
              style: TextStyle(fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 0.7, color: accent),
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              copy,
              style: TextStyle(
                fontSize: 11.5,
                height: 1.4,
                color: done ? const Color(0xFFA7F3D0) : const Color(0xFFE4DCFF),
              ),
            ),
          ),
          if (!done) ...[
            SmallButton(
              key: const ValueKey('replay-pause'),
              label: _replayPaused ? t('taskDetail.replay.resume') : t('taskDetail.replay.pause'),
              onPressed: _toggleReplayPause,
            ),
            const SizedBox(width: 6),
          ],
          SmallButton(
            key: const ValueKey('replay-stop'),
            label: done ? t('taskDetail.replay.close') : t('taskDetail.replay.stop'),
            onPressed: _stopReplay,
          ),
        ],
      ),
    );
  }

  Widget _planPanel(RunProgress progress) {
    final t = context.t;
    final count = progress.plan.length;
    return Panel(
      title: t('taskDetail.plan.title'),
      count: t(count == 1 ? 'taskDetail.plan.stepsOne' : 'taskDetail.plan.stepsMany', {'count': count}),
      child: progress.plan.isEmpty
          ? EmptyState(t('taskDetail.plan.empty'))
          : ListView(
              padding: const EdgeInsets.fromLTRB(14, 12, 14, 14),
              children: [
                for (var i = 0; i < progress.plan.length; i++)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 7),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        SizedBox(
                          width: 18,
                          child: Text('${i + 1}.', style: mono(size: 12, color: DiveColors.accent)),
                        ),
                        Expanded(
                          child: Text(
                            progress.plan[i],
                            style: const TextStyle(fontSize: 12, color: DiveColors.body),
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
    );
  }
}

/// Rings on the frame where a replayed step acts, with its "Would …" label.
class _ReplayTargetLayer extends StatelessWidget {
  const _ReplayTargetLayer({required this.target, required this.frame});

  final ReplayTarget target;
  final StepFrame frame;

  @override
  Widget build(BuildContext context) {
    final frameWidth = frame.width;
    final frameHeight = frame.height;
    if (frameWidth == null || frameHeight == null || frameWidth <= 0 || frameHeight <= 0) {
      return const SizedBox.shrink();
    }
    return IgnorePointer(
      child: LayoutBuilder(builder: (context, constraints) {
        final boxWidth = constraints.maxWidth;
        final boxHeight = constraints.maxHeight;
        if (boxWidth <= 0 || boxHeight <= 0) return const SizedBox.shrink();
        // Where BoxFit.contain put the image.
        final scale = math.min(boxWidth / frameWidth, boxHeight / frameHeight);
        final width = frameWidth * scale;
        final height = frameHeight * scale;
        final left = (boxWidth - width) / 2;
        final top = (boxHeight - height) / 2;
        final x = left + target.x / 1000 * width;
        final y = top + target.y / 1000 * height;
        final toX = target.toX;
        final toY = target.toY;
        return ClipRect(
          child: Stack(
            children: [
              Positioned(left: x - 13, top: y - 13, child: const _ReplayRing(pulse: true)),
              if (toX != null && toY != null)
                Positioned(
                  left: left + toX / 1000 * width - 13,
                  top: top + toY / 1000 * height - 13,
                  child: const _ReplayRing(pulse: false),
                ),
              Positioned(
                left: math.max(8, math.min(x + 12, left + width - 120)),
                top: math.max(8, y + 12),
                child: Container(
                  constraints: const BoxConstraints(maxWidth: 160),
                  padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                  decoration: BoxDecoration(
                    color: const Color(0xEB120C26),
                    border: Border.all(color: const Color(0x8CA78BFA)),
                    borderRadius: BorderRadius.circular(6),
                  ),
                  child: Text(
                    target.label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 10,
                      fontWeight: FontWeight.w600,
                      height: 1.3,
                      color: Color(0xFFE9E2FF),
                    ),
                  ),
                ),
              ),
            ],
          ),
        );
      }),
    );
  }
}

class _ReplayRing extends StatefulWidget {
  const _ReplayRing({required this.pulse});

  final bool pulse;

  @override
  State<_ReplayRing> createState() => _ReplayRingState();
}

class _ReplayRingState extends State<_ReplayRing> with SingleTickerProviderStateMixin {
  late final AnimationController _pulse = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 550),
  );

  @override
  void initState() {
    super.initState();
    if (widget.pulse) unawaited(_pulse.repeat(reverse: true));
  }

  @override
  void dispose() {
    _pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final color = widget.pulse ? const Color(0xFFC4B5FD) : DiveColors.accent;
    final ring = Container(
      width: 26,
      height: 26,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        border: Border.all(color: color, width: 2),
        boxShadow: [
          BoxShadow(color: color.withAlpha(0x38), spreadRadius: 4),
          BoxShadow(color: color.withAlpha(0x8C), blurRadius: 18),
        ],
      ),
    );
    if (!widget.pulse) return ring;
    return AnimatedBuilder(
      animation: _pulse,
      builder: (context, child) {
        final t = Curves.easeInOut.transform(_pulse.value);
        return Opacity(
          opacity: 0.75 + 0.25 * t,
          child: Transform.scale(scale: 0.9 + 0.18 * t, child: child),
        );
      },
      child: ring,
    );
  }
}
