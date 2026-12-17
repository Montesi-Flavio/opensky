import {
  app,
  BrowserWindow,
  clipboard,
  globalShortcut,
  ipcMain,
  Menu,
  nativeImage,
  powerSaveBlocker,
  screen,
  session,
  shell,
  Tray,
  webContents,
} from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { SidecarClient } from './sidecar';
import { SecretStore } from './secrets';
import { resolveSidecarBinary } from './platform';
import { loadDevEnv } from './env';
import { OverlayManager } from './overlay';
import { ConfirmPillManager, type ConfirmPillAnchor } from './confirmPill';
import {
  buildSettingsSnapshot,
  buildSidecarArgs,
  loadSettingsFile,
  saveSettingsFile,
  validateRawSettings,
} from './settings';
import { IPC } from '../shared/ipc';
import {
  localeArgValue,
  resolveLocale,
  translate,
  type Locale,
  type MessageKey,
  type MessageParams,
} from '../shared/i18n';
import { localizeSidecarMessage, localizeSidecarRpcError } from '../shared/i18n/errors';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from '../shared/settings';
import type { BarState, ConsoleSection } from '../shared/bar';
import { describeApprovalAction } from '../shared/runModel';
import { CONFIRM_PILL_DEFAULT_MS } from '../shared/pill';
import type {
  ConfirmResult,
  ConfigView,
  LiveEvent,
  LiveProvidersResult,
  LiveStartParams,
  LiveStartResult,
  LiveStopResult,
  PingResult,
  RunGetResult,
  RunListResult,
  RunsClearResult,
  SidecarStatus,
} from '../shared/rpc';

const EXTERNAL_LINK_HOSTS = new Set([
  'icodehq.vercel.app',
  'github.com',
  'bailian.console.aliyun.com',
  'help.aliyun.com',
  'aistudio.google.com',
]);
const BAR_WIDTH = 560;
const BAR_INITIAL_HEIGHT = 132;
const BAR_MIN_HEIGHT = 64;
const BAR_MAX_HEIGHT = 360;

interface DesktopRect {
  x?: number;
  y?: number;
  width: number;
  height: number;
}

interface DesktopWindowInfo {
  id: string;
  title?: string;
  rect?: DesktopRect;
  dpiScale?: number;
}

interface RuntimeState {
  sidecarAlive: boolean;
  sidecarMessage?: string;
  liveActive: boolean;
  liveState: string;
  approvalRequestId?: string;
  approvalCallId?: string;
}

let mainWindow: BrowserWindow | null = null;
let barWindow: BrowserWindow | null = null;
let onboardingWindow: BrowserWindow | null = null;
let onboardingFirstRun = false;
let onboardingCompleted = false;
let tray: Tray | null = null;
let client: SidecarClient | null = null;
let dataDir = '';
let settingsFile = '';
let secretStore: SecretStore | null = null;
let currentSettings: AppSettings;
let quitting = false;
let trayHintShown = false;
let lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };
let powerBlockerId: number | null = null;
let sidecarConfig: ConfigView | null = null;
let configRefreshPending = false;
let overlayManager: OverlayManager | null = null;
let confirmPillManager: ConfirmPillManager | null = null;
const confirmRequests = new Map<string, Promise<ConfirmResult>>();
let overlayMarkCounter = 0;
const toolOverlayMarks = new Map<string, string>();
const overlayClearTimers = new Map<string, NodeJS.Timeout>();
let activeWindowInfo: DesktopWindowInfo | null = null;
let previousWindowId: string | null = null;
let activeWindowPollTimer: NodeJS.Timeout | null = null;
let activeWindowPollInFlight = false;
let barClickThrough = false;
let currentLocale: Locale = 'en';

function uiError(key: MessageKey, params?: MessageParams): Error {
  return new Error(translate(currentLocale, key, params));
}

function systemLocale(): string {
  try {
    return app.getSystemLocale() || app.getLocale();
  } catch {
    return app.getLocale();
  }
}

const runtime: RuntimeState = {
  sidecarAlive: false,
  sidecarMessage: 'starting sidecar…',
  liveActive: false,
  liveState: 'idle',
};

app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');

function contentProtectionEnabled(): boolean {
  if (process.env.ICODE_DIVE_DISABLE_CONTENT_PROTECTION === '1') {
    return false;
  }
  return currentSettings ? currentSettings.contentProtection !== false : true;
}

function applyContentProtection(enabled: boolean): void {
  for (const window of [mainWindow, barWindow]) {
    if (!window || window.isDestroyed()) {
      continue;
    }
    try {
      window.setContentProtection(enabled);
    } catch {
      // Best-effort across platforms.
    }
  }
  overlayManager?.setContentProtection(enabled);
  confirmPillManager?.setContentProtection(enabled);
}

function pathOptions() {
  return {
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    appPath: app.getAppPath(),
    env: process.env,
  };
}

function resolveIconPath(): string | undefined {
  const candidates = app.isPackaged
    ? [path.join(process.resourcesPath, 'icon.png')]
    : [
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-icon.png'),
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-avatar.png'),
      ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return undefined;
}

function consoleIsVisible(): boolean {
  return Boolean(mainWindow && !mainWindow.isDestroyed() && mainWindow.isVisible());
}

function isLiveActive(): boolean {
  return runtime.liveActive;
}

function setPowerBlocker(active: boolean): void {
  if (active) {
    if (powerBlockerId === null) {
      powerBlockerId = powerSaveBlocker.start('prevent-app-suspension');
    }
    return;
  }
  if (powerBlockerId !== null) {
    if (powerSaveBlocker.isStarted(powerBlockerId)) {
      powerSaveBlocker.stop(powerBlockerId);
    }
    powerBlockerId = null;
  }
}

function buildBarState(): BarState {
  const policy = sidecarConfig?.policy?.trim() || currentSettings?.policy || 'review';
  const model = currentSettings?.liveModel?.trim() || currentSettings?.liveProvider?.trim() || 'realtime';
  return {
    sidecarAlive: runtime.sidecarAlive,
    sidecarMessage: runtime.sidecarMessage,
    identity: { model, policy },
    updatedAt: Date.now(),
  };
}

function sendBarState(): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  const state = buildBarState();
  if (!runtime.liveActive && barClickThrough) {
    setBarClickThrough(false);
  }
  barWindow.webContents.send(IPC.BAR_STATE, state);
}

