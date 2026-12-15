import { app, BrowserWindow, ipcMain, Menu, powerSaveBlocker, session } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { SidecarClient } from './sidecar';
import { resolveSidecarBinary, resolveWhisperPaths } from './platform';
import { loadDevEnv } from './env';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  ModelCheckResult,
  PingResult,
  PttEvent,
  RunEvent,
  SidecarStatus,
  StopResult,
  SubmitResult,
  VoiceCancelResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
} from '../shared/rpc';

let mainWindow: BrowserWindow | null = null;
let client: SidecarClient | null = null;
let dataDir = '';
let quitting = false;
let lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };
let powerBlockerId: number | null = null;

app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');

function sendStatus(status: SidecarStatus): void {
  lastStatus = status;
  if (!status.alive) {
    setVoiceAwake(false);
  }
  mainWindow?.webContents.send(IPC.STATUS, status);
}

function sendEvent(event: RunEvent): void {
  mainWindow?.webContents.send(IPC.EVENT, event);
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

function sendVoiceEvent(event: VoiceEvent): void {
  if (event.type === 'voice_state') {
    if (event.state === 'listening') {
      setVoiceAwake(true);
    } else if (event.state === 'idle') {
      setVoiceAwake(false);
    }
  }
  mainWindow?.webContents.send(IPC.VOICE_EVENT, event);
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

function registerIpc(): void {
  ipcMain.handle(IPC.PING, () => requireClient().request<PingResult>('ping'));
  ipcMain.handle(IPC.CONFIG_GET, () => requireClient().request<ConfigView>('config.get'));
  ipcMain.handle(IPC.MODEL_CHECK, () => requireClient().request<ModelCheckResult>('model.check'));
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
  const window = new BrowserWindow({
    width: 1080,
    height: 800,
    minWidth: 840,
    minHeight: 600,
    backgroundColor: '#0b1220',
    autoHideMenuBar: true,
    title: 'iCode Dive',
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  mainWindow = window;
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

async function shutdownAndQuit(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  const active = client;
  client = null;
  setVoiceAwake(false);
  if (active) {
    await active.shutdown(2000);
  }
  app.quit();
}

app.whenReady().then(async () => {
  if (!app.isPackaged) {
    loadDevEnv(path.join(app.getAppPath(), '.env.local'));
  }
  dataDir = path.join(app.getPath('userData'), 'data');
  fs.mkdirSync(dataDir, { recursive: true });

  const pathOptions = {
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    appPath: app.getAppPath(),
    env: process.env,
  };
  const binaryPath = resolveSidecarBinary(pathOptions);
  const whisperPaths = resolveWhisperPaths(pathOptions);
  const args = [
    '--policy',
    process.env.ICODE_DIVE_POLICY || 'review',
    '--data-dir',
    dataDir,
    '--bridge',
    process.env.ICODE_DIVE_BRIDGE || 'auto',
  ];
  if (process.platform === 'win32' && process.env.ICODE_DIVE_PTT !== 'off') {
    args.push('--ptt');
  }
  if (whisperPaths) {
    args.push('--whisper-bin', whisperPaths.binary, '--whisper-model', whisperPaths.model);
    if (!process.env.ICODE_DIVE_STT_PROVIDER) {
      args.push('--stt-provider', 'local-whisper');
    }
  }
  configureMediaPermissions();
  client = new SidecarClient(
    binaryPath,
    args,
    path.join(app.getPath('userData'), 'logs', 'sidecar.log'),
  );
  client.on('event', sendEvent);
  client.on('status', sendStatus);
  client.on('voice', sendVoiceEvent);
  client.on('ptt', sendPttEvent);
  registerIpc();
  client.start();

  await createWindow();

  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) {
      void createWindow();
    }
  });
});

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') {
    void shutdownAndQuit();
  }
});

app.on('before-quit', (event) => {
  if (!quitting && client) {
    event.preventDefault();
    void shutdownAndQuit();
  }
});
