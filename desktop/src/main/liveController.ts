import { powerSaveBlocker, screen } from 'electron';
import { describeApprovalAction } from '../shared/runModel';
import { CONFIRM_PILL_DEFAULT_MS } from '../shared/pill';
import { parseVoiceApproval } from '../shared/approvalVoice';
import type { LiveEvent, WindowInfo } from '../shared/rpc';
import type { Locale } from '../shared/i18n';
import type { ConfirmPillAnchor, ConfirmPillManager } from './confirmPill';
import type { OverlayManager } from './overlay';
import type { ApprovalCoordinator } from './approvalCoordinator';
import type { WindowManager } from './windowManager';

export interface LiveControllerOptions {
  windows: WindowManager;
  overlayManager: OverlayManager;
  confirmPillManager: ConfirmPillManager;
  approvals: ApprovalCoordinator;
  locale(): Locale;
  localizeMessage(value: string): string;
}

function liveEventInput(event: LiveEvent): Record<string, unknown> | null {
  const candidate = event.input ?? event.arguments;
  if (candidate && typeof candidate === 'object' && !Array.isArray(candidate)) {
    return candidate as Record<string, unknown>;
  }
  if (typeof candidate === 'string') {
    try {
      const parsed: unknown = JSON.parse(candidate);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        return parsed as Record<string, unknown>;
      }
    } catch {
      return null;
    }
  }
  return null;
}

function normalizedPointToDip(
  windowInfo: WindowInfo,
  normX: number,
  normY: number,
): { x: number; y: number } | null {
  const rect = windowInfo.rect;
  if (!rect || !Number.isFinite(normX) || !Number.isFinite(normY)) {
    return null;
  }
  const rectX = rect.x ?? 0;
  const rectY = rect.y ?? 0;
  const rectWidth = rect.width ?? 0;
  const rectHeight = rect.height ?? 0;
  const physicalX = rectX + (normX / 1000) * rectWidth;
  const physicalY = rectY + (normY / 1000) * rectHeight;
  if (process.platform === 'win32') {
    try {
      const point = screen.screenToDipPoint({
        x: Math.round(physicalX),
        y: Math.round(physicalY),
      });
      return { x: point.x, y: point.y };
    } catch {
      // fall through to raw coordinates
    }
  }
  return { x: physicalX, y: physicalY };
}

function confirmPillCountdownMs(): number {
  const raw = process.env.ICODE_DIVE_CONFIRM_TIMEOUT_MS;
  const parsed = raw ? Number(raw) : NaN;
  if (Number.isFinite(parsed) && parsed > 0) {
    return Math.min(Math.max(Math.round(parsed), 1000), 300_000);
  }
  return CONFIRM_PILL_DEFAULT_MS;
}

/**
 * Owns live-session UI state (active/idle, approval IDs, overlay marks, power
 * blocker) and translates provider-neutral live events into window, overlay
 * and approval-pill updates.
 */
export class LiveController {
  private liveActive = false;
  private liveState = 'idle';
  private approvalRequestId?: string;
  private approvalCallId?: string;
  private voiceApprovalRequestId?: string;
  private powerBlockerId: number | null = null;
  private overlayMarkCounter = 0;
  private readonly toolOverlayMarks = new Map<string, string>();
  private readonly overlayClearTimers = new Map<string, NodeJS.Timeout>();

  constructor(private readonly options: LiveControllerOptions) {}

  isActive(): boolean {
    return this.liveActive;
  }

  state(): string {
    return this.liveState;
  }

