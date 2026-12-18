import { ipcMain, shell } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { IPC } from '../../shared/ipc';
import type { MessageKey, MessageParams } from '../../shared/i18n';

export interface FilesIpcOptions {
  dataDir: string;
  error(key: MessageKey, params?: MessageParams): Error;
}

function isInsideDir(targetPath: string, baseDir: string): boolean {
  const target = path.resolve(targetPath);
  const base = path.resolve(baseDir);
  const normalize = (value: string) => (process.platform === 'win32' ? value.toLowerCase() : value);
  const normalizedTarget = normalize(target);
  const normalizedBase = normalize(base);
  return normalizedTarget === normalizedBase || normalizedTarget.startsWith(normalizedBase + path.sep);
}

export function registerFilesIpc(options: FilesIpcOptions): void {
  const dataDir = options.dataDir;

  ipcMain.handle(IPC.RUNS_REVEAL, (_event, runId: unknown) => {
    if (typeof runId !== 'string' || !/^[A-Za-z0-9._-]+$/.test(runId)) {
      throw options.error('main.error.invalidRunId');
    }
    const runFile = path.join(dataDir, 'runs', runId, 'run.json');
    if (!isInsideDir(runFile, dataDir) || !fs.existsSync(runFile)) {
      throw options.error('main.error.runFolderNotFound');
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
