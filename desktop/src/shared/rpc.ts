import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from './settings';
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

export interface ConfigView {
  version: string;
  mode: string;
  model: string;
  baseUrl?: string;
  bridge?: string;
  policy?: string;
  sttProvider?: string;
  sttModel?: string;
  sttBaseUrl?: string;
}

export type VoiceState = 'idle' | 'listening' | 'processing';

export interface VoiceEvent {
  type: 'voice_state' | 'voice_transcript' | 'voice_error' | string;
  sessionId?: string;
  state?: VoiceState;
  text?: string;
  final?: boolean;
  durationMs?: number;
  processingMs?: number;
  code?: string;
  message?: string;
}

export interface PttEvent {
  action: 'pressed' | 'released' | 'stop' | string;
  at?: number;
}

export interface VoiceStartResult {
  sessionId: string;
  state: VoiceState;
}

export interface VoiceStopResult {
  ok: boolean;
  sessionId?: string;
}

export interface VoiceCancelResult {
  ok: boolean;
}

export type LiveState =
  | 'connecting'
  | 'ready'
  | 'listening'
  | 'speaking'
  | 'thinking'
  | 'acting'
  | 'idle'
  | 'closing'
  | 'closed';

export interface LiveCapabilities {
  transports?: string[];
  audioInRates?: number[];
  audioOut?: boolean;
  videoMode?: 'frames' | 'image_items' | 'none' | string;
  maxFps?: number;
  maxImages?: number;
  toolCalling?: boolean;
  parallelTools?: boolean;
  vadModes?: string[];
  maxContext?: number;
  inactivityLimitMs?: number;
  keepAlive?: string;
}

export interface LiveModelInfo {
  id: string;
  label?: string;
  default?: boolean;
}

export interface LiveProviderInfo {
  id: string;
  name: string;
  region?: string;
  models: LiveModelInfo[];
  capabilities: LiveCapabilities;
  docsUrl?: string;
  consoleUrl?: string;
  experimental?: boolean;
}

export interface LiveProvidersResult {
  providers: LiveProviderInfo[];
}

export interface LiveVideoConfig {
  enabled?: boolean;
  fps?: number;
  maxWidth?: number;
  quality?: number;
}

export interface LiveStartParams {
  provider: string;
  model?: string;
  region?: string;
  workspaceId?: string;
  instructions?: string;
  vadMode?: string;
  outputAudio?: boolean;
  video?: LiveVideoConfig;
}

export interface LiveStartResult {
  sessionId: string;
  provider: string;
  model?: string;
  state: LiveState;
  capabilities: LiveCapabilities;
}

export interface LiveUsage {
  inputTokens?: number;
  outputTokens?: number;
  audioMs?: number;
  images?: number;
  estimatedCostCny?: number;
}

export interface LiveEvent {
  type: string;
  sessionId?: string;
  timestamp?: string;
  state?: LiveState;
  itemId?: string;
  role?: string;
  text?: string;
  delta?: string;
  final?: boolean;
  callId?: string;
  name?: string;
  arguments?: unknown;
  ok?: boolean;
  output?: string;
  error?: string;
  pcm?: string;
  sampleRate?: number;
  usage?: LiveUsage;
  code?: string;
  message?: string;
  retryable?: boolean;
  reason?: string;
  requestId?: string;
  input?: unknown;
}

export interface LiveStopResult {
  ok: boolean;
  sessionId?: string;
}

export interface PingResult {
  pong: boolean;
  version: string;
}

export interface ModelCheckResult {
  ok: boolean;
  provider: string;
  model: string;
  baseUrl?: string;
  available: boolean;
  vision?: boolean;
  latencyMs: number;
  detail?: string;
}

export interface RunMeta {
  runId: string;
  taskId: string;
  text: string;
  startedAt: string;
  finishedAt?: string;
  finishReason?: string;
  summary?: string;
  error?: string;
  iterations?: number;
  policy?: string;
  mode?: string;
  model?: string;
}

