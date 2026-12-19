import {
  BrowserWindow,
  globalShortcut,
  Menu,
  nativeImage,
  screen,
  Tray,
  webContents,
  type WebContents,
} from 'electron';
import path from 'node:path';
import { translate, type Locale } from '../shared/i18n';
import type { AppSettings } from '../shared/settings';
import type { BarState, ConsoleSection } from '../shared/bar';
import type { ConfigView, LiveEvent, SidecarStatus, WindowInfo } from '../shared/rpc';
import { IPC } from '../shared/ipc';
import type { UpdateState } from '../shared/updates';
import { localeArgValue } from '../shared/i18n';
import { LISTEN_TOGGLE_ACCELERATOR, SHOW_BAR_ACCELERATOR } from '../shared/shortcuts';
import { resolveIconPath } from './appPaths';
import type { ConfirmPillManager } from './confirmPill';
import type { OverlayManager } from './overlay';
import type { RpcWindowKind } from './rpcBridge';

export interface WindowManagerOptions {
  settings(): AppSettings;
  locale(): Locale;
  status(): SidecarStatus;
  sidecarConfig(): ConfigView | null;
  queryActiveWindow(): Promise<WindowInfo | null>;
  contentProtectionEnabled(): boolean;
  isLiveActive(): boolean;
  isQuitting(): boolean;
  overlayManager: OverlayManager;
  confirmPillManager: ConfirmPillManager;
  onQuit(): void;
}

const BAR_WIDTH = 560;
const BAR_INITIAL_HEIGHT = 132;
const BAR_MIN_HEIGHT = 64;
const BAR_MAX_HEIGHT = 360;

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * Owns the console, Dive Bar and onboarding windows, the tray, bar geometry,
 * active-window tracking, content protection and locale application.
 */
export class WindowManager {
  private mainWindow: BrowserWindow | null = null;
  private barWindow: BrowserWindow | null = null;
  private onboardingWindow: BrowserWindow | null = null;
  private onboardingFirstRun = false;
  private onboardingCompleted = false;
  private tray: Tray | null = null;
  private trayHintShown = false;
  private barClickThrough = false;
  private activeWindowInfo: WindowInfo | null = null;
  private previousWindowId: string | null = null;
  private activeWindowPollTimer: NodeJS.Timeout | null = null;
  private activeWindowPollInFlight = false;
  private pendingListeningToggle = false;
  private appliedLocale: Locale;

  constructor(private readonly options: WindowManagerOptions) {
    this.appliedLocale = options.locale();
  }

  windowForSender(sender: WebContents): BrowserWindow | null {
    if (this.mainWindow && !this.mainWindow.isDestroyed() && this.mainWindow.webContents === sender) {
      return this.mainWindow;
    }
    if (
      this.onboardingWindow &&
      !this.onboardingWindow.isDestroyed() &&
      this.onboardingWindow.webContents === sender
    ) {
      return this.onboardingWindow;
    }
    return null;
  }

  windowKindOf(sender: WebContents): RpcWindowKind | null {
    if (this.barWindow && !this.barWindow.isDestroyed() && sender === this.barWindow.webContents) {
      return 'bar';
    }
    if (this.mainWindow && !this.mainWindow.isDestroyed() && sender === this.mainWindow.webContents) {
      return 'console';
    }
    if (
      this.onboardingWindow &&
      !this.onboardingWindow.isDestroyed() &&
      sender === this.onboardingWindow.webContents
    ) {
      return 'onboarding';
    }
    if (this.options.confirmPillManager.isSender(sender)) {
      return 'pill';
    }
    return null;
  }

  isConsoleVisible(): boolean {
    return Boolean(this.mainWindow && !this.mainWindow.isDestroyed() && this.mainWindow.isVisible());
  }

  isBarVisible(): boolean {
    return Boolean(this.barWindow && !this.barWindow.isDestroyed() && this.barWindow.isVisible());
  }

  isBarFocused(): boolean {
    return Boolean(this.barWindow && !this.barWindow.isDestroyed() && this.barWindow.isFocused());
  }