  handleEvent(event: LiveEvent): void {
    const windows = this.options.windows;
    windows.broadcastLiveEvent(event);

    if (event.type === 'input_transcript' && event.final && this.approvalRequestId) {
      const text = (event.text ?? event.delta ?? '').trim();
      const decision = text ? parseVoiceApproval(text) : null;
      if (decision && this.voiceApprovalRequestId !== this.approvalRequestId) {
        const requestId = this.approvalRequestId;
        this.voiceApprovalRequestId = requestId;
        void this.options.approvals
          .handleConfirm({ requestId, allow: decision === 'allow' })
          .catch(() => {
            if (this.voiceApprovalRequestId === requestId) {
              this.voiceApprovalRequestId = undefined;
            }
          });
      }
    }

    if (event.type === 'state' && event.state) {
      this.liveState = event.state;
      this.liveActive = event.state !== 'idle' && event.state !== 'closed';
      this.setPowerBlocker(this.liveActive);
      windows.sendBarState();
      return;
    }

    if (event.type === 'tool_call') {
      this.showOverlayForLiveToolCall(event);
      return;
    }

    if (event.type === 'tool_result') {
      this.scheduleOverlayClearForLiveTool(event);
      if (event.callId && this.approvalCallId === event.callId) {
        if (this.approvalRequestId) {
          this.options.confirmPillManager.hideForRequest(this.approvalRequestId);
        }
        this.approvalRequestId = undefined;
        this.approvalCallId = undefined;
        this.voiceApprovalRequestId = undefined;
        this.options.confirmPillManager.hide();
      }
      return;
    }

    if (event.type === 'approval_request') {
      const requestId = event.requestId?.trim() || `approval-${Date.now()}`;
      this.approvalRequestId = requestId;
      this.approvalCallId = event.callId;
      this.voiceApprovalRequestId = undefined;
      const locale = this.options.locale();
      const action = describeApprovalAction(event.name ?? '', event.input, locale);
      if (!windows.isConsoleVisible()) {
        windows.showBarInactive();
        windows.flashMainFrame(true);
      }
      const anchor = this.liveApprovalAnchor(event);
      if (anchor) {
        this.options.confirmPillManager.show({
          approval: {
            requestId,
            action,
            reason: event.reason
              ? this.options.localizeMessage(event.reason)
              : undefined,
            countdownMs: confirmPillCountdownMs(),
          },
          anchor,
        });
      } else {
        this.options.confirmPillManager.hide();
      }
      return;
    }

    if (event.type === 'error') {
      if (!event.retryable) {
        this.options.confirmPillManager.hide();
      }
      return;
    }

    if (event.type === 'closed') {
      this.liveActive = false;
      this.liveState = 'idle';
      this.approvalRequestId = undefined;
      this.approvalCallId = undefined;
      this.voiceApprovalRequestId = undefined;
      this.setPowerBlocker(false);
      this.clearOverlayMarks();
      this.options.confirmPillManager.hide();
      this.options.approvals.clear();
      windows.flashMainFrame(false);
      windows.sendBarState();
      windows.updateTrayMenu();
    }
  }

  handleRuntimeOffline(): void {
    this.setPowerBlocker(false);
    this.liveActive = false;
    this.liveState = 'idle';
    this.approvalRequestId = undefined;
    this.approvalCallId = undefined;
    this.voiceApprovalRequestId = undefined;
    this.clearOverlayMarks(true);
    this.options.confirmPillManager.hide();
    this.options.approvals.clear();
    this.options.windows.broadcastLiveEvent({ type: 'closed', reason: 'runtime_offline' });
  }

  resetRuntimeState(): void {
    this.clearOverlayMarks(true);
    this.options.confirmPillManager.hide();
    this.options.approvals.clear();
    this.liveActive = false;
    this.liveState = 'idle';
    this.approvalRequestId = undefined;
    this.approvalCallId = undefined;
    this.voiceApprovalRequestId = undefined;
    this.setPowerBlocker(false);
    this.options.windows.sendBarState();
    this.options.windows.updateTrayMenu();
  }

  dispose(): void {
    this.setPowerBlocker(false);
    this.clearOverlayMarks(true);
  }

  clearOverlayMarks(immediate = false): void {
    for (const timer of this.overlayClearTimers.values()) {
      clearTimeout(timer);
    }
    this.overlayClearTimers.clear();
    this.toolOverlayMarks.clear();
    this.options.overlayManager.clearAll(immediate);
  }

  private setPowerBlocker(active: boolean): void {
    if (active) {
      if (this.powerBlockerId === null) {
        this.powerBlockerId = powerSaveBlocker.start('prevent-app-suspension');
      }
      return;
    }
    if (this.powerBlockerId !== null) {
      if (powerSaveBlocker.isStarted(this.powerBlockerId)) {
        powerSaveBlocker.stop(this.powerBlockerId);
      }
      this.powerBlockerId = null;
    }
  }

