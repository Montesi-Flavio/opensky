import 'dart:convert';

import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../run_model.dart';
import '../theme.dart';
import 'event_body.dart';
import 'widgets.dart';

/// Readable step list. Port of desktop/src/renderer/RunSteps.tsx.
class RunSteps extends StatelessWidget {
  const RunSteps({
    super.key,
    required this.steps,
    this.selectedStepId,
    this.onSelectStep,
    this.expandedSteps = const {},
    this.onToggleStep,
    this.emptyText,
  });

  final List<RunStep> steps;
  final String? selectedStepId;
  final ValueChanged<String>? onSelectStep;
  final Set<String> expandedSteps;
  final ValueChanged<String>? onToggleStep;
  /// Defaults to `runSteps.empty`.
  final String? emptyText;

  @override
  Widget build(BuildContext context) {
    if (steps.isEmpty) {
      return EmptyState(emptyText ?? context.t('runSteps.empty'));
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final step in steps)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: _StepItem(
              step: step,
              selected: step.id == selectedStepId,
              expanded: expandedSteps.contains(step.id),
              onSelect: onSelectStep == null ? null : () => onSelectStep!(step.id),
              onToggle: onToggleStep == null ? null : () => onToggleStep!(step.id),
            ),
          ),
      ],
    );
  }
}

String _glyph(StepStatus status) => switch (status) {
      StepStatus.active => '●',
      StepStatus.waiting => '◷',
      StepStatus.planned => '◇',
      StepStatus.done => '✓',
      StepStatus.failed => '✕',
      StepStatus.denied => '⊘',
      StepStatus.stopped => '■',
    };

Color _glyphColor(StepStatus status) => switch (status) {
      StepStatus.active => DiveColors.accent,
      StepStatus.waiting || StepStatus.denied => DiveColors.amber,
      StepStatus.planned => _plannedColor,
      StepStatus.done => DiveColors.green,
      StepStatus.failed => DiveColors.red,
      StepStatus.stopped => DiveColors.muted,
    };

const _plannedColor = Color(0xFFC4B5FD);

String _approvalStateLabel(String state, Translator t) => switch (state) {
      'pending' => t('status.run.pending'),
      'allowed' => t('status.run.allowed'),
      'denied' => t('status.run.denied'),
      _ => state,
    };

Color _borderColor(StepStatus status, bool selected) {
  if (selected) return DiveColors.accentStrong;
  return switch (status) {
    StepStatus.active => const Color(0x595EEAD4),
    StepStatus.waiting => const Color(0x73FBBF24),
    StepStatus.failed => const Color(0x73F87171),
    StepStatus.denied => const Color(0x66FBBF24),
    StepStatus.planned => const Color(0x66A78BFA),
    _ => const Color(0x99223352),
  };
}

class _StepItem extends StatelessWidget {
  const _StepItem({
    required this.step,
    required this.selected,
    required this.expanded,
    this.onSelect,
    this.onToggle,
  });

  final RunStep step;
  final bool selected;
  final bool expanded;
  final VoidCallback? onSelect;
  final VoidCallback? onToggle;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final badge = switch (step.status) {
      StepStatus.waiting => (t('runSteps.badge.waiting'), DiveColors.amber),
      StepStatus.planned => (t('runSteps.badge.planned'), _plannedColor),
      StepStatus.denied => (t('runSteps.badge.denied'), DiveColors.red),
      StepStatus.failed => (t('runSteps.badge.failed'), DiveColors.red),
      _ => null,
    };
    final waited = step.waitedMs;
    return Container(
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(
        color: selected
            ? const Color(0x8C0E2C36)
            : step.status == StepStatus.planned
                ? const Color(0x3D2E2052)
                : const Color(0xB80D1627),
        border: Border.all(color: _borderColor(step.status, selected)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: InkWell(
                  onTap: onSelect,
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(10, 8, 6, 8),
                    child: Row(
                      children: [
                        Container(
                          width: 18,
                          height: 18,
                          alignment: Alignment.center,
                          decoration: const BoxDecoration(
                            shape: BoxShape.circle,
                            color: Color(0x0FFFFFFF),
                          ),
                          child: Text(
                            _glyph(step.status),
                            style: TextStyle(fontSize: 11, color: _glyphColor(step.status)),
                          ),
                        ),
                        const SizedBox(width: 8),
                        SizedBox(
                          width: 14,
                          child: Text(
                            '${step.index}',
                            textAlign: TextAlign.right,
                            style: mono(size: 10, color: DiveColors.dim),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            step.displayTitle,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(color: DiveColors.text, fontSize: 12.5),
                          ),
                        ),
                        if (badge != null) ...[
                          const SizedBox(width: 8),
                          _Badge(label: badge.$1, color: badge.$2),
                        ],
                        const SizedBox(width: 8),
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                          decoration: BoxDecoration(
                            color: const Color(0x990F1E35),
                            border: Border.all(color: const Color(0xB3223352)),
                            borderRadius: BorderRadius.circular(999),
                          ),
                          child: Text(step.toolName, style: mono(size: 10, color: DiveColors.eventType)),
                        ),
                        if (waited != null && waited > 0) ...[
                          const SizedBox(width: 8),
                          Text(
                            t('runSteps.waited', {'duration': formatStepDuration(waited)}),
                            style: mono(size: 10, color: DiveColors.amber),
                          ),
                        ],
                        SizedBox(
                          width: 52,
                          child: Text(
                            step.isRunning ? '…' : formatStepDuration(step.durationMs),
                            textAlign: TextAlign.right,
                            style: mono(size: 10, color: DiveColors.muted),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              SizedBox(
                width: 28,
                child: InkWell(
                  onTap: onToggle,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    child: Text(
                      expanded ? '▾' : '▸',
                      textAlign: TextAlign.center,
                      semanticsLabel: expanded ? t('runSteps.expandHide') : t('runSteps.expandShow'),
                      style: const TextStyle(color: DiveColors.muted, fontSize: 12),
                    ),
                  ),
                ),
              ),
            ],
          ),
          if (expanded) _StepDetail(step: step),
        ],
      ),
    );
  }
}