  activeWindow(): WindowInfo | null {
    return this.activeWindowInfo;
  }

  previousWindow(): string | null {
    return this.previousWindowId;
  }

  hidePillForRequest(requestId: string): void {
    this.options.confirmPillManager.hideForRequest(requestId);
  }

  prepareForApproval(): void {
    if (
      this.mainWindow &&
      !this.mainWindow.isDestroyed() &&
      this.mainWindow.isVisible()
    ) {
      this.mainWindow.flashFrame(false);
      this.mainWindow.hide();
      this.showBarInactive();
    } else if (!this.isConsoleVisible()) {
      this.showBarInactive();
    }
  }

  contentProtectionEnabled(): boolean {
    return this.options.contentProtectionEnabled();
  }

  applyContentProtection(enabled = this.options.contentProtectionEnabled()): void {
    for (const window of [this.mainWindow, this.barWindow]) {
      if (!window || window.isDestroyed()) {
        continue;
      }
      try {
        window.setContentProtection(enabled);
      } catch {
        // Best-effort across platforms.
      }
    }
    this.options.overlayManager.setContentProtection(enabled);
    this.options.confirmPillManager.setContentProtection(enabled);
  }

  applyLocale(nextLocale: Locale): void {
    const changed = nextLocale !== this.appliedLocale;
    this.appliedLocale = nextLocale;
    this.updateTrayMenu();
    if (this.mainWindow && !this.mainWindow.isDestroyed()) {
      this.mainWindow.setTitle(translate(nextLocale, 'main.window.mainTitle'));
    }
    if (this.barWindow && !this.barWindow.isDestroyed()) {
      this.barWindow.setTitle(translate(nextLocale, 'main.window.mainTitle'));
    }
    if (this.onboardingWindow && !this.onboardingWindow.isDestroyed()) {
      this.onboardingWindow.setTitle(translate(nextLocale, 'main.window.onboardingTitle'));
    }
    this.options.overlayManager.setTitle(translate(nextLocale, 'main.window.overlayTitle'));
    this.options.confirmPillManager.setTitle(translate(nextLocale, 'main.window.pillTitle'));
    if (!changed) {
      return;
    }
    for (const contents of webContents.getAllWebContents()) {
      if (!contents.isDestroyed()) {
        contents.send(IPC.LOCALE_CHANGED, nextLocale);
      }
    }
    this.sendBarState();
  }

  buildBarState(): BarState {
    const settings = this.options.settings();
    const policy = this.options.sidecarConfig()?.policy?.trim() || settings.policy || 'review';
    const model = settings.liveModel?.trim() || settings.liveProvider?.trim() || 'realtime';
    const status = this.options.status();
    return {
      sidecarAlive: status.alive,
      sidecarMessage: status.message,
      identity: { model, policy },
      updatedAt: Date.now(),
    };
  }

  sendBarState(): void {
    if (!this.barWindow || this.barWindow.isDestroyed()) {
      return;
    }
    const state = this.buildBarState();
    if (!this.options.isLiveActive() && this.barClickThrough) {
      this.setBarClickThrough(false);
    }
    this.barWindow.webContents.send(IPC.BAR_STATE, state);
  }

  updateTrayMenu(): void {
    if (!this.tray) {
      return;
    }
    const locale = this.appliedLocale;
    this.tray.setContextMenu(
      Menu.buildFromTemplate([
        {
          label: translate(locale, 'main.tray.showBar'),
          click: () => this.showBarFocus(),
        },
        {
          label: translate(locale, 'main.tray.openConsole'),
          click: () => this.showMainWindow('history'),
        },
        { type: 'separator' },
        {
          label: translate(locale, 'main.tray.quit'),
          click: () => this.options.onQuit(),
        },
      ]),
    );
  }

