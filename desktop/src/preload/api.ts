import { ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import type { UpdateState, UpdatesApi } from '../shared/updates';
import {
  RpcMethods,
  type ConfirmResult,
  type AgentAudioCommitResult,
  type AgentStartParams,
  type AgentStartResult,
  type AgentStopResult,
  type LiveEvent,
  type LiveProvidersResult,
  type LiveStartParams,
  type LiveStartResult,
  type LiveStopResult,
  type HarnessChoiceResolveParams,
  type HarnessChoiceResolveResult,
  type PingResult,
  type RpcMethodName,
  type RpcParamsByMethod,
  type RpcResultByMethod,
  type RunGetResult,
  type RunListResult,
  type RunsClearResult,
  type ConfigView,
} from '../shared/rpc';

export function invokeRpc<M extends RpcMethodName>(
  method: M,
  params?: RpcParamsByMethod[M],
): Promise<RpcResultByMethod[M]> {
  return ipcRenderer.invoke(IPC.RPC, method, params) as Promise<RpcResultByMethod[M]>;
}

export function rpcPing(): Promise<PingResult> {
  return invokeRpc(RpcMethods.ping);
}

export function rpcGetConfig(): Promise<ConfigView> {
  return invokeRpc(RpcMethods.configGet);
}

export function rpcListRuns(limit?: number): Promise<RunListResult> {
  return invokeRpc(RpcMethods.runsList, { limit: typeof limit === 'number' ? limit : 0 });
}

export function rpcGetRun(runId: string): Promise<RunGetResult> {
  return invokeRpc(RpcMethods.runsGet, { runId }) as Promise<RunGetResult>;
}

export function rpcClearRuns(): Promise<RunsClearResult> {
  return invokeRpc(RpcMethods.runsClear);
}

export function rpcConfirm(requestId: string, allow: boolean): Promise<ConfirmResult> {
  return invokeRpc(RpcMethods.confirmResponse, { requestId, allow });
}

export interface LiveApi {
  ping(): Promise<PingResult>;
  confirm(requestId: string, allow: boolean): Promise<ConfirmResult>;
  listLiveProviders(): Promise<LiveProvidersResult>;
  liveStart(params: LiveStartParams): Promise<LiveStartResult>;
  liveAudio(
    sessionId: string,
    seq: number,
    pcmBase64: string,
    sampleRate?: number,
    timestampMs?: number,
  ): Promise<{ ok: boolean }>;
  liveText(sessionId: string, text: string): Promise<{ ok: boolean }>;
  liveInterrupt(sessionId: string): Promise<{ ok: boolean }>;
  liveStop(sessionId: string): Promise<LiveStopResult>;
  agentStart(params: AgentStartParams): Promise<AgentStartResult>;
  agentAudio(
    sessionId: string,
    seq: number,
    pcmBase64: string,
    sampleRate?: number,
    timestampMs?: number,
  ): Promise<{ ok: boolean }>;
  agentAudioCommit(sessionId: string): Promise<AgentAudioCommitResult>;
  agentInterrupt(sessionId: string): Promise<{ ok: boolean }>;
  agentStop(sessionId: string): Promise<AgentStopResult>;
  resolveHarnessChoice(
    params: HarnessChoiceResolveParams,
  ): Promise<HarnessChoiceResolveResult>;
  onLiveEvent(listener: (event: LiveEvent) => void): () => void;
}

/**
 * Shared preload implementation for live session RPC and approval responses.
 * Each window's preload composes this with its own local-IPC methods.
 */
export function createLiveApi(): LiveApi {
  return {
    ping: () => rpcPing(),
    confirm: (requestId, allow) => rpcConfirm(requestId, allow),
    listLiveProviders: () => invokeRpc(RpcMethods.liveProvidersList),
    liveStart: (params) =>
      invokeRpc(RpcMethods.liveStart, params) as Promise<LiveStartResult>,
    liveAudio: (sessionId, seq, pcmBase64, sampleRate, timestampMs) =>
      invokeRpc(RpcMethods.liveAudio, {
        sessionId,
        seq,
        pcm: pcmBase64,
        sampleRate: typeof sampleRate === 'number' ? sampleRate : 16000,
        timestampMs: typeof timestampMs === 'number' ? timestampMs : Date.now(),
      }).then(() => ({ ok: true })),
    liveText: (sessionId, text) =>
      invokeRpc(RpcMethods.liveText, { sessionId, text }).then((result) => ({ ok: result.ok })),
    liveInterrupt: (sessionId) =>
      invokeRpc(RpcMethods.liveInterrupt, { sessionId }).then((result) => ({ ok: result.ok })),
    liveStop: (sessionId) => invokeRpc(RpcMethods.liveStop, { sessionId }),
    agentStart: (params) =>
      invokeRpc(RpcMethods.agentStart, params) as Promise<AgentStartResult>,
    agentAudio: (sessionId, seq, pcmBase64, sampleRate, timestampMs) =>
      invokeRpc(RpcMethods.agentAudio, {
        sessionId,
        seq,
        pcm: pcmBase64,
        sampleRate: typeof sampleRate === 'number' ? sampleRate : 16000,
        timestampMs: typeof timestampMs === 'number' ? timestampMs : Date.now(),
      }).then(() => ({ ok: true })),
    agentAudioCommit: (sessionId) =>
      invokeRpc(RpcMethods.agentAudioCommit, { sessionId }),
    agentInterrupt: (sessionId) =>
      invokeRpc(RpcMethods.agentInterrupt, { sessionId }).then((result) => ({ ok: result.ok })),
    agentStop: (sessionId) => invokeRpc(RpcMethods.agentStop, { sessionId }),
    resolveHarnessChoice: (params) =>
      invokeRpc(RpcMethods.harnessChoiceResolve, params),
    onLiveEvent: (listener) => {
      const handler = (_event: Electron.IpcRendererEvent, event: LiveEvent) => listener(event);
      ipcRenderer.on(IPC.LIVE_EVENT, handler);
      return () => ipcRenderer.removeListener(IPC.LIVE_EVENT, handler);
    },
  };
}


export function createUpdatesApi(): UpdatesApi {
  return {
    state: () => ipcRenderer.invoke(IPC.UPDATES_STATE) as Promise<UpdateState | null>,
    check: () => ipcRenderer.invoke(IPC.UPDATES_CHECK) as Promise<UpdateState | null>,
    download: () => ipcRenderer.invoke(IPC.UPDATES_DOWNLOAD) as Promise<UpdateState | null>,
    install: () => ipcRenderer.invoke(IPC.UPDATES_INSTALL) as Promise<boolean>,
    setAutoCheck: (enabled: boolean) =>
      ipcRenderer.invoke(IPC.UPDATES_SET_AUTO_CHECK, enabled) as Promise<UpdateState | null>,
    onState: (listener: (state: UpdateState) => void) => {
      const handler = (_event: Electron.IpcRendererEvent, state: UpdateState) => listener(state);
      ipcRenderer.on(IPC.UPDATES_STATE_CHANGED, handler);
      return () => ipcRenderer.removeListener(IPC.UPDATES_STATE_CHANGED, handler);
    },
  };
}
