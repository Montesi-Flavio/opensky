export type UpdateStatus =
  | 'disabled'
  | 'idle'
  | 'checking'
  | 'not-available'
  | 'available'
  | 'downloading'
  | 'downloaded'
  | 'error';

export interface UpdateState {
  status: UpdateStatus;
  autoCheck: boolean;
  supported: boolean;
  currentVersion: string;
  version?: string;
  percent?: number;
  message?: string;
  checkedAt?: number | null;
}

export interface UpdatesApi {
  state(): Promise<UpdateState | null>;
  check(): Promise<UpdateState | null>;
  download(): Promise<UpdateState | null>;
  install(): Promise<boolean>;
  setAutoCheck(enabled: boolean): Promise<UpdateState | null>;
  onState(listener: (state: UpdateState) => void): () => void;
}