function clampBarToDisplays(): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  const bounds = barWindow.getBounds();
  const area = screen.getDisplayMatching(bounds).workArea;
  const maxX = Math.max(area.x, area.x + area.width - bounds.width);
  const maxY = Math.max(area.y, area.y + area.height - bounds.height);
  const x = Math.min(Math.max(bounds.x, area.x), maxX);
  const y = Math.min(Math.max(bounds.y, area.y), maxY);
  if (x !== bounds.x || y !== bounds.y) {
    barWindow.setBounds({ ...bounds, x, y });
  }
}

function resizeBar(heightRaw: number): void {
  if (!barWindow || barWindow.isDestroyed() || !Number.isFinite(heightRaw)) {
    return;
  }
  const height = Math.max(BAR_MIN_HEIGHT, Math.min(BAR_MAX_HEIGHT, Math.ceil(heightRaw)));
  const bounds = barWindow.getBounds();
  if (bounds.height === height) {
    return;
  }
  const area = screen.getDisplayMatching(bounds).workArea;
  const maxX = Math.max(area.x, area.x + area.width - bounds.width);
  const maxY = Math.max(area.y, area.y + area.height - height);
  barWindow.setBounds({
    x: Math.min(Math.max(bounds.x, area.x), maxX),
    y: Math.min(Math.max(bounds.y, area.y), maxY),
    width: bounds.width,
    height,
  });
}

function setBarClickThrough(enabled: boolean): void {
  if (!barWindow || barWindow.isDestroyed()) {
    barClickThrough = false;
    return;
  }
  if (barClickThrough === enabled) {
    return;
  }
  barClickThrough = enabled;
  try {
    barWindow.setIgnoreMouseEvents(enabled, { forward: true });
  } catch {
    try {
      barWindow.setIgnoreMouseEvents(enabled);
    } catch {
      // ignore unsupported click-through
    }
  }
}

function confirmPillCountdownMs(): number {
  const raw = process.env.ICODE_DIVE_CONFIRM_TIMEOUT_MS;
  const parsed = raw ? Number(raw) : NaN;
  if (Number.isFinite(parsed) && parsed > 0) {
    return Math.min(Math.max(Math.round(parsed), 1000), 300_000);
  }
  return CONFIRM_PILL_DEFAULT_MS;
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
  windowInfo: DesktopWindowInfo,
  normX: number,
  normY: number,
): { x: number; y: number } | null {
  const rect = windowInfo.rect;
  if (!rect || !Number.isFinite(normX) || !Number.isFinite(normY)) {
    return null;
  }
  const rectX = rect.x ?? 0;
  const rectY = rect.y ?? 0;
  const physicalX = rectX + (normX / 1000) * rect.width;
  const physicalY = rectY + (normY / 1000) * rect.height;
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

function liveApprovalAnchor(event: LiveEvent): ConfirmPillAnchor | null {
  const windowInfo = activeWindowInfo;
  if (!windowInfo?.rect) {
    return null;
  }
  const input = liveEventInput(event);
  if (!input) {
    return null;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const name = event.name?.trim().toLowerCase();
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return null;
    }
    return normalizedPointToDip(windowInfo, x, y);
  }
  if (name === 'drag') {
    const fromX = num(input.from_x);
    const fromY = num(input.from_y);
    const toX = num(input.to_x);
    const toY = num(input.to_y);
    if (fromX === null || fromY === null || toX === null || toY === null) {
      return null;
    }
    const start = normalizedPointToDip(windowInfo, fromX, fromY);
    const end = normalizedPointToDip(windowInfo, toX, toY);
    if (!start || !end) {
      return null;
    }
    return { x: (start.x + end.x) / 2, y: (start.y + end.y) / 2 };
  }
  return null;
}

function clearOverlayMarks(immediate = false): void {
  for (const timer of overlayClearTimers.values()) {
    clearTimeout(timer);
  }
  overlayClearTimers.clear();
  toolOverlayMarks.clear();
  overlayManager?.clearAll(immediate);
}

function showOverlayForLiveToolCall(event: LiveEvent): void {
  if (!overlayManager || !activeWindowInfo?.rect) {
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
  const toolKey = event.callId?.trim() || `overlay-${++overlayMarkCounter}`;
  const markId = `tool:${toolKey}`;
  const label = describeApprovalAction(name, input, currentLocale);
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
    overlayManager.showMark({ ...base, screenX: point.x, screenY: point.y });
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
    overlayManager.showMark({
      ...base,
      screenX: start.x,
      screenY: start.y,
      toScreenX: end.x,
      toScreenY: end.y,
    });
  }
  toolOverlayMarks.set(toolKey, markId);
}

function scheduleOverlayClearForLiveTool(event: LiveEvent): void {
  const key = event.callId?.trim();
  if (!key) {
    return;
  }
  const markId = toolOverlayMarks.get(key);
  if (!markId) {
    return;
  }
  toolOverlayMarks.delete(key);
  const existing = overlayClearTimers.get(key);
  if (existing) {
    clearTimeout(existing);
  }
  const timer = setTimeout(() => {
    overlayClearTimers.delete(key);
    overlayManager?.clearMark(markId);
  }, 650);
  overlayClearTimers.set(key, timer);
}

async function queryActiveWindow(): Promise<DesktopWindowInfo | null> {
  if (!client || !runtime.sidecarAlive) {
    return null;
  }
  try {
    return await client.request<DesktopWindowInfo>('window.active');
  } catch {
    return null;
  }
}

async function captureActiveWindow(): Promise<void> {
  if (!barWindow || barWindow.isDestroyed() || consoleIsVisible()) {
    return;
  }
  if (barWindow.isFocused() || confirmPillManager?.isFocused()) {
    return;
  }
  const window = await queryActiveWindow();
  if (!window || !window.id || window.id.trim() === '') {
    return;
  }
  if (
    barWindow &&
    !barWindow.isDestroyed() &&
    !barWindow.isFocused() &&
    !consoleIsVisible() &&
    !confirmPillManager?.isFocused()
  ) {
    previousWindowId = window.id;
    activeWindowInfo = window;
  }
}

