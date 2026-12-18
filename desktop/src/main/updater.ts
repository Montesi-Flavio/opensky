import fs from 'node:fs';
import path from 'node:path';
import type { AppUpdater } from 'electron-updater';
import type { UpdateState, UpdateStatus } from '../shared/updates';

export interface UpdaterOptions {
  userDataDir: string;
  logsDir: string;
  isPackaged: boolean;
  resourcesPath: string;
  currentVersion: string;
  broadcast(state: UpdateState): void;
  prepareForInstall(): Promise<void>;
  env?: NodeJS.ProcessEnv;
}

const UPDATE_PREFS_FILE = 'desktop-updates.json';
const UPDATE_CHECK_INTERVAL_MS = 6 * 60 * 60 * 1000;
const UPDATE_INITIAL_DELAY_MS = 8000;

/**
 * Owns electron-updater for the packaged desktop app. Checks happen in the
 * background on a timer; downloads and installs stay explicit so a metered
 * connection or active voice session is never interrupted unexpectedly.
 */
export class UpdaterService {
  private readonly env: NodeJS.ProcessEnv;
  private readonly prefsFile: string;
  private updater: AppUpdater | null = null;
  private autoCheck = true;
  private state: UpdateState;
  private checkTimer: NodeJS.Timeout | null = null;
  private intervalTimer: NodeJS.Timeout | null = null;
  private installing = false;
  private disposed = false;

  constructor(private readonly options: UpdaterOptions) {
    this.env = options.env ?? process.env;
    this.prefsFile = path.join(options.userDataDir, UPDATE_PREFS_FILE);
    this.autoCheck = this.readPrefs();
    this.state = {
      status: 'disabled',
      autoCheck: this.autoCheck,
      supported: false,
      currentVersion: options.currentVersion,
      checkedAt: null,
    };
  }

  start(): void {
    if (this.disposed || this.updater) {
      return;
    }
    const feed = this.updateFeedURL();
    const packagedFeed =
      this.options.isPackaged &&
      fs.existsSync(path.join(this.options.resourcesPath, 'app-update.yml'));
    if (this.env.ICODE_DIVE_SMOKE === '1' || !this.options.isPackaged || (feed === '' && !packagedFeed)) {
      this.updater = null;
      this.state = {
        ...this.state,
        status: 'disabled',
        supported: false,
        checkedAt: null,
      };
      this.log('updater disabled', {
        packaged: this.options.isPackaged,
        smoke: this.env.ICODE_DIVE_SMOKE === '1',
        runtimeFeed: feed !== '',
        packagedFeed,
      });
      this.broadcast();
      return;
    }
    try {
      const module = require('electron-updater') as typeof import('electron-updater');
      this.updater = module.autoUpdater;
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      this.state = {
        ...this.state,
        status: 'disabled',
        supported: false,
        message,
        checkedAt: null,
      };
      this.log('updater unavailable', message);
      this.broadcast();
      return;
    }
    this.updater.autoDownload = false;
    this.updater.autoInstallOnAppQuit = false;
    if (feed !== '') {
      this.updater.setFeedURL({ provider: 'generic', url: feed });
    }
    this.updater.logger = {
      info: (...args: unknown[]) => this.log('[updates]', ...args),
      warn: (...args: unknown[]) => this.log('[updates]', ...args),
      error: (...args: unknown[]) => this.log('[updates]', ...args),
      debug: (...args: unknown[]) => this.log('[updates]', ...args),
    } as unknown as NonNullable<AppUpdater['logger']>;

    this.updater.on('checking-for-update', () => {
      this.setState({ status: 'checking', message: undefined, percent: undefined });
    });
    this.updater.on('update-available', (info) => {
      this.log('update available', info.version);
      this.setState({
        status: 'available',
        version: info.version,
        percent: undefined,
        message: undefined,
        checkedAt: Date.now(),
      });
    });
    this.updater.on('update-not-available', (info) => {
      this.log('update not available', info.version);
      this.setState({
        status: 'not-available',
        version: info.version,
        percent: undefined,
        message: undefined,
        checkedAt: Date.now(),
      });
    });
    this.updater.on('download-progress', (progress) => {
      const percent = Math.max(0, Math.min(100, Math.round(Number(progress.percent) || 0)));
      this.setState({ status: 'downloading', percent, message: undefined });
    });
    this.updater.on('update-downloaded', (info) => {
      this.log('update downloaded', info.version);
      this.setState({
        status: 'downloaded',
        version: info.version,
        percent: 100,
        message: undefined,
        checkedAt: Date.now(),
      });
    });
    this.updater.on('error', (error) => {
      const message = error instanceof Error ? error.message : String(error);
      this.log('update error', message);
      this.setState({ status: 'error', message });
    });

    this.state = {
      ...this.state,
      status: 'idle',
      supported: true,
      message: undefined,
      checkedAt: null,
    };
    this.broadcast();
    this.schedule(UPDATE_INITIAL_DELAY_MS);
  }