  private liveApprovalAnchor(event: LiveEvent): ConfirmPillAnchor | null {
    const windowInfo = this.options.windows.activeWindow();
    const input = liveEventInput(event);
    const num = (value: unknown): number | null =>
      typeof value === 'number' && Number.isFinite(value) ? value : null;
    const name = event.name?.trim().toLowerCase();
    if (windowInfo?.rect && input) {
      if (name === 'click' || name === 'scroll') {
        const x = num(input.x);
        const y = num(input.y);
        if (x !== null && y !== null) {
          const point = normalizedPointToDip(windowInfo, x, y);
          if (point) {
            return point;
          }
        }
      }
      if (name === 'drag') {
        const fromX = num(input.from_x);
        const fromY = num(input.from_y);
        const toX = num(input.to_x);
        const toY = num(input.to_y);
        if (fromX !== null && fromY !== null && toX !== null && toY !== null) {
          const start = normalizedPointToDip(windowInfo, fromX, fromY);
          const end = normalizedPointToDip(windowInfo, toX, toY);
          if (start && end) {
            return { x: (start.x + end.x) / 2, y: (start.y + end.y) / 2 };
          }
        }
      }
      const center = normalizedPointToDip(windowInfo, 500, 500);
      if (center) {
        return center;
      }
    }
    const area = screen.getPrimaryDisplay().workArea;
    return { x: area.x + area.width / 2, y: area.y + area.height / 2 };
  }

  private showOverlayForLiveToolCall(event: LiveEvent): void {
    const activeWindowInfo = this.options.windows.activeWindow();
    if (!activeWindowInfo?.rect) {
      return;
    }
    const name = event.name?.trim().toLowerCase();
    if (name !== 'click' && name !== 'scroll' && name !== 'drag') {
      return;
    }
    const input = liveEventInput(event);
    if (!input) {
      return;
    }
    const num = (value: unknown): number | null =>
      typeof value === 'number' && Number.isFinite(value) ? value : null;
    const toolKey = event.callId?.trim() || `overlay-${++this.overlayMarkCounter}`;
    const markId = `tool:${toolKey}`;
    const label = describeApprovalAction(name, input, this.options.locale());
    const kind: 'click' | 'scroll' | 'drag' = name;
    const base = {
      id: markId,
      kind,
      label,
      tone: 'action' as const,
      ttlMs: 15000,
    };
    if (name === 'click' || name === 'scroll') {
      const x = num(input.x);
      const y = num(input.y);
      if (x === null || y === null) {
        return;
      }
      const point = normalizedPointToDip(activeWindowInfo, x, y);
      if (!point) {
        return;
      }
      this.options.overlayManager.showMark({ ...base, screenX: point.x, screenY: point.y });
    } else {
      const fromX = num(input.from_x);
      const fromY = num(input.from_y);
      const toX = num(input.to_x);
      const toY = num(input.to_y);
      if (fromX === null || fromY === null || toX === null || toY === null) {
        return;
      }
      const start = normalizedPointToDip(activeWindowInfo, fromX, fromY);
      const end = normalizedPointToDip(activeWindowInfo, toX, toY);
      if (!start || !end) {
        return;
      }
      this.options.overlayManager.showMark({
        ...base,
        screenX: start.x,
        screenY: start.y,
        toScreenX: end.x,
        toScreenY: end.y,
      });
    }
    this.toolOverlayMarks.set(toolKey, markId);
  }

  private scheduleOverlayClearForLiveTool(event: LiveEvent): void {
    const key = event.callId?.trim();
    if (!key) {
      return;
    }
    const markId = this.toolOverlayMarks.get(key);
    if (!markId) {
      return;
    }
    this.toolOverlayMarks.delete(key);
    const existing = this.overlayClearTimers.get(key);
    if (existing) {
      clearTimeout(existing);
    }
    const timer = setTimeout(() => {
      this.overlayClearTimers.delete(key);
      this.options.overlayManager.clearMark(markId);
    }, 650);
    this.overlayClearTimers.set(key, timer);
  }
}