function startActiveWindowPolling(): void {
  if (activeWindowPollTimer) {
    return;
  }
  activeWindowPollTimer = setInterval(() => {
    if (!barWindow || barWindow.isDestroyed() || barWindow.isFocused()) {
      return;
    }
    if (confirmPillManager?.isFocused() || consoleIsVisible() || activeWindowPollInFlight) {
      return;
    }
    if (!barWindow.isVisible() && !runtime.liveActive) {
      return;
    }
    activeWindowPollInFlight = true;
    void queryActiveWindow()
      .then((window) => {
        if (!window || !window.id || window.id.trim() === '') {
          return;
        }
        if (
          barWindow &&
          !barWindow.isDestroyed() &&
          !barWindow.isFocused() &&
          !consoleIsVisible() &&
          !confirmPillManager?.isFocused() &&
          (barWindow.isVisible() || runtime.liveActive)
        ) {
          previousWindowId = window.id;
          activeWindowInfo = window;
        }
      })
      .finally(() => {
        activeWindowPollInFlight = false;
      });
  }, 180);
}

function stopActiveWindowPolling(): void {
  if (activeWindowPollTimer) {
    clearInterval(activeWindowPollTimer);
    activeWindowPollTimer = null;
  }
}

function showBarFocus(): void {
  if (consoleIsVisible()) {
    return;
  }
  const reveal = () => {
    if (!barWindow || barWindow.isDestroyed() || consoleIsVisible()) {
      return;
    }
    barWindow.show();
    barWindow.focus();
    barWindow.webContents.send(IPC.BAR_FOCUS_INPUT);
  };
  if (!barWindow || barWindow.isDestroyed()) {
    void createBarWindow().then(reveal);
    return;
  }
  if (barWindow.isFocused()) {
    reveal();
    return;
  }
  void Promise.race([captureActiveWindow(), sleep(160)]).finally(reveal);
}

function showBarInactive(): void {
  if (!barWindow || barWindow.isDestroyed() || barWindow.isVisible()) {
    return;
  }
  barWindow.showInactive();
}

function hideBarWindow(): void {
  if (barWindow && !barWindow.isDestroyed() && barWindow.isVisible()) {
    barWindow.hide();
  }
}

async function releaseBarFocus(): Promise<void> {
  if (!barWindow || barWindow.isDestroyed() || !barWindow.isFocused()) {
    return;
  }
  const target = previousWindowId;
  if (!target) {
    barWindow.blur();
    return;
  }
  try {
    await requireClient().request('window.focus', { windowId: target });
  } catch {
    if (barWindow && !barWindow.isDestroyed()) {
      barWindow.blur();
    }
  }
}

async function createBarWindow(): Promise<void> {
  if (barWindow && !barWindow.isDestroyed()) {
    return;
  }
  const area = screen.getPrimaryDisplay().workArea;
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
      additionalArguments: [localeArgValue(currentLocale)],
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  barWindow = bar;
  if (contentProtectionEnabled()) {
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
    if (barWindow === bar) {
      barWindow = null;
    }
  });
  bar.on('blur', () => {
    setTimeout(() => {
      void captureActiveWindow();
    }, 80);
  });
  bar.webContents.on('did-finish-load', () => {
    sendBarState();
  });
  await bar.loadFile(path.join(__dirname, '../renderer/bar.html'));
}

function sendConsoleNavigate(section: 'task' | 'history' | 'settings'): void {
  if (!mainWindow || mainWindow.isDestroyed()) {
    return;
  }
  mainWindow.webContents.send(IPC.CONSOLE_NAVIGATE, section);
}

function showMainWindow(section?: ConsoleSection): void {
  const reveal = () => {
    if (!mainWindow || mainWindow.isDestroyed()) {
      return;
    }
    confirmPillManager?.hide();
    overlayManager?.suppress();
    hideBarWindow();
    if (mainWindow.isMinimized()) {
      mainWindow.restore();
    }
    mainWindow.show();
    mainWindow.focus();
    if (section) {
      sendConsoleNavigate(section === 'settings' ? 'settings' : 'history');
    }
  };
  if (!mainWindow || mainWindow.isDestroyed()) {
    void createWindow().then(reveal);
    return;
  }
  reveal();
}

async function refreshSidecarConfig(): Promise<void> {
  if (!client || configRefreshPending) {
    return;
  }
  configRefreshPending = true;
  try {
    sidecarConfig = await client.request<ConfigView>('config.get');
    sendBarState();
  } catch {
    // Sidecar may still be starting; the next ping/status refreshes it.
  } finally {
    configRefreshPending = false;
  }
}

function sendStatus(status: SidecarStatus): void {
  lastStatus = status;
  runtime.sidecarAlive = status.alive;
  runtime.sidecarMessage = status.message;
  if (!status.alive) {
    setPowerBlocker(false);
    runtime.liveActive = false;
    runtime.liveState = 'idle';
    sidecarConfig = null;
    clearOverlayMarks(true);
    confirmPillManager?.hide();
    confirmRequests.clear();
    const closedEvent: LiveEvent = { type: 'closed', reason: 'runtime_offline' };
    barWindow?.webContents.send(IPC.LIVE_EVENT, closedEvent);
    mainWindow?.webContents.send(IPC.LIVE_EVENT, closedEvent);
    onboardingWindow?.webContents.send(IPC.LIVE_EVENT, closedEvent);
  }
  mainWindow?.webContents.send(IPC.STATUS, status);
  updateTrayMenu();
  sendBarState();
  if (status.alive) {
    void refreshSidecarConfig();
  }
}