  snapshot(): UpdateState {
    return {
      ...this.state,
      autoCheck: this.autoCheck,
      supported: this.updater !== null,
      currentVersion: this.options.currentVersion,
    };
  }

  check(): UpdateState {
    this.runCheck();
    return this.snapshot();
  }

  download(): UpdateState {
    if (!this.updater || this.state.status !== 'available') {
      return this.snapshot();
    }
    this.setState({ status: 'downloading', percent: 0, message: undefined });
    this.updater.downloadUpdate().catch((error: unknown) => {
      const message = error instanceof Error ? error.message : String(error);
      this.log('update download failed', message);
      this.setState({ status: 'error', message });
    });
    return this.snapshot();
  }

  async install(): Promise<boolean> {
    const updater = this.updater;
    if (!updater || this.state.status !== 'downloaded' || this.installing) {
      return false;
    }
    this.installing = true;
    try {
      await this.options.prepareForInstall();
      updater.quitAndInstall(true, true);
      return true;
    } catch (error) {
      this.installing = false;
      const message = error instanceof Error ? error.message : String(error);
      this.log('update install failed', message);
      this.setState({ status: 'error', message });
      return false;
    }
  }

  setAutoCheck(enabled: boolean): UpdateState {
    this.autoCheck = enabled === true;
    this.writePrefs();
    this.schedule(UPDATE_INITIAL_DELAY_MS);
    this.broadcast();
    return this.snapshot();
  }

  dispose(): void {
    this.disposed = true;
    this.clearTimers();
  }

  private runCheck(): void {
    if (!this.updater || this.disposed) {
      return;
    }
    if (this.state.status === 'downloading' || this.state.status === 'downloaded') {
      return;
    }
    this.setState({ status: 'checking', message: undefined, percent: undefined });
    this.updater.checkForUpdates().catch((error: unknown) => {
      const message = error instanceof Error ? error.message : String(error);
      this.log('update check failed', message);
      this.setState({ status: 'error', message });
    });
  }

  private schedule(delayMs: number): void {
    this.clearTimers();
    if (!this.updater || !this.autoCheck || this.disposed) {
      return;
    }
    this.checkTimer = setTimeout(() => {
      this.checkTimer = null;
      this.runCheck();
    }, delayMs);
    this.checkTimer.unref?.();
    this.intervalTimer = setInterval(() => this.runCheck(), UPDATE_CHECK_INTERVAL_MS);
    this.intervalTimer.unref?.();
  }

  private clearTimers(): void {
    if (this.checkTimer !== null) {
      clearTimeout(this.checkTimer);
      this.checkTimer = null;
    }
    if (this.intervalTimer !== null) {
      clearInterval(this.intervalTimer);
      this.intervalTimer = null;
    }
  }

  private readPrefs(): boolean {
    try {
      const raw = JSON.parse(fs.readFileSync(this.prefsFile, 'utf8')) as { autoCheck?: unknown };
      return raw.autoCheck !== false;
    } catch {
      return true;
    }
  }

  private writePrefs(): void {
    try {
      fs.mkdirSync(path.dirname(this.prefsFile), { recursive: true });
      fs.writeFileSync(this.prefsFile, JSON.stringify({ autoCheck: this.autoCheck }), 'utf8');
    } catch (error) {
      this.log('update preference write failed', error instanceof Error ? error.message : String(error));
    }
  }

  private updateFeedURL(): string {
    const raw = this.env.ICODE_DIVE_UPDATE_URL || this.env.ICODE_DIVE_UPDATE_FEED_BASE_URL || '';
    if (!/^https?:\/\//i.test(raw)) {
      return '';
    }
    return raw.replace(/\/+$/u, '');
  }

  private setState(patch: Partial<UpdateState> & { status?: UpdateStatus }): void {
    this.state = { ...this.state, ...patch };
    this.broadcast();
  }

  private broadcast(): void {
    this.options.broadcast(this.snapshot());
  }

  private log(...args: unknown[]): void {
    const values = args.map((value) => {
      if (typeof value === 'string') return value;
      try {
        return JSON.stringify(value);
      } catch {
        return String(value);
      }
    });
    const line = `${new Date().toISOString()} ${values.join(' ')}`.slice(0, 4000) + '\n';
    try {
      fs.mkdirSync(this.options.logsDir, { recursive: true });
      fs.appendFileSync(path.join(this.options.logsDir, 'updater.log'), line, 'utf8');
    } catch {
      // Updater diagnostics are best-effort.
    }
  }
}
