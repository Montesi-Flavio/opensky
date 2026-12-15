import 'dart:io';

import 'package:material_ui/material_ui.dart';

import '../app_controller.dart';
import '../models.dart';
import '../paths.dart';
import '../run_model.dart';
import '../theme.dart';
import 'event_body.dart';
import 'run_steps.dart';
import 'widgets.dart';

Future<void> showHistoryDialog(BuildContext context, AppController controller) {
  return showDialog<void>(
    context: context,
    barrierColor: const Color(0xB803070F),
    builder: (_) => HistoryDialog(controller: controller),
  );
}

String _two(int value) => value.toString().padLeft(2, '0');

String formatHistoryTime(String? value) {
  if (value == null || value.isEmpty) return '—';
  final date = DateTime.tryParse(value)?.toLocal();
  if (date == null) return value;
  return '${date.year}-${_two(date.month)}-${_two(date.day)} '
      '${_two(date.hour)}:${_two(date.minute)}:${_two(date.second)}';
}

String _eventTime(RunEvent event) {
  final date = DateTime.tryParse(event.timestamp ?? '')?.toLocal();
  if (date == null) return '—';
  return '${_two(date.hour)}:${_two(date.minute)}:${_two(date.second)}';
}

String formatRunDuration(RunMeta meta) {
  final duration = meta.duration;
  if (duration == null) return '—';
  final ms = duration.inMilliseconds;
  return ms >= 1000 ? '${(ms / 1000).toStringAsFixed(1)}s' : '${ms}ms';
}

/// Label and color of a run's outcome, as in the Electron History modal.
(String, Color) runStatus(RunMeta meta) {
  final reason = meta.finishReason;
  return switch (reason) {
    'done' => ('done', DiveColors.green),
    'stopped' => ('stopped', DiveColors.amber),
    null || '' => ('incomplete', DiveColors.red),
    _ => (reason, DiveColors.red),
  };
}

/// Port of desktop/src/renderer/HistoryModal.tsx.
class HistoryDialog extends StatefulWidget {
  const HistoryDialog({super.key, required this.controller});

  final AppController controller;

  @override
  State<HistoryDialog> createState() => _HistoryDialogState();
}

class _HistoryDialogState extends State<HistoryDialog> {
  List<RunMeta> _runs = const [];
  String? _selectedRunId;
  RunDetail? _detail;
  RunProgress? _progress;
  String? _framePath;
  bool _loading = false;
  bool _loadingDetail = false;
  String? _error;
  bool _confirmClear = false;
  bool _clearing = false;
  String? _selectedStepId;
  final Set<String> _expandedSteps = {};
  bool _rawEventsOpen = false;
  int _detailRequest = 0;

  AppController get _c => widget.controller;

  @override
  void initState() {
    super.initState();
    _loadRuns(selectFirst: true);
  }

