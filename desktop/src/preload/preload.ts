import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  DiveApi,
  LogExportResult,
  SidecarStatus,
  WindowControlsApi,
} from '../shared/rpc';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from '../shared/settings';
import {
  createLiveApi,
  createUpdatesApi,
  rpcClearRuns,
  rpcConfirm,
  rpcGetConfig,
  rpcGetRun,
  rpcListRuns,
  rpcPing,
} from './api';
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

const live = createLiveApi();
const updates = createUpdatesApi();

const api: DiveApi = {
  platform: process.platform,
  locale: readBootLocale(),
  windowControls,
  ping: () => rpcPing(),
  getConfig: () => rpcGetConfig(),
  getSettings: () => ipcRenderer.invoke(IPC.SETTINGS_GET) as Promise<SettingsSnapshot>,
  saveSettings: (settings: AppSettings, secret?: SaveSecretUpdate) =>
    ipcRenderer.invoke(IPC.SETTINGS_SAVE, settings, secret) as Promise<SettingsSnapshot>,
  openOnboarding: () => ipcRenderer.send(IPC.ONBOARDING_OPEN),
  finishOnboarding: () => ipcRenderer.send(IPC.ONBOARDING_FINISH),
  listRuns: (limit?: number) => rpcListRuns(limit),
  getRun: (runId: string) => rpcGetRun(runId),
  clearRuns: () => rpcClearRuns(),
  revealRun: (runId: string) =>
    ipcRenderer.invoke(IPC.RUNS_REVEAL, runId) as Promise<{ ok: boolean }>,
  openDataFolder: () =>
    ipcRenderer.invoke(IPC.OPEN_DATA_FOLDER) as Promise<{ ok: boolean }>,
  exportLogs: () => ipcRenderer.invoke(IPC.LOGS_EXPORT) as Promise<LogExportResult>,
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
  confirm: (requestId: string, allow: boolean) => rpcConfirm(requestId, allow),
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
  listLiveProviders: live.listLiveProviders,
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
  chooseFolder: () => ipcRenderer.invoke(IPC.CHOOSE_FOLDER),
  onLiveEvent: live.onLiveEvent,
  onLocaleChange: subscribeLocale,
  updates,
};

contextBridge.exposeInMainWorld('dive', api);
