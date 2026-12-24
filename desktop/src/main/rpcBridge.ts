import { ipcMain, type WebContents } from 'electron';
import { IPC } from '../shared/ipc';
import { RpcMethodKinds, RpcMethods, type RpcMethodName } from '../shared/rpc';
import type { MessageKey, MessageParams } from '../shared/i18n';
import type { AgentStartParams, LiveStartParams } from '../shared/rpc';
import type { SidecarClient } from './sidecar';

export type RpcWindowKind = 'console' | 'bar' | 'onboarding' | 'pill';

type RpcErrorFactory = (key: MessageKey, params?: MessageParams) => Error;

export type RpcHook = (params: unknown, sender: WebContents) => Promise<unknown> | unknown;

export interface RpcBridgeOptions {
  getClient(): SidecarClient | null;
  windowKindOf(sender: WebContents): RpcWindowKind | null;
  error: RpcErrorFactory;
  hooks?: Partial<Record<RpcMethodName, RpcHook>>;
  onAfterRequest?: (method: RpcMethodName, result: unknown) => void;
}

// Sidecar RPC methods each renderer window may call. Non-sidecar operations
// (settings, files, windows) stay on their own explicit IPC channels.
const ALLOWED: Record<RpcWindowKind, ReadonlySet<RpcMethodName>> = {
  bar: new Set<RpcMethodName>([
    RpcMethods.ping,
    RpcMethods.liveProvidersList,
    RpcMethods.liveStart,
    RpcMethods.liveAudio,
    RpcMethods.liveText,
    RpcMethods.liveInterrupt,
    RpcMethods.liveStop,
    RpcMethods.agentStart,
    RpcMethods.agentAudio,
    RpcMethods.agentAudioCommit,
    RpcMethods.agentInterrupt,
    RpcMethods.agentStop,
    RpcMethods.confirmResponse,
    RpcMethods.harnessChoiceResolve,
  ]),
  console: new Set<RpcMethodName>([
    RpcMethods.ping,
    RpcMethods.configGet,
    RpcMethods.runsList,
    RpcMethods.runsGet,
    RpcMethods.runsClear,
    RpcMethods.liveProvidersList,
    RpcMethods.liveStart,
    RpcMethods.liveAudio,
    RpcMethods.liveText,
    RpcMethods.liveInterrupt,
    RpcMethods.liveStop,
    RpcMethods.confirmResponse,
    RpcMethods.harnessChoiceResolve,
  ]),
  onboarding: new Set<RpcMethodName>([
    RpcMethods.ping,
    RpcMethods.configGet,
    RpcMethods.liveProvidersList,
    RpcMethods.liveStart,
    RpcMethods.liveAudio,
    RpcMethods.liveText,
    RpcMethods.liveInterrupt,
    RpcMethods.liveStop,
    RpcMethods.confirmResponse,
  ]),
  pill: new Set<RpcMethodName>([RpcMethods.confirmResponse]),
};

export function registerRpcBridge(options: RpcBridgeOptions): void {
  ipcMain.handle(IPC.RPC, async (event, rawMethod: unknown, rawParams?: unknown) => {
    if (typeof rawMethod !== 'string' || !Object.prototype.hasOwnProperty.call(RpcMethodKinds, rawMethod)) {
      throw options.error('main.error.methodNotAllowed');
    }
    const method = rawMethod as RpcMethodName;
    const kind = options.windowKindOf(event.sender);
    if (!kind || !ALLOWED[kind].has(method)) {
      throw options.error('main.error.methodNotAllowed');
    }
    const hook = options.hooks?.[method];
    if (hook) {
      return hook(rawParams, event.sender);
    }
    const client = options.getClient();
    if (!client) {
      throw options.error('main.error.sidecarNotAvailable');
    }
    const params = prepareParams(method, rawParams, options.error);
    if (RpcMethodKinds[method] === 'notification') {
      client.notify(method, params);
      return { ok: true };
    }
    const result = await client.request<unknown>(method, params);
    options.onAfterRequest?.(method, result);
    return result;
  });
}

function prepareParams(method: RpcMethodName, raw: unknown, error: RpcErrorFactory): unknown {
  switch (method) {
    case RpcMethods.liveStart:
      return normalizeLiveStart(raw, error);
    case RpcMethods.liveAudio:
      return normalizeLiveAudio(raw, error);
    case RpcMethods.liveText:
      return normalizeLiveText(raw, error);
    case RpcMethods.liveInterrupt:
      return normalizeLiveInterrupt(raw, error);
    case RpcMethods.liveStop:
      return normalizeLiveStop(raw);
    case RpcMethods.agentStart:
      return normalizeAgentStart(raw, error);
    case RpcMethods.agentAudio:
      return normalizeAgentAudio(raw, error);
    case RpcMethods.agentAudioCommit:
    case RpcMethods.agentInterrupt:
    case RpcMethods.agentStop:
      return normalizeAgentSessionId(raw, error);
    case RpcMethods.runsList:
      return normalizeRunsList(raw);
    case RpcMethods.runsGet:
      return normalizeRunsGet(raw);
    default:
      return raw === undefined ? undefined : raw;
  }
}

