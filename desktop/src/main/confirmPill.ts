import { BrowserWindow, screen, type WebContents } from 'electron';
import { IPC } from '../shared/ipc';
import { localeArgValue, translate, type Locale } from '../shared/i18n';
import type { PillApproval } from '../shared/pill';

export interface ConfirmPillAnchor {
  x: number;
  y: number;
}

export interface ConfirmPillShowSpec {
  approval: PillApproval;
  anchor: ConfirmPillAnchor;
}

export interface ConfirmPillManagerOptions {
  preloadPath: string;
  htmlPath: string;
  contentProtection?: boolean;
  getLocale?: () => Locale;
}

const PILL_WIDTH = 520;
const PILL_DEFAULT_HEIGHT = 124;
const PILL_MIN_HEIGHT = 56;
const PILL_MAX_HEIGHT = 360;
const DISPLAY_MARGIN = 10;
const ANCHOR_GAP = 16;
const REVEAL_FALLBACK_MS = 90;

function clamp(value: number, min: number, max: number): number {
  if (max < min) {
    return min;
  }
  return Math.min(Math.max(value, min), max);
}

export class ConfirmPillManager {
  private window: BrowserWindow | null = null;
  private loaded = false;
  private current: ConfirmPillShowSpec | null = null;
  private height = PILL_DEFAULT_HEIGHT;
  private awaitingLayout = false;
  private revealTimer: NodeJS.Timeout | null = null;
  private disposed = false;

  constructor(private readonly options: ConfirmPillManagerOptions) {
    this.ensureWindow();
  }

  show(spec: ConfirmPillShowSpec): void {
    if (this.disposed) {
      return;
    }
    this.current = spec;
    const window = this.ensureWindow();
    if (!window || window.isDestroyed() || !this.loaded) {
      return;
    }
    this.beginShow();
  }

  hide(): void {
    this.current = null;
    this.cancelReveal();
    this.awaitingLayout = false;
    if (!this.window || this.window.isDestroyed()) {
      return;
    }
    if (this.loaded) {
      this.window.webContents.send(IPC.PILL_HIDE);
    }
    if (this.window.isVisible()) {
      this.window.hide();
    }
  }

  hideForRequest(requestId: string): void {
    if (this.current?.approval.requestId === requestId) {
      this.hide();
    }
  }

  setHeight(rawHeight: number): void {
    if (!Number.isFinite(rawHeight)) {
      return;
    }
    const next = clamp(Math.ceil(rawHeight), PILL_MIN_HEIGHT, PILL_MAX_HEIGHT);
    const changed = next !== this.height;
    this.height = next;
    if (!this.current || !this.window || this.window.isDestroyed()) {
      return;
    }
    if (changed) {
      this.positionWindow();
    }
    if (this.awaitingLayout && this.loaded) {
      this.reveal();
    }
  }

  setContentProtection(enabled: boolean): void {
    this.options.contentProtection = enabled;
    if (this.window && !this.window.isDestroyed()) {
      try {
        this.window.setContentProtection(enabled);
      } catch {
        // Content protection is best-effort across platforms.
      }
    }
  }

  handleDisplayChange(): void {
    if (!this.current || !this.window || this.window.isDestroyed()) {
      return;
    }
    this.positionWindow();
  }

  setTitle(title: string): void {
    if (this.window && !this.window.isDestroyed()) {
      this.window.setTitle(title);
    }
  }

  isFocused(): boolean {
    return Boolean(
      this.window &&
        !this.window.isDestroyed() &&
        this.window.isVisible() &&
        this.window.isFocused(),
    );
  }

  isSender(webContents: WebContents): boolean {
    return Boolean(
      this.window && !this.window.isDestroyed() && this.window.webContents === webContents,
    );
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    this.current = null;
    this.cancelReveal();
    if (this.window && !this.window.isDestroyed()) {
      this.window.destroy();
    }
    this.window = null;
    this.loaded = false;
    this.awaitingLayout = false;
  }

