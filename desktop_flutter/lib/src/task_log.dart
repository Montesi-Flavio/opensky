import 'dart:convert';

import 'models.dart';
import 'run_model.dart';

// Port of desktop/src/shared/taskLog.ts.

String _formatMs(int? ms) {
  if (ms == null || ms < 0) return '';
  if (ms < 1000) return '${ms}ms';
  return '${(ms / 1000).toStringAsFixed(1)}s';
}

/// A plain-text summary of a task for "Copy log".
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
}) {
  final lines = <String>[
    'iCode Dive task',
    'Prompt: ${prompt.isEmpty ? '(empty task)' : prompt}',
    'Status: $status',
    if (duration != null && duration.isNotEmpty) 'Duration: $duration',
    if (startedAt != null && startedAt.isNotEmpty) 'Started: $startedAt',
    if (runId != null && runId.isNotEmpty) 'Run: $runId',
    if (taskId != null && taskId.isNotEmpty) 'Task: $taskId',
    if (runtime != null && runtime.isNotEmpty) 'Runtime: $runtime',
    if (policy != null && policy.isNotEmpty) 'Policy: $policy',
    '',
    'Steps (${progress.steps.length}):',
    if (progress.steps.isEmpty) '  (none)',
  ];
  for (final step in progress.steps) {
    final parts = ['${step.index}. [${step.status.name}] ${step.displayTitle}', '(${step.toolName})'];
    final duration = _formatMs(step.durationMs);
    if (duration.isNotEmpty) parts.add('· $duration');
    final waited = step.waitedMs;
    if (waited != null && waited > 0) parts.add('· waited ${_formatMs(waited)}');
    lines.add(parts.join(' '));
    final approval = step.approval;
    if (approval != null) {
      final reason = (approval.reason ?? '').isNotEmpty ? ' · ${approval.reason}' : '';
      lines.add('   approval: ${approval.state}$reason');
    }
    final output = step.output;
    if ((output?.error ?? '').isNotEmpty) {
      lines.add('   error: ${output!.error}');
    } else if ((output?.text ?? '').isNotEmpty) {
      lines.add('   result: ${output!.text}');
    }
  }
  if (progress.plan.isNotEmpty) {
    lines
      ..add('')
      ..add('Plan:');
    for (var i = 0; i < progress.plan.length; i++) {
      lines.add('  ${i + 1}. ${progress.plan[i]}');
    }
  }
  if ((progress.summary ?? '').isNotEmpty) {
    lines
      ..add('')
      ..add('Summary: ${progress.summary}');
  }
  if ((progress.error ?? '').isNotEmpty) {
    lines
      ..add('')
      ..add('Error: ${progress.error}');
  }
  if (progress.notices.isNotEmpty) {
    lines
      ..add('')
      ..add('Notices:');
    for (final notice in progress.notices) {
      lines.add('  - ${notice.text}');
    }
  }
  return lines.join('\n');
}

/// The raw events, one JSON object per line.
String buildEventsJsonl(List<RunEvent> events) =>
    events.map((event) => jsonEncode(event.data)).join('\n');
