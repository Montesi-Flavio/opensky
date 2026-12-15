import {
  app,
  BrowserWindow,
  ipcMain,
  Menu,
  nativeImage,
  powerSaveBlocker,
  screen,
  session,
  Tray,
} from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { SidecarClient } from './sidecar';
import { resolveSidecarBinary, resolveWhisperPaths } from './platform';
import { loadDevEnv } from './env';
import {
  buildSettingsSnapshot,
  buildSidecarArgs,
  loadSettingsFile,
  saveSettingsFile,
  validateRawSettings,
} from './settings';
import { IPC } from '../shared/ipc';
import type { AppSettings, SettingsSnapshot } from '../shared/settings';
import type {
  ConfirmResult,
  ConfigView,
  HudState,
  ModelCheckResult,
  PingResult,
  PttEvent,
  RunEvent,
  RunGetResult,
  RunListResult,
  RunsClearResult,
  SidecarState,
  SidecarStatus,
  StopResult,
  SubmitResult,
  VoiceCancelResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
  VoiceState,
} from '../shared/rpc';

const RUNNING_STATES = new Set<SidecarState>(['planning', 'executing', 'reviewing']);
const HUD_WIDTH = 460;
const HUD_HEIGHT = 110;

let mainWindow: BrowserWindow | null = null;
let hudWindow: BrowserWindow | null = null;
let tray: Tray | null = null;
let client: SidecarClient | null = null;
let dataDir = '';
let settingsFile = '';
let currentSettings: AppSettings;
let quitting = false;
let trayHintShown = false;
let lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };
let powerBlockerId: number | null = null;
let hudHideTimer: NodeJS.Timeout | null = null;

const runtime: HudState = {
  voiceState: 'idle',
  taskState: 'idle',
  approvalPending: 0,
  sidecarAlive: false,
  updatedAt: Date.now(),
};

app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');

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

function isTaskActive(): boolean {
  return RUNNING_STATES.has(runtime.taskState as SidecarState);
}

function hudShouldStayVisible(): boolean {
  return runtime.voiceState !== 'idle' || isTaskActive() || runtime.approvalPending > 0;
}

function clearHudTimer(): void {
  if (hudHideTimer) {
    clearTimeout(hudHideTimer);
    hudHideTimer = null;
  }
}

function sendHudState(): void {
  if (!hudWindow || hudWindow.isDestroyed()) {
    return;
  }
  const state: HudState = { ...runtime, updatedAt: Date.now() };
  hudWindow.webContents.send(IPC.HUD_STATE, state);
}

function positionHud(): void {
  if (!hudWindow || hudWindow.isDestroyed()) {
    return;
  }
  const display = screen.getDisplayNearestPoint(screen.getCursorScreenPoint());
  const area = display.workArea;
  const x = Math.round(area.x + (area.width - HUD_WIDTH) / 2);
  const y = Math.round(area.y + area.height - HUD_HEIGHT - 48);
  hudWindow.setBounds({ x, y, width: HUD_WIDTH, height: HUD_HEIGHT });
}

function showHud(): void {
  if (!hudWindow || hudWindow.isDestroyed()) {
    return;
  }
  positionHud();
  hudWindow.showInactive();
}

function hideHud(): void {
  if (!hudWindow || hudWindow.isDestroyed()) {
    return;
  }
  hudWindow.hide();
}

function scheduleHudHide(delayMs: number): void {
  clearHudTimer();
  hudHideTimer = setTimeout(() => {
    hudHideTimer = null;
    if (!hudShouldStayVisible()) {
      hideHud();
    }
  }, delayMs);
}

function updateHud(options: { transient?: boolean; transientMs?: number } = {}): void {
  sendHudState();
  if (hudShouldStayVisible()) {
    clearHudTimer();
    showHud();
    return;
  }
  if (options.transient) {
    showHud();
    scheduleHudHide(options.transientMs ?? 3000);
    return;
  }
  scheduleHudHide(1500);
}

