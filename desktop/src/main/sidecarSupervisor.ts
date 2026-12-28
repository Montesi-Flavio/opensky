import path from 'node:path';
import { app } from 'electron';
import type { Locale, MessageKey, MessageParams } from '../shared/i18n';
import { localizeSidecarMessage, localizeSidecarRpcError } from '../shared/i18n/errors';
import type { AppSettings } from '../shared/settings';
import type { ConfigView, LiveEvent, PingResult, SidecarStatus, WindowInfo } from '../shared/rpc';
import { pathOptions } from './appPaths';
import { resolveSidecarBinary } from './platform';
import { SidecarClient } from './sidecar';
import { buildSidecarArgs } from './settings';

export interface SidecarSupervisorOptions {
  dataDir: string;
  userDataDir: string;
  error(key: MessageKey, params?: MessageParams): Error;
  locale(): Locale;
  getSettings(): AppSettings;
  getLiveApiKey(): string | null;
  getPlannerApiKey(): string | null;
  getDeepSeekApiKey(): string | null;
  getQwenApiKey(): string | null;
  getClaudeApiKey(): string | null;
  onStatus(status: SidecarStatus): void;
  onLiveEvent(event: LiveEvent): void;
  onConfigChanged(config: ConfigView | null): void;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function agentHostEntryPath(): string {
  if (app.isPackaged) {
    return path.join(process.resourcesPath, 'agent-host', 'dist', 'index.js');
  }
  return path.resolve(app.getAppPath(), '..', 'agent-host', 'dist', 'index.js');
}

/**
 * Owns the sidecar child process, its JSON-RPC client, status transitions and
 * the last non-secret config snapshot. It never touches windows directly;
 * observers subscribe through the callbacks in options.
 */
export class SidecarSupervisor {
  private client: SidecarClient | null = null;
  private lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };
  private sidecarConfig: ConfigView | null = null;
  private configRefreshPending = false;

  constructor(private readonly options: SidecarSupervisorOptions) {}

  start(): void {
    if (this.client) {
      return;
    }
    const args = buildSidecarArgs({
      settings: this.options.getSettings(),
      env: process.env,
      dataDir: this.options.dataDir,
    });
    const childEnv: NodeJS.ProcessEnv = { ...process.env };
    const liveApiKey = this.options.getLiveApiKey();
    if (liveApiKey) {
      childEnv.ICODE_DIVE_LIVE_API_KEY = liveApiKey;
    } else {
      delete childEnv.ICODE_DIVE_LIVE_API_KEY;
    }
    const plannerApiKey = this.options.getPlannerApiKey();
    if (plannerApiKey) {
      childEnv.ICODE_DIVE_PLANNER_API_KEY = plannerApiKey;
    } else {
      delete childEnv.ICODE_DIVE_PLANNER_API_KEY;
    }
    const deepseekApiKey = this.options.getDeepSeekApiKey();
    if (deepseekApiKey) {
      childEnv.ICODE_DIVE_DEEPSEEK_API_KEY = deepseekApiKey;
    } else {
      delete childEnv.ICODE_DIVE_DEEPSEEK_API_KEY;
    }
    const qwenApiKey = this.options.getQwenApiKey();
    if (qwenApiKey) {
      childEnv.ICODE_DIVE_QWEN_API_KEY = qwenApiKey;
    } else {
      delete childEnv.ICODE_DIVE_QWEN_API_KEY;
    }
    const claudeApiKey = this.options.getClaudeApiKey();
    if (claudeApiKey) {
      childEnv.ICODE_DIVE_CLAUDE_API_KEY = claudeApiKey;
    } else {
      delete childEnv.ICODE_DIVE_CLAUDE_API_KEY;
    }
    // The Agent Host stays an independent Node service. The desktop only
    // supplies the bundled Node runtime path and the host entry location; the
    // Go sidecar owns supervision and the socket client.
    childEnv.ICODE_DIVE_AGENT_HOST_NODE = process.execPath;
    childEnv.ICODE_DIVE_AGENT_HOST_NODE_ELECTRON = '1';
    childEnv.ICODE_DIVE_AGENT_HOST_ENTRY = agentHostEntryPath();
    const client = new SidecarClient(
      resolveSidecarBinary(pathOptions()),
      args,
      path.join(this.options.userDataDir, 'logs', 'sidecar.log'),
      childEnv,
    );
    client.setErrorFactory(
      (info) => new Error(localizeSidecarRpcError(this.options.locale(), info)),
    );
    client.on('status', (status: SidecarStatus) => this.handleStatus(status));
    client.on('live', (event: LiveEvent) => this.options.onLiveEvent(event));
    this.client = client;
    client.start();
  }

