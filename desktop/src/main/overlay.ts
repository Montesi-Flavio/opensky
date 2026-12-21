import { BrowserWindow, screen } from 'electron';
import { IPC } from '../shared/ipc';
import { localeArgValue, translate, type Locale } from '../shared/i18n';
import { displayIdsForSegment } from '../shared/geometry';
import { actionFeedbackArgValue, type ActionFeedbackMode } from '../shared/settings';
import type {
  OverlayAction,
  OverlayActionClear,
  OverlayActionKind,
  OverlayActionResult,
  OverlayActionOutcome,
  OverlayClear,
  OverlayMark,
  OverlayMarkKind,
  OverlayRect,
  OverlayTone,
} from '../shared/overlay';

export interface OverlayMarkSpec {
  id: string;
  kind: OverlayMarkKind;
  screenX: number;
  screenY: number;
  toScreenX?: number;
  toScreenY?: number;
  label?: string;
  tone?: OverlayTone;
  ttlMs?: number;
}

/** Screen-space (DIP) description of an in-flight AI action. */
export interface OverlayActionSpec {
  id: string;
  kind: OverlayActionKind;
  label: string;
  screenX: number;
  screenY: number;
  fromScreenX?: number;
  fromScreenY?: number;
  toScreenX?: number;
  toScreenY?: number;
  cursorScreenX?: number;
  cursorScreenY?: number;
  boundsScreen?: OverlayRect;
  button?: string;
  count?: number;
  direction?: string;
  amount?: number;
  keys?: string[];
  text?: string;
  durationMs?: number;
  glideMs?: number;
  ttlMs?: number;
}

export interface OverlayActionResultSpec {
  id: string;
  outcome: OverlayActionOutcome;
  label: string;
  ttlMs?: number;
}

interface DisplayState {
  displayId: number;
  bounds: Electron.Rectangle;
  window: BrowserWindow;
  loaded: boolean;
  marks: Map<string, OverlayMark>;
  actions: Map<string, OverlayAction>;
  actionResults: Map<string, OverlayActionResult>;
  hideTimer: NodeJS.Timeout | null;
}

interface MarkRecord {
  displayId: number;
  timer: NodeJS.Timeout | null;
}

interface ActionRecord {
  displayIds: number[];
  timer: NodeJS.Timeout | null;
}

const DEFAULT_ACTION_TTL_MS = 15_000;
const ACTION_RESULT_HOLD_MS = 3200;

export interface OverlayManagerOptions {
  preloadPath: string;
  htmlPath: string;
  contentProtection?: boolean;
  actionFeedback?: ActionFeedbackMode;
  getLocale?: () => Locale;
}

function localActionForDisplay(
  spec: OverlayActionSpec,
  display: Electron.Display,
  primary: boolean,
): OverlayAction {
  const offsetX = display.bounds.x;
  const offsetY = display.bounds.y;
  return {
    id: spec.id,
    kind: spec.kind,
    label: spec.label,
    x: spec.screenX - offsetX,
    y: spec.screenY - offsetY,
    fromX: spec.fromScreenX !== undefined ? spec.fromScreenX - offsetX : undefined,
    fromY: spec.fromScreenY !== undefined ? spec.fromScreenY - offsetY : undefined,
    toX: spec.toScreenX !== undefined ? spec.toScreenX - offsetX : undefined,
    toY: spec.toScreenY !== undefined ? spec.toScreenY - offsetY : undefined,
    cursorX: spec.cursorScreenX !== undefined ? spec.cursorScreenX - offsetX : undefined,
    cursorY: spec.cursorScreenY !== undefined ? spec.cursorScreenY - offsetY : undefined,
    bounds: spec.boundsScreen
      ? {
          x: spec.boundsScreen.x - offsetX,
          y: spec.boundsScreen.y - offsetY,
          width: spec.boundsScreen.width,
          height: spec.boundsScreen.height,
        }
      : undefined,
    button: spec.button,
    count: spec.count,
    direction: spec.direction,
    amount: spec.amount,
    keys: spec.keys ? [...spec.keys] : undefined,
    text: spec.text,
    durationMs: spec.durationMs,
    glideMs: spec.glideMs,
    primary,
    createdAt: Date.now(),
  };
}

export class OverlayManager {
  private readonly displays = new Map<number, DisplayState>();
  private readonly records = new Map<string, MarkRecord>();
  private readonly actionRecords = new Map<string, ActionRecord>();
  private suppressed = false;
  private disposed = false;
  private actionFeedback: ActionFeedbackMode;

