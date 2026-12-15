import { app, BrowserWindow, ipcMain, Menu } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { SidecarClient } from './sidecar';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  PingResult,
  RunEvent,
  SidecarStatus,
  StopResult,
  SubmitResult,
} from '../shared/rpc';

let mainWindow: BrowserWindow | null = null;
let client: SidecarClient | null = null;
let dataDir = '';
let quitting = false;
let lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };

function resolveSidecarBinary(): string {
  if (process.env.ICODE_DIVE_SIDECAR) {
    return process.env.ICODE_DIVE_SIDECAR;
  }
  if (app.isPackaged) {
    return path.join(process.resourcesPath, 'sidecar', 'icode-dive-sidecar.exe');
  }
  const executable = process.platform === 'win32' ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
  return path.resolve(app.getAppPath(), '..', 'sidecar', 'bin', executable);
}

function sendStatus(status: SidecarStatus): void {
  lastStatus = status;
  mainWindow?.webContents.send(IPC.STATUS, status);
}

function sendEvent(event: RunEvent): void {
  mainWindow?.webContents.send(IPC.EVENT, event);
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
  ipcMain.handle(IPC.TASK_SUBMIT, (_event, text: string) =>
    requireClient().request<SubmitResult>('task.submit', { text }),
  );
  ipcMain.handle(IPC.STOP, () => requireClient().request<StopResult>('stop', {}));
  ipcMain.handle(IPC.CONFIRM, (_event, requestId: string, allow: boolean) =>
    requireClient().request<ConfirmResult>('confirm.response', { requestId, allow }),
  );
  ipcMain.handle(IPC.STATUS_GET, () => lastStatus);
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
  if (active) {
    await active.shutdown(2000);
  }
  app.quit();
}

app.whenReady().then(async () => {
  dataDir = path.join(app.getPath('userData'), 'data');
  fs.mkdirSync(dataDir, { recursive: true });

  const binaryPath = resolveSidecarBinary();
  const args = [
    '--policy',
    process.env.ICODE_DIVE_POLICY || 'review',
    '--data-dir',
    dataDir,
    '--bridge',
    process.env.ICODE_DIVE_BRIDGE || 'auto',
  ];
  client = new SidecarClient(
    binaryPath,
    args,
    path.join(app.getPath('userData'), 'logs', 'sidecar.log'),
  );
  client.on('event', sendEvent);
  client.on('status', sendStatus);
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
