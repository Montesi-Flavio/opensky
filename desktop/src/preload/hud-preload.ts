import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { HudState } from '../shared/rpc';

contextBridge.exposeInMainWorld('hud', {
  onState: (listener: (state: HudState) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, state: HudState) => listener(state);
    ipcRenderer.on(IPC.HUD_STATE, handler);
    return () => ipcRenderer.removeListener(IPC.HUD_STATE, handler);
  },
});