function handleLiveEvent(event: LiveEvent): void {
  barWindow?.webContents.send(IPC.LIVE_EVENT, event);
  mainWindow?.webContents.send(IPC.LIVE_EVENT, event);
  onboardingWindow?.webContents.send(IPC.LIVE_EVENT, event);

  if (event.type === 'state' && event.state) {
    runtime.liveState = event.state;
    runtime.liveActive = event.state !== 'idle' && event.state !== 'closed';
    setPowerBlocker(runtime.liveActive);
    sendBarState();
    return;
  }

  if (event.type === 'tool_call') {
    showOverlayForLiveToolCall(event);
    return;
  }

  if (event.type === 'tool_result') {
    scheduleOverlayClearForLiveTool(event);
    if (event.callId && runtime.approvalCallId === event.callId) {
      if (runtime.approvalRequestId) {
        confirmPillManager?.hideForRequest(runtime.approvalRequestId);
      }
      runtime.approvalRequestId = undefined;
      runtime.approvalCallId = undefined;
      confirmPillManager?.hide();
    }
    return;
  }

  if (event.type === 'approval_request') {
    const requestId = event.requestId?.trim() || `approval-${Date.now()}`;
    runtime.approvalRequestId = requestId;
    runtime.approvalCallId = event.callId;
    const action = describeApprovalAction(event.name ?? '', event.input, currentLocale);
    if (!consoleIsVisible()) {
      showBarInactive();
      const anchor = liveApprovalAnchor(event);
      if (anchor && confirmPillManager) {
        mainWindow?.flashFrame(true);
        confirmPillManager.show({
          approval: {
            requestId,
            action,
            reason: event.reason ? localizeSidecarMessage(event.reason, currentLocale) : undefined,
            countdownMs: confirmPillCountdownMs(),
          },
          anchor,
        });
      } else {
        confirmPillManager?.hide();
      }
    } else {
      confirmPillManager?.hide();
    }
    return;
  }

  if (event.type === 'error') {
    if (!event.retryable) {
      confirmPillManager?.hide();
    }
    return;
  }

  if (event.type === 'closed') {
    runtime.liveActive = false;
    runtime.liveState = 'idle';
    runtime.approvalRequestId = undefined;
    runtime.approvalCallId = undefined;
    setPowerBlocker(false);
    clearOverlayMarks();
    confirmPillManager?.hide();
    confirmRequests.clear();
    mainWindow?.flashFrame(false);
    sendBarState();
    updateTrayMenu();
  }
}

async function createWindow(): Promise<void> {
  if (mainWindow && !mainWindow.isDestroyed()) {
    return;
  }
  const iconPath = resolveIconPath();
  const window = new BrowserWindow({
    width: 1080,
    height: 800,
    minWidth: 840,
    minHeight: 600,
    show: false,
    roundedCorners: true,
    backgroundColor: '#0b1220',
    autoHideMenuBar: true,
    title: translate(currentLocale, 'main.window.mainTitle'),
    ...(process.platform === 'darwin'
      ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 14, y: 14 } }
      : { frame: false }),
    ...(iconPath ? { icon: iconPath } : {}),
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      additionalArguments: [localeArgValue(currentLocale)],
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  mainWindow = window;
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
  if (contentProtectionEnabled()) {
    try {
      window.setContentProtection(true);
    } catch {
      // Best-effort.
    }
  }
  window.on('show', () => {
    if (!quitting) {
      hideBarWindow();
    }
  });
  window.on('hide', () => {
    if (!quitting) {
      overlayManager?.resume();
      showBarInactive();
    }
  });
  window.on('close', (event) => {
    if (!quitting) {
      event.preventDefault();
      window.hide();
      showBarInactive();
      if (process.platform === 'win32' && tray && !trayHintShown) {
        trayHintShown = true;
        try {
          tray.displayBalloon({
            iconType: 'info',
            title: 'iCode Dive',
            content: translate(currentLocale, 'main.tray.balloonContent'),
          });
        } catch {
          // ignore balloon failures
        }
      }
    }
  });
  window.on('closed', () => {
    if (mainWindow === window) {
      mainWindow = null;
    }
  });

  Menu.setApplicationMenu(null);
  if (process.env.VITE_DEV_SERVER_URL) {
    await window.loadURL(process.env.VITE_DEV_SERVER_URL);
  } else {
    await window.loadFile(path.join(__dirname, '../renderer/index.html'));
  }
}

function updateTrayMenu(): void {
  if (!tray) {
    return;
  }
  tray.setContextMenu(
    Menu.buildFromTemplate([
      {
        label: translate(currentLocale, 'main.tray.showBar'),
        click: () => showBarFocus(),
      },
      {
        label: translate(currentLocale, 'main.tray.openConsole'),
        click: () => showMainWindow('history'),
      },
      { type: 'separator' },
      {
        label: translate(currentLocale, 'main.tray.quit'),
        click: () => {
          void shutdownAndQuit();
        },
      },
    ]),
  );
}

function applyLocale(nextLocale: Locale): void {
  const changed = nextLocale !== currentLocale;
  currentLocale = nextLocale;
  updateTrayMenu();
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.setTitle(translate(currentLocale, 'main.window.mainTitle'));
  }
  if (barWindow && !barWindow.isDestroyed()) {
    barWindow.setTitle(translate(currentLocale, 'main.window.mainTitle'));
  }
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.setTitle(translate(currentLocale, 'main.window.onboardingTitle'));
  }
  overlayManager?.setTitle(translate(currentLocale, 'main.window.overlayTitle'));
  confirmPillManager?.setTitle(translate(currentLocale, 'main.window.pillTitle'));
  if (!changed) {
    return;
  }
  for (const contents of webContents.getAllWebContents()) {
    if (!contents.isDestroyed()) {
      contents.send(IPC.LOCALE_CHANGED, currentLocale);
    }
  }
  sendBarState();
}

function refreshSystemLocale(): void {
  if (!currentSettings || currentSettings.language !== 'system') {
    return;
  }
  const nextLocale = resolveLocale('system', systemLocale());
  if (nextLocale !== currentLocale) {
    applyLocale(nextLocale);
  }
}

function createTray(): void {
  if (tray) {
    return;
  }
  const iconPath = resolveIconPath();
  if (!iconPath) {
    return;
  }
  try {
    const image = nativeImage.createFromPath(iconPath);
    const trayIcon = image.isEmpty() ? iconPath : image.resize({ width: 16, height: 16 });
    tray = new Tray(trayIcon);
    tray.setToolTip('iCode Dive');
    tray.on('click', () => {
      if (consoleIsVisible()) {
        mainWindow?.focus();
        return;
      }
      if (barWindow && !barWindow.isDestroyed() && barWindow.isVisible() && barWindow.isFocused()) {
        hideBarWindow();
      } else {
        showBarFocus();
      }
    });
    tray.on('double-click', () => showMainWindow('history'));
    updateTrayMenu();
  } catch {
    tray = null;
  }
}

