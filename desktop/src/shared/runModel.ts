import type { RunEvent } from './rpc';

export type StepStatus = 'active' | 'waiting' | 'planned' | 'done' | 'failed' | 'denied' | 'stopped';

export interface StepFrame {
  frameId?: string;
  path: string;
  width?: number;
  height?: number;
}

export interface StepApproval {
  requestId: string;
  state: 'pending' | 'allowed' | 'denied';
  reason?: string;
}

export interface RunStep {
  id: string;
  index: number;
  toolName: string;
  title: string;
  activeTitle: string;
  status: StepStatus;
  input?: unknown;
  output?: {
    ok?: boolean;
    text?: string;
    error?: string;
  };
  startedAt?: number;
  endedAt?: number;
  durationMs?: number;
  waitedMs?: number;
  approval?: StepApproval;
  frame?: StepFrame;
  dryRun?: boolean;
  planned?: boolean;
  rawEvents: RunEvent[];
}

export interface RunNotice {
  kind: string;
  text: string;
}

export interface RunProgress {
  prompt?: string;
  status: 'idle' | 'running' | 'done' | 'error' | 'stopped';
  plan: string[];
  steps: RunStep[];
  notices: RunNotice[];
  frames: StepFrame[];
  startedAt?: number;
  endedAt?: number;
  finishReason?: string;
  summary?: string;
  error?: string;
  dryRun?: boolean;
  plannedCount?: number;
  currentStep?: RunStep;
}

export interface RunEventRecord {
  event: RunEvent;
  receivedAt?: number;
}

function recordOf(input: unknown): Record<string, unknown> | null {
  if (input === undefined || input === null) {
    return null;
  }
  if (typeof input === 'string') {
    try {
      const parsed: unknown = JSON.parse(input);
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : null;
    } catch {
      return null;
    }
  }
  if (typeof input === 'object' && !Array.isArray(input)) {
    return input as Record<string, unknown>;
  }
  return null;
}

function asString(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined;
}

function asNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value
    .map((item) => (typeof item === 'string' ? item : ''))
    .filter((item) => item.trim() !== '');
}

function compactText(value: string, max = 48): string {
  const cleaned = value.replace(/\s+/g, ' ').trim();
  if (!cleaned) {
    return '';
  }
  return cleaned.length > max ? `${cleaned.slice(0, max - 1)}…` : cleaned;
}

function normalizeKey(key: string): string {
  const normalized = key.trim().toLowerCase();
  const names: Record<string, string> = {
    control: 'Ctrl',
    ctrl: 'Ctrl',
    shift: 'Shift',
    alt: 'Alt',
    option: 'Alt',
    escape: 'Esc',
    esc: 'Esc',
    return: 'Enter',
    enter: 'Enter',
    tab: 'Tab',
    space: 'Space',
    backspace: 'Backspace',
    delete: 'Delete',
    del: 'Delete',
    up: 'Up',
    down: 'Down',
    left: 'Left',
    right: 'Right',
    command: 'Cmd',
    cmd: 'Cmd',
    meta: 'Meta',
    win: 'Win',
    primary: 'Ctrl',
  };
  if (names[normalized]) {
    return names[normalized];
  }
  if (normalized.length === 1) {
    return normalized.toUpperCase();
  }
  return normalized.charAt(0).toUpperCase() + normalized.slice(1);
}

function displayUrl(raw: string | undefined): string {
  const value = (raw ?? '').trim();
  if (!value) {
    return 'a link';
  }
  try {
    const url = new URL(value);
    const path = url.pathname === '/' ? '' : url.pathname;
    return compactText(`${url.host}${path}`);
  } catch {
    return compactText(value);
  }
}

function displayPath(raw: string | undefined): string {
  const value = (raw ?? '').trim();
  if (!value) {
    return 'an app';
  }
  const parts = value.split(/[\\/]/).filter(Boolean);
  return compactText(parts[parts.length - 1] ?? value);
}

