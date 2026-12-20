import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import {
  actionFeedbackFromArgv,
  parseActionFeedback,
  type ActionFeedbackMode,
} from '../shared/settings';
import type {
  OverlayAction,
  OverlayActionClear,
  OverlayActionResult,
  OverlayApi,
  OverlayClear,
  OverlayMark,
} from '../shared/overlay';
import { readBootLocale, subscribeLocale } from './locale';

let currentActionFeedback: ActionFeedbackMode = actionFeedbackFromArgv(process.argv) ?? 'auto';
const actionFeedbackListeners = new Set<(mode: ActionFeedbackMode) => void>();
ipcRenderer.on(IPC.OVERLAY_ACTION_FEEDBACK, (_event, value: unknown) => {
  const next = parseActionFeedback(value);
  if (!next) {
    return;
  }
  currentActionFeedback = next;
  for (const listener of actionFeedbackListeners) {
    listener(next);
  }
});

const overlayApi: OverlayApi = {
  locale: readBootLocale(),
  get actionFeedback() {
    return currentActionFeedback;
  },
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
  onActionFeedbackChange: (listener: (mode: ActionFeedbackMode) => void) => {
    actionFeedbackListeners.add(listener);
    return () => {
      actionFeedbackListeners.delete(listener);
    };
  },
  onLocaleChange: subscribeLocale,
};

contextBridge.exposeInMainWorld('overlay', overlayApi);
