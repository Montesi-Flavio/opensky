import 'dart:convert';

import 'i18n/i18n.dart';
import 'models.dart';
import 'run_model.dart';

// Port of desktop/src/shared/taskLog.ts.

String _formatMs(int? ms) {
  if (ms == null || ms < 0) return '';
  if (ms < 1000) return '${ms}ms';
  return '${(ms / 1000).toStringAsFixed(1)}s';
}

String _statusLabel(DiveLocale locale, String status) => switch (status) {
      'done' || 'failed' || 'stopped' || 'incomplete' => translate(locale, 'status.run.$status'),
      _ => status,
    };

String _approvalStateLabel(DiveLocale locale, String state) => switch (state) {
      'pending' || 'allowed' || 'denied' => translate(locale, 'status.run.$state'),
      _ => state,
    };

/// A plain-text summary of a task for "Copy log", in [locale].
String buildTaskLog({
  required String prompt,
  required String status,
  required RunProgress progress,
  String? duration,
  String? startedAt,
  String? runtime,
  String? policy,
  String? runId,
  String? taskId,
  DiveLocale locale = DiveLocale.en,
}) {
  String t(String key, [MessageParams? params]) => translate(locale, key, params);
  bool has(String? value) => value != null && value.isNotEmpty;
  final lines = <String>[
    t('taskLog.title'),
    '${t('taskLog.prompt')}: ${prompt.isEmpty ? t('taskDetail.emptyTask') : prompt}',
    '${t('taskLog.status')}: $status',
    if (has(duration)) '${t('taskLog.duration')}: $duration',
    if (has(startedAt)) '${t('taskLog.started')}: $startedAt',
    if (has(runId)) '${t('taskLog.run')}: $runId',
    if (has(taskId)) '${t('taskLog.task')}: $taskId',
    if (has(runtime)) '${t('taskLog.runtime')}: $runtime',
    if (has(policy)) '${t('taskLog.policy')}: $policy',
    '',
    '${t('taskLog.steps', {'count': progress.steps.length})}:',
    if (progress.steps.isEmpty) '  ${t('taskLog.none')}',
  ];
  for (final step in progress.steps) {
    final parts = [
      '${step.index}. [${_statusLabel(locale, step.status.name)}] ${step.displayTitle}',
      '(${step.toolName})',
    ];
    final duration = _formatMs(step.durationMs);
    if (duration.isNotEmpty) parts.add('· $duration');
    final waited = step.waitedMs;
    if (waited != null && waited > 0) parts.add('· ${t('runSteps.waited', {'duration': _formatMs(waited)})}');
    lines.add(parts.join(' '));
    final approval = step.approval;
    if (approval != null) {
      final reason = (approval.reason ?? '').isNotEmpty ? ' · ${approval.reason}' : '';
      lines.add('   ${t('taskLog.approval')}: ${_approvalStateLabel(locale, approval.state)}$reason');
    }
    final output = step.output;
    if ((output?.error ?? '').isNotEmpty) {
      lines.add('   ${t('taskLog.error')}: ${output!.error}');
    } else if ((output?.text ?? '').isNotEmpty) {
      lines.add('   ${t('taskLog.result')}: ${output!.text}');
    }
  }
  if (progress.plan.isNotEmpty) {
    lines
      ..add('')
      ..add('${t('taskLog.plan')}:');
    for (var i = 0; i < progress.plan.length; i++) {
      lines.add('  ${i + 1}. ${progress.plan[i]}');
    }
  }
  if ((progress.summary ?? '').isNotEmpty) {
    lines
      ..add('')
      ..add('${t('taskLog.summary')}: ${progress.summary}');
  }
  if ((progress.error ?? '').isNotEmpty) {
    lines
      ..add('')
      ..add('${t('taskLog.error')}: ${progress.error}');
  }
  if (progress.notices.isNotEmpty) {
    lines
      ..add('')
      ..add('${t('taskLog.notices')}:');
    for (final notice in progress.notices) {
      lines.add('  - ${notice.text}');
    }
  }
  return lines.join('\n');
}

/// The raw events, one JSON object per line.
String buildEventsJsonl(List<RunEvent> events) =>
    events.map((event) => jsonEncode(event.data)).join('\n');
