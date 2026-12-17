import { BrowserWindow, screen } from 'electron';
import { IPC } from '../shared/ipc';
import { localeArgValue, translate, type Locale } from '../shared/i18n';
import type {
  OverlayClear,
  OverlayMark,
  OverlayMarkKind,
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

interface DisplayState {
  displayId: number;
  bounds: Electron.Rectangle;
  window: BrowserWindow;
  loaded: boolean;
  marks: Map<string, OverlayMark>;
  hideTimer: NodeJS.Timeout | null;
}

interface MarkRecord {
  displayId: number;
  timer: NodeJS.Timeout | null;
}

export interface OverlayManagerOptions {
  preloadPath: string;
  htmlPath: string;
  contentProtection?: boolean;
  getLocale?: () => Locale;
}

export class OverlayManager {
  private readonly displays = new Map<number, DisplayState>();
  private readonly records = new Map<string, MarkRecord>();
  private suppressed = false;
  private disposed = false;

  constructor(private readonly options: OverlayManagerOptions) {}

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

  clearAll(immediate = false): void {
    for (const record of this.records.values()) {
      if (record.timer) {
        clearTimeout(record.timer);
      }
    }
    this.records.clear();
    for (const state of this.displays.values()) {
      state.marks.clear();
      if (state.window.isDestroyed()) {
        continue;
      }
      if (state.loaded) {
        state.window.webContents.send(IPC.OVERLAY_CLEAR, { all: true } satisfies OverlayClear);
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
        additionalArguments: [localeArgValue(locale)],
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
      hideTimer: null,
    };
    this.displays.set(display.id, state);
    window.webContents.on('did-finish-load', () => {
      if (this.displays.get(display.id) !== state || window.isDestroyed()) {
        return;
      }
      state.loaded = true;
      for (const mark of state.marks.values()) {
        window.webContents.send(IPC.OVERLAY_MARK, mark);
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
    if (state.marks.size > 0) {
      return;
    }
    if (state.hideTimer) {
      clearTimeout(state.hideTimer);
    }
    state.hideTimer = setTimeout(() => {
      state.hideTimer = null;
      if (state.marks.size === 0 && !state.window.isDestroyed()) {
        state.window.hide();
      }
    }, 240);
  }
}