  constructor(private readonly options: OverlayManagerOptions) {
    this.actionFeedback = options.actionFeedback ?? 'auto';
  }

  showMark(spec: OverlayMarkSpec): void {
    if (this.suppressed || this.disposed) {
      return;
    }
    const display = screen.getDisplayNearestPoint({
      x: Math.round(spec.screenX),
      y: Math.round(spec.screenY),
    });
    const state = this.ensureDisplay(display);
    const local: OverlayMark = {
      id: spec.id,
      kind: spec.kind,
      x: spec.screenX - display.bounds.x,
      y: spec.screenY - display.bounds.y,
      toX: spec.toScreenX !== undefined ? spec.toScreenX - display.bounds.x : undefined,
      toY: spec.toScreenY !== undefined ? spec.toScreenY - display.bounds.y : undefined,
      label: spec.label,
      tone: spec.tone,
      createdAt: Date.now(),
    };
    state.marks.set(local.id, local);
    if (state.hideTimer) {
      clearTimeout(state.hideTimer);
      state.hideTimer = null;
    }
    if (!state.window.isDestroyed()) {
      if (!state.window.isVisible()) {
        state.window.showInactive();
      }
      if (state.loaded) {
        state.window.webContents.send(IPC.OVERLAY_MARK, local);
      }
    }
    const existing = this.records.get(spec.id);
    if (existing?.timer) {
      clearTimeout(existing.timer);
    }
    let timer: NodeJS.Timeout | null = null;
    if (spec.ttlMs && spec.ttlMs > 0) {
      timer = setTimeout(() => {
        this.clearMark(spec.id);
      }, spec.ttlMs);
    }
    this.records.set(spec.id, { displayId: display.id, timer });
  }

  clearMark(id: string): void {
    const record = this.records.get(id);
    if (!record) {
      return;
    }
    if (record.timer) {
      clearTimeout(record.timer);
    }
    this.records.delete(id);
    const state = this.displays.get(record.displayId);
    if (!state) {
      return;
    }
    state.marks.delete(id);
    if (!state.window.isDestroyed() && state.loaded) {
      state.window.webContents.send(IPC.OVERLAY_CLEAR, { ids: [id] } satisfies OverlayClear);
    }
    this.scheduleHideIfEmpty(state);
  }

  clearMarks(ids: string[]): void {
    for (const id of ids) {
      this.clearMark(id);
    }
  }

  showAction(spec: OverlayActionSpec): void {
    if (this.suppressed || this.disposed) {
      return;
    }
    const allDisplays = screen.getAllDisplays();
    let targetDisplays: Electron.Display[];
    let primaryDisplayId: number;
    if (
      spec.kind === 'drag' &&
      spec.fromScreenX !== undefined &&
      spec.fromScreenY !== undefined &&
      spec.toScreenX !== undefined &&
      spec.toScreenY !== undefined
    ) {
      const intersecting = displayIdsForSegment(
        { x: spec.fromScreenX, y: spec.fromScreenY },
        { x: spec.toScreenX, y: spec.toScreenY },
        allDisplays.map((display) => ({ id: display.id, ...display.bounds })),
      );
      const matched = allDisplays.filter((display) => intersecting.includes(display.id));
      targetDisplays =
        matched.length > 0
          ? matched
          : [
              screen.getDisplayNearestPoint({
                x: Math.round(spec.screenX),
                y: Math.round(spec.screenY),
              }),
            ];
      const primaryDisplay = screen.getDisplayNearestPoint({
        x: Math.round(spec.toScreenX),
        y: Math.round(spec.toScreenY),
      });
      primaryDisplayId = primaryDisplay.id;
      if (!targetDisplays.some((display) => display.id === primaryDisplayId)) {
        targetDisplays = [...targetDisplays, primaryDisplay];
      }
    } else {
      const display = screen.getDisplayNearestPoint({
        x: Math.round(spec.screenX),
        y: Math.round(spec.screenY),
      });
      targetDisplays = [display];
      primaryDisplayId = display.id;
    }

    // Only one AI action visual is active at a time; a new action replaces
    // the previous mark/result on every display so feedback never piles up.
    for (const otherId of [...this.actionRecords.keys()]) {
      this.clearAction(otherId);
    }

    const displayIds: number[] = [];
    for (const display of targetDisplays) {
      const state = this.ensureDisplay(display);
      const local = localActionForDisplay(
        spec,
        display,
        display.id === primaryDisplayId,
      );
      state.actions.set(local.id, local);
      state.actionResults.delete(local.id);
      if (state.hideTimer) {
        clearTimeout(state.hideTimer);
        state.hideTimer = null;
      }
      if (!state.window.isDestroyed()) {
        if (!state.window.isVisible()) {
          state.window.showInactive();
        }
        if (state.loaded) {
          state.window.webContents.send(IPC.OVERLAY_ACTION, local);
        }
      }
      displayIds.push(display.id);
    }
    const ttl = spec.ttlMs && spec.ttlMs > 0 ? spec.ttlMs : DEFAULT_ACTION_TTL_MS;
    const timer = setTimeout(() => {
      this.clearAction(spec.id);
    }, ttl);
    this.actionRecords.set(spec.id, { displayIds, timer });
  }

