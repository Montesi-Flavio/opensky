import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { BarState, BarWindowApi, ConsoleSection } from '../shared/bar';
import type { SettingsSnapshot } from '../shared/settings';
import { createLiveApi } from './api';
import { readBootLocale, subscribeLocale } from './locale';

const live = createLiveApi();

const diveApi = {
  platform: process.platform,
  locale: readBootLocale(),
  ping: () => live.ping(),
  getSettings: () => ipcRenderer.invoke(IPC.SETTINGS_GET) as Promise<SettingsSnapshot>,
  confirm: (requestId: string, allow: boolean) => live.confirm(requestId, allow),
  listLiveProviders: () => live.listLiveProviders(),
  liveStart: live.liveStart,
  liveAudio: live.liveAudio,
  liveText: live.liveText,
  liveInterrupt: live.liveInterrupt,
  liveStop: live.liveStop,
  agentStart: live.agentStart,
  agentAudio: live.agentAudio,
  agentAudioCommit: live.agentAudioCommit,
  agentInterrupt: live.agentInterrupt,
  agentStop: live.agentStop,
  resolveHarnessChoice: live.resolveHarnessChoice,
  getFrameDataUrl: (framePath: string) =>
    ipcRenderer.invoke(IPC.FRAME_DATA_URL, framePath) as Promise<string | null>,
  chooseFolder: () => ipcRenderer.invoke(IPC.CHOOSE_FOLDER),
  onLiveEvent: live.onLiveEvent,
  onLocaleChange: subscribeLocale,
};

const barApi: BarWindowApi = {
  locale: readBootLocale(),
  getState: () => ipcRenderer.invoke(IPC.BAR_STATE_GET) as Promise<BarState>,
  resize: (width: number, height: number) =>
    ipcRenderer.send(IPC.BAR_RESIZE, width, height),
  dragStart: (offsetX: number, offsetY: number) =>
    ipcRenderer.send(IPC.BAR_DRAG_START, offsetX, offsetY),
  dragEnd: () => ipcRenderer.send(IPC.BAR_DRAG_END),
  hide: () => ipcRenderer.send(IPC.BAR_HIDE),
  focus: () => ipcRenderer.send(IPC.BAR_FOCUS),
  openConsole: (section: ConsoleSection) => ipcRenderer.send(IPC.BAR_OPEN_CONSOLE, section),
  quit: () => ipcRenderer.send(IPC.BAR_QUIT),
  setClickThrough: (enabled: boolean) =>
    ipcRenderer.send(IPC.BAR_SET_CLICK_THROUGH, enabled),
  setTooltipVisible: (visible: boolean) =>
    ipcRenderer.send(IPC.BAR_TOOLTIP, visible),
  onState: (listener: (state: BarState) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, state: BarState) => listener(state);
    ipcRenderer.on(IPC.BAR_STATE, handler);
    return () => ipcRenderer.removeListener(IPC.BAR_STATE, handler);
  },
  onFocusInput: (listener: () => void) => {
    const handler = () => listener();
    ipcRenderer.on(IPC.BAR_FOCUS_INPUT, handler);
    return () => ipcRenderer.removeListener(IPC.BAR_FOCUS_INPUT, handler);
  },
  onToggleListening: (listener: () => void) => {
    const handler = () => listener();
    ipcRenderer.on(IPC.BAR_TOGGLE_LISTENING, handler);
    return () => ipcRenderer.removeListener(IPC.BAR_TOGGLE_LISTENING, handler);
  },
  onLocaleChange: subscribeLocale,
};

contextBridge.exposeInMainWorld('dive', diveApi);
contextBridge.exposeInMainWorld('diveBar', barApi);