function createClient(args: string[], env: NodeJS.ProcessEnv): void {
  const binaryPath = resolveSidecarBinary(pathOptions());
  const newClient = new SidecarClient(
    binaryPath,
    args,
    path.join(app.getPath('userData'), 'logs', 'sidecar.log'),
    env,
  );
  newClient.setErrorFactory(
    (info) => new Error(localizeSidecarRpcError(currentLocale, info)),
  );
  newClient.on('status', sendStatus);
  newClient.on('live', handleLiveEvent);
  client = newClient;
  newClient.start();
}

function startSidecar(): void {
  const args = buildSidecarArgs({
    settings: currentSettings,
    env: process.env,
    dataDir,
  });
  const childEnv: NodeJS.ProcessEnv = { ...process.env };
  const liveApiKey = secretStore?.getLiveApiKey() ?? null;
  if (liveApiKey) {
    childEnv.ICODE_DIVE_LIVE_API_KEY = liveApiKey;
  } else {
    delete childEnv.ICODE_DIVE_LIVE_API_KEY;
  }
  createClient(args, childEnv);
}

async function stopSidecar(): Promise<void> {
  const active = client;
  client = null;
  if (!active) {
    return;
  }
  active.removeAllListeners();
  await active.shutdown(2000);
  runtime.sidecarAlive = false;
  sidecarConfig = null;
  sendBarState();
  updateTrayMenu();
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function waitForSidecarPing(timeoutMs = 4000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown = null;
  while (Date.now() < deadline) {
    if (!client) {
      throw uiError('status.sidecarNotRunning');
    }
    try {
      await client.request<PingResult>('ping');
      return;
    } catch (error) {
      lastError = error;
      await sleep(100);
    }
  }
  const rawDetail = lastError instanceof Error ? lastError.message : String(lastError ?? '');
  const detail = rawDetail ? localizeSidecarMessage(rawDetail, currentLocale) : '';
  throw detail
    ? uiError('status.sidecarDidNotBecomeReadyDetail', { detail })
    : uiError('status.sidecarDidNotBecomeReady');
}

function resetRuntimeState(message?: string): void {
  clearOverlayMarks(true);
  confirmPillManager?.hide();
  confirmRequests.clear();
  runtime.liveActive = false;
  runtime.liveState = 'idle';
  runtime.approvalRequestId = undefined;
  runtime.approvalCallId = undefined;
  setPowerBlocker(false);
  if (message !== undefined) {
    runtime.sidecarMessage = message;
  }
  sendBarState();
  updateTrayMenu();
}

async function restartSidecar(nextSettings: AppSettings): Promise<void> {
  if (isLiveActive()) {
    throw uiError('main.error.settingsWhileLive');
  }
  lastStatus = { alive: false, message: 'restarting sidecar…' };
  runtime.sidecarAlive = false;
  runtime.sidecarMessage = lastStatus.message;
  mainWindow?.webContents.send(IPC.STATUS, lastStatus);
  sendBarState();
  await stopSidecar();
  currentSettings = nextSettings;
  sidecarConfig = null;
  resetRuntimeState('restarting sidecar…');
  startSidecar();
  await waitForSidecarPing();
  await refreshSidecarConfig();
}

function settingsSnapshot(): SettingsSnapshot {
  return {
    ...buildSettingsSnapshot(currentSettings, secretStore?.hasLiveApiKey() ?? false),
    dataDir,
  };
}

function isInsideDir(targetPath: string, baseDir: string): boolean {
  const target = path.resolve(targetPath);
  const base = path.resolve(baseDir);
  const normalize = (value: string) => (process.platform === 'win32' ? value.toLowerCase() : value);
  const normalizedTarget = normalize(target);
  const normalizedBase = normalize(base);
  return normalizedTarget === normalizedBase || normalizedTarget.startsWith(normalizedBase + path.sep);
}

function windowForSender(sender: Electron.WebContents): BrowserWindow | null {
  if (mainWindow && !mainWindow.isDestroyed() && mainWindow.webContents === sender) {
    return mainWindow;
  }
  if (onboardingWindow && !onboardingWindow.isDestroyed() && onboardingWindow.webContents === sender) {
    return onboardingWindow;
  }
  return null;
}

function requireClient(): SidecarClient {
  if (!client) {
    throw uiError('main.error.sidecarNotAvailable');
  }
  return client;
}

function requireSecrets(): SecretStore {
  if (!secretStore) {
    throw uiError('main.error.secureStorageNotInitialized');
  }
  return secretStore;
}

function registerIpc(): void {
  ipcMain.on(IPC.WINDOW_MINIMIZE, (event) => {
    const window = windowForSender(event.sender);
    if (window && window.isMinimizable()) {
      window.minimize();
    }
  });
  ipcMain.on(IPC.WINDOW_TOGGLE_MAXIMIZE, (event) => {
    const window = windowForSender(event.sender);
    if (!window || !window.isMaximizable()) {
      return;
    }
    if (window.isMaximized()) {
      window.unmaximize();
    } else {
      window.maximize();
    }
  });
  ipcMain.on(IPC.WINDOW_CLOSE, (event) => {
    const window = windowForSender(event.sender);
    if (window) {
      window.close();
    }
  });
  ipcMain.handle(IPC.WINDOW_IS_MAXIMIZED, (event) => {
    const window = windowForSender(event.sender);
    return window ? window.isMaximized() : false;
  });
  ipcMain.handle(IPC.PING, async () => {
    const result = await requireClient().request<PingResult>('ping');
    void refreshSidecarConfig();
    return result;
  });
  ipcMain.handle(IPC.CONFIG_GET, () => requireClient().request<ConfigView>('config.get'));
  ipcMain.handle(IPC.SETTINGS_GET, () => settingsSnapshot());
  ipcMain.handle(IPC.SETTINGS_SAVE, async (event, raw: unknown, rawSecret?: unknown) => {
    const next = validateRawSettings(raw, currentLocale);
    if (isLiveActive()) {
      throw uiError('main.error.settingsWhileLive');
    }
    let liveKeyUpdate: string | null | undefined;
    if (rawSecret && typeof rawSecret === 'object' && 'liveApiKey' in rawSecret) {
      const value = (rawSecret as Record<string, unknown>).liveApiKey;
      if (value === null) {
        liveKeyUpdate = null;
      } else if (typeof value === 'string' && value.trim()) {
        liveKeyUpdate = value.trim();
      }
    }
    const sender = event.sender;
    const sendProgress = (stage: SettingsSaveProgress['stage'], message?: string) => {
      if (!sender.isDestroyed()) {
        sender.send(IPC.SETTINGS_SAVE_PROGRESS, { stage, message } satisfies SettingsSaveProgress);
      }
    };
    sendProgress('saving');
    try {
      if (liveKeyUpdate === null) {
        requireSecrets().clearLiveApiKey();
      } else if (typeof liveKeyUpdate === 'string') {
        requireSecrets().setLiveApiKey(liveKeyUpdate);
      }
      saveSettingsFile(settingsFile, next);
      sendProgress('restarting');
      await restartSidecar(next);
      applyContentProtection(contentProtectionEnabled());
      applyLocale(resolveLocale(next.language, systemLocale()));
      const snapshot = settingsSnapshot();
      sendProgress('ready');
      return snapshot;
    } catch (error) {
      sendProgress('error', error instanceof Error ? error.message : String(error));
      throw error;
    }
  });
  ipcMain.handle(IPC.RUNS_LIST, (_event, limit?: number) =>
    requireClient().request<RunListResult>('runs.list', typeof limit === 'number' ? { limit } : {}),
  );
  ipcMain.handle(IPC.RUNS_GET, (_event, runId: string) =>
    requireClient().request<RunGetResult>('runs.get', { runId }),
  );
  ipcMain.handle(IPC.RUNS_CLEAR, () => requireClient().request<RunsClearResult>('runs.clear'));
  ipcMain.handle(IPC.RUNS_REVEAL, (_event, runId: unknown) => {
    if (typeof runId !== 'string' || !/^[A-Za-z0-9._-]+$/.test(runId)) {
      throw uiError('main.error.invalidRunId');
    }
    const runFile = path.join(dataDir, 'runs', runId, 'run.json');
    if (!isInsideDir(runFile, dataDir) || !fs.existsSync(runFile)) {
      throw uiError('main.error.runFolderNotFound');
    }
    shell.showItemInFolder(runFile);
    return { ok: true };
  });
  ipcMain.handle(IPC.OPEN_DATA_FOLDER, async () => {
    fs.mkdirSync(dataDir, { recursive: true });
    const problem = await shell.openPath(dataDir);
    if (problem) {
      throw new Error(problem);
    }
    return { ok: true };
  });
  ipcMain.handle(IPC.OPEN_EXTERNAL, async (_event, raw: unknown) => {
    if (typeof raw !== 'string') {
      throw uiError('main.error.invalidUrl');
    }
    let target: URL;
    try {
      target = new URL(raw);
    } catch {
      throw uiError('main.error.invalidUrl');
    }
    if (target.protocol !== 'https:' || !EXTERNAL_LINK_HOSTS.has(target.hostname.toLowerCase())) {
      throw uiError('main.error.urlNotAllowed');
    }
    await shell.openExternal(target.toString());
    return { ok: true };
  });
  ipcMain.handle(IPC.COPY_TEXT, (_event, text: unknown) => {
    if (typeof text !== 'string' || text.length > 2_000_000) {
      throw uiError('main.error.invalidText');
    }
    clipboard.writeText(text);
    return { ok: true };
  });
  ipcMain.handle(IPC.CONFIRM, async (_event, requestId: string, allow: boolean) => {
    const id = typeof requestId === 'string' ? requestId.trim() : '';
    if (!id) {
      throw uiError('main.error.requestIdRequired');
    }
    const existing = confirmRequests.get(id);
    if (existing) {
      return existing;
    }
    const pending = (async (): Promise<ConfirmResult> => {
      const target = previousWindowId;
      if (target) {
        try {
          await requireClient().request('window.focus', { windowId: target });
        } catch {
          // Best-effort; the sidecar surfaces active-window errors.
        }
      }
      confirmPillManager?.hideForRequest(id);
      if (mainWindow && !mainWindow.isDestroyed() && mainWindow.isVisible()) {
        mainWindow.flashFrame(false);
        mainWindow.hide();
        showBarInactive();
      } else if (!consoleIsVisible()) {
        showBarInactive();
      }
      return requireClient().request<ConfirmResult>('confirm.response', {
        requestId: id,
        allow: allow === true,
      });
    })();
    confirmRequests.set(id, pending);
    try {
      const result = await pending;
      if (!result.ok && confirmRequests.get(id) === pending) {
        confirmRequests.delete(id);
      }
      return result;
    } catch (error) {
      if (confirmRequests.get(id) === pending) {
        confirmRequests.delete(id);
      }
      throw error;
    }
  });
  ipcMain.handle(IPC.STATUS_GET, () => lastStatus);
  ipcMain.handle(IPC.BAR_STATE_GET, () => buildBarState());
  ipcMain.on(IPC.BAR_RESIZE, (_event, height: number) => resizeBar(height));
  ipcMain.on(IPC.PILL_RESIZE, (_event, height: number) => {
    if (typeof height === 'number') {
      confirmPillManager?.setHeight(height);
    }
  });
  ipcMain.on(IPC.BAR_HIDE, () => hideBarWindow());
  ipcMain.on(IPC.BAR_FOCUS, () => showBarFocus());
  ipcMain.on(IPC.BAR_OPEN_CONSOLE, (_event, section: ConsoleSection) => {
    if (section === 'task' || section === 'history' || section === 'settings') {
      showMainWindow(section);
    }
  });
  ipcMain.on(IPC.BAR_SET_CLICK_THROUGH, (event, enabled: boolean) => {
    if (barWindow && !barWindow.isDestroyed() && event.sender === barWindow.webContents) {
      setBarClickThrough(enabled === true);
    }
  });
  ipcMain.on(IPC.ONBOARDING_OPEN, () => {
    void openOnboardingFromSettings();
  });
  ipcMain.on(IPC.ONBOARDING_FINISH, (event) => {
    if (onboardingWindow && !onboardingWindow.isDestroyed() && event.sender === onboardingWindow.webContents) {
      finishOnboarding();
    }
  });

  ipcMain.handle(IPC.LIVE_PROVIDERS_LIST, () =>
    requireClient().request<LiveProvidersResult>('live.providers.list'),
  );
  ipcMain.handle(IPC.LIVE_START, (_event, params: LiveStartParams) => {
    if (!params || typeof params !== 'object' || typeof params.provider !== 'string' || !params.provider.trim()) {
      throw uiError('main.error.liveProviderRequired');
    }
    return requireClient().request<LiveStartResult>('live.start', {
      provider: params.provider.trim(),
      model: typeof params.model === 'string' ? params.model.trim() : undefined,
      region: typeof params.region === 'string' ? params.region.trim() : undefined,
      workspaceId: typeof params.workspaceId === 'string' ? params.workspaceId.trim() : undefined,
      instructions: typeof params.instructions === 'string' ? params.instructions : undefined,
      vadMode: typeof params.vadMode === 'string' ? params.vadMode : undefined,
      outputAudio: params.outputAudio === true,
      video: params.video,
    });
  });
  ipcMain.handle(
    IPC.LIVE_AUDIO,
    (
      _event,
      sessionId: string,
      seq: number,
      pcmBase64: string,
      sampleRate?: number,
      timestampMs?: number,
    ) => {
      if (typeof sessionId !== 'string' || !sessionId || typeof pcmBase64 !== 'string') {
        throw uiError('main.error.invalidLiveAudio');
      }
      if (pcmBase64.length > 2_000_000) {
        throw uiError('main.error.liveAudioTooLarge');
      }
      requireClient().notify('live.audio', {
        sessionId,
        seq: Number.isFinite(seq) ? Math.trunc(seq) : 0,
        pcm: pcmBase64,
        sampleRate: Number.isFinite(sampleRate) ? Math.trunc(sampleRate as number) : 16000,
        timestampMs: Number.isFinite(timestampMs) ? Math.trunc(timestampMs as number) : Date.now(),
      });
      return { ok: true };
    },
  );
  ipcMain.handle(IPC.LIVE_TEXT, (_event, sessionId: string, text: string) => {
    if (typeof sessionId !== 'string' || !sessionId || typeof text !== 'string' || !text.trim()) {
      throw uiError('main.error.liveTextRequired');
    }
    return requireClient().request<{ ok: boolean }>('live.text', {
      sessionId,
      text: text.trim(),
    });
  });
  ipcMain.handle(IPC.LIVE_INTERRUPT, (_event, sessionId: string) => {
    if (typeof sessionId !== 'string' || !sessionId) {
      throw uiError('main.error.liveSessionIdRequired');
    }
    return requireClient().request<{ ok: boolean }>('live.interrupt', { sessionId });
  });
  ipcMain.handle(IPC.LIVE_STOP, (_event, sessionId: string) =>
    requireClient().request<LiveStopResult>('live.stop', {
      sessionId: typeof sessionId === 'string' ? sessionId : '',
    }),
  );
  ipcMain.handle(IPC.FRAME_DATA_URL, async (_event, framePath: string) => {
    if (!framePath || !dataDir || !isInsideDir(framePath, dataDir)) {
      return null;
    }
    try {
      const data = fs.readFileSync(framePath);
      const mimeType = framePath.toLowerCase().endsWith('.png') ? 'image/png' : 'image/jpeg';
      return `data:${mimeType};base64,${data.toString('base64')}`;
    } catch {
      return null;
    }
  });
}

async function runSmokeTest(): Promise<void> {
  const screenshotPath = (process.env.ICODE_DIVE_SMOKE_SCREENSHOT ?? '').trim();
  let failure: unknown = null;
  try {
    await waitForSidecarPing(15_000);
    if (!barWindow || barWindow.isDestroyed()) {
      throw new Error('Dive Bar window was not created');
    }
    const deadline = Date.now() + 5000;
    let rendered = false;
    while (Date.now() < deadline) {
      try {
        rendered = await barWindow.webContents.executeJavaScript(
          "Boolean(document.querySelector('.bar-card'))",
        );
      } catch {
        rendered = false;
      }
      if (rendered) {
        break;
      }
      await sleep(100);
    }
    if (!rendered) {
      throw new Error('Dive Bar UI did not render');
    }
    if (screenshotPath) {
      await sleep(150);
      const image = await barWindow.webContents.capturePage();
      const png = image.toPNG();
      if (png.length === 0) {
        throw new Error('Dive Bar screenshot was empty');
      }
      fs.mkdirSync(path.dirname(screenshotPath), { recursive: true });
      fs.writeFileSync(screenshotPath, png);
    }
  } catch (error) {
    failure = error;
    console.error(
      `ICODE_DIVE_SMOKE_FAILED: ${error instanceof Error ? error.message : String(error)}`,
    );
  }
  if (!failure) {
    console.log('ICODE_DIVE_SMOKE_OK');
  }
  try {
    await shutdownAndQuit();
  } catch {
    // Best-effort cleanup.
  }
  if (failure) {
    app.exit(1);
  }
}

async function shutdownAndQuit(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  stopActiveWindowPolling();
  setPowerBlocker(false);
  globalShortcut.unregisterAll();
  if (tray) {
    tray.destroy();
    tray = null;
  }
  const active = client;
  client = null;
  if (active) {
    active.removeAllListeners();
    await active.shutdown(2000);
  }
  onboardingCompleted = true;
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.destroy();
    onboardingWindow = null;
  }
  clearOverlayMarks(true);
  overlayManager?.dispose();
  overlayManager = null;
  confirmRequests.clear();
  confirmPillManager?.dispose();
  confirmPillManager = null;
  if (barWindow && !barWindow.isDestroyed()) {
    barWindow.destroy();
    barWindow = null;
  }
  app.quit();
}

