import type { RunEvent } from './rpc';
import type { RunProgress } from './runModel';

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

export function buildTaskLog(input: TaskLogInput): string {
  const { progress } = input;
  const lines: string[] = [];
  lines.push('iCode Dive task');
  lines.push(`Prompt: ${input.prompt || '(empty task)'}`);
  lines.push(`Status: ${input.status}`);
  if (input.duration) lines.push(`Duration: ${input.duration}`);
  if (input.startedAt) lines.push(`Started: ${input.startedAt}`);
  if (input.runId) lines.push(`Run: ${input.runId}`);
  if (input.taskId) lines.push(`Task: ${input.taskId}`);
  if (input.runtime) lines.push(`Runtime: ${input.runtime}`);
  if (input.policy) lines.push(`Policy: ${input.policy}`);

  lines.push('');
  lines.push(`Steps (${progress.steps.length}):`);
  if (progress.steps.length === 0) {
    lines.push('  (none)');
  }
  for (const step of progress.steps) {
    const title =
      step.status === 'active' || step.status === 'waiting' ? step.activeTitle : step.title;
    const parts = [`${step.index}. [${step.status}] ${title}`, `(${step.toolName})`];
    const duration = formatMs(step.durationMs);
    if (duration) parts.push(`· ${duration}`);
    if (step.waitedMs && step.waitedMs > 0) parts.push(`· waited ${formatMs(step.waitedMs)}`);
    lines.push(parts.join(' '));
    if (step.approval) {
      const reason = step.approval.reason ? ` · ${step.approval.reason}` : '';
      lines.push(`   approval: ${step.approval.state}${reason}`);
    }
    if (step.output?.error) {
      lines.push(`   error: ${step.output.error}`);
    } else if (step.output?.text) {
      lines.push(`   result: ${step.output.text}`);
    }
  }

  if (progress.plan.length > 0) {
    lines.push('');
    lines.push('Plan:');
    progress.plan.forEach((item, index) => lines.push(`  ${index + 1}. ${item}`));
  }
  if (progress.summary) {
    lines.push('');
    lines.push(`Summary: ${progress.summary}`);
  }
  if (progress.error) {
    lines.push('');
    lines.push(`Error: ${progress.error}`);
  }
  if (progress.notices.length > 0) {
    lines.push('');
    lines.push('Notices:');
    for (const notice of progress.notices) {
      lines.push(`  - ${notice.text}`);
    }
  }
  return lines.join('\n');
}

export function buildEventsJsonl(events: RunEvent[]): string {
  return events.map((event) => JSON.stringify(event)).join('\n');
}
