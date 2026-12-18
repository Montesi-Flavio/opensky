import {
  isLanguageSetting,
  translate,
  type LanguageSetting,
  type Locale,
} from './i18n';

export type { LanguageSetting } from './i18n';

export type PolicyMode = 'dry-run' | 'review' | 'auto';

export interface AppSettings {
  version: 1;
  liveProvider: string;
  liveModel: string;
  liveRegion: string;
  liveWorkspaceId: string;
  liveInputDeviceId: string;
  liveVideoEnabled: boolean;
  liveSpeakReplies: boolean;
  liveFps: number;
  policy: PolicyMode;
  contentProtection: boolean;
  onboardingComplete: boolean;
  language: LanguageSetting;
}

export type SettingsSaveStage = 'saving' | 'restarting' | 'ready' | 'error';

export interface SettingsSaveProgress {
  stage: SettingsSaveStage;
  message?: string;
}

export interface SettingsSnapshot {
  settings: AppSettings;
  liveApiKeyConfigured: boolean;
  dataDir?: string;
}

export interface SaveSecretUpdate {
  /** A non-empty string replaces the stored key; null removes it. */
  liveApiKey?: string | null;
}

export const DEFAULT_SETTINGS: AppSettings = {
  version: 1,
  liveProvider: '',
  liveModel: '',
  liveRegion: 'cn-beijing',
  liveWorkspaceId: '',
  liveInputDeviceId: '',
  liveVideoEnabled: true,
  liveSpeakReplies: true,
  liveFps: 1,
  policy: 'review',
  contentProtection: true,
  onboardingComplete: false,
  language: 'system',
};

const POLICY_MODES = new Set<PolicyMode>(['dry-run', 'review', 'auto']);

function asString(value: unknown, fallback: string): string {
  return typeof value === 'string' ? value : fallback;
}

function asBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === 'boolean' ? value : fallback;
}

function asPositiveInt(value: unknown, fallback: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return fallback;
  }
  const truncated = Math.trunc(value);
  return truncated > 0 ? truncated : fallback;
}

export function normalizeSettings(raw: unknown): AppSettings {
  const input = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  const policy = POLICY_MODES.has(input.policy as PolicyMode)
    ? (input.policy as PolicyMode)
    : DEFAULT_SETTINGS.policy;
  const language = isLanguageSetting(input.language)
    ? input.language
    : DEFAULT_SETTINGS.language;

  return {
    version: 1,
    liveProvider: asString(input.liveProvider, DEFAULT_SETTINGS.liveProvider).trim().toLowerCase(),
    liveModel: asString(input.liveModel, DEFAULT_SETTINGS.liveModel).trim(),
    liveRegion:
      asString(input.liveRegion, DEFAULT_SETTINGS.liveRegion).trim() || DEFAULT_SETTINGS.liveRegion,
    liveWorkspaceId: asString(input.liveWorkspaceId, DEFAULT_SETTINGS.liveWorkspaceId).trim(),
    liveInputDeviceId: asString(input.liveInputDeviceId, DEFAULT_SETTINGS.liveInputDeviceId).trim(),
    liveVideoEnabled: asBoolean(input.liveVideoEnabled, DEFAULT_SETTINGS.liveVideoEnabled),
    liveSpeakReplies: asBoolean(input.liveSpeakReplies, DEFAULT_SETTINGS.liveSpeakReplies),
    liveFps: asPositiveInt(input.liveFps, DEFAULT_SETTINGS.liveFps),
    policy,
    contentProtection: asBoolean(input.contentProtection, DEFAULT_SETTINGS.contentProtection),
    onboardingComplete: asBoolean(input.onboardingComplete, DEFAULT_SETTINGS.onboardingComplete),
    language,
  };
}

export function validateSettings(settings: AppSettings, locale: Locale = 'en'): string | null {
  if (!POLICY_MODES.has(settings.policy)) {
    return translate(locale, 'settings.error.unsupportedPolicy', { policy: settings.policy });
  }
  if (settings.liveProvider.length > 64 || settings.liveWorkspaceId.length > 128) {
    return translate(locale, 'settings.error.providerSettingsTooLong');
  }
  if (settings.liveInputDeviceId.length > 256) {
    return translate(locale, 'settings.error.inputDeviceIdTooLong');
  }
  if (!Number.isFinite(settings.liveFps) || settings.liveFps <= 0 || settings.liveFps > 60) {
    return translate(locale, 'settings.error.liveFpsRange');
  }
  if (settings.liveProvider === 'qwen' && !settings.liveWorkspaceId.trim()) {
    return translate(locale, 'settings.error.qwenWorkspaceRequired');
  }
  return null;
}