export function describeToolCall(
  name: string,
  input: unknown,
  tense: 'active' | 'past',
): string {
  const tool = (name || 'tool').trim().toLowerCase();
  const active = tense === 'active';
  const record = recordOf(input);

  switch (tool) {
    case 'observe':
      return active ? 'Looking at the screen…' : 'Looked at the screen';
    case 'observe_region':
      return active ? 'Looking closer…' : 'Looked closer';
    case 'click': {
      const button = (asString(record?.button) ?? 'left').trim().toLowerCase();
      const count = asNumber(record?.count) ?? 1;
      if (count === 2) {
        return active ? 'Double-clicking…' : 'Double-clicked';
      }
      if (button === 'right') {
        return active ? 'Right-clicking…' : 'Right-clicked';
      }
      if (button === 'middle') {
        return active ? 'Middle-clicking…' : 'Middle-clicked';
      }
      return active ? 'Clicking…' : 'Clicked';
    }
    case 'type': {
      const text = compactText(asString(record?.text) ?? '');
      if (!text) {
        return active ? 'Typing…' : 'Typed';
      }
      return active ? `Typing "${text}"…` : `Typed "${text}"`;
    }
    case 'press': {
      const keys = asStringArray(record?.keys)
        .slice(0, 4)
        .map(normalizeKey);
      if (keys.length === 0) {
        return active ? 'Pressing keys…' : 'Pressed keys';
      }
      const label = keys.join('+');
      return active ? `Pressing ${label}…` : `Pressed ${label}`;
    }
    case 'scroll': {
      const direction = compactText(asString(record?.direction) ?? '', 16).toLowerCase();
      if (!direction) {
        return active ? 'Scrolling…' : 'Scrolled';
      }
      return active ? `Scrolling ${direction}…` : `Scrolled ${direction}`;
    }
    case 'drag':
      return active ? 'Dragging…' : 'Dragged';
    case 'open_url': {
      const target = displayUrl(asString(record?.url));
      return active ? `Opening ${target}…` : `Opened ${target}`;
    }
    case 'open_app': {
      const target = displayPath(asString(record?.path));
      return active ? `Opening ${target}…` : `Opened ${target}`;
    }
    case 'wait_for_change':
      return active
        ? 'Waiting for the screen to change…'
        : 'Waited for the screen to change';
    case 'plan':
      return active ? 'Updating the plan…' : 'Updated the plan';
    case 'mark': {
      const label = compactText(asString(record?.label) ?? '', 32);
      if (!label) {
        return active ? 'Marking the screen…' : 'Marked the screen';
      }
      return active ? `Marking "${label}"…` : `Marked "${label}"`;
    }
    case 'done': {
      const summary = compactText(asString(record?.summary) ?? '');
      if (active) {
        return 'Finishing…';
      }
      return summary ? `Finished — ${summary}` : 'Finished';
    }
    case 'fail': {
      const reason = compactText(asString(record?.reason) ?? '');
      if (active) {
        return 'Reporting a problem…';
      }
      return reason ? `Reported a problem — ${reason}` : 'Reported a problem';
    }
    default: {
      const label = name || 'tool';
      return active ? `Running ${label}…` : `Ran ${label}`;
    }
  }
}

export function describeApprovalAction(name: string, input: unknown): string {
  const tool = (name || 'tool').trim().toLowerCase();
  const record = recordOf(input);
  switch (tool) {
    case 'observe':
      return 'Look at the screen';
    case 'observe_region':
      return 'Look closer';
    case 'click': {
      const button = (asString(record?.button) ?? 'left').trim().toLowerCase();
      const count = asNumber(record?.count) ?? 1;
      if (count === 2) return 'Double-click';
      if (button === 'right') return 'Right-click';
      if (button === 'middle') return 'Middle-click';
      return 'Click';
    }
    case 'type': {
      const text = compactText(asString(record?.text) ?? '');
      return text ? `Type "${text}"` : 'Type';
    }
    case 'press': {
      const keys = asStringArray(record?.keys)
        .slice(0, 4)
        .map(normalizeKey);
      return keys.length > 0 ? `Press ${keys.join('+')}` : 'Press keys';
    }
    case 'scroll': {
      const direction = compactText(asString(record?.direction) ?? '', 16).toLowerCase();
      return direction ? `Scroll ${direction}` : 'Scroll';
    }
    case 'drag':
      return 'Drag';
    case 'open_url':
      return `Open ${displayUrl(asString(record?.url))}`;
    case 'open_app':
      return `Open ${displayPath(asString(record?.path))}`;
    case 'wait_for_change':
      return 'Wait for the screen to change';
    case 'plan':
      return 'Update the plan';
    case 'mark': {
      const label = compactText(asString(record?.label) ?? '', 32);
      return label ? `Mark "${label}"` : 'Mark the screen';
    }
    case 'done':
      return 'Finish';
    case 'fail':
      return 'Report a problem';
    default:
      return `Run ${name || 'tool'}`;
  }
}