  async stop(): Promise<void> {
    const active = this.client;
    this.client = null;
    this.sidecarConfig = null;
    this.configRefreshPending = false;
    if (!active) {
      return;
    }
    active.removeAllListeners();
    await active.shutdown(2000);
    this.lastStatus = { alive: false, message: this.lastStatus.message };
  }

  async restart(onRestarting?: (status: SidecarStatus) => void): Promise<void> {
    this.lastStatus = { alive: false, message: 'restarting sidecar…' };
    this.sidecarConfig = null;
    await this.stop();
    onRestarting?.(this.lastStatus);
    this.start();
    await this.waitForPing();
    await this.refreshConfig();
  }

  async shutdown(): Promise<void> {
    const active = this.client;
    this.client = null;
    this.sidecarConfig = null;
    this.configRefreshPending = false;
    if (!active) {
      return;
    }
    active.removeAllListeners();
    await active.shutdown(2000);
  }

  status(): SidecarStatus {
    return this.lastStatus;
  }

  configuration(): ConfigView | null {
    return this.sidecarConfig;
  }

  clientOrNull(): SidecarClient | null {
    return this.client;
  }

  requireClient(): SidecarClient {
    if (!this.client) {
      throw this.options.error('main.error.sidecarNotAvailable');
    }
    return this.client;
  }

  request<T>(method: string, params?: unknown): Promise<T> {
    return this.requireClient().request<T>(method, params);
  }

  notify(method: string, params?: unknown): void {
    this.requireClient().notify(method, params);
  }

  async refreshConfig(): Promise<void> {
    if (!this.client || this.configRefreshPending) {
      return;
    }
    this.configRefreshPending = true;
    try {
      const config = await this.client.request<ConfigView>('config.get');
      this.sidecarConfig = config;
      this.options.onConfigChanged(config);
    } catch {
      // Sidecar may still be starting; the next ping/status refreshes it.
    } finally {
      this.configRefreshPending = false;
    }
  }

  async waitForPing(timeoutMs = 4000): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    let lastError: unknown = null;
    while (Date.now() < deadline) {
      if (!this.client) {
        throw this.options.error('status.sidecarNotRunning');
      }
      try {
        await this.client.request<PingResult>('ping');
        return;
      } catch (error) {
        lastError = error;
        await sleep(100);
      }
    }
    const rawDetail = lastError instanceof Error ? lastError.message : String(lastError ?? '');
    const detail = rawDetail ? localizeSidecarMessage(rawDetail, this.options.locale()) : '';
    throw detail
      ? this.options.error('status.sidecarDidNotBecomeReadyDetail', { detail })
      : this.options.error('status.sidecarDidNotBecomeReady');
  }

  async queryActiveWindow(): Promise<WindowInfo | null> {
    if (!this.client || !this.lastStatus.alive) {
      return null;
    }
    try {
      return await this.client.request<WindowInfo>('window.active');
    } catch {
      return null;
    }
  }

  private handleStatus(status: SidecarStatus): void {
    this.lastStatus = status;
    if (!status.alive) {
      this.sidecarConfig = null;
    }
    this.options.onStatus(status);
    if (status.alive) {
      void this.refreshConfig();
    }
  }
}
