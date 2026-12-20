import { powerSaveBlocker, screen } from 'electron';
import { describeApprovalAction } from '../shared/runModel';
import { CONFIRM_PILL_DEFAULT_MS } from '../shared/pill';
import { parseVoiceApproval } from '../shared/approvalVoice';
import type { ActionReport, LiveEvent, WindowInfo } from '../shared/rpc';
import {
  classifyOverlayResult,
  overlayActionKindForTool,
  overlayActionLabel,
} from '../shared/actionVisuals';
import { translate, type Locale } from '../shared/i18n';
import type { OverlayRect } from '../shared/overlay';
import type { ConfirmPillAnchor, ConfirmPillManager } from './confirmPill';
import type { OverlayActionSpec, OverlayManager } from './overlay';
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

function recordOf(value: unknown): Record<string, unknown> | null {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return null;
}

function finiteNumber(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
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
  if (process.platform === 'win32' || process.platform === 'linux') {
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

function physicalRectToDip(rect: unknown): OverlayRect | null {
  const record = recordOf(rect);
  if (!record) {
    return null;
  }
  const x = finiteNumber(record.x);
  const y = finiteNumber(record.y);
  const width = finiteNumber(record.width);
  const height = finiteNumber(record.height);
  if (x === null || y === null || width === null || height === null || width <= 0 || height <= 0) {
    return null;
  }
  if (process.platform === 'win32' || process.platform === 'linux') {
    try {
      const topLeft = screen.screenToDipPoint({ x: Math.round(x), y: Math.round(y) });
      const bottomRight = screen.screenToDipPoint({
        x: Math.round(x + width),
        y: Math.round(y + height),
      });
      return {
        x: topLeft.x,
        y: topLeft.y,
        width: Math.max(1, bottomRight.x - topLeft.x),
        height: Math.max(1, bottomRight.y - topLeft.y),
      };
    } catch {
      // fall through to raw coordinates
    }
  }
  return { x, y, width, height };
}

function windowInfoForAction(
  report: ActionReport | undefined,
  fallback: WindowInfo | null,
): WindowInfo | null {
  const rect = report?.windowRect;
  if (rect && (rect.width ?? 0) > 1 && (rect.height ?? 0) > 1) {
    return { id: report?.windowId ?? '', rect };
  }
  return fallback;
}

function reportPointToDip(
  windowInfo: WindowInfo,
  point: { x?: number; y?: number } | undefined,
): { x: number; y: number } | null {
  if (!point) {
    return null;
  }
  const x = finiteNumber(point.x);
  const y = finiteNumber(point.y);
  if (x === null || y === null) {
    return null;
  }
  return normalizedPointToDip(windowInfo, x, y);
}

function inputTargetPoint(
  windowInfo: WindowInfo,
  target: Record<string, unknown> | null,
): { point: { x: number; y: number } | null; bounds: OverlayRect | null } {
  const pointRecord = target ? recordOf(target.point) : null;
  const pointX = pointRecord ? finiteNumber(pointRecord.x) : null;
  const pointY = pointRecord ? finiteNumber(pointRecord.y) : null;
  let point =
    pointX !== null && pointY !== null
      ? normalizedPointToDip(windowInfo, pointX, pointY)
      : null;
  const bounds = physicalRectToDip(target?.bounds);
  if (!point && bounds) {
    point = { x: bounds.x + bounds.width / 2, y: bounds.y + bounds.height / 2 };
  }
  return { point, bounds };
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
 * Owns live-session UI state (active/idle, approval IDs, overlay actions, power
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
  private overlayActionCounter = 0;
  private approvalOverlay?: { id: string; callId?: string };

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

    if (event.type === 'action') {
      this.showOverlayAction(event);
      return;
    }

    if (event.type === 'tool_result') {
      this.finishOverlayActions(event);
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
      this.showApprovalOverlay(event, requestId, action);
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
    this.approvalOverlay = undefined;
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
        const target = recordOf(input.target);
        const pointRecord = recordOf(target?.point);
        const x = num(pointRecord?.x) ?? num(input.x);
        const y = num(pointRecord?.y) ?? num(input.y);
        if (x !== null && y !== null) {
          const point = normalizedPointToDip(windowInfo, x, y);
          if (point) {
            return point;
          }
        }
        const { point } = inputTargetPoint(windowInfo, target);
        if (point) {
          return point;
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
        const from = inputTargetPoint(windowInfo, recordOf(input.from));
        const to = inputTargetPoint(windowInfo, recordOf(input.to));
        if (from.point && to.point) {
          return {
            x: (from.point.x + to.point.x) / 2,
            y: (from.point.y + to.point.y) / 2,
          };
        }
        return from.point ?? to.point;
      }
      const center = normalizedPointToDip(windowInfo, 500, 500);
      if (center) {
        return center;
      }
    }
    const area = screen.getPrimaryDisplay().workArea;
    return { x: area.x + area.width / 2, y: area.y + area.height / 2 };
  }

  private showApprovalOverlay(event: LiveEvent, requestId: string, actionLabel: string): void {
    if (this.approvalOverlay) {
      this.options.overlayManager.clearAction(this.approvalOverlay.id);
      this.approvalOverlay = undefined;
    }
    const name = (event.name ?? '').trim().toLowerCase();
    const input = liveEventInput(event);
    const windowInfo = this.options.windows.activeWindow();
    let point: { x: number; y: number } | null = null;
    let bounds: OverlayRect | undefined;
    if (windowInfo?.rect && input) {
      if (name === 'click' || name === 'scroll') {
        const target = recordOf(input.target);
        const direct = inputTargetPoint(windowInfo, target);
        point = direct.point;
        bounds = direct.bounds ?? undefined;
        if (!point) {
          const x = finiteNumber(input.x);
          const y = finiteNumber(input.y);
          if (x !== null && y !== null) {
            point = normalizedPointToDip(windowInfo, x, y);
          }
        }
      } else if (name === 'drag') {
        const from = inputTargetPoint(windowInfo, recordOf(input.from));
        const to = inputTargetPoint(windowInfo, recordOf(input.to));
        if (from.point && to.point) {
          point = {
            x: (from.point.x + to.point.x) / 2,
            y: (from.point.y + to.point.y) / 2,
          };
        } else {
          point = from.point ?? to.point;
        }
        bounds = from.bounds ?? to.bounds ?? undefined;
      }
      if (!point) {
        point = normalizedPointToDip(windowInfo, 500, 500);
      }
    }
    if (!point) {
      const area = screen.getPrimaryDisplay().workArea;
      point = { x: area.x + area.width / 2, y: area.y + area.height / 2 };
    }
    const locale = this.options.locale();
    const id = `approval:${event.callId?.trim() || requestId}`;
    this.options.overlayManager.showAction({
      id,
      kind: 'approval',
      label: translate(locale, 'overlay.action.waiting', { action: actionLabel }),
      screenX: point.x,
      screenY: point.y,
      boundsScreen: bounds,
      ttlMs: 120_000,
    });
    this.approvalOverlay = {
      id,
      callId: event.callId?.trim() || undefined,
    };
  }

  private showOverlayAction(event: LiveEvent): void {
    const report = event.action;
    const name = (event.name ?? report?.name ?? '').trim().toLowerCase();
    const kind = overlayActionKindForTool(name);
    if (!report || !kind) {
      return;
    }
    const windowInfo = windowInfoForAction(report, this.options.windows.activeWindow());
    if (!windowInfo) {
      return;
    }
    const locale = this.options.locale();
    const input = liveEventInput(event) ?? {};
    const label = overlayActionLabel(name, input, report, locale, describeApprovalAction);
    const target = reportPointToDip(windowInfo, report.target);
    const to = reportPointToDip(windowInfo, report.to);
    const cursorStart = reportPointToDip(windowInfo, report.cursorStart);
    const center = normalizedPointToDip(windowInfo, 500, 500);
    const bounds = physicalRectToDip(report.bounds) ?? undefined;
    const id = event.callId?.trim() || `action-${++this.overlayActionCounter}`;
    let spec: OverlayActionSpec | null = null;
    const base: Pick<OverlayActionSpec, 'id' | 'label'> = { id, label };
    switch (kind) {
      case 'drag': {
        if (!target || !to) {
          return;
        }
        const durationMs = Math.max(50, report.durationMs || 400);
        spec = {
          ...base,
          kind,
          screenX: to.x,
          screenY: to.y,
          fromScreenX: target.x,
          fromScreenY: target.y,
          toScreenX: to.x,
          toScreenY: to.y,
          cursorScreenX: cursorStart?.x,
          cursorScreenY: cursorStart?.y,
          button: (report.button || 'left').toLowerCase(),
          durationMs,
          glideMs: report.glideMs || 0,
          boundsScreen: bounds,
        };
        break;
      }
      case 'click': {
        if (!target) {
          return;
        }
        spec = {
          ...base,
          kind,
          screenX: target.x,
          screenY: target.y,
          cursorScreenX: cursorStart?.x,
          cursorScreenY: cursorStart?.y,
          button: (report.button || 'left').toLowerCase(),
          count: report.count || 1,
          durationMs: cursorStart ? report.durationMs || 180 : 0,
          boundsScreen: bounds,
        };
        break;
      }
      case 'scroll': {
        if (!target) {
          return;
        }
        spec = {
          ...base,
          kind,
          screenX: target.x,
          screenY: target.y,
          cursorScreenX: cursorStart?.x,
          cursorScreenY: cursorStart?.y,
          direction: (report.direction || 'down').toLowerCase(),
          amount: report.amount || 3,
          durationMs: cursorStart ? report.durationMs || 180 : 0,
          boundsScreen: bounds,
        };
        break;
      }
      case 'type': {
        const focus = target ?? cursorStart ?? center;
        if (!focus) {
          return;
        }
        const text = report.text ?? '';
        const chars = Array.from(text).length;
        spec = {
          ...base,
          kind,
          screenX: focus.x,
          screenY: focus.y,
          text,
          durationMs: Math.min(1800, Math.max(450, chars * 36)),
        };
        break;
      }
      case 'press': {
        const focus = target ?? cursorStart ?? center;
        if (!focus) {
          return;
        }
        const keys = report.keys ?? [];
        spec = {
          ...base,
          kind,
          screenX: focus.x,
          screenY: focus.y,
          keys,
          durationMs: Math.min(1400, Math.max(350, keys.length * 170)),
        };
        break;
      }
      case 'open': {
        const focus = target ?? center;
        if (!focus) {
          return;
        }
        spec = {
          ...base,
          kind,
          screenX: focus.x,
          screenY: focus.y,
        };
        break;
      }
      case 'approval':
        return;
    }
    if (!spec) {
      return;
    }
    this.clearApprovalOverlay(event.callId?.trim() || undefined);
    this.options.overlayManager.showAction(spec);
  }

  private clearApprovalOverlay(callId?: string): void {
    const pending = this.approvalOverlay;
    if (!pending) {
      return;
    }
    if (callId && pending.callId && pending.callId !== callId) {
      return;
    }
    this.options.overlayManager.clearAction(pending.id);
    this.approvalOverlay = undefined;
  }

  private finishOverlayActions(event: LiveEvent): void {
    const callId = event.callId?.trim();
    const result = classifyOverlayResult(event, this.options.locale());
    const ttlMs = result.outcome === 'takeover' ? 2200 : undefined;
    if (callId) {
      this.options.overlayManager.finishAction({ id: callId, ...result, ttlMs });
    }
    const pending = this.approvalOverlay;
    if (!pending) {
      return;
    }
    if (callId && pending.callId && pending.callId !== callId) {
      return;
    }
    this.options.overlayManager.finishAction({ id: pending.id, ...result, ttlMs });
    this.approvalOverlay = undefined;
  }
}