function eventTime(record: RunEventRecord): number | undefined {
  const timestamp = record.event.timestamp;
  if (timestamp) {
    const parsed = Date.parse(timestamp);
    if (Number.isFinite(parsed)) {
      return parsed;
    }
  }
  return record.receivedAt;
}

export function buildRunProgress(
  records: RunEventRecord[],
  prompt?: string,
): RunProgress {
  const steps: RunStep[] = [];
  const stepsById = new Map<string, RunStep>();
  const approvalSteps = new Map<string, { stepId: string; startedAt?: number }>();
  const frames: StepFrame[] = [];
  const notices: RunNotice[] = [];
  const plan: string[] = [];

  let status: RunProgress['status'] = records.length === 0 ? 'idle' : 'running';
  let startedAt: number | undefined;
  let endedAt: number | undefined;
  let finishReason: string | undefined;
  let summary: string | undefined;
  let error: string | undefined;
  let runEnded = false;
  let openStepId: string | null = null;
  let dryRun = false;
  let plannedCount = 0;

  const addSyntheticStep = (id: string, name: string, startedAtValue?: number): RunStep => {
    const step: RunStep = {
      id,
      index: steps.length + 1,
      toolName: name,
      title: describeToolCall(name, undefined, 'past'),
      activeTitle: describeToolCall(name, undefined, 'active'),
      status: 'active',
      startedAt: startedAtValue,
      rawEvents: [],
    };
    steps.push(step);
    stepsById.set(id, step);
    openStepId = id;
    return step;
  };

  const openStep = (): RunStep | undefined => {
    if (openStepId) {
      const current = stepsById.get(openStepId);
      if (current && (current.status === 'active' || current.status === 'waiting')) {
        return current;
      }
    }
    for (let i = steps.length - 1; i >= 0; i -= 1) {
      const step = steps[i];
      if (step.status === 'active' || step.status === 'waiting') {
        return step;
      }
    }
    return undefined;
  };

  records.forEach((record, index) => {
    const event = record.event;
    const time = eventTime(record);
    if (startedAt === undefined && time !== undefined) {
      startedAt = time;
    }

    switch (event.type) {
      case 'tool_call': {
        const id = event.toolCallId?.trim() || `step-${index}`;
        const name = event.name?.trim() || 'tool';
        const planned = event.planned === true;
        if (event.dryRun || planned) {
          dryRun = true;
        }
        const plannedTitle = planned ? describePlannedTool(name, event.input) : '';
        if (planned) {
          plannedCount += 1;
        }
        const step: RunStep = {
          id,
          index: steps.length + 1,
          toolName: name,
          title: planned ? plannedTitle : describeToolCall(name, event.input, 'past'),
          activeTitle: planned ? plannedTitle : describeToolCall(name, event.input, 'active'),
          status: planned ? 'planned' : 'active',
          input: event.input,
          startedAt: time,
          dryRun: event.dryRun === true || planned,
          planned: planned || undefined,
          rawEvents: [event],
        };
        steps.push(step);
        stepsById.set(id, step);
        openStepId = planned ? null : id;
        status = 'running';
        break;
      }
      case 'frame': {
        const frame: StepFrame = {
          frameId: event.frameId,
          path: event.path ?? '',
          width: event.width,
          height: event.height,
        };
        if (frame.path) {
          frames.push(frame);
        }
        const step = openStep();
        if (step) {
          step.frame = frame;
          step.rawEvents.push(event);
        }
        break;
      }
      case 'approval_request': {
        const step =
          (event.toolCallId ? stepsById.get(event.toolCallId) : undefined) ??
          openStep() ??
          addSyntheticStep(event.toolCallId?.trim() || `approval-${index}`, event.name || 'tool', time);
        step.rawEvents.push(event);
        step.status = 'waiting';
        const requestId = event.requestId?.trim() || `approval-${index}`;
        step.approval = {
          requestId,
          state: 'pending',
          reason: event.reason,
        };
        approvalSteps.set(requestId, { stepId: step.id, startedAt: time });
        status = 'running';
        break;
      }
      case 'approval_resolved': {
        const pending = event.requestId ? approvalSteps.get(event.requestId) : undefined;
        const step = pending ? stepsById.get(pending.stepId) : openStep();
        if (step) {
          step.rawEvents.push(event);
          if (pending?.startedAt !== undefined && time !== undefined) {
            step.waitedMs = Math.max(0, time - pending.startedAt);
          }
          const allowed = event.allowed === true;
          const approval = step.approval ?? {
            requestId: event.requestId ?? '',
            state: 'pending' as const,
          };
          approval.state = allowed ? 'allowed' : 'denied';
          if (event.reason) {
            approval.reason = event.reason;
          }
          step.approval = approval;
          step.status = allowed ? 'active' : 'denied';
          if (!allowed && step.id === openStepId) {
            openStepId = null;
          }
        }
        break;
      }
      case 'tool_result': {
        const id = event.toolCallId?.trim() || `result-${index}`;
        const step = stepsById.get(id) ?? addSyntheticStep(id, event.name || 'tool', time);
        step.rawEvents.push(event);
        step.output = {
          ok: event.ok,
          text: event.text,
          error: event.error,
        };
        step.endedAt = time;
        if (step.startedAt !== undefined && step.endedAt !== undefined) {
          step.durationMs = Math.max(0, step.endedAt - step.startedAt);
        }
        const errorText = (event.error ?? '').toLowerCase();
        if (step.planned || event.planned) {
          step.status = 'planned';
        } else if (event.ok === false) {
          step.status =
            step.approval?.state === 'denied' ||
            errorText.includes('approval denied') ||
            errorText.includes('policy denied')
              ? 'denied'
              : 'failed';
        } else {
          step.status = 'done';
        }
        if (step.id === openStepId) {
          openStepId = null;
        }
        break;
      }
      case 'plan_updated': {
        const items = Array.isArray(event.items) ? [...event.items] : [];
        plan.splice(0, plan.length, ...items);
        const planStep = [...steps].reverse().find((step) => step.toolName.toLowerCase() === 'plan');
        if (planStep) {
          planStep.rawEvents.push(event);
        }
        break;
      }
      case 'mark': {
        const markStep = [...steps].reverse().find((step) => step.toolName.toLowerCase() === 'mark');
        if (markStep) {
          markStep.rawEvents.push(event);
        } else {
          notices.push({
            kind: 'mark',
            text: event.label ? `Marked ${event.label}` : 'Marked the screen',
          });
        }
        break;
      }
      case 'guard': {
        const reason = event.reason || 'guard';
        const detail = event.text?.trim();
        notices.push({
          kind: 'guard',
          text: detail ? `${reason} · ${detail}` : reason,
        });
        break;
      }
      case 'context_compacted':
        notices.push({
          kind: 'context_compacted',
          text: `Context compacted · dropped ${event.droppedMessages ?? 0} messages`,
        });
        break;
      case 'run_end': {
        runEnded = true;
        const reason = event.finishReason ?? '';
        finishReason = reason || undefined;
        summary = event.summary;
        error = event.error;
        if (event.dryRun) {
          dryRun = true;
        }
        if (typeof event.plannedCount === 'number') {
          plannedCount = event.plannedCount;
        }
        status = reason === 'done' ? 'done' : reason === 'stopped' ? 'stopped' : 'error';
        endedAt = time;
        const terminalStatus: StepStatus =
          reason === 'done' ? 'done' : reason === 'stopped' ? 'stopped' : 'failed';
        const lastOpen = [...steps].reverse().find(
          (step) => step.status === 'active' || step.status === 'waiting',
        );
        for (const step of steps) {
          if (step.status === 'active' || step.status === 'waiting') {
            step.status = terminalStatus;
            if (step === lastOpen) {
              step.rawEvents.push(event);
            }
          }
        }
        break;
      }
      default:
        break;
    }
  });

  if (records.length > 0 && !runEnded) {
    status = 'running';
  }
  const currentStep = [...steps]
    .reverse()
    .find((step) => step.status === 'active' || step.status === 'waiting');

  return {
    prompt,
    status,
    plan,
    steps,
    notices,
    frames,
    startedAt,
    endedAt,
    finishReason,
    summary,
    error,
    dryRun: dryRun || undefined,
    plannedCount: dryRun ? plannedCount : undefined,
    currentStep,
  };
}

export function describePlannedTool(name: string, input: unknown): string {
  const action = describeApprovalAction(name, input);
  return `Would ${action.charAt(0).toLowerCase()}${action.slice(1)}`;
}
