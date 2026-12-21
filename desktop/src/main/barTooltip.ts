import { BrowserWindow, screen } from 'electron';
import type { BarAnchor } from '../shared/bar';
import { translate, type Locale } from '../shared/i18n';
import { BAR_TOOLTIP_PAD, tooltipBounds } from '../shared/barLayout';

export interface BarTooltipManagerOptions {
  locale(): Locale;
  contentProtection(): boolean;
}

const TOOLTIP_HTML = `<!doctype html>
<html>
<head>
<meta charset="utf-8" />
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'" />
<style>
  html, body {
    margin: 0;
    width: 100%;
    height: 100%;
    background: transparent;
    overflow: hidden;
    user-select: none;
  }
  body {
    padding: ${BAR_TOOLTIP_PAD}px;
    box-sizing: border-box;
    font-family: Inter, -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC',
      'Microsoft YaHei', 'Noto Sans SC', sans-serif;
  }
  #tip {
    display: inline-block;
    padding: 7px 12px;
    border-radius: 999px;
    border: 1px solid #223352;
    background: rgba(11, 19, 34, 0.97);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
    color: #cbd5e1;
    font-size: 11px;
    line-height: 1.2;
    white-space: nowrap;
  }
</style>
</head>
<body><div id="tip"></div></body>
</html>`;

const TOOLTIP_HTML_URL = `data:text/html;charset=utf-8,${encodeURIComponent(TOOLTIP_HTML)}`;

/**
 * Display-only hover hint in its own click-through window. Resizing the bar
 * window to reveal a tooltip causes synthetic pointerleave/pointerenter events
 * on Windows, which makes a hover hint flicker; a separate fixed window avoids
 * touching the bar's bounds while the pointer is over the orb.
 */
export class BarTooltipManager {
  private window: BrowserWindow | null = null;
  private loaded = false;
  private showToken = 0;
  private pendingShow: (() => void) | null = null;
  private contentProtection: boolean;

  constructor(private readonly options: BarTooltipManagerOptions) {
    this.contentProtection = options.contentProtection();
  }

  show(barBounds: Electron.Rectangle, anchor: BarAnchor): void {
    const token = ++this.showToken;
    const window = this.ensureWindow();
    if (!window || window.isDestroyed()) {
      return;
    }
    const text = translate(this.options.locale(), 'bar.orb.title');
    const apply = () => {
      if (token !== this.showToken || !this.loaded || !this.window || this.window.isDestroyed()) {
        return;
      }
      const target = this.window;
      void target.webContents
        .executeJavaScript(
          `(() => {
            const tip = document.getElementById('tip');
            if (!tip) return null;
            tip.textContent = ${JSON.stringify(text)};
            const rect = tip.getBoundingClientRect();
            return { width: rect.width, height: rect.height };
          })()`,
        )
        .then((size: { width?: number; height?: number } | null) => {
          if (
            token !== this.showToken ||
            !size ||
            typeof size.width !== 'number' ||
            typeof size.height !== 'number' ||
            !this.window ||
            this.window.isDestroyed()
          ) {
            return;
          }
          const workArea = screen.getDisplayMatching(barBounds).workArea;
          const bounds = tooltipBounds(workArea, barBounds, anchor, size.width, size.height);
          target.setBounds(bounds);
          if (!target.isVisible()) {
            target.showInactive();
          }
        })
        .catch(() => undefined);
    };
    if (this.loaded) {
      apply();
    } else {
      this.pendingShow = apply;
    }
  }

  hide(): void {
    this.showToken++;
    this.pendingShow = null;
    if (this.window && !this.window.isDestroyed() && this.window.isVisible()) {
      this.window.hide();
    }
  }

  setContentProtection(enabled: boolean): void {
    this.contentProtection = enabled;
    if (this.window && !this.window.isDestroyed()) {
      try {
        this.window.setContentProtection(enabled);
      } catch {
        // Best effort across platforms.
      }
    }
  }

  dispose(): void {
    this.hide();
    if (this.window && !this.window.isDestroyed()) {
      this.window.destroy();
    }
    this.window = null;
    this.loaded = false;
  }

  private ensureWindow(): BrowserWindow | null {
    if (this.window && !this.window.isDestroyed()) {
      return this.window;
    }
    const window = new BrowserWindow({
      width: 320,
      height: 48,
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
      ...(process.platform === 'win32' ? { type: 'toolbar' } : {}),
      webPreferences: {
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        backgroundThrottling: false,
      },
    });
    this.window = window;
    this.loaded = false;
    if (this.contentProtection) {
      try {
        window.setContentProtection(true);
      } catch {
        // Best effort across platforms.
      }
    }
    try {
      window.setAlwaysOnTop(true, 'screen-saver');
    } catch {
      window.setAlwaysOnTop(true);
    }
    window.setIgnoreMouseEvents(true);
    window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    window.webContents.on('will-navigate', (event) => event.preventDefault());
    window.webContents.on('did-finish-load', () => {
      if (this.window !== window || window.isDestroyed()) {
        return;
      }
      this.loaded = true;
      const pending = this.pendingShow;
      this.pendingShow = null;
      if (pending) {
        pending();
      }
    });
    window.on('closed', () => {
      if (this.window === window) {
        this.window = null;
        this.loaded = false;
        this.pendingShow = null;
      }
    });
    void window.loadURL(TOOLTIP_HTML_URL);
    return window;
  }
}
