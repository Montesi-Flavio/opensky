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
}

export interface ConfigView {
  version: string;
  mode: string;
  model: string;
  baseUrl?: string;
  bridge?: string;
  policy?: string;
}

export interface PingResult {
  pong: boolean;
  version: string;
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

export interface SidecarStatus {
  alive: boolean;
  pid?: number;
  message?: string;
}

export interface DiveApi {
  ping(): Promise<PingResult>;
  getConfig(): Promise<ConfigView>;
  submitTask(text: string): Promise<SubmitResult>;
  stopTask(): Promise<StopResult>;
  confirm(requestId: string, allow: boolean): Promise<ConfirmResult>;
  getFrameDataUrl(path: string): Promise<string | null>;
  onEvent(listener: (event: RunEvent) => void): () => void;
  getStatus(): Promise<SidecarStatus>;
  onStatus(listener: (status: SidecarStatus) => void): () => void;
}