export interface RunListResult {
  runs: RunMeta[];
}

export interface RunGetResult {
  meta: RunMeta;
  events: RunEvent[];
}

export interface RunsClearResult {
  ok: boolean;
}

export interface SubmitResult {
  taskId: string;
  accepted: boolean;
}

export interface StopResult {
  ok: boolean;
}

export interface ConfirmResult {
  ok: boolean;
}

export interface PreviewStartResult {
  previewId: string;
  accepted: boolean;
}

export interface PreviewCancelResult {
  ok: boolean;
}

export interface PreviewEventPayload {
  previewId: string;
  event: RunEvent;
}

export interface PreviewEndPayload {
  previewId: string;
  dryRun: boolean;
  plannedCount: number;
  summary?: string;
  error?: string;
  finishReason?: string;
  cancelled?: boolean;
}

export interface WindowControlsApi {
  minimize(): void;
  toggleMaximize(): void;
  close(): void;
  isMaximized(): Promise<boolean>;
  onMaximizedChange(listener: (maximized: boolean) => void): () => void;
}

export interface ConsoleTask {
  taskId: string;
  text: string;
}

export interface SidecarStatus {
  alive: boolean;
  pid?: number;
  message?: string;
}

export interface DiveApi {
  readonly platform: string;
  windowControls: WindowControlsApi;
  ping(): Promise<PingResult>;
  getConfig(): Promise<ConfigView>;
  checkModel(): Promise<ModelCheckResult>;
  getSettings(): Promise<SettingsSnapshot>;
  saveSettings(settings: AppSettings, secret?: SaveSecretUpdate): Promise<SettingsSnapshot>;
  openOnboarding(): void;
  finishOnboarding(): void;
  listRuns(limit?: number): Promise<RunListResult>;
  getRun(runId: string): Promise<RunGetResult>;
  clearRuns(): Promise<RunsClearResult>;
  revealRun(runId: string): Promise<{ ok: boolean }>;
  openDataFolder(): Promise<{ ok: boolean }>;
  openExternal(url: string): Promise<{ ok: boolean }>;
  copyText(text: string): Promise<{ ok: boolean }>;
  onSettingsSaveProgress(listener: (progress: SettingsSaveProgress) => void): () => void;
  submitTask(text: string): Promise<SubmitResult>;
  startDryRunPreview(text: string): Promise<PreviewStartResult>;
  cancelDryRunPreview(previewId: string): Promise<PreviewCancelResult>;
  onPreviewEvent(listener: (payload: PreviewEventPayload) => void): () => void;
  onPreviewEnd(listener: (payload: PreviewEndPayload) => void): () => void;
  stopTask(): Promise<StopResult>;
  confirm(requestId: string, allow: boolean): Promise<ConfirmResult>;
  getFrameDataUrl(path: string): Promise<string | null>;
  onEvent(listener: (event: RunEvent) => void): () => void;
  onConsoleNavigate(listener: (section: 'task' | 'history' | 'settings') => void): () => void;
  onConsoleTask(listener: (task: ConsoleTask) => void): () => void;
  getStatus(): Promise<SidecarStatus>;
  onStatus(listener: (status: SidecarStatus) => void): () => void;
  voiceStart(sampleRate: number, channels: number, format: 'pcm16'): Promise<VoiceStartResult>;
  voicePcm(sessionId: string, seq: number, pcmBase64: string): Promise<{ ok: boolean }>;
  voiceStop(sessionId: string): Promise<VoiceStopResult>;
  voiceCancel(sessionId: string): Promise<VoiceCancelResult>;
  onVoiceEvent(listener: (event: VoiceEvent) => void): () => void;
  onPttEvent(listener: (event: PttEvent) => void): () => void;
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
  onLiveEvent(listener: (event: LiveEvent) => void): () => void;
}
