import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { OverlayApi, OverlayClear, OverlayMark } from '../shared/overlay';

const overlayApi: OverlayApi = {
  onMark: (listener: (mark: OverlayMark) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, mark: OverlayMark) => listener(mark);
    ipcRenderer.on(IPC.OVERLAY_MARK, handler);
    return () => ipcRenderer.removeListener(IPC.OVERLAY_MARK, handler);
  },
  onClear: (listener: (clear: OverlayClear) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, clear: OverlayClear) => listener(clear);
    ipcRenderer.on(IPC.OVERLAY_CLEAR, handler);
    return () => ipcRenderer.removeListener(IPC.OVERLAY_CLEAR, handler);
  },
};

contextBridge.exposeInMainWorld('overlay', overlayApi);
