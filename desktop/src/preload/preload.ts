import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  ConsoleTask,
  DiveApi,
  LiveEvent,
  LiveProvidersResult,
  LiveStartParams,
  LiveStartResult,
  LiveStopResult,
  ModelCheckResult,
  PingResult,
  RunEvent,
  RunGetResult,
  RunListResult,
  RunsClearResult,
  SidecarStatus,
  StopResult,
  SubmitResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
  VoiceCancelResult,
  PttEvent,
  WindowControlsApi,
  PreviewCancelResult,
  PreviewEndPayload,
  PreviewEventPayload,
  PreviewStartResult,
} from '../shared/rpc';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from '../shared/settings';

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
  windowControls,
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  getConfig: () => ipcRenderer.invoke(IPC.CONFIG_GET) as Promise<ConfigView>,
  checkModel: () => ipcRenderer.invoke(IPC.MODEL_CHECK) as Promise<ModelCheckResult>,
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
  submitTask: (text: string) => ipcRenderer.invoke(IPC.TASK_SUBMIT, text) as Promise<SubmitResult>,
  startDryRunPreview: (text: string) =>
    ipcRenderer.invoke(IPC.PREVIEW_START, text) as Promise<PreviewStartResult>,
  cancelDryRunPreview: (previewId: string) =>
    ipcRenderer.invoke(IPC.PREVIEW_CANCEL, previewId) as Promise<PreviewCancelResult>,
  onPreviewEvent: (listener: (payload: PreviewEventPayload) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: PreviewEventPayload) =>
      listener(payload);
    ipcRenderer.on(IPC.PREVIEW_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.PREVIEW_EVENT, handler);
  },
  onPreviewEnd: (listener: (payload: PreviewEndPayload) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: PreviewEndPayload) =>
      listener(payload);
    ipcRenderer.on(IPC.PREVIEW_END, handler);
    return () => ipcRenderer.removeListener(IPC.PREVIEW_END, handler);
  },
  stopTask: () => ipcRenderer.invoke(IPC.STOP) as Promise<StopResult>,
  confirm: (requestId: string, allow: boolean) =>
    ipcRenderer.invoke(IPC.CONFIRM, requestId, allow) as Promise<ConfirmResult>,
  getFrameDataUrl: (framePath: string) =>
    ipcRenderer.invoke(IPC.FRAME_DATA_URL, framePath) as Promise<string | null>,
  getStatus: () => ipcRenderer.invoke(IPC.STATUS_GET) as Promise<SidecarStatus>,
  voiceStart: (sampleRate: number, channels: number, format: 'pcm16') =>
    ipcRenderer.invoke(IPC.VOICE_START, sampleRate, channels, format) as Promise<VoiceStartResult>,
  voicePcm: (sessionId: string, seq: number, pcmBase64: string) =>
    ipcRenderer.invoke(IPC.VOICE_PCM, sessionId, seq, pcmBase64) as Promise<{ ok: boolean }>,
  voiceStop: (sessionId: string) =>
    ipcRenderer.invoke(IPC.VOICE_STOP, sessionId) as Promise<VoiceStopResult>,
  voiceCancel: (sessionId: string) =>
    ipcRenderer.invoke(IPC.VOICE_CANCEL, sessionId) as Promise<VoiceCancelResult>,
  onVoiceEvent: (listener: (event: VoiceEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, voiceEvent: VoiceEvent) => listener(voiceEvent);
    ipcRenderer.on(IPC.VOICE_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.VOICE_EVENT, handler);
  },
  onPttEvent: (listener: (event: PttEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, pttEvent: PttEvent) => listener(pttEvent);
    ipcRenderer.on(IPC.PTT_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.PTT_EVENT, handler);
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
  onEvent: (listener: (event: RunEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, event: RunEvent) => listener(event);
    ipcRenderer.on(IPC.EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.EVENT, handler);
  },
  onConsoleNavigate: (listener: (section: 'task' | 'history' | 'settings') => void) => {
    const handler = (
      _event: Electron.IpcRendererEvent,
      section: 'task' | 'history' | 'settings',
    ) => listener(section);
    ipcRenderer.on(IPC.CONSOLE_NAVIGATE, handler);
    return () => ipcRenderer.removeListener(IPC.CONSOLE_NAVIGATE, handler);
  },
  onConsoleTask: (listener: (task: ConsoleTask) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, task: ConsoleTask) => listener(task);
    ipcRenderer.on(IPC.CONSOLE_TASK, handler);
    return () => ipcRenderer.removeListener(IPC.CONSOLE_TASK, handler);
  },
  onStatus: (listener: (status: SidecarStatus) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, status: SidecarStatus) => listener(status);
    ipcRenderer.on(IPC.STATUS, handler);
    return () => ipcRenderer.removeListener(IPC.STATUS, handler);
  },
};

contextBridge.exposeInMainWorld('dive', api);
