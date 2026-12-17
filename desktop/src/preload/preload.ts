import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  DiveApi,
  LiveEvent,
  LiveProvidersResult,
  LiveStartParams,
  LiveStartResult,
  LiveStopResult,
  PingResult,
  RunGetResult,
  RunListResult,
  RunsClearResult,
  SidecarStatus,
  WindowControlsApi,
} from '../shared/rpc';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from '../shared/settings';
import { readBootLocale, subscribeLocale } from './locale';

const windowControls: WindowControlsApi = {
  minimize: () => ipcRenderer.send(IPC.WINDOW_MINIMIZE),
  toggleMaximize: () => ipcRenderer.send(IPC.WINDOW_TOGGLE_MAXIMIZE),
  close: () => ipcRenderer.send(IPC.WINDOW_CLOSE),
  isMaximized: () => ipcRenderer.invoke(IPC.WINDOW_IS_MAXIMIZED) as Promise<boolean>,
  onMaximizedChange: (listener: (maximized: boolean) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, maximized: boolean) =>
      listener(Boolean(maximized));
    ipcRenderer.on(IPC.WINDOW_MAXIMIZED, handler);
    return () => ipcRenderer.removeListener(IPC.WINDOW_MAXIMIZED, handler);
  },
};

const api: DiveApi = {
  platform: process.platform,
  locale: readBootLocale(),
  windowControls,
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  getConfig: () => ipcRenderer.invoke(IPC.CONFIG_GET) as Promise<ConfigView>,
  getSettings: () => ipcRenderer.invoke(IPC.SETTINGS_GET) as Promise<SettingsSnapshot>,
  saveSettings: (settings: AppSettings, secret?: SaveSecretUpdate) =>
    ipcRenderer.invoke(IPC.SETTINGS_SAVE, settings, secret) as Promise<SettingsSnapshot>,
  openOnboarding: () => ipcRenderer.send(IPC.ONBOARDING_OPEN),
  finishOnboarding: () => ipcRenderer.send(IPC.ONBOARDING_FINISH),
  listRuns: (limit?: number) => ipcRenderer.invoke(IPC.RUNS_LIST, limit) as Promise<RunListResult>,
  getRun: (runId: string) => ipcRenderer.invoke(IPC.RUNS_GET, runId) as Promise<RunGetResult>,
  clearRuns: () => ipcRenderer.invoke(IPC.RUNS_CLEAR) as Promise<RunsClearResult>,
  revealRun: (runId: string) =>
    ipcRenderer.invoke(IPC.RUNS_REVEAL, runId) as Promise<{ ok: boolean }>,
  openDataFolder: () =>
    ipcRenderer.invoke(IPC.OPEN_DATA_FOLDER) as Promise<{ ok: boolean }>,
  openExternal: (url: string) =>
    ipcRenderer.invoke(IPC.OPEN_EXTERNAL, url) as Promise<{ ok: boolean }>,
  copyText: (text: string) =>
    ipcRenderer.invoke(IPC.COPY_TEXT, text) as Promise<{ ok: boolean }>,
  onSettingsSaveProgress: (listener: (progress: SettingsSaveProgress) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, progress: SettingsSaveProgress) =>
      listener(progress);
    ipcRenderer.on(IPC.SETTINGS_SAVE_PROGRESS, handler);
    return () => ipcRenderer.removeListener(IPC.SETTINGS_SAVE_PROGRESS, handler);
  },
  confirm: (requestId: string, allow: boolean) =>
    ipcRenderer.invoke(IPC.CONFIRM, requestId, allow) as Promise<ConfirmResult>,
  getFrameDataUrl: (path: string) =>
    ipcRenderer.invoke(IPC.FRAME_DATA_URL, path) as Promise<string | null>,
  onConsoleNavigate: (listener: (section: 'task' | 'history' | 'settings') => void) => {
    const handler = (
      _event: Electron.IpcRendererEvent,
      section: 'task' | 'history' | 'settings',
    ) => listener(section);
    ipcRenderer.on(IPC.CONSOLE_NAVIGATE, handler);
    return () => ipcRenderer.removeListener(IPC.CONSOLE_NAVIGATE, handler);
  },
  getStatus: () => ipcRenderer.invoke(IPC.STATUS_GET) as Promise<SidecarStatus>,
  onStatus: (listener: (status: SidecarStatus) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, status: SidecarStatus) =>
      listener(status);
    ipcRenderer.on(IPC.STATUS, handler);
    return () => ipcRenderer.removeListener(IPC.STATUS, handler);
  },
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

contextBridge.exposeInMainWorld('dive', api);