  clampBarToDisplays(): void {
    if (!this.barWindow || this.barWindow.isDestroyed()) {
      return;
    }
    const bounds = this.barWindow.getBounds();
    const area = screen.getDisplayMatching(bounds).workArea;
    const maxX = Math.max(area.x, area.x + area.width - bounds.width);
    const maxY = Math.max(area.y, area.y + area.height - bounds.height);
    const x = Math.min(Math.max(bounds.x, area.x), maxX);
    const y = Math.min(Math.max(bounds.y, area.y), maxY);
    if (x !== bounds.x || y !== bounds.y) {
      this.barWindow.setBounds({ ...bounds, x, y });
    }
  }

  resizeBar(heightRaw: number): void {
    if (!this.barWindow || this.barWindow.isDestroyed() || !Number.isFinite(heightRaw)) {
      return;
    }
    const height = Math.max(BAR_MIN_HEIGHT, Math.min(BAR_MAX_HEIGHT, Math.ceil(heightRaw)));
    const bounds = this.barWindow.getBounds();
    if (bounds.height === height) {
      return;
    }
    const area = screen.getDisplayMatching(bounds).workArea;
    const maxX = Math.max(area.x, area.x + area.width - bounds.width);
    const maxY = Math.max(area.y, area.y + area.height - height);
    this.barWindow.setBounds({
      x: Math.min(Math.max(bounds.x, area.x), maxX),
      y: Math.min(Math.max(bounds.y, area.y), maxY),
      width: bounds.width,
      height,
    });
  }

  setBarClickThrough(enabled: boolean): void {
    if (!this.barWindow || this.barWindow.isDestroyed()) {
      this.barClickThrough = false;
      return;
    }
    if (this.barClickThrough === enabled) {
      return;
    }
    this.barClickThrough = enabled;
    try {
      this.barWindow.setIgnoreMouseEvents(enabled, { forward: true });
    } catch {
      try {
        this.barWindow.setIgnoreMouseEvents(enabled);
      } catch {
        // ignore unsupported click-through
      }
    }
  }

  publishStatus(status: SidecarStatus): void {
    this.mainWindow?.webContents.send(IPC.STATUS, status);
  }

  handleSidecarStatus(status: SidecarStatus): void {
    this.publishStatus(status);
    this.updateTrayMenu();
    this.sendBarState();
  }

  broadcastLiveEvent(event: LiveEvent): void {
    this.barWindow?.webContents.send(IPC.LIVE_EVENT, event);
    this.mainWindow?.webContents.send(IPC.LIVE_EVENT, event);
    this.onboardingWindow?.webContents.send(IPC.LIVE_EVENT, event);
  }

  broadcastUpdateState(state: UpdateState): void {
    for (const window of [this.mainWindow, this.barWindow, this.onboardingWindow]) {
      if (window && !window.isDestroyed()) {
        window.webContents.send(IPC.UPDATES_STATE_CHANGED, state);
      }
    }
  }

  hideBarWindow(): void {
    if (this.barWindow && !this.barWindow.isDestroyed() && this.barWindow.isVisible()) {
      this.barWindow.hide();
    }
  }

  showBarInactive(): void {
    if (!this.barWindow || this.barWindow.isDestroyed() || this.barWindow.isVisible()) {
      return;
    }
    this.barWindow.showInactive();
  }

  showBarFocus(): void {
    if (this.isConsoleVisible()) {
      return;
    }
    const reveal = () => {
      if (!this.barWindow || this.barWindow.isDestroyed() || this.isConsoleVisible()) {
        return;
      }
      this.barWindow.show();
      this.barWindow.focus();
      this.barWindow.webContents.send(IPC.BAR_FOCUS_INPUT);
    };
    if (!this.barWindow || this.barWindow.isDestroyed()) {
      void this.createBarWindow().then(reveal);
      return;
    }
    if (this.barWindow.isFocused()) {
      reveal();
      return;
    }
    void Promise.race([this.captureActiveWindow(), sleep(160)]).finally(reveal);
  }

  hideMainWindow(): void {
    if (this.mainWindow && !this.mainWindow.isDestroyed() && this.mainWindow.isVisible()) {
      this.mainWindow.hide();
    }
  }

