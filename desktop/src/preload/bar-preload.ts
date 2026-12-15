import { contextBridge, ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { BarState, BarWindowApi, ConsoleSection } from '../shared/bar';
import type {
  ConfirmResult,
  PingResult,
  PttEvent,
  StopResult,
  SubmitResult,
  VoiceCancelResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
} from '../shared/rpc';

const diveApi = {
  platform: process.platform,
  ping: () => ipcRenderer.invoke(IPC.PING) as Promise<PingResult>,
  submitTask: (text: string) => ipcRenderer.invoke(IPC.TASK_SUBMIT, text) as Promise<SubmitResult>,
  stopTask: () => ipcRenderer.invoke(IPC.STOP) as Promise<StopResult>,
  confirm: (requestId: string, allow: boolean) =>
    ipcRenderer.invoke(IPC.CONFIRM, requestId, allow) as Promise<ConfirmResult>,
  voiceStart: (sampleRate: number, channels: number, format: 'pcm16') =>
    ipcRenderer.invoke(IPC.VOICE_START, sampleRate, channels, format) as Promise<VoiceStartResult>,
  voicePcm: (sessionId: string, seq: number, pcmBase64: string) =>
    ipcRenderer.invoke(IPC.VOICE_PCM, sessionId, seq, pcmBase64) as Promise<{ ok: boolean }>,
  voiceStop: (sessionId: string) =>
    ipcRenderer.invoke(IPC.VOICE_STOP, sessionId) as Promise<VoiceStopResult>,
  voiceCancel: (sessionId: string) =>
    ipcRenderer.invoke(IPC.VOICE_CANCEL, sessionId) as Promise<VoiceCancelResult>,
  onVoiceEvent: (listener: (event: VoiceEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, voiceEvent: VoiceEvent) =>
      listener(voiceEvent);
    ipcRenderer.on(IPC.VOICE_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.VOICE_EVENT, handler);
  },
  onPttEvent: (listener: (event: PttEvent) => void) => {
    const handler = (_event: Electron.IpcRendererEvent, pttEvent: PttEvent) => listener(pttEvent);
    ipcRenderer.on(IPC.PTT_EVENT, handler);
    return () => ipcRenderer.removeListener(IPC.PTT_EVENT, handler);
  },
};

const barApi: BarWindowApi = {
  getState: () => ipcRenderer.invoke(IPC.BAR_STATE_GET) as Promise<BarState>,
  resize: (height: number) => ipcRenderer.send(IPC.BAR_RESIZE, height),
  hide: () => ipcRenderer.send(IPC.BAR_HIDE),
  focus: () => ipcRenderer.send(IPC.BAR_FOCUS),
  openConsole: (section: ConsoleSection) => ipcRenderer.send(IPC.BAR_OPEN_CONSOLE, section),
  dismissResult: () => ipcRenderer.send(IPC.BAR_DISMISS_RESULT),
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
};

contextBridge.exposeInMainWorld('dive', diveApi);
contextBridge.exposeInMainWorld('diveBar', barApi);
