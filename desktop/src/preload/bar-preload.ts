import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { BarState, BarWindowApi, ConsoleSection } from '../shared/bar';
import type {
  ConfirmResult,
  LiveEvent,
  LiveProvidersResult,
  LiveStartParams,
  LiveStartResult,
  LiveStopResult,
  PingResult,
} from '../shared/rpc';
import type { SettingsSnapshot } from '../shared/settings';
import { readBootLocale, subscribeLocale } from './locale';

const diveApi = {
  platform: process.platform,
  locale: readBootLocale(),
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  getSettings: () => ipcRenderer.invoke(IPC.SETTINGS_GET) as Promise<SettingsSnapshot>,
  confirm: (requestId: string, allow: boolean) =>
    ipcRenderer.invoke(IPC.CONFIRM, requestId, allow) as Promise<ConfirmResult>,
  listLiveProviders: () =>
    ipcRenderer.invoke(IPC.LIVE_PROVIDERS_LIST) as Promise<LiveProvidersResult>,
  liveStart: (params: LiveStartParams) =>
    ipcRenderer.invoke(IPC.LIVE_START, params) as Promise<LiveStartResult>,
  liveAudio: (
    sessionId: string,
    seq: number,
    pcmBase64: string,
    sampleRate?: number,
    timestampMs?: number,
  ) =>
    ipcRenderer.invoke(
      IPC.LIVE_AUDIO,
      sessionId,
      seq,
      pcmBase64,
      sampleRate,
      timestampMs,
    ) as Promise<{ ok: boolean }>,
  liveText: (sessionId: string, text: string) =>
    ipcRenderer.invoke(IPC.LIVE_TEXT, sessionId, text) as Promise<{ ok: boolean }>,
  liveInterrupt: (sessionId: string) =>
    ipcRenderer.invoke(IPC.LIVE_INTERRUPT, sessionId) as Promise<{ ok: boolean }>,
  liveStop: (sessionId: string) =>
    ipcRenderer.invoke(IPC.LIVE_STOP, sessionId) as Promise<LiveStopResult>,
  onLiveEvent: (listener: (event: LiveEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, liveEvent: LiveEvent) =>
      listener(liveEvent);
    ipcRenderer.on(IPC.LIVE_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.LIVE_EVENT, handler);
  },
  onLocaleChange: subscribeLocale,
};

const barApi: BarWindowApi = {
  locale: readBootLocale(),
  getState: () => ipcRenderer.invoke(IPC.BAR_STATE_GET) as Promise<BarState>,
  resize: (height: number) => ipcRenderer.send(IPC.BAR_RESIZE, height),
  hide: () => ipcRenderer.send(IPC.BAR_HIDE),
  focus: () => ipcRenderer.send(IPC.BAR_FOCUS),
  openConsole: (section: ConsoleSection) => ipcRenderer.send(IPC.BAR_OPEN_CONSOLE, section),
  setClickThrough: (enabled: boolean) =>
    ipcRenderer.send(IPC.BAR_SET_CLICK_THROUGH, enabled),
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
  onLocaleChange: subscribeLocale,
};

contextBridge.exposeInMainWorld('dive', diveApi);
contextBridge.exposeInMainWorld('diveBar', barApi);