  flashMainFrame(flag: boolean): void {
    if (this.mainWindow && !this.mainWindow.isDestroyed()) {
      this.mainWindow.flashFrame(flag);
    }
  }

  sendConsoleNavigate(section: 'task' | 'history' | 'settings'): void {
    if (!this.mainWindow || this.mainWindow.isDestroyed()) {
      return;
    }
    this.mainWindow.webContents.send(IPC.CONSOLE_NAVIGATE, section);
  }

  showMainWindow(section?: ConsoleSection): void {
    const reveal = () => {
      if (!this.mainWindow || this.mainWindow.isDestroyed()) {
        return;
      }
      this.options.confirmPillManager.hide();
      this.options.overlayManager.suppress();
      this.hideBarWindow();
      if (this.mainWindow.isMinimized()) {
        this.mainWindow.restore();
      }
      this.mainWindow.show();
      this.mainWindow.focus();
      if (section) {
        this.sendConsoleNavigate(section === 'settings' ? 'settings' : 'history');
      }
    };
    if (!this.mainWindow || this.mainWindow.isDestroyed()) {
      void this.createMainWindow().then(reveal);
      return;
    }
    reveal();
  }

  async createMainWindow(): Promise<void> {
    if (this.mainWindow && !this.mainWindow.isDestroyed()) {
      return;
    }
    const iconPath = resolveIconPath();
    const locale = this.options.locale();
    const window = new BrowserWindow({
      width: 1080,
      height: 800,
      minWidth: 840,
      minHeight: 600,
      show: false,
      roundedCorners: true,
      backgroundColor: '#0b1220',
      autoHideMenuBar: true,
      title: translate(locale, 'main.window.mainTitle'),
      ...(process.platform === 'darwin'
        ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 14, y: 14 } }
        : { frame: false }),
      ...(iconPath ? { icon: iconPath } : {}),
      webPreferences: {
        preload: path.join(__dirname, '../preload/preload.js'),
        additionalArguments: [localeArgValue(locale)],
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: false,
        backgroundThrottling: false,
      },
    });
    this.mainWindow = window;
    if (process.platform !== 'darwin') {
      window.setAutoHideMenuBar(true);
      window.setMenuBarVisibility(false);
    }
    window.on('maximize', () => {
      if (!window.isDestroyed()) {
        window.webContents.send(IPC.WINDOW_MAXIMIZED, true);
      }
    });
    window.on('unmaximize', () => {
      if (!window.isDestroyed()) {
        window.webContents.send(IPC.WINDOW_MAXIMIZED, false);
      }
    });
    if (this.contentProtectionEnabled()) {
      try {
        window.setContentProtection(true);
      } catch {
        // Best-effort.
      }
    }
    window.on('show', () => {
      if (!this.options.isQuitting()) {
        this.hideBarWindow();
      }
    });
    window.on('hide', () => {
      if (!this.options.isQuitting()) {
        this.options.overlayManager.resume();
        this.showBarInactive();
      }
    });
    window.on('close', (event) => {
      if (!this.options.isQuitting()) {
        event.preventDefault();
        window.hide();
        this.showBarInactive();
        if (process.platform === 'win32' && this.tray && !this.trayHintShown) {
          this.trayHintShown = true;
          try {
            this.tray.displayBalloon({
              iconType: 'info',
              title: 'iCode Dive',
              content: translate(this.options.locale(), 'main.tray.balloonContent'),
            });
          } catch {
            // ignore balloon failures
          }
        }
      }
    });
    window.on('closed', () => {
      if (this.mainWindow === window) {
        this.mainWindow = null;
      }
    });

    Menu.setApplicationMenu(null);
    if (process.env.VITE_DEV_SERVER_URL) {
      await window.loadURL(process.env.VITE_DEV_SERVER_URL);
    } else {
      await window.loadFile(path.join(__dirname, '../renderer/index.html'));
    }
  }

  async createBarWindow(): Promise<void> {
    if (this.barWindow && !this.barWindow.isDestroyed()) {
      return;
    }
    const area = screen.getPrimaryDisplay().workArea;
    const locale = this.options.locale();
    const bar = new BrowserWindow({
      x: Math.round(area.x + (area.width - BAR_WIDTH) / 2),
      y: area.y + 12,
      width: BAR_WIDTH,
      height: BAR_INITIAL_HEIGHT,
      frame: false,
      transparent: true,
      resizable: false,
      movable: true,
      skipTaskbar: true,
      alwaysOnTop: true,
      show: false,
      hasShadow: false,
      backgroundColor: '#00000000',
      webPreferences: {
        preload: path.join(__dirname, '../preload/bar-preload.js'),
        additionalArguments: [localeArgValue(locale)],
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: false,
        backgroundThrottling: false,
      },
    });
    this.barWindow = bar;
    if (this.contentProtectionEnabled()) {
      try {
        bar.setContentProtection(true);
      } catch {
        // Best-effort.
      }
    }
    try {
      bar.setAlwaysOnTop(true, 'screen-saver');
    } catch {
      bar.setAlwaysOnTop(true);
    }
    bar.on('closed', () => {
      if (this.barWindow === bar) {
        this.barWindow = null;
      }
    });
    bar.on('blur', () => {
      setTimeout(() => {
        void this.captureActiveWindow();
      }, 80);
    });
    bar.webContents.on('did-finish-load', () => {
      this.sendBarState();
      this.flushPendingListeningToggle();
    });
    await bar.loadFile(path.join(__dirname, '../renderer/bar.html'));
  }

  async createOnboardingWindow(firstRun: boolean): Promise<void> {
    if (this.onboardingWindow && !this.onboardingWindow.isDestroyed()) {
      this.onboardingWindow.show();
      this.onboardingWindow.focus();
      return;
    }
    this.onboardingFirstRun = firstRun;
    this.onboardingCompleted = false;
    const iconPath = resolveIconPath();
    const locale = this.options.locale();
    const window = new BrowserWindow({
      width: 520,
      height: 620,
      center: true,
      resizable: false,
      minimizable: false,
      maximizable: false,
      fullscreenable: false,
      show: false,
      roundedCorners: true,
      autoHideMenuBar: true,
      title: translate(locale, 'main.window.onboardingTitle'),
      backgroundColor: '#0b1220',
      ...(process.platform === 'darwin'
        ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 12, y: 12 } }
        : { frame: false }),
      ...(iconPath ? { icon: iconPath } : {}),
      webPreferences: {
        preload: path.join(__dirname, '../preload/preload.js'),
        additionalArguments: [localeArgValue(locale)],
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: false,
        backgroundThrottling: false,
      },
    });
    this.onboardingWindow = window;
    window.setMenuBarVisibility(false);
    window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    window.webContents.on('will-navigate', (event) => event.preventDefault());
    window.on('closed', () => {
      if (this.onboardingWindow === window) {
        this.onboardingWindow = null;
      }
      if (this.options.isQuitting() || this.onboardingCompleted) {
        return;
      }
      if (this.onboardingFirstRun) {
        this.onboardingFirstRun = false;
        this.options.onQuit();
      } else if (!this.isConsoleVisible()) {
        this.showBarFocus();
      }
    });
    await window.loadFile(path.join(__dirname, '../renderer/onboarding.html'));
    if (!window.isDestroyed()) {
      window.show();
      window.focus();
    }
  }

  finishOnboarding(): void {
    const window = this.onboardingWindow;
    if (!window || window.isDestroyed()) {
      return;
    }
    const wasFirstRun = this.onboardingFirstRun;
    this.onboardingCompleted = true;
    this.onboardingFirstRun = false;
    this.onboardingWindow = null;
    window.close();
    if (wasFirstRun || !this.isConsoleVisible()) {
      this.startDesktopUi();
    } else {
      this.createTray();
    }
  }

  async openOnboardingFromSettings(): Promise<void> {
    if (this.onboardingWindow && !this.onboardingWindow.isDestroyed()) {
      this.onboardingWindow.show();
      this.onboardingWindow.focus();
      return;
    }
    this.hideBarWindow();
    await this.createOnboardingWindow(false);
  }

  shouldShowOnboarding(): boolean {
    if (process.env.ICODE_DIVE_SMOKE === '1' || process.env.ICODE_DIVE_SKIP_ONBOARDING === '1') {
      return false;
    }
    return this.options.settings().onboardingComplete !== true;
  }

  createTray(): void {
    if (this.tray) {
      return;
    }
    const iconPath = resolveIconPath();
    if (!iconPath) {
      return;
    }
    try {
      const image = nativeImage.createFromPath(iconPath);
      const trayIcon = image.isEmpty() ? iconPath : image.resize({ width: 16, height: 16 });
      this.tray = new Tray(trayIcon);
      this.tray.setToolTip('iCode Dive');
      this.tray.on('click', () => {
        if (this.isConsoleVisible()) {
          this.mainWindow?.focus();
          return;
        }
        if (this.isBarVisible() && this.isBarFocused()) {
          this.hideBarWindow();
        } else {
          this.showBarFocus();
        }
      });
      this.tray.on('double-click', () => this.showMainWindow('history'));
      this.updateTrayMenu();
    } catch {
      this.tray = null;
    }
  }

  startDesktopUi(): void {
    this.createTray();
    this.showBarFocus();
    this.startActiveWindowPolling();
    try {
      if (!globalShortcut.isRegistered(LISTEN_TOGGLE_ACCELERATOR)) {
        globalShortcut.register(LISTEN_TOGGLE_ACCELERATOR, () => {
          this.toggleListeningFromShortcut();
        });
      }
      if (!globalShortcut.isRegistered(SHOW_BAR_ACCELERATOR)) {
        globalShortcut.register(SHOW_BAR_ACCELERATOR, () => {
          if (!this.isConsoleVisible()) {
            this.showBarFocus();
          }
        });
      }
    } catch {
      // Global shortcuts are optional; local Bar keydown and tray remain available.
    }
  }

  /**
   * Global Ctrl/⌘+Shift+Space handler: toggle the realtime listening session
   * without stealing focus from the target window.
   */
  toggleListeningFromShortcut(): void {
    if (!this.barWindow || this.barWindow.isDestroyed()) {
      this.pendingListeningToggle = true;
      void this.createBarWindow()
        .then(() => this.flushPendingListeningToggle())
        .catch(() => {
          this.pendingListeningToggle = false;
        });
      return;
    }
    if (this.barWindow.webContents.isLoading()) {
      this.pendingListeningToggle = true;
      return;
    }
    this.sendListeningToggle();
  }

  private flushPendingListeningToggle(): void {
    if (!this.pendingListeningToggle) {
      return;
    }
    if (!this.barWindow || this.barWindow.isDestroyed() || this.barWindow.webContents.isLoading()) {
      return;
    }
    this.pendingListeningToggle = false;
    this.sendListeningToggle();
  }

  private sendListeningToggle(): void {
    const bar = this.barWindow;
    if (!bar || bar.isDestroyed()) {
      return;
    }
    if (!bar.isVisible()) {
      bar.showInactive();
    }
    bar.webContents.send(IPC.BAR_TOGGLE_LISTENING);
  }

  startActiveWindowPolling(): void {
    if (this.activeWindowPollTimer) {
      return;
    }
    this.activeWindowPollTimer = setInterval(() => {
      if (!this.barWindow || this.barWindow.isDestroyed() || this.barWindow.isFocused()) {
        return;
      }
      if (
        this.options.confirmPillManager.isFocused() ||
        this.isConsoleVisible() ||
        this.activeWindowPollInFlight
      ) {
        return;
      }
      if (!this.isBarVisible() && !this.options.isLiveActive()) {
        return;
      }
      this.activeWindowPollInFlight = true;
      void this.queryActiveWindow()
        .then((window) => {
          if (!window || !window.id || window.id.trim() === '') {
            return;
          }
          if (
            this.barWindow &&
            !this.barWindow.isDestroyed() &&
            !this.barWindow.isFocused() &&
            !this.isConsoleVisible() &&
            !this.options.confirmPillManager.isFocused() &&
            (this.isBarVisible() || this.options.isLiveActive())
          ) {
            this.previousWindowId = window.id;
            this.activeWindowInfo = window;
          }
        })
        .finally(() => {
          this.activeWindowPollInFlight = false;
        });
    }, 180);
  }

  stopActiveWindowPolling(): void {
    if (this.activeWindowPollTimer) {
      clearInterval(this.activeWindowPollTimer);
      this.activeWindowPollTimer = null;
    }
  }

  handleDisplayChange(): void {
    this.clampBarToDisplays();
    this.options.overlayManager.handleDisplayChange();
    this.options.confirmPillManager.handleDisplayChange();
  }

  configureMediaPermissions(mediaSession: Electron.Session): void {
    const allowedWindow = (contents: Electron.WebContents | null): boolean =>
      Boolean(
        contents &&
          ((this.barWindow &&
            !this.barWindow.isDestroyed() &&
            contents === this.barWindow.webContents) ||
            (this.mainWindow &&
              !this.mainWindow.isDestroyed() &&
              contents === this.mainWindow.webContents) ||
            (this.onboardingWindow &&
              !this.onboardingWindow.isDestroyed() &&
              contents === this.onboardingWindow.webContents)),
      );
    mediaSession.setPermissionRequestHandler((contents, permission, callback, details) => {
      if (permission !== 'media' || !allowedWindow(contents)) {
        callback(false);
        return;
      }
      const mediaTypes = (details as { mediaTypes?: string[] }).mediaTypes ?? [];
      callback(mediaTypes.every((type) => type === 'audio'));
    });
    mediaSession.setPermissionCheckHandler((contents, permission) =>
      permission === 'media' && allowedWindow(contents),
    );
  }

  barWindowOrNull(): BrowserWindow | null {
    return this.barWindow;
  }

  focusPrimaryWindow(): void {
    if (this.onboardingWindow && !this.onboardingWindow.isDestroyed()) {
      this.onboardingWindow.show();
      this.onboardingWindow.focus();
    } else if (this.isConsoleVisible()) {
      this.mainWindow?.focus();
    } else {
      this.showBarFocus();
    }
  }

  hasTray(): boolean {
    return this.tray !== null;
  }

  shutdownCleanup(): void {
    this.stopActiveWindowPolling();
    if (this.tray) {
      this.tray.destroy();
      this.tray = null;
    }
    this.onboardingCompleted = true;
    if (this.onboardingWindow && !this.onboardingWindow.isDestroyed()) {
      this.onboardingWindow.destroy();
    }
    this.onboardingWindow = null;
    if (this.barWindow && !this.barWindow.isDestroyed()) {
      this.barWindow.destroy();
    }
    this.barWindow = null;
    this.mainWindow = null;
    this.activeWindowInfo = null;
    this.previousWindowId = null;
    this.pendingListeningToggle = false;
  }

  private async queryActiveWindow(): Promise<WindowInfo | null> {
    return this.options.queryActiveWindow();
  }

  private async captureActiveWindow(): Promise<void> {
    if (!this.barWindow || this.barWindow.isDestroyed() || this.isConsoleVisible()) {
      return;
    }
    if (this.barWindow.isFocused() || this.options.confirmPillManager.isFocused()) {
      return;
    }
    const window = await this.queryActiveWindow();
    if (!window || !window.id || window.id.trim() === '') {
      return;
    }
    if (
      this.barWindow &&
      !this.barWindow.isDestroyed() &&
      !this.barWindow.isFocused() &&
      !this.isConsoleVisible() &&
      !this.options.confirmPillManager.isFocused()
    ) {
      this.previousWindowId = window.id;
      this.activeWindowInfo = window;
    }
  }
}