  private ensureWindow(): BrowserWindow | null {
    if (this.disposed) {
      return null;
    }
    if (this.window && !this.window.isDestroyed()) {
      return this.window;
    }
    const locale = this.options.getLocale?.() ?? 'en';
    const window = new BrowserWindow({
      width: PILL_WIDTH,
      height: this.height,
      title: translate(locale, 'main.window.pillTitle'),
      frame: false,
      transparent: true,
      resizable: false,
      movable: false,
      minimizable: false,
      maximizable: false,
      fullscreenable: false,
      focusable: true,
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
    this.window = window;
    this.loaded = false;
    if (this.options.contentProtection !== false) {
      try {
        window.setContentProtection(true);
      } catch {
        // Content protection is best-effort across platforms.
      }
    }
    try {
      window.setAlwaysOnTop(true, 'screen-saver');
    } catch {
      window.setAlwaysOnTop(true);
    }
    window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    window.webContents.on('will-navigate', (event) => event.preventDefault());
    window.webContents.on('did-finish-load', () => {
      if (this.window !== window || window.isDestroyed()) {
        return;
      }
      this.loaded = true;
      this.positionWindow();
      if (this.current) {
        this.beginShow();
      }
    });
    window.on('closed', () => {
      if (this.window === window) {
        this.window = null;
        this.loaded = false;
        this.awaitingLayout = false;
      }
    });
    void window.loadFile(this.options.htmlPath);
    return window;
  }

  private beginShow(): void {
    const window = this.window;
    const current = this.current;
    if (!window || window.isDestroyed() || !this.loaded || !current) {
      return;
    }
    this.cancelReveal();
    if (window.isVisible()) {
      this.positionWindow();
      window.webContents.send(IPC.PILL_SHOW, current.approval);
      return;
    }
    this.awaitingLayout = true;
    this.positionWindow();
    window.webContents.send(IPC.PILL_SHOW, current.approval);
    this.revealTimer = setTimeout(() => {
      this.revealTimer = null;
      this.reveal();
    }, REVEAL_FALLBACK_MS);
  }

  private reveal(): void {
    this.cancelReveal();
    this.awaitingLayout = false;
    const window = this.window;
    if (!window || window.isDestroyed() || !this.current || !this.loaded) {
      return;
    }
    this.positionWindow();
    if (!window.isVisible()) {
      window.showInactive();
    }
  }

  private cancelReveal(): void {
    if (this.revealTimer) {
      clearTimeout(this.revealTimer);
      this.revealTimer = null;
    }
  }

  private positionWindow(): void {
    const window = this.window;
    const current = this.current;
    if (!window || window.isDestroyed() || !current) {
      return;
    }
    const display = screen.getDisplayNearestPoint({
      x: Math.round(current.anchor.x),
      y: Math.round(current.anchor.y),
    });
    const area = display.workArea;
    const width = PILL_WIDTH;
    const height = this.height;
    const minX = area.x + DISPLAY_MARGIN;
    const maxX = area.x + area.width - width - DISPLAY_MARGIN;
    const minY = area.y + DISPLAY_MARGIN;
    const maxY = area.y + area.height - height - DISPLAY_MARGIN;
    const x = clamp(Math.round(current.anchor.x - width / 2), minX, maxX);
    const spaceBelow = area.y + area.height - (current.anchor.y + ANCHOR_GAP) - DISPLAY_MARGIN;
    const spaceAbove = current.anchor.y - ANCHOR_GAP - (area.y + DISPLAY_MARGIN);
    let preferredY: number;
    if (spaceBelow >= height) {
      preferredY = current.anchor.y + ANCHOR_GAP;
    } else if (spaceAbove >= height) {
      preferredY = current.anchor.y - ANCHOR_GAP - height;
    } else if (spaceBelow >= spaceAbove) {
      preferredY = current.anchor.y + ANCHOR_GAP;
    } else {
      preferredY = current.anchor.y - ANCHOR_GAP - height;
    }
    const y = clamp(Math.round(preferredY), minY, maxY);
    window.setBounds({
      x: Math.round(x),
      y: Math.round(y),
      width,
      height,
    });
  }
}