  finishAction(spec: OverlayActionResultSpec): void {
    if (this.suppressed || this.disposed) {
      return;
    }
    const record = this.actionRecords.get(spec.id);
    if (!record) {
      return;
    }
    if (record.timer) {
      clearTimeout(record.timer);
    }
    const result: OverlayActionResult = {
      id: spec.id,
      outcome: spec.outcome,
      label: spec.label,
    };
    for (const displayId of record.displayIds) {
      const state = this.displays.get(displayId);
      if (!state || !state.actions.has(spec.id)) {
        continue;
      }
      state.actionResults.set(spec.id, result);
      if (!state.window.isDestroyed()) {
        if (!state.window.isVisible()) {
          state.window.showInactive();
        }
        if (state.loaded) {
          state.window.webContents.send(IPC.OVERLAY_ACTION_RESULT, result);
        }
      }
    }
    const hold = spec.ttlMs && spec.ttlMs > 0 ? spec.ttlMs : ACTION_RESULT_HOLD_MS;
    record.timer = setTimeout(() => {
      this.clearAction(spec.id);
    }, hold);
  }

  clearAction(id: string): void {
    const record = this.actionRecords.get(id);
    if (!record) {
      return;
    }
    if (record.timer) {
      clearTimeout(record.timer);
    }
    this.actionRecords.delete(id);
    for (const displayId of record.displayIds) {
      const state = this.displays.get(displayId);
      if (!state) {
        continue;
      }
      const hadAction = state.actions.delete(id);
      const hadResult = state.actionResults.delete(id);
      if ((hadAction || hadResult) && !state.window.isDestroyed() && state.loaded) {
        state.window.webContents.send(IPC.OVERLAY_ACTION_CLEAR, {
          ids: [id],
        } satisfies OverlayActionClear);
      }
      this.scheduleHideIfEmpty(state);
    }
  }

  clearAll(immediate = false): void {
    for (const record of this.records.values()) {
      if (record.timer) {
        clearTimeout(record.timer);
      }
    }
    this.records.clear();
    for (const record of this.actionRecords.values()) {
      if (record.timer) {
        clearTimeout(record.timer);
      }
    }
    this.actionRecords.clear();
    for (const state of this.displays.values()) {
      state.marks.clear();
      state.actions.clear();
      state.actionResults.clear();
      if (state.window.isDestroyed()) {
        continue;
      }
      if (state.loaded) {
        state.window.webContents.send(IPC.OVERLAY_CLEAR, { all: true } satisfies OverlayClear);
        state.window.webContents.send(IPC.OVERLAY_ACTION_CLEAR, {
          all: true,
        } satisfies OverlayActionClear);
      }
      if (immediate) {
        if (state.hideTimer) {
          clearTimeout(state.hideTimer);
          state.hideTimer = null;
        }
        state.window.hide();
      } else {
        this.scheduleHideIfEmpty(state);
      }
    }
  }

  suppress(): void {
    this.suppressed = true;
    this.clearAll(true);
  }

  resume(): void {
    this.suppressed = false;
  }

  setContentProtection(enabled: boolean): void {
    this.options.contentProtection = enabled;
    for (const state of this.displays.values()) {
      if (state.window.isDestroyed()) {
        continue;
      }
      try {
        state.window.setContentProtection(enabled);
      } catch {
        // Content protection is best-effort across platforms.
      }
    }
  }

