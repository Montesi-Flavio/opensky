import path from 'node:path';
import { resolveLocale, translate, type Locale, type MessageKey, type MessageParams } from '../shared/i18n';
import type {
  ActionFeedbackMode,
  AppSettings,
  SettingsSaveProgress,
  SettingsSnapshot,
} from '../shared/settings';
import { SecretStore } from './secrets';
import {
  buildSettingsSnapshot,
  loadSettingsFile,
  saveSettingsFile,
  validateRawSettings,
} from './settings';

export interface SettingsServiceOptions {
  userDataDir: string;
  dataDir: string;
  systemLocale(): string;
  error(key: MessageKey, params?: MessageParams): Error;
  isLiveActive(): boolean;
  restartSidecar(): Promise<void>;
  onLocaleChanged(locale: Locale): void;
  onContentProtectionChanged(enabled: boolean): void;
  onActionFeedbackChanged(mode: ActionFeedbackMode): void;
}

export type SettingsProgressReporter = (progress: SettingsSaveProgress) => void;

/**
 * Owns the persisted settings file, the encrypted live API key and the active
 * UI locale. Saving settings validates input, persists the file/key and then
 * asks the supervisor to restart the sidecar with the new configuration.
 */
export class SettingsService {
  private readonly settingsFile: string;
  private readonly secretStore: SecretStore;
  private settings: AppSettings;
  private currentLocale: Locale;

  constructor(private readonly options: SettingsServiceOptions) {
    this.settingsFile = path.join(options.userDataDir, 'settings.json');
    this.secretStore = new SecretStore(path.join(options.userDataDir, 'secrets.json'));
    this.settings = loadSettingsFile(this.settingsFile);
    this.currentLocale = resolveLocale(this.settings.language, options.systemLocale());
  }

  current(): AppSettings {
    return this.settings;
  }

  locale(): Locale {
    return this.currentLocale;
  }

  dataDir(): string {
    return this.options.dataDir;
  }

  liveApiKey(): string | null {
    return this.secretStore.getLiveApiKey();
  }

  plannerApiKey(): string | null {
    return this.secretStore.getPlannerApiKey();
  }

  contentProtectionEnabled(): boolean {
    if (process.env.ICODE_DIVE_DISABLE_CONTENT_PROTECTION === '1') {
      return false;
    }
    return this.settings.contentProtection !== false;
  }

  snapshot(): SettingsSnapshot {
    return {
      ...buildSettingsSnapshot(
        this.settings,
        this.secretStore.hasLiveApiKey(),
        this.secretStore.hasPlannerApiKey(),
      ),
      dataDir: this.options.dataDir,
    };
  }

  refreshSystemLocale(): void {
    if (this.settings.language !== 'system') {
      return;
    }
    const next = resolveLocale('system', this.options.systemLocale());
    if (next !== this.currentLocale) {
      this.currentLocale = next;
      this.options.onLocaleChanged(next);
    }
  }

  async save(
    raw: unknown,
    rawSecret: unknown,
    report?: SettingsProgressReporter,
  ): Promise<SettingsSnapshot> {
    const next = validateRawSettings(raw, this.currentLocale);
    if (this.options.isLiveActive()) {
      throw this.options.error('main.error.settingsWhileLive');
    }
    let liveKeyUpdate: string | null | undefined;
    let plannerKeyUpdate: string | null | undefined;
    if (rawSecret && typeof rawSecret === 'object') {
      const record = rawSecret as Record<string, unknown>;
      if ('liveApiKey' in record) {
        const value = record.liveApiKey;
        if (value === null) {
          liveKeyUpdate = null;
        } else if (typeof value === 'string' && value.trim()) {
          liveKeyUpdate = value.trim();
        }
      }
      if ('plannerApiKey' in record) {
        const value = record.plannerApiKey;
        if (value === null) {
          plannerKeyUpdate = null;
        } else if (typeof value === 'string' && value.trim()) {
          plannerKeyUpdate = value.trim();
        }
      }
    }
    report?.({ stage: 'saving' });
    try {
      if (liveKeyUpdate === null) {
        this.secretStore.clearLiveApiKey();
      } else if (typeof liveKeyUpdate === 'string') {
        this.secretStore.setLiveApiKey(liveKeyUpdate);
      }
      if (plannerKeyUpdate === null) {
        this.secretStore.clearPlannerApiKey();
      } else if (typeof plannerKeyUpdate === 'string') {
        this.secretStore.setPlannerApiKey(plannerKeyUpdate);
      }
      saveSettingsFile(this.settingsFile, next);
      this.settings = next;
      report?.({ stage: 'restarting' });
      await this.options.restartSidecar();
      this.options.onContentProtectionChanged(this.contentProtectionEnabled());
      this.options.onActionFeedbackChanged(next.actionFeedback);
      const resolved = resolveLocale(next.language, this.options.systemLocale());
      this.currentLocale = resolved;
      this.options.onLocaleChanged(resolved);
      report?.({ stage: 'ready' });
      return this.snapshot();
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      report?.({ stage: 'error', message });
      throw error;
    }
  }

  localizedError(key: MessageKey, params?: MessageParams): Error {
    return new Error(translate(this.currentLocale, key, params));
  }
}
