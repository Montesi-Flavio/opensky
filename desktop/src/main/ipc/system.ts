import { BrowserWindow, clipboard, dialog, ipcMain, shell } from 'electron';
import { IPC } from '../../shared/ipc';
import type { MessageKey, MessageParams } from '../../shared/i18n';
import type { SidecarStatus } from '../../shared/rpc';

const EXTERNAL_LINK_HOSTS = new Set([
  'icodehq.vercel.app',
  'github.com',
  'bailian.console.aliyun.com',
  'help.aliyun.com',
  'aistudio.google.com',
]);

export interface SystemIpcOptions {
  status(): SidecarStatus;
  error(key: MessageKey, params?: MessageParams): Error;
}

export function registerSystemIpc(options: SystemIpcOptions): void {
  ipcMain.handle(IPC.OPEN_EXTERNAL, async (_event, raw: unknown) => {
    if (typeof raw !== 'string') {
      throw options.error('main.error.invalidUrl');
    }
    let target: URL;
    try {
      target = new URL(raw);
    } catch {
      throw options.error('main.error.invalidUrl');
    }
    if (target.protocol !== 'https:' || !EXTERNAL_LINK_HOSTS.has(target.hostname.toLowerCase())) {
      throw options.error('main.error.urlNotAllowed');
    }
    await shell.openExternal(target.toString());
    return { ok: true };
  });

  ipcMain.handle(IPC.COPY_TEXT, (_event, text: unknown) => {
    if (typeof text !== 'string' || text.length > 2_000_000) {
      throw options.error('main.error.invalidText');
    }
    clipboard.writeText(text);
    return { ok: true };
  });

  ipcMain.handle(IPC.STATUS_GET, () => options.status());

  ipcMain.handle(IPC.CHOOSE_FOLDER, async (event) => {
    const parent = BrowserWindow.fromWebContents(event.sender);
    const pickerOptions = {
      title: 'Choose a project folder',
      properties: ['openDirectory' as const, 'createDirectory' as const],
    };
    const result = parent
      ? await dialog.showOpenDialog(parent, pickerOptions)
      : await dialog.showOpenDialog(pickerOptions);
    if (result.canceled || result.filePaths.length === 0) {
      return { canceled: true };
    }
    return { canceled: false, path: result.filePaths[0] };
  });
}
