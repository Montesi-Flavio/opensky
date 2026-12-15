import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type {
  ConfirmResult,
  ConfigView,
  DiveApi,
  ModelCheckResult,
  PingResult,
  RunEvent,
  SidecarStatus,
  StopResult,
  SubmitResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
  VoiceCancelResult,
  PttEvent,
} from '../shared/rpc';

const api: DiveApi = {
  platform: process.platform,
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  getConfig: () => ipcRenderer.invoke(IPC.CONFIG_GET) as Promise<ConfigView>,
  checkModel: () => ipcRenderer.invoke(IPC.MODEL_CHECK) as Promise<ModelCheckResult>,
  submitTask: (text: string) => ipcRenderer.invoke(IPC.TASK_SUBMIT, text) as Promise<SubmitResult>,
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
  onEvent: (listener: (event: RunEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, event: RunEvent) => listener(event);
    ipcRenderer.on(IPC.EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.EVENT, handler);
  },
  onStatus: (listener: (status: SidecarStatus) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, status: SidecarStatus) => listener(status);
    ipcRenderer.on(IPC.STATUS, handler);
    return () => ipcRenderer.removeListener(IPC.STATUS, handler);
  },
};

contextBridge.exposeInMainWorld('dive', api);
