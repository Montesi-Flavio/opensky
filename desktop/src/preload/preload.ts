import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  DiveApi,
  PingResult,
  RunEvent,
  SidecarStatus,
  StopResult,
  SubmitResult,
} from '../shared/rpc';

const api: DiveApi = {
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  getConfig: () => ipcRenderer.invoke(IPC.CONFIG_GET) as Promise<ConfigView>,
  submitTask: (text: string) => ipcRenderer.invoke(IPC.TASK_SUBMIT, text) as Promise<SubmitResult>,
  stopTask: () => ipcRenderer.invoke(IPC.STOP) as Promise<StopResult>,
  confirm: (requestId: string, allow: boolean) =>
    ipcRenderer.invoke(IPC.CONFIRM, requestId, allow) as Promise<ConfirmResult>,
  getFrameDataUrl: (framePath: string) =>
    ipcRenderer.invoke(IPC.FRAME_DATA_URL, framePath) as Promise<string | null>,
  getStatus: () => ipcRenderer.invoke(IPC.STATUS_GET) as Promise<SidecarStatus>,
  onEvent: (listener: (event: RunEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, event: RunEvent) => listener(event);
    ipcRenderer.on(IPC.EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.EVENT, handler);
  },
  onStatus: (listener: (status: SidecarStatus) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, status: SidecarStatus) => listener(status);
    ipcRenderer.on(IPC.STATUS, handler);
    return () => ipcRenderer.removeListener(IPC.STATUS, handler);
  },
};

contextBridge.exposeInMainWorld('dive', api);