function shouldShowOnboarding(): boolean {
  if (process.env.ICODE_DIVE_SMOKE === '1' || process.env.ICODE_DIVE_SKIP_ONBOARDING === '1') {
    return false;
  }
  return currentSettings?.onboardingComplete !== true;
}

function startDesktopUi(): void {
  createTray();
  showBarFocus();
  startActiveWindowPolling();
  try {
    if (!globalShortcut.isRegistered('Control+Alt+Space')) {
      globalShortcut.register('Control+Alt+Space', () => {
        if (!consoleIsVisible()) {
          showBarFocus();
        }
      });
    }
  } catch {
    // Global shortcut is optional; tray remains available.
  }
}

async function createOnboardingWindow(firstRun: boolean): Promise<void> {
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.show();
    onboardingWindow.focus();
    return;
  }
  onboardingFirstRun = firstRun;
  onboardingCompleted = false;
  const iconPath = resolveIconPath();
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
    title: translate(currentLocale, 'main.window.onboardingTitle'),
    backgroundColor: '#0b1220',
    ...(process.platform === 'darwin'
      ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 12, y: 12 } }
      : { frame: false }),
    ...(iconPath ? { icon: iconPath } : {}),
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      additionalArguments: [localeArgValue(currentLocale)],
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  onboardingWindow = window;
  window.setMenuBarVisibility(false);
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  window.webContents.on('will-navigate', (event) => event.preventDefault());
  window.on('closed', () => {
    if (onboardingWindow === window) {
      onboardingWindow = null;
    }
    if (quitting || onboardingCompleted) {
      return;
    }
    if (onboardingFirstRun) {
      onboardingFirstRun = false;
      void shutdownAndQuit();
    } else if (!consoleIsVisible()) {
      showBarFocus();
    }
  });
  await window.loadFile(path.join(__dirname, '../renderer/onboarding.html'));
  if (!window.isDestroyed()) {
    window.show();
    window.focus();
  }
}

