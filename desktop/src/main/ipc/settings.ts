import { ipcMain } from 'electron';
import { IPC } from '../../shared/ipc';
import type { SettingsSaveProgress } from '../../shared/settings';
import type { MessageKey, MessageParams } from '../../shared/i18n';
import type { SettingsService } from '../settingsService';

export interface SettingsIpcOptions {
  settings: SettingsService;
  error(key: MessageKey, params?: MessageParams): Error;
}

export function registerSettingsIpc(options: SettingsIpcOptions): void {
  ipcMain.handle(IPC.SETTINGS_GET, () => options.settings.snapshot());
  ipcMain.handle(IPC.SETTINGS_SAVE, async (event, raw: unknown, rawSecret?: unknown) => {
    const sender = event.sender;
    const sendProgress = (progress: SettingsSaveProgress) => {
      if (!sender.isDestroyed()) {
        sender.send(IPC.SETTINGS_SAVE_PROGRESS, progress);
      }
    };
    return options.settings.save(raw, rawSecret, sendProgress);
  });
}
