import type { Locale } from './i18n';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from './settings';
import type { UpdatesApi } from './updates';
import type * as Gen from './protocol.gen';

export {
  EventLiveEvent,
  ProtocolVersion,
  RpcMethodKinds,
  RpcMethods,
} from './protocol.gen';
export type {
  RpcMethodName,
  RpcParamsByMethod,
  RpcResultByMethod,
} from './protocol.gen';

export interface RpcRequest {
  jsonrpc: '2.0';
  id: number;
  method: string;
  params?: unknown;
}

export interface RpcError {
  code: number;
  message: string;
  data?: unknown;
}

export interface RpcResponse {
  jsonrpc: '2.0';
  id: number | string | null;
  result?: unknown;
  error?: RpcError;
}

export type SidecarState =
  | 'idle'
  | 'planning'
  | 'executing'
  | 'reviewing'
  | 'done'
  | 'stopped'
  | 'error';

export interface RunEvent {
  type: string;
  taskId?: string;
  timestamp?: string;
  state?: SidecarState;
  toolCallId?: string;
  requestId?: string;
  name?: string;
  input?: unknown;
  ok?: boolean;
  allowed?: boolean;
  reason?: string;
  text?: string;
  error?: string;
  frameId?: string;
  windowId?: string;
  path?: string;
  mimeType?: string;
  width?: number;
  height?: number;
  scale?: number;
  hash?: string;
  finishReason?: string;
  iterations?: number;
  summary?: string;
  droppedMessages?: number;
  estimatedTokens?: number;
  items?: string[];
  x?: number;
  y?: number;
  label?: string;
  dryRun?: boolean;
  planned?: boolean;
  plannedCount?: number;
}

// ---------------------------------------------------------------------------
// Generated wire types. See desktop/src/shared/protocol.gen.ts.
// ---------------------------------------------------------------------------

export type ConfigView = Gen.ConfigResult;
export type WindowInfo = Gen.WindowInfo;
export type LiveCapabilities = Gen.Capabilities;
export type LiveModelInfo = Gen.ModelInfo;
export type LiveProviderInfo = Gen.ProviderInfo;
export type LiveProvidersResult = Gen.LiveProvidersListResult;
export type LiveUsage = Gen.Usage;
export type Verdict = Gen.Verdict;
export type TargetOutcome = Gen.TargetOutcome;
export type ActionReport = Gen.ActionReport;
export type ActionPoint = Gen.ActionPoint;

export type LiveState =
  | 'connecting'
  | 'ready'
  | 'listening'
  | 'transcribing'
  | 'speaking'
  | 'thinking'
  | 'acting'
  | 'idle'
  | 'closing'
  | 'closed';

export type LiveVideoConfig = Gen.VideoConfig;

export type LiveStartParams = Gen.LiveStartParams;

export type LiveStartResult = Omit<Gen.StartResult, 'state'> & { state: LiveState };

export type LiveEvent = Omit<Gen.LiveEvent, 'state'> & { state?: LiveState };

export type LiveStopResult = Gen.LiveStopResult;
export type AgentStartParams = Gen.AgentStartParams;
export type AgentStartResult = Omit<Gen.AgentStartResult, 'state'> & { state: LiveState };
export type AgentAudioCommitResult = Gen.AgentAudioCommitResult;
export type AgentStopResult = Gen.AgentStopResult;
export type HarnessChoice = Gen.HarnessChoice;
export type HarnessStatus = Gen.HarnessStatus;
export type HarnessChoiceResolveParams = Gen.HarnessChoiceResolveParams;
export type HarnessChoiceResolveResult = Gen.HarnessChoiceResolveResult;
export interface ChooseFolderResult {
  canceled: boolean;
  path?: string;
}
export type PingResult = Gen.PingResult;
export type RunMeta = Gen.RunMeta;
export type RunListResult = Gen.RunsListResult;
export type RunGetResult = Omit<Gen.RunsGetResult, 'events'> & { events: RunEvent[] };
export type RunsClearResult = Gen.RunsClearResult;
export type ConfirmResult = Gen.ConfirmResult;

export interface LogExportResult {
  ok: boolean;
  path?: string;
  canceled?: boolean;
}

// ---------------------------------------------------------------------------

export interface WindowControlsApi {
  minimize(): void;
  toggleMaximize(): void;
  close(): void;
  isMaximized(): Promise<boolean>;
  onMaximizedChange(listener: (maximized: boolean) => void): () => void;
}

export interface SidecarStatus {
  alive: boolean;
  pid?: number;
  message?: string;
}

export interface DiveApi {
  readonly platform: string;
  readonly locale: Locale;
  windowControls: WindowControlsApi;
  ping(): Promise<PingResult>;
  getConfig(): Promise<ConfigView>;
  getSettings(): Promise<SettingsSnapshot>;
  saveSettings(settings: AppSettings, secret?: SaveSecretUpdate): Promise<SettingsSnapshot>;
  openOnboarding(): void;
  finishOnboarding(): void;
  listRuns(limit?: number): Promise<RunListResult>;
  getRun(runId: string): Promise<RunGetResult>;
  clearRuns(): Promise<RunsClearResult>;
  revealRun(runId: string): Promise<{ ok: boolean }>;
  openDataFolder(): Promise<{ ok: boolean }>;
  exportLogs(): Promise<LogExportResult>;
  openExternal(url: string): Promise<{ ok: boolean }>;
  copyText(text: string): Promise<{ ok: boolean }>;
  onSettingsSaveProgress(listener: (progress: SettingsSaveProgress) => void): () => void;
  confirm(requestId: string, allow: boolean): Promise<ConfirmResult>;
  getFrameDataUrl(path: string): Promise<string | null>;
  onConsoleNavigate(listener: (section: 'task' | 'history' | 'settings') => void): () => void;
  getStatus(): Promise<SidecarStatus>;
  onStatus(listener: (status: SidecarStatus) => void): () => void;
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
  resolveHarnessChoice(params: HarnessChoiceResolveParams): Promise<HarnessChoiceResolveResult>;
  chooseFolder(): Promise<ChooseFolderResult>;
  onLiveEvent(listener: (event: LiveEvent) => void): () => void;
  onLocaleChange(listener: (locale: Locale) => void): () => void;
  updates: UpdatesApi;
}
