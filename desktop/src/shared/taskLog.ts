import type { RunEvent } from './rpc';
import type { RunProgress } from './runModel';
import { translate, type Locale, type MessageKey } from './i18n';

export interface TaskLogInput {
  prompt: string;
  status: string;
  duration?: string;
  startedAt?: string;
  runtime?: string;
  policy?: string;
  runId?: string;
  taskId?: string;
  progress: RunProgress;
}

function formatMs(ms?: number): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) {
    return '';
  }
  if (ms < 1000) {
    return `${Math.round(ms)}ms`;
  }
  return `${(ms / 1000).toFixed(1)}s`;
}

function statusLabel(locale: Locale, status: string): string {
  switch (status) {
    case 'done':
      return translate(locale, 'status.run.done');
    case 'failed':
      return translate(locale, 'status.run.failed');
    case 'stopped':
      return translate(locale, 'status.run.stopped');
    case 'incomplete':
      return translate(locale, 'status.run.incomplete');
    default:
      return status;
  }
}

function approvalStateLabel(locale: Locale, state: string): string {
  const keys: Record<string, MessageKey> = {
    pending: 'status.run.pending',
    allowed: 'status.run.allowed',
    denied: 'status.run.denied',
  };
  return keys[state] ? translate(locale, keys[state]) : state;
}

export function buildTaskLog(input: TaskLogInput, locale: Locale = 'en'): string {
  const { progress } = input;
  const t = (key: MessageKey, params?: Record<string, string | number>) =>
    translate(locale, key, params);
  const lines: string[] = [];
  lines.push(t('taskLog.title'));
  lines.push(`${t('taskLog.prompt')}: ${input.prompt || t('taskDetail.emptyTask')}`);
  lines.push(`${t('taskLog.status')}: ${input.status}`);
  if (input.duration) lines.push(`${t('taskLog.duration')}: ${input.duration}`);
  if (input.startedAt) lines.push(`${t('taskLog.started')}: ${input.startedAt}`);
  if (input.runId) lines.push(`${t('taskLog.run')}: ${input.runId}`);
  if (input.taskId) lines.push(`${t('taskLog.task')}: ${input.taskId}`);
  if (input.runtime) lines.push(`${t('taskLog.runtime')}: ${input.runtime}`);
  if (input.policy) lines.push(`${t('taskLog.policy')}: ${input.policy}`);

  lines.push('');
  lines.push(`${t('taskLog.steps', { count: progress.steps.length })}:`);
  if (progress.steps.length === 0) {
    lines.push(`  ${t('taskLog.none')}`);
  }
  for (const step of progress.steps) {
    const title =
      step.status === 'active' || step.status === 'waiting' ? step.activeTitle : step.title;
    const parts = [
      `${step.index}. [${statusLabel(locale, step.status)}] ${title}`,
      `(${step.toolName})`,
    ];
    const duration = formatMs(step.durationMs);
    if (duration) parts.push(`· ${duration}`);
    if (step.waitedMs && step.waitedMs > 0) {
      parts.push(`· ${t('runSteps.waited', { duration: formatMs(step.waitedMs) })}`);
    }
    lines.push(parts.join(' '));
    if (step.approval) {
      const reason = step.approval.reason ? ` · ${step.approval.reason}` : '';
      lines.push(`   ${t('taskLog.approval')}: ${approvalStateLabel(locale, step.approval.state)}${reason}`);
    }
    if (step.output?.error) {
      lines.push(`   ${t('taskLog.error')}: ${step.output.error}`);
    } else if (step.output?.text) {
      lines.push(`   ${t('taskLog.result')}: ${step.output.text}`);
    }
  }

  if (progress.plan.length > 0) {
    lines.push('');
    lines.push(`${t('taskLog.plan')}:`);
    progress.plan.forEach((item, index) => lines.push(`  ${index + 1}. ${item}`));
  }
  if (progress.summary) {
    lines.push('');
    lines.push(`${t('taskLog.summary')}: ${progress.summary}`);
  }
  if (progress.error) {
    lines.push('');
    lines.push(`${t('taskLog.error')}: ${progress.error}`);
  }
  if (progress.notices.length > 0) {
    lines.push('');
    lines.push(`${t('taskLog.notices')}:`);
    for (const notice of progress.notices) {
      lines.push(`  - ${notice.text}`);
    }
  }
  return lines.join('\n');
}

export function buildEventsJsonl(events: RunEvent[]): string {
  return events.map((event) => JSON.stringify(event)).join('\n');
}
