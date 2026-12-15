import type { SidecarState, VoiceState } from './rpc';

export type BarPhase =
  | 'offline'
  | 'idle'
  | 'listening'
  | 'transcribing'
  | 'working'
  | 'reviewing'
  | 'done'
  | 'stopped'
  | 'error';

export type ConsoleSection = 'task' | 'history' | 'settings';

export type BarResultKind = 'done' | 'stopped' | 'error';

export interface BarResult {
  kind: BarResultKind;
  message?: string;
  durationMs?: number;
}

export interface BarApproval {
  requestId: string;
  toolCallId?: string;
  name: string;
  action: string;
  input?: unknown;
  reason?: string;
  requestedAt: number;
}

export interface BarState {
  phase: BarPhase;
  sidecarAlive: boolean;
  sidecarMessage?: string;
  voice: {
    state: VoiceState;
    transcript?: string;
    error?: string;
  };
  task: {
    state: SidecarState | 'idle';
    currentStep?: string;
    startedAt?: number;
    durationMs?: number;
    approvalPending: number;
    approvalName?: string;
    approval?: BarApproval;
    error?: string;
    summary?: string;
  };
  identity: {
    model?: string;
    policy?: string;
    shortcut?: string;
  };
  autoSubmitVoice: boolean;
  result?: BarResult;
  updatedAt: number;
}

export interface BarWindowApi {
  getState(): Promise<BarState>;
  resize(height: number): void;
  hide(): void;
  focus(): void;
  openConsole(section: ConsoleSection): void;
  dismissResult(): void;
  setClickThrough(enabled: boolean): void;
  onState(listener: (state: BarState) => void): () => void;
  onFocusInput(listener: () => void): () => void;
}
