export type PolicyMode = 'dry-run' | 'review' | 'auto';

export interface AppSettings {
  version: 1;
  liveProvider: string;
  liveModel: string;
  liveRegion: string;
  liveWorkspaceId: string;
  liveVideoEnabled: boolean;
  liveSpeakReplies: boolean;
  liveFps: number;
  policy: PolicyMode;
  contentProtection: boolean;
  onboardingComplete: boolean;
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
  liveVideoEnabled: false,
  liveSpeakReplies: true,
  liveFps: 1,
  policy: 'review',
  contentProtection: true,
  onboardingComplete: false,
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

  return {
    version: 1,
    liveProvider: asString(input.liveProvider, DEFAULT_SETTINGS.liveProvider).trim().toLowerCase(),
    liveModel: asString(input.liveModel, DEFAULT_SETTINGS.liveModel).trim(),
    liveRegion:
      asString(input.liveRegion, DEFAULT_SETTINGS.liveRegion).trim() || DEFAULT_SETTINGS.liveRegion,
    liveWorkspaceId: asString(input.liveWorkspaceId, DEFAULT_SETTINGS.liveWorkspaceId).trim(),
    liveVideoEnabled: asBoolean(input.liveVideoEnabled, DEFAULT_SETTINGS.liveVideoEnabled),
    liveSpeakReplies: asBoolean(input.liveSpeakReplies, DEFAULT_SETTINGS.liveSpeakReplies),
    liveFps: asPositiveInt(input.liveFps, DEFAULT_SETTINGS.liveFps),
    policy,
    contentProtection: asBoolean(input.contentProtection, DEFAULT_SETTINGS.contentProtection),
    onboardingComplete: asBoolean(input.onboardingComplete, DEFAULT_SETTINGS.onboardingComplete),
  };
}

export function validateSettings(settings: AppSettings): string | null {
  if (!POLICY_MODES.has(settings.policy)) {
    return `unsupported policy: ${settings.policy}`;
  }
  if (settings.liveProvider.length > 64 || settings.liveWorkspaceId.length > 128) {
    return 'realtime provider settings are too long';
  }
  if (!Number.isFinite(settings.liveFps) || settings.liveFps <= 0 || settings.liveFps > 60) {
    return 'liveFps must be between 0 and 60';
  }
  if (settings.liveProvider === 'qwen' && !settings.liveWorkspaceId.trim()) {
    return 'Qwen-Omni-Realtime requires a Workspace ID (starts with ws-).';
  }
  return null;
}
