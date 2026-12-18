import { app, dialog, ipcMain, shell } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { IPC } from '../../shared/ipc';
import { translate, type Locale, type MessageKey, type MessageParams } from '../../shared/i18n';

export interface FilesIpcOptions {
  dataDir: string;
  logsDir: string;
  locale(): Locale;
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

  ipcMain.handle(IPC.LOGS_EXPORT, async () => {
    const logsDir = options.logsDir;
    let bundle = `iCode Dive log export\nExported: ${new Date().toISOString()}\nLogs directory: ${logsDir}\n\n`;
    try {
      if (fs.existsSync(logsDir)) {
        const entries = fs
          .readdirSync(logsDir, { withFileTypes: true })
          .filter((entry) => entry.isFile())
          .sort((left, right) => left.name.localeCompare(right.name));
        if (entries.length === 0) {
          bundle += '(no log files found)\n';
        }
        for (const entry of entries) {
          const filePath = path.join(logsDir, entry.name);
          try {
            const content = fs.readFileSync(filePath, 'utf8');
            bundle += `===== ${entry.name} =====\n${content.trimEnd()}\n\n`;
          } catch (error) {
            bundle += `===== ${entry.name} (unreadable: ${error instanceof Error ? error.message : String(error)}) =====\n\n`;
          }
        }
      } else {
        bundle += '(logs directory not found)\n';
      }
    } catch (error) {
      bundle += `(failed to read logs: ${error instanceof Error ? error.message : String(error)})\n`;
    }
    const stamp = new Date().toISOString().replace(/[:.]/g, '-').replace('T', '_').slice(0, 19);
    let defaultDir = options.dataDir;
    try {
      const documents = app.getPath('documents');
      fs.mkdirSync(documents, { recursive: true });
      defaultDir = documents;
    } catch {
      // Fall back to the local data directory when Documents is unavailable.
    }
    const result = await dialog.showSaveDialog({
      title: translate(options.locale(), 'settings.privacy.exportLogsTitle'),
      defaultPath: path.join(defaultDir, `icode-dive-logs-${stamp}.log`),
      filters: [{ name: 'Log files', extensions: ['log', 'txt'] }],
    });
    if (result.canceled || !result.filePath) {
      return { ok: false, canceled: true };
    }
    fs.writeFileSync(result.filePath, bundle, 'utf8');
    return { ok: true, path: result.filePath };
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
