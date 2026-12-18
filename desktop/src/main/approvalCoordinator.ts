import type { MessageKey, MessageParams } from '../shared/i18n';
import { RpcMethods } from '../shared/rpc';
import type { ConfirmResult } from '../shared/rpc';

export interface ApprovalCoordinatorOptions {
  request<T>(method: string, params?: unknown): Promise<T>;
  previousWindowId(): string | null;
  hidePillForRequest(requestId: string): void;
  prepareForApproval(): void;
  error(key: MessageKey, params?: MessageParams): Error;
}

/**
 * Handles confirm.response from any window: deduplicates single-use approval
 * requests, restores focus to the target window, hides the pill/window and
 * forwards the decision to the sidecar.
 */
export class ApprovalCoordinator {
  private readonly pending = new Map<string, Promise<ConfirmResult>>();

  constructor(private readonly options: ApprovalCoordinatorOptions) {}

  async handleConfirm(raw: unknown): Promise<ConfirmResult> {
    const params =
      raw && typeof raw === 'object' && !Array.isArray(raw)
        ? (raw as Record<string, unknown>)
        : {};
    const id = typeof params.requestId === 'string' ? params.requestId.trim() : '';
    if (!id) {
      throw this.options.error('main.error.requestIdRequired');
    }
    const existing = this.pending.get(id);
    if (existing) {
      return existing;
    }
    const allow = params.allow === true;
    const pending = (async (): Promise<ConfirmResult> => {
      const target = this.options.previousWindowId();
      if (target) {
        try {
          await this.options.request('window.focus', { windowId: target });
        } catch {
          // Best-effort; the sidecar surfaces active-window errors.
        }
      }
      this.options.hidePillForRequest(id);
      this.options.prepareForApproval();
      return this.options.request<ConfirmResult>(RpcMethods.confirmResponse, {
        requestId: id,
        allow,
      });
    })();
    this.pending.set(id, pending);
    try {
      const result = await pending;
      if (!result.ok && this.pending.get(id) === pending) {
        this.pending.delete(id);
      }
      return result;
    } catch (error) {
      if (this.pending.get(id) === pending) {
        this.pending.delete(id);
      }
      throw error;
    }
  }

  clear(): void {
    this.pending.clear();
  }
}
