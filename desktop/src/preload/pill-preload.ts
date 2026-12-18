import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { PillApi, PillApproval } from '../shared/pill';
import { rpcConfirm } from './api';
import { readBootLocale, subscribeLocale } from './locale';

const pillApi: PillApi = {
  locale: readBootLocale(),
  confirm: (requestId: string, allow: boolean) => rpcConfirm(requestId, allow),
  resize: (height: number) => ipcRenderer.send(IPC.PILL_RESIZE, height),
  onShow: (listener: (approval: PillApproval) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, approval: PillApproval) =>
      listener(approval);
    ipcRenderer.on(IPC.PILL_SHOW, handler);
    return () => ipcRenderer.removeListener(IPC.PILL_SHOW, handler);
  },
  onHide: (listener: () => void) => {
    const handler = () => listener();
    ipcRenderer.on(IPC.PILL_HIDE, handler);
    return () => ipcRenderer.removeListener(IPC.PILL_HIDE, handler);
  },
  onLocaleChange: subscribeLocale,
};

contextBridge.exposeInMainWorld('pill', pillApi);
