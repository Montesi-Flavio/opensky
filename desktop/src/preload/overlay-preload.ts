import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  OverlayAction,
  OverlayActionClear,
  OverlayActionResult,
  OverlayApi,
  OverlayClear,
  OverlayMark,
} from '../shared/overlay';
import { readBootLocale, subscribeLocale } from './locale';

const overlayApi: OverlayApi = {
  locale: readBootLocale(),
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
  onAction: (listener: (action: OverlayAction) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, action: OverlayAction) => listener(action);
    ipcRenderer.on(IPC.OVERLAY_ACTION, handler);
    return () => ipcRenderer.removeListener(IPC.OVERLAY_ACTION, handler);
  },
  onActionResult: (listener: (result: OverlayActionResult) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, result: OverlayActionResult) =>
      listener(result);
    ipcRenderer.on(IPC.OVERLAY_ACTION_RESULT, handler);
    return () => ipcRenderer.removeListener(IPC.OVERLAY_ACTION_RESULT, handler);
  },
  onActionClear: (listener: (clear: OverlayActionClear) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, clear: OverlayActionClear) =>
      listener(clear);
    ipcRenderer.on(IPC.OVERLAY_ACTION_CLEAR, handler);
    return () => ipcRenderer.removeListener(IPC.OVERLAY_ACTION_CLEAR, handler);
  },
  onLocaleChange: subscribeLocale,
};

contextBridge.exposeInMainWorld('overlay', overlayApi);