  Future<void> _loadRuns({required bool selectFirst}) async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final runs = await _c.requireClient().listRuns(limit: 100);
      if (!mounted) return;
      setState(() => _runs = runs);
      if (selectFirst && runs.isNotEmpty) {
        await _select(runs.first.runId);
      } else if (runs.isEmpty) {
        setState(() {
          _selectedRunId = null;
          _detail = null;
          _progress = null;
        });
      }
    } on Object catch (err) {
      if (mounted) setState(() => _error = '$err');
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _select(String runId) async {
    final request = ++_detailRequest;
    setState(() {
      _selectedRunId = runId;
      _loadingDetail = true;
      _error = null;
      _detail = null;
      _progress = null;
      _framePath = null;
      _selectedStepId = null;
      _expandedSteps.clear();
      _rawEventsOpen = false;
    });
    try {
      final detail = await _c.requireClient().getRun(runId);
      if (!mounted || request != _detailRequest) return;
      final progress = buildRunProgress(
        [for (final event in detail.events) RunEventRecord(event)],
        prompt: detail.meta.text,
      );
      final frames = detail.events.where((e) => e.type == 'frame' && (e.path ?? '').isNotEmpty);
      setState(() {
        _detail = detail;
        _progress = progress;
        _framePath = frames.isEmpty ? null : frames.last.path;
        _selectedStepId = progress.steps.isEmpty ? null : progress.steps.last.id;
      });
    } on Object catch (err) {
      if (mounted && request == _detailRequest) setState(() => _error = '$err');
    } finally {
      if (mounted && request == _detailRequest) setState(() => _loadingDetail = false);
    }
  }

  Future<void> _clear() async {
    setState(() {
      _clearing = true;
      _error = null;
    });
    try {
      await _c.requireClient().clearRuns();
      if (!mounted) return;
      setState(() {
        _confirmClear = false;
        _selectedRunId = null;
        _detail = null;
        _progress = null;
        _framePath = null;
      });
      await _loadRuns(selectFirst: false);
    } on Object catch (err) {
      if (mounted) setState(() => _error = '$err');
    } finally {
      if (mounted) setState(() => _clearing = false);
    }
  }

  void _selectStep(String stepId) {
    final steps = _progress?.steps ?? const <RunStep>[];
    final index = steps.indexWhere((step) => step.id == stepId);
    String? path;
    for (var i = index; i >= 0; i--) {
      final candidate = steps[i].frame?.path;
      if (candidate != null && candidate.isNotEmpty) {
        path = candidate;
        break;
      }
    }
    setState(() {
      _selectedStepId = stepId;
      if (path != null) _framePath = path;
    });
  }

  void _selectFrame(String path) {
    final steps = _progress?.steps ?? const <RunStep>[];
    final step = steps.where((item) => item.frame?.path == path).firstOrNull;
    setState(() {
      _framePath = path;
      if (step != null) _selectedStepId = step.id;
    });
  }

  @override
  Widget build(BuildContext context) {
    return DiveDialog(
      title: 'History',
      subtitle: 'Stored locally in your iCode Dive data directory',
      maxWidth: 1040,
      height: 720,
      actions: [
        if (_confirmClear) ...[
          SmallButton(
            label: _clearing ? 'Clearing…' : 'Confirm clear',
            danger: true,
            onPressed: _clearing ? null : _clear,
          ),
          SmallButton(
            label: 'Cancel',
            onPressed: _clearing ? null : () => setState(() => _confirmClear = false),
          ),
        ] else
          SmallButton(
            label: 'Clear history',
            onPressed: _runs.isEmpty || _loading ? null : () => setState(() => _confirmClear = true),
          ),
        SmallButton(label: 'Close', onPressed: () => Navigator.of(context).pop()),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (_error != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(14, 10, 14, 0),
              child: ErrorBanner(_error!),
            ),
          Expanded(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Container(
                  width: 290,
                  decoration: const BoxDecoration(
                    border: Border(right: BorderSide(color: Color(0xCC223352))),
                  ),
                  child: _runList(),
                ),
                Expanded(child: _detailPane()),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _runList() {
    if (_loading && _runs.isEmpty) return const EmptyState('Loading history…');
    if (_runs.isEmpty) return const EmptyState('No task history yet.');
    return ListView.separated(
      padding: const EdgeInsets.all(10),
      itemCount: _runs.length,
      separatorBuilder: (_, _) => const SizedBox(height: 8),
      itemBuilder: (context, index) {
        final run = _runs[index];
        final (label, color) = runStatus(run);
        final selected = run.runId == _selectedRunId;
        return InkWell(
          onTap: () => _select(run.runId),
          borderRadius: BorderRadius.circular(10),
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
            decoration: BoxDecoration(
              color: selected ? const Color(0x990E2C36) : const Color(0xB30D1627),
              border: Border.all(color: selected ? DiveColors.accentStrong : const Color(0xA6223352)),
              borderRadius: BorderRadius.circular(10),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                      decoration: BoxDecoration(
                        border: Border.all(color: color.withAlpha(0x73)),
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: Text(
                        label.toUpperCase(),
                        style: TextStyle(
                          color: color,
                          fontSize: 10,
                          fontWeight: FontWeight.w700,
                          letterSpacing: 0.6,
                        ),
                      ),
                    ),
                    const Spacer(),
                    Text(formatRunDuration(run), style: mono(size: 10, color: DiveColors.muted)),
                  ],
                ),
                const SizedBox(height: 5),
                Text(
                  run.text.isEmpty ? '(empty task)' : run.text,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(color: DiveColors.body, fontSize: 12),
                ),
                const SizedBox(height: 5),
                Text(formatHistoryTime(run.startedAt), style: mono(size: 10, color: DiveColors.dim)),
              ],
            ),
          ),
        );
      },
    );
  }

  Widget _detailPane() {
    final detail = _detail;
    if (_loadingDetail) return const EmptyState('Loading run…');
    if (detail == null) return const EmptyState('Select a task to inspect its timeline.');
    final meta = detail.meta;
    final progress = _progress;
    final frameEvents = detail.events.where((e) => e.type == 'frame' && (e.path ?? '').isNotEmpty).toList();
    final recentFrames = frameEvents.length > 12 ? frameEvents.sublist(frameEvents.length - 12) : frameEvents;

    return ListView(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      children: [
        _box(Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SelectableText(
              meta.text,
              style: const TextStyle(color: DiveColors.text, fontSize: 13, fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 8),
            _metaRow('run', meta.runId),
            _metaRow('task', meta.taskId),
            _metaRow('status', '${meta.finishReason ?? '—'} · ${formatRunDuration(meta)}'),
            _metaRow('started', formatHistoryTime(meta.startedAt)),
            _metaRow('model', '${meta.mode ?? '—'} / ${meta.model ?? '—'}'),
            if ((meta.summary ?? '').isNotEmpty) _metaRow('summary', meta.summary!, plain: true),
            if ((meta.error ?? '').isNotEmpty) _metaRow('error', meta.error!, color: DiveColors.red),
          ],
        )),
        if (progress != null && progress.steps.isNotEmpty) ...[
          const SizedBox(height: 10),
          Row(
            children: [
              const Text(
                'STEPS',
                style: TextStyle(
                  color: DiveColors.header,
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                  letterSpacing: 0.72,
                ),
              ),
              const Spacer(),
              Text('${progress.steps.length} steps', style: mono(color: DiveColors.muted)),
            ],
          ),
          const SizedBox(height: 8),
          RunSteps(
            steps: progress.steps,
            selectedStepId: _selectedStepId,
            onSelectStep: _selectStep,
            expandedSteps: _expandedSteps,
            onToggleStep: (id) => setState(() {
              if (!_expandedSteps.remove(id)) _expandedSteps.add(id);
            }),
            emptyText: 'No readable steps in this run.',
          ),
          for (final notice in progress.notices)
            Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: Text(
                notice.text,
                style: TextStyle(
                  color: notice.kind == 'guard' ? DiveColors.red : DiveColors.muted,
                  fontSize: 11,
                ),
              ),
            ),
        ],
        if (recentFrames.isNotEmpty) ...[
          const SizedBox(height: 10),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final frame in recentFrames)
                SmallButton(
                  label: frame.frameId ?? 'frame',
                  active: frame.path == _framePath,
                  onPressed: () => _selectFrame(frame.path!),
                ),
            ],
          ),
          const SizedBox(height: 8),
          Container(
            height: 190,
            clipBehavior: Clip.antiAlias,
            decoration: BoxDecoration(
              color: DiveColors.frameBg,
              border: Border.all(color: const Color(0xB3223352)),
              borderRadius: BorderRadius.circular(10),
            ),
            child: _framePreview(),
          ),
        ],
        const SizedBox(height: 10),
        InkWell(
          onTap: () => setState(() => _rawEventsOpen = !_rawEventsOpen),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Row(
              children: [
                Text(
                  '${_rawEventsOpen ? '▾' : '▸'} RAW EVENTS',
                  style: const TextStyle(
                    color: DiveColors.header,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 0.72,
                  ),
                ),
                const Spacer(),
                Text('${detail.events.length}', style: mono(color: DiveColors.muted)),
              ],
            ),
          ),
        ),
        if (_rawEventsOpen)
          for (final event in detail.events)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: EventRow(time: _eventTime(event), event: event),
            ),
      ],
    );
  }

  Widget _framePreview() {
    final path = _framePath;
    if (path == null || !isInsideDir(path, _c.dataDir)) {
      return const Center(child: EmptyState('No frame image available.'));
    }
    return Image.file(
      File(path),
      key: ValueKey(path),
      fit: BoxFit.contain,
      width: double.infinity,
      height: double.infinity,
      gaplessPlayback: true,
      errorBuilder: (context, _, _) => const Center(child: EmptyState('No frame image available.')),
    );
  }

  Widget _box(Widget child) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: const Color(0x8C0B1425),
          border: Border.all(color: const Color(0xB3223352)),
          borderRadius: BorderRadius.circular(10),
        ),
        child: child,
      );

  Widget _metaRow(String label, String value, {bool plain = false, Color? color}) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 76,
            child: Text(label, style: const TextStyle(color: DiveColors.muted, fontSize: 11)),
          ),
          Expanded(
            child: SelectableText(
              value,
              style: plain || color != null
                  ? TextStyle(color: color ?? DiveColors.body, fontSize: 11)
                  : mono(color: DiveColors.monoText),
            ),
          ),
        ],
      ),
    );
  }
}