  setTitle(title: string): void {
    for (const state of this.displays.values()) {
      if (!state.window.isDestroyed()) {
        state.window.setTitle(title);
      }
    }
  }

  setActionFeedback(mode: ActionFeedbackMode): void {
    this.actionFeedback = mode;
    for (const state of this.displays.values()) {
      if (!state.window.isDestroyed() && state.loaded) {
        state.window.webContents.send(IPC.OVERLAY_ACTION_FEEDBACK, mode);
      }
    }
  }

  handleDisplayChange(): void {
    this.clearAll(true);
    const states = [...this.displays.values()];
    this.displays.clear();
    for (const state of states) {
      if (state.hideTimer) {
        clearTimeout(state.hideTimer);
        state.hideTimer = null;
      }
      if (!state.window.isDestroyed()) {
        state.window.destroy();
      }
    }
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    this.clearAll(true);
    for (const state of this.displays.values()) {
      if (state.hideTimer) {
        clearTimeout(state.hideTimer);
        state.hideTimer = null;
      }
      if (!state.window.isDestroyed()) {
        state.window.destroy();
      }
    }
    this.displays.clear();
  }

  private ensureDisplay(display: Electron.Display): DisplayState {
    const existing = this.displays.get(display.id);
    if (
      existing &&
      !existing.window.isDestroyed() &&
      existing.bounds.x === display.bounds.x &&
      existing.bounds.y === display.bounds.y &&
      existing.bounds.width === display.bounds.width &&
      existing.bounds.height === display.bounds.height
    ) {
      return existing;
    }
    if (existing && !existing.window.isDestroyed()) {
      existing.window.destroy();
    }

    const locale = this.options.getLocale?.() ?? 'en';
    const window = new BrowserWindow({
      x: display.bounds.x,
      y: display.bounds.y,
      width: display.bounds.width,
      height: display.bounds.height,
      title: translate(locale, 'main.window.overlayTitle'),
      frame: false,
      transparent: true,
      resizable: false,
      movable: false,
      focusable: false,
      skipTaskbar: true,
      alwaysOnTop: true,
      show: false,
      hasShadow: false,
      backgroundColor: '#00000000',
      webPreferences: {
        preload: this.options.preloadPath,
        additionalArguments: [localeArgValue(locale), actionFeedbackArgValue(this.actionFeedback)],
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: false,
        backgroundThrottling: false,
      },
    });
    try {
      window.setAlwaysOnTop(true, 'screen-saver');
    } catch {
      window.setAlwaysOnTop(true);
    }
    if (this.options.contentProtection !== false) {
      try {
        window.setContentProtection(true);
      } catch {
        // Content protection is best-effort across platforms.
      }
    }
    window.setIgnoreMouseEvents(true);
    window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    window.webContents.on('will-navigate', (event) => event.preventDefault());

    const state: DisplayState = {
      displayId: display.id,
      bounds: { ...display.bounds },
      window,
      loaded: false,
      marks: new Map(),
      actions: new Map(),
      actionResults: new Map(),
      hideTimer: null,
    };
    this.displays.set(display.id, state);
    window.webContents.on('did-finish-load', () => {
      if (this.displays.get(display.id) !== state || window.isDestroyed()) {
        return;
      }
      state.loaded = true;
      window.webContents.send(IPC.OVERLAY_ACTION_FEEDBACK, this.actionFeedback);
      for (const mark of state.marks.values()) {
        window.webContents.send(IPC.OVERLAY_MARK, mark);
      }
      for (const action of state.actions.values()) {
        window.webContents.send(IPC.OVERLAY_ACTION, action);
      }
      for (const result of state.actionResults.values()) {
        window.webContents.send(IPC.OVERLAY_ACTION_RESULT, result);
      }
    });
    window.on('closed', () => {
      if (this.displays.get(display.id) === state) {
        this.displays.delete(display.id);
      }
    });
    void window.loadFile(this.options.htmlPath);
    return state;
  }

  private scheduleHideIfEmpty(state: DisplayState): void {
    if (state.marks.size > 0 || state.actions.size > 0) {
      return;
    }
    if (state.hideTimer) {
      clearTimeout(state.hideTimer);
    }
    state.hideTimer = setTimeout(() => {
      state.hideTimer = null;
      if (state.marks.size === 0 && state.actions.size === 0 && !state.window.isDestroyed()) {
        state.window.hide();
      }
    }, 240);
  }
}