async function createHudWindow(): Promise<void> {
  if (hudWindow && !hudWindow.isDestroyed()) {
    return;
  }
  const hud = new BrowserWindow({
    width: HUD_WIDTH,
    height: HUD_HEIGHT,
    frame: false,
    transparent: true,
    resizable: false,
    movable: false,
    skipTaskbar: true,
    alwaysOnTop: true,
    focusable: false,
    show: false,
    hasShadow: false,
    webPreferences: {
      preload: path.join(__dirname, '../preload/hud-preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  hudWindow = hud;
  hud.setIgnoreMouseEvents(true);
  try {
    hud.setAlwaysOnTop(true, 'screen-saver');
  } catch {
    hud.setAlwaysOnTop(true);
  }
  hud.on('closed', () => {
    if (hudWindow === hud) {
      hudWindow = null;
    }
  });
  hud.webContents.on('did-finish-load', () => {
    sendHudState();
    if (hudShouldStayVisible()) {
      showHud();
    }
  });
  await hud.loadFile(path.join(__dirname, '../renderer/hud.html'));
}

function showMainWindow(): void {
  if (!mainWindow || mainWindow.isDestroyed()) {
    void createWindow().then(() => {
      if (mainWindow) {
        mainWindow.show();
        mainWindow.focus();
      }
    });
    return;
  }
  if (mainWindow.isMinimized()) {
    mainWindow.restore();
  }
  mainWindow.show();
  mainWindow.focus();
}

function setVoiceAwake(active: boolean): void {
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

function sendStatus(status: SidecarStatus): void {
  lastStatus = status;
  runtime.sidecarAlive = status.alive;
  if (!status.alive) {
    setVoiceAwake(false);
  }
  mainWindow?.webContents.send(IPC.STATUS, status);
  updateTrayMenu();
  updateHud();
}

function sendEvent(event: RunEvent): void {
  mainWindow?.webContents.send(IPC.EVENT, event);
  switch (event.type) {
    case 'state':
      if (event.state) {
        runtime.taskState = event.state;
        if (event.state === 'planning') {
          runtime.error = undefined;
        }
      }
      updateHud();
      updateTrayMenu();
      break;
    case 'tool_call':
      runtime.lastTool = event.name;
      updateHud();
      break;
    case 'approval_request':
      runtime.approvalPending += 1;
      runtime.approvalName = event.name;
      updateHud();
      if (mainWindow && !mainWindow.isDestroyed()) {
        // Show without stealing focus from the target application; flash taskbar.
        mainWindow.showInactive();
        mainWindow.flashFrame(true);
      }
      break;
    case 'approval_resolved':
      runtime.approvalPending = Math.max(0, runtime.approvalPending - 1);
      if (runtime.approvalPending === 0) {
        runtime.approvalName = undefined;
        mainWindow?.flashFrame(false);
      }
      updateHud();
      break;
    case 'run_end': {
      const reason = event.finishReason;
      runtime.taskState =
        reason === 'done' ? 'done' : reason === 'stopped' ? 'stopped' : 'error';
      runtime.approvalPending = 0;
      runtime.approvalName = undefined;
      runtime.lastTool = undefined;
      if (reason !== 'done' && reason !== 'stopped') {
        runtime.error = event.error || `Task finished: ${reason || 'error'}`;
        updateHud({ transient: true, transientMs: 3000 });
      } else {
        runtime.error = undefined;
        updateHud();
      }
      mainWindow?.flashFrame(false);
      updateTrayMenu();
      break;
    }
    default:
      break;
  }
}

function sendVoiceEvent(event: VoiceEvent): void {
  mainWindow?.webContents.send(IPC.VOICE_EVENT, event);
  if (event.type === 'voice_state') {
    if (event.state === 'listening') {
      setVoiceAwake(true);
      runtime.voiceError = undefined;
      runtime.error = undefined;
    } else if (event.state === 'idle') {
      setVoiceAwake(false);
    }
    if (event.state) {
      runtime.voiceState = event.state;
    }
    updateHud();
    return;
  }
  if (event.type === 'voice_transcript' && event.text) {
    runtime.transcript = event.text.trim();
    runtime.voiceError = undefined;
    updateHud();
    return;
  }
  if (event.type === 'voice_error') {
    runtime.voiceError = event.message || 'Voice capture failed';
    updateHud({ transient: true, transientMs: 3000 });
  }
}

function sendPttEvent(event: PttEvent): void {
  if (event.action === 'stop') {
    setVoiceAwake(false);
  }
  mainWindow?.webContents.send(IPC.PTT_EVENT, event);
}

function configureMediaPermissions(): void {
  const mediaSession = session.defaultSession;
  mediaSession.setPermissionRequestHandler((webContents, permission, callback, details) => {
    if (permission !== 'media' || !mainWindow || webContents !== mainWindow.webContents) {
      callback(false);
      return;
    }
    const mediaTypes = (details as { mediaTypes?: string[] }).mediaTypes ?? [];
    callback(mediaTypes.every((type) => type === 'audio'));
  });
  mediaSession.setPermissionCheckHandler((webContents, permission) => {
    return permission === 'media' && mainWindow !== null && webContents === mainWindow.webContents;
  });
}

function isInsideDir(targetPath: string, baseDir: string): boolean {
  const target = path.resolve(targetPath);
  const base = path.resolve(baseDir);
  const normalize = (value: string) => (process.platform === 'win32' ? value.toLowerCase() : value);
  const normalizedTarget = normalize(target);
  const normalizedBase = normalize(base);
  return normalizedTarget === normalizedBase || normalizedTarget.startsWith(normalizedBase + path.sep);
}

function requireClient(): SidecarClient {
  if (!client) {
    throw new Error('sidecar is not available');
  }
  return client;
}

function settingsSnapshot(): SettingsSnapshot {
  return buildSettingsSnapshot(currentSettings, process.env, resolveWhisperPaths(pathOptions()));
}

function registerIpc(): void {
  ipcMain.handle(IPC.PING, () => requireClient().request<PingResult>('ping'));
  ipcMain.handle(IPC.CONFIG_GET, () => requireClient().request<ConfigView>('config.get'));
  ipcMain.handle(IPC.MODEL_CHECK, () => requireClient().request<ModelCheckResult>('model.check'));
  ipcMain.handle(IPC.SETTINGS_GET, () => settingsSnapshot());
  ipcMain.handle(IPC.SETTINGS_SAVE, async (_event, raw: unknown) => {
    const next = validateRawSettings(raw);
    if (isTaskActive() || runtime.voiceState !== 'idle') {
      throw new Error('Cannot change settings while a task or voice session is active');
    }
    saveSettingsFile(settingsFile, next);
    await restartSidecar(next);
    return settingsSnapshot();
  });
  ipcMain.handle(IPC.RUNS_LIST, (_event, limit?: number) =>
    requireClient().request<RunListResult>('runs.list', typeof limit === 'number' ? { limit } : {}),
  );
  ipcMain.handle(IPC.RUNS_GET, (_event, runId: string) =>
    requireClient().request<RunGetResult>('runs.get', { runId }),
  );
  ipcMain.handle(IPC.RUNS_CLEAR, () => requireClient().request<RunsClearResult>('runs.clear'));
  ipcMain.handle(IPC.TASK_SUBMIT, (_event, text: string) =>
    requireClient().request<SubmitResult>('task.submit', { text }),
  );
  ipcMain.handle(IPC.STOP, () => requireClient().request<StopResult>('stop', {}));
  ipcMain.handle(IPC.CONFIRM, (_event, requestId: string, allow: boolean) =>
    requireClient().request<ConfirmResult>('confirm.response', { requestId, allow }),
  );
  ipcMain.handle(IPC.STATUS_GET, () => lastStatus);
  ipcMain.handle(IPC.VOICE_START, (_event, sampleRate: number, channels: number, format: 'pcm16') =>
    requireClient().request<VoiceStartResult>('voice.start', { sampleRate, channels, format }),
  );
  ipcMain.handle(IPC.VOICE_PCM, (_event, sessionId: string, seq: number, pcmBase64: string) => {
    if (typeof sessionId !== 'string' || !sessionId || typeof pcmBase64 !== 'string') {
      throw new Error('invalid voice.pcm parameters');
    }
    if (pcmBase64.length > 2_000_000) {
      throw new Error('voice frame is too large');
    }
    requireClient().notify('voice.pcm', { sessionId, seq, pcm: pcmBase64 });
    return { ok: true };
  });
  ipcMain.handle(IPC.VOICE_STOP, (_event, sessionId: string) =>
    requireClient().request<VoiceStopResult>('voice.stop', { sessionId }),
  );
  ipcMain.handle(IPC.VOICE_CANCEL, (_event, sessionId: string) =>
    requireClient().request<VoiceCancelResult>('voice.cancel', {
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
    backgroundColor: '#0b1220',
    autoHideMenuBar: true,
    title: 'iCode Dive',
    ...(iconPath ? { icon: iconPath } : {}),
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  mainWindow = window;
  window.on('close', (event) => {
    if (!quitting) {
      event.preventDefault();
      window.hide();
      if (process.platform === 'win32' && tray && !trayHintShown) {
        trayHintShown = true;
        try {
          tray.displayBalloon({
            iconType: 'info',
            title: 'iCode Dive',
            content: 'Still running in the system tray. Use Quit in the tray menu to exit.',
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
        label: 'Show iCode Dive',
        click: () => showMainWindow(),
      },
      {
        label: 'Stop current task',
        enabled: isTaskActive(),
        click: () => {
          void requireClient()
            .request('stop', {})
            .catch((error) => {
              runtime.error = error instanceof Error ? error.message : String(error);
              updateHud({ transient: true, transientMs: 3000 });
            });
        },
      },
      { type: 'separator' },
      {
        label: 'Quit',
        click: () => {
          void shutdownAndQuit();
        },
      },
    ]),
  );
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
    tray.on('click', () => showMainWindow());
    tray.on('double-click', () => showMainWindow());
    updateTrayMenu();
  } catch {
    tray = null;
  }
}

function createClient(args: string[]): void {
  const binaryPath = resolveSidecarBinary(pathOptions());
  const newClient = new SidecarClient(
    binaryPath,
    args,
    path.join(app.getPath('userData'), 'logs', 'sidecar.log'),
  );
  newClient.on('event', sendEvent);
  newClient.on('status', sendStatus);
  newClient.on('voice', sendVoiceEvent);
  newClient.on('ptt', sendPttEvent);
  client = newClient;
  newClient.start();
}

function startSidecar(): void {
  const whisperPaths = resolveWhisperPaths(pathOptions());
  const args = buildSidecarArgs({
    settings: currentSettings,
    env: process.env,
    dataDir,
    whisperPaths,
    platform: process.platform,
  });
  createClient(args);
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
  updateHud();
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
      throw new Error('sidecar is not running');
    }
    try {
      await client.request<PingResult>('ping');
      return;
    } catch (error) {
      lastError = error;
      await sleep(100);
    }
  }
  const detail = lastError instanceof Error ? lastError.message : String(lastError ?? '');
  throw new Error(detail ? `sidecar did not become ready: ${detail}` : 'sidecar did not become ready');
}

function resetRuntimeState(): void {
  runtime.voiceState = 'idle';
  runtime.transcript = undefined;
  runtime.voiceError = undefined;
  runtime.taskState = 'idle';
  runtime.lastTool = undefined;
  runtime.approvalPending = 0;
  runtime.approvalName = undefined;
  runtime.error = undefined;
  updateHud();
  updateTrayMenu();
}

async function restartSidecar(nextSettings: AppSettings): Promise<void> {
  if (isTaskActive() || runtime.voiceState !== 'idle') {
    throw new Error('Cannot restart sidecar while a task or voice session is active');
  }
  lastStatus = { alive: false, message: 'restarting sidecar…' };
  runtime.sidecarAlive = false;
  mainWindow?.webContents.send(IPC.STATUS, lastStatus);
  await stopSidecar();
  currentSettings = nextSettings;
  resetRuntimeState();
  startSidecar();
  await waitForSidecarPing();
}

async function shutdownAndQuit(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  clearHudTimer();
  setVoiceAwake(false);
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
  if (hudWindow && !hudWindow.isDestroyed()) {
    hudWindow.destroy();
    hudWindow = null;
  }
  app.quit();
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    showMainWindow();
  });

  app.whenReady().then(async () => {
    if (!app.isPackaged) {
      loadDevEnv(path.join(app.getAppPath(), '.env.local'));
    }
    dataDir = path.join(app.getPath('userData'), 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    settingsFile = path.join(app.getPath('userData'), 'settings.json');
    currentSettings = loadSettingsFile(settingsFile);

    configureMediaPermissions();
    registerIpc();
    createTray();
    await createWindow();
    try {
      await createHudWindow();
    } catch {
      // HUD is optional; the app remains usable without it.
    }
    startSidecar();

    screen.on('display-metrics-changed', () => positionHud());
    screen.on('display-added', () => positionHud());
    screen.on('display-removed', () => positionHud());

    app.on('activate', () => {
      showMainWindow();
    });
  });
}

app.on('window-all-closed', () => {
  if (!tray && process.platform !== 'darwin') {
    void shutdownAndQuit();
  }
});

app.on('before-quit', (event) => {
  if (!quitting) {
    event.preventDefault();
    void shutdownAndQuit();
  }
});
