import { ipcMain } from 'electron';
import { IPC } from '../../shared/ipc';
import type { UpdaterService } from '../updater';
import type { WindowManager } from '../windowManager';

export interface UpdatesIpcOptions {
  updater: UpdaterService;
  windows: WindowManager;
}

export function registerUpdatesIpc(options: UpdatesIpcOptions): void {
  const allowed = (sender: Electron.WebContents): boolean =>
    options.windows.windowKindOf(sender) === 'console';

  ipcMain.handle(IPC.UPDATES_STATE, (event) =>
    allowed(event.sender) ? options.updater.snapshot() : null,
  );
  ipcMain.handle(IPC.UPDATES_CHECK, (event) =>
    allowed(event.sender) ? options.updater.check() : null,
  );
  ipcMain.handle(IPC.UPDATES_DOWNLOAD, (event) =>
    allowed(event.sender) ? options.updater.download() : null,
  );
  ipcMain.handle(IPC.UPDATES_INSTALL, async (event) =>
    allowed(event.sender) ? options.updater.install() : false,
  );
  ipcMain.handle(IPC.UPDATES_SET_AUTO_CHECK, (event, enabled: unknown) =>
    allowed(event.sender) ? options.updater.setAutoCheck(enabled === true) : null,
  );
}