function asRecord(raw: unknown): Record<string, unknown> | null {
  return raw && typeof raw === 'object' && !Array.isArray(raw)
    ? (raw as Record<string, unknown>)
    : null;
}

function normalizeLiveStart(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw) as Partial<LiveStartParams> | null;
  if (!params || typeof params.provider !== 'string' || !params.provider.trim()) {
    throw error('main.error.liveProviderRequired');
  }
  return {
    provider: params.provider.trim(),
    model: typeof params.model === 'string' ? params.model.trim() : undefined,
    region: typeof params.region === 'string' ? params.region.trim() : undefined,
    workspaceId: typeof params.workspaceId === 'string' ? params.workspaceId.trim() : undefined,
    instructions: typeof params.instructions === 'string' ? params.instructions : undefined,
    vadMode: typeof params.vadMode === 'string' ? params.vadMode : undefined,
    outputAudio: params.outputAudio === true,
    video: params.video,
  };
}

function normalizeLiveAudio(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw);
  if (
    !params ||
    typeof params.sessionId !== 'string' ||
    !params.sessionId ||
    typeof params.pcm !== 'string'
  ) {
    throw error('main.error.invalidLiveAudio');
  }
  if (params.pcm.length > 2_000_000) {
    throw error('main.error.liveAudioTooLarge');
  }
  const seq = typeof params.seq === 'number' && Number.isFinite(params.seq) ? Math.trunc(params.seq) : 0;
  const sampleRate =
    typeof params.sampleRate === 'number' && Number.isFinite(params.sampleRate)
      ? Math.trunc(params.sampleRate)
      : 16000;
  const timestampMs =
    typeof params.timestampMs === 'number' && Number.isFinite(params.timestampMs)
      ? Math.trunc(params.timestampMs)
      : Date.now();
  return {
    sessionId: params.sessionId,
    seq,
    pcm: params.pcm,
    sampleRate,
    timestampMs,
  };
}

function normalizeAgentStart(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw) as Partial<AgentStartParams> | null;
  if (!params || typeof params.planner !== 'string' || !params.planner.trim()) {
    throw error('main.error.agentPlannerRequired');
  }
  return {
    planner: params.planner.trim(),
    model: typeof params.model === 'string' ? params.model.trim() : undefined,
    instructions: typeof params.instructions === 'string' ? params.instructions : undefined,
  };
}

function normalizeAgentAudio(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw);
  if (
    !params ||
    typeof params.sessionId !== 'string' ||
    !params.sessionId ||
    typeof params.pcm !== 'string'
  ) {
    throw error('main.error.invalidAgentAudio');
  }
  if (params.pcm.length > 2_000_000) {
    throw error('main.error.agentAudioTooLarge');
  }
  const seq = typeof params.seq === 'number' && Number.isFinite(params.seq) ? Math.trunc(params.seq) : 0;
  const sampleRate =
    typeof params.sampleRate === 'number' && Number.isFinite(params.sampleRate)
      ? Math.trunc(params.sampleRate)
      : 16000;
  const timestampMs =
    typeof params.timestampMs === 'number' && Number.isFinite(params.timestampMs)
      ? Math.trunc(params.timestampMs)
      : Date.now();
  return { sessionId: params.sessionId, seq, pcm: params.pcm, sampleRate, timestampMs };
}

function normalizeAgentSessionId(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw);
  if (!params || typeof params.sessionId !== 'string' || !params.sessionId) {
    throw error('main.error.agentSessionIdRequired');
  }
  return { sessionId: params.sessionId };
}

function normalizeLiveText(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw);
  if (
    !params ||
    typeof params.sessionId !== 'string' ||
    !params.sessionId ||
    typeof params.text !== 'string' ||
    !params.text.trim()
  ) {
    throw error('main.error.liveTextRequired');
  }
  return { sessionId: params.sessionId, text: params.text.trim() };
}

function normalizeLiveInterrupt(raw: unknown, error: RpcErrorFactory): Record<string, unknown> {
  const params = asRecord(raw);
  if (!params || typeof params.sessionId !== 'string' || !params.sessionId) {
    throw error('main.error.liveSessionIdRequired');
  }
  return { sessionId: params.sessionId };
}

function normalizeLiveStop(raw: unknown): Record<string, unknown> {
  const params = asRecord(raw);
  return { sessionId: params && typeof params.sessionId === 'string' ? params.sessionId : '' };
}

function normalizeRunsList(raw: unknown): Record<string, unknown> {
  const params = asRecord(raw);
  const limit = params?.limit;
  return typeof limit === 'number' && Number.isFinite(limit) ? { limit: Math.trunc(limit) } : {};
}

function normalizeRunsGet(raw: unknown): Record<string, unknown> {
  const params = asRecord(raw);
  return params && typeof params.runId === 'string' ? { runId: params.runId } : {};
}
