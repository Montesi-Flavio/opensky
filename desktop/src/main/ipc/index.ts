import type { Locale, MessageKey, MessageParams } from '../../shared/i18n';
import { RpcMethods } from '../../shared/rpc';
import type { ApprovalCoordinator } from '../approvalCoordinator';
import { registerRpcBridge } from '../rpcBridge';
import type { SettingsService } from '../settingsService';
import type { SidecarSupervisor } from '../sidecarSupervisor';
import type { UpdaterService } from '../updater';
import type { WindowManager } from '../windowManager';
import { registerFilesIpc } from './files';
import { registerSettingsIpc } from './settings';
import { registerSystemIpc } from './system';
import { registerUpdatesIpc } from './updates';
import { registerWindowsIpc } from './windows';

export interface IpcOptions {
  windows: WindowManager;
  settings: SettingsService;
  supervisor: SidecarSupervisor;
  approvals: ApprovalCoordinator;
  updater: UpdaterService;
  dataDir: string;
  logsDir: string;
  locale(): Locale;
  setPillHeight(height: number): void;
  error(key: MessageKey, params?: MessageParams): Error;
}

export function registerIpc(options: IpcOptions): void {
  registerRpcBridge({
    getClient: () => options.supervisor.clientOrNull(),
    windowKindOf: (sender) => options.windows.windowKindOf(sender),
    error: options.error,
    hooks: {
      [RpcMethods.confirmResponse]: (raw) => options.approvals.handleConfirm(raw),
    },
    onAfterRequest: (method) => {
      if (method === RpcMethods.ping) {
        void options.supervisor.refreshConfig();
      }
    },
  });
  registerSettingsIpc({ settings: options.settings, error: options.error });
  registerWindowsIpc({ windows: options.windows, setPillHeight: options.setPillHeight });
  registerFilesIpc({
    dataDir: options.dataDir,
    logsDir: options.logsDir,
    locale: options.locale,
    error: options.error,
  });
  registerSystemIpc({ status: () => options.supervisor.status(), error: options.error });
  registerUpdatesIpc({ updater: options.updater, windows: options.windows });
}