function finishOnboarding(): void {
  const window = onboardingWindow;
  if (!window || window.isDestroyed()) {
    return;
  }
  const wasFirstRun = onboardingFirstRun;
  onboardingCompleted = true;
  onboardingFirstRun = false;
  onboardingWindow = null;
  window.close();
  if (wasFirstRun || !consoleIsVisible()) {
    startDesktopUi();
  } else {
    createTray();
  }
}

async function openOnboardingFromSettings(): Promise<void> {
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.show();
    onboardingWindow.focus();
    return;
  }
  hideBarWindow();
  await createOnboardingWindow(false);
}

function configureMediaPermissions(): void {
  const mediaSession = session.defaultSession;
  mediaSession.setPermissionRequestHandler((webContents, permission, callback, details) => {
    const allowedWindow =
      (barWindow && !barWindow.isDestroyed() && webContents === barWindow.webContents) ||
      Boolean(onboardingWindow && !onboardingWindow.isDestroyed() && webContents === onboardingWindow.webContents);
    if (permission !== 'media' || !allowedWindow) {
      callback(false);
      return;
    }
    const mediaTypes = (details as { mediaTypes?: string[] }).mediaTypes ?? [];
    callback(mediaTypes.every((type) => type === 'audio'));
  });
  mediaSession.setPermissionCheckHandler((webContents, permission) => {
    const allowedWindow =
      (barWindow && !barWindow.isDestroyed() && webContents === barWindow.webContents) ||
      Boolean(onboardingWindow && !onboardingWindow.isDestroyed() && webContents === onboardingWindow.webContents);
    return permission === 'media' && Boolean(allowedWindow);
  });
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    if (onboardingWindow && !onboardingWindow.isDestroyed()) {
      onboardingWindow.show();
      onboardingWindow.focus();
    } else if (consoleIsVisible()) {
      mainWindow?.focus();
    } else {
      showBarFocus();
    }
  });

  app.whenReady().then(async () => {
    if (!app.isPackaged) {
      loadDevEnv(path.join(app.getAppPath(), '.env.local'));
    }
    dataDir = path.join(app.getPath('userData'), 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    settingsFile = path.join(app.getPath('userData'), 'settings.json');
    secretStore = new SecretStore(path.join(app.getPath('userData'), 'secrets.json'));
    currentSettings = loadSettingsFile(settingsFile);
    currentLocale = resolveLocale(currentSettings.language, systemLocale());

    configureMediaPermissions();
    registerIpc();
    overlayManager = new OverlayManager({
      preloadPath: path.join(__dirname, '../preload/overlay-preload.js'),
      htmlPath: path.join(__dirname, '../renderer/overlay.html'),
      contentProtection: contentProtectionEnabled(),
      getLocale: () => currentLocale,
    });
    confirmPillManager = new ConfirmPillManager({
      preloadPath: path.join(__dirname, '../preload/pill-preload.js'),
      htmlPath: path.join(__dirname, '../renderer/pill.html'),
      contentProtection: contentProtectionEnabled(),
      getLocale: () => currentLocale,
    });
    startSidecar();
    await createWindow();
    try {
      await createBarWindow();
    } catch {
      // Dive Bar is optional; the app remains usable without it.
    }
    if (shouldShowOnboarding()) {
      await createOnboardingWindow(true);
    } else {
      startDesktopUi();
    }

    const handleDisplayChange = () => {
      clampBarToDisplays();
      overlayManager?.handleDisplayChange();
      confirmPillManager?.handleDisplayChange();
    };
    screen.on('display-metrics-changed', handleDisplayChange);
    screen.on('display-added', handleDisplayChange);
    screen.on('display-removed', handleDisplayChange);

    app.on('browser-window-focus', () => refreshSystemLocale());
    app.on('activate', () => {
      refreshSystemLocale();
      if (onboardingWindow && !onboardingWindow.isDestroyed()) {
        onboardingWindow.show();
        onboardingWindow.focus();
      } else if (consoleIsVisible()) {
        mainWindow?.focus();
      } else {
        showBarFocus();
      }
    });

    if (process.env.ICODE_DIVE_SMOKE === '1') {
      void runSmokeTest();
    }
  });
}

app.on('will-quit', () => {
  globalShortcut.unregisterAll();
});

app.on('window-all-closed', () => {
  if (!tray && process.platform !== 'darwin') {
    void shutdownAndQuit();
  }
});

app.on('before-quit', (event) => {
  if (!quitting) {
    event.preventDefault();
    awaitOrQuit();
  }
});

function awaitOrQuit(): void {
  void shutdownAndQuit();
}
