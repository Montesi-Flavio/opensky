import type { ConfirmResult } from './rpc';

export const CONFIRM_PILL_DEFAULT_MS = 30_000;

export interface PillApproval {
  requestId: string;
  action: string;
  reason?: string;
  countdownMs: number;
}

export interface PillApi {
  confirm(requestId: string, allow: boolean): Promise<ConfirmResult>;
  resize(height: number): void;
  onShow(listener: (approval: PillApproval) => void): () => void;
  onHide(listener: () => void): () => void;
}