class _Badge extends StatelessWidget {
  const _Badge({required this.label, required this.color});

  final String label;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        border: Border.all(color: color.withAlpha(0x73)),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        label.toUpperCase(),
        style: TextStyle(color: color, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 0.7),
      ),
    );
  }
}

class _StepDetail extends StatefulWidget {
  const _StepDetail({required this.step});

  final RunStep step;

  @override
  State<_StepDetail> createState() => _StepDetailState();
}

class _StepDetailState extends State<_StepDetail> {
  bool _rawOpen = false;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final step = widget.step;
    final output = step.output;
    final approval = step.approval;
    final frame = step.frame;
    final rows = <(String, Widget)>[
      (
        t('runSteps.detail.input'),
        Container(
          width: double.infinity,
          padding: const EdgeInsets.all(8),
          decoration: BoxDecoration(
            color: const Color(0x4D000000),
            borderRadius: BorderRadius.circular(8),
          ),
          child: SelectableText(
            const JsonEncoder.withIndent('  ').convert(step.input ?? const {}),
            style: mono(),
          ),
        ),
      ),
      if ((output?.text ?? '').isNotEmpty || (output?.error ?? '').isNotEmpty)
        (
          t('runSteps.detail.result'),
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if ((output?.text ?? '').isNotEmpty)
                SelectableText(output!.text!, style: const TextStyle(color: DiveColors.body, fontSize: 12)),
              if ((output?.error ?? '').isNotEmpty)
                SelectableText(
                  localizeSidecarMessage(output!.error!, t.locale),
                  style: const TextStyle(color: DiveColors.red, fontSize: 12),
                ),
            ],
          ),
        ),
      if (approval != null)
        (
          t('runSteps.detail.approval'),
          Text.rich(TextSpan(
            style: const TextStyle(color: DiveColors.body, fontSize: 12),
            children: [
              TextSpan(
                text: _approvalStateLabel(approval.state, t),
                style: TextStyle(
                  fontWeight: FontWeight.w600,
                  color: switch (approval.state) {
                    'allowed' => DiveColors.green,
                    'denied' => DiveColors.red,
                    _ => DiveColors.amber,
                  },
                ),
              ),
              if ((approval.reason ?? '').isNotEmpty)
                TextSpan(text: ' · ${localizeSidecarMessage(approval.reason!, t.locale)}'),
            ],
          )),
        ),
      if (frame != null)
        (
          t('runSteps.detail.frame'),
          Text(
            '${frame.frameId ?? t('taskDetail.preview.frameFallback')}'
            '${frame.width != null && frame.height != null ? ' · ${frame.width}×${frame.height}' : ''}',
            style: mono(),
          ),
        ),
    ];

    return Container(
      padding: const EdgeInsets.fromLTRB(36, 4, 12, 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (label, value) in rows)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(
                    width: 72,
                    child: Text(label, style: const TextStyle(color: DiveColors.muted, fontSize: 11)),
                  ),
                  Expanded(child: value),
                ],
              ),
            ),
          if (step.rawEvents.isNotEmpty) ...[
            InkWell(
              onTap: () => setState(() => _rawOpen = !_rawOpen),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 4),
                child: Text(
                  '${_rawOpen ? '▾' : '▸'} ${t('runSteps.rawEvents', {'count': step.rawEvents.length})}',
                  style: const TextStyle(color: DiveColors.muted, fontSize: 11),
                ),
              ),
            ),
            if (_rawOpen)
              for (final event in step.rawEvents)
                Padding(
                  padding: const EdgeInsets.only(top: 6),
                  child: EventRow(time: '—', event: event),
                ),
          ],
        ],
      ),
    );
  }
}
