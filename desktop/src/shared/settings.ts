import {
  isLanguageSetting,
  translate,
  type LanguageSetting,
  type Locale,
} from './i18n';

export type { LanguageSetting } from './i18n';

export type PolicyMode = 'dry-run' | 'review' | 'auto';

export type ActionFeedbackMode = 'auto' | 'full' | 'subtle' | 'off';

export type VoiceMode = 'agent' | 'realtime';

export interface AppSettings {
  version: 1;
  voiceMode: VoiceMode;
  liveProvider: string;
  liveModel: string;
  liveRegion: string;
  liveWorkspaceId: string;
  liveInputDeviceId: string;
  liveVideoEnabled: boolean;
  liveSpeakReplies: boolean;
  liveFps: number;
  plannerBaseUrl: string;
  plannerModel: string;
  ttsVoice: string;
  policy: PolicyMode;
  contentProtection: boolean;
  actionFeedback: ActionFeedbackMode;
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
  plannerApiKeyConfigured: boolean;
  dataDir?: string;
}

export interface SaveSecretUpdate {
  /** A non-empty string replaces the stored key; null removes it. */
  liveApiKey?: string | null;
  plannerApiKey?: string | null;
}

export const DEFAULT_SETTINGS: AppSettings = {
  version: 1,
  voiceMode: 'agent',
  liveProvider: '',
  liveModel: '',
  liveRegion: 'cn-beijing',
  liveWorkspaceId: '',
  liveInputDeviceId: '',
  liveVideoEnabled: true,
  liveSpeakReplies: true,
  liveFps: 1,
  plannerBaseUrl: 'https://api.minimaxi.com/v1',
  plannerModel: 'MiniMax-M4',
  ttsVoice: 'English_Graceful_Lady',
  policy: 'review',
  contentProtection: true,
  actionFeedback: 'auto',
  onboardingComplete: false,
  language: 'system',
};

const POLICY_MODES = new Set<PolicyMode>(['dry-run', 'review', 'auto']);
const ACTION_FEEDBACK_MODES = new Set<ActionFeedbackMode>(['auto', 'full', 'subtle', 'off']);
const VOICE_MODES = new Set<VoiceMode>(['agent', 'realtime']);

export const ACTION_FEEDBACK_ARG_PREFIX = '--icode-dive-action-feedback=';

export function parseActionFeedback(value: unknown): ActionFeedbackMode | null {
  if (typeof value !== 'string') {
    return null;
  }
  const normalized = value.trim();
  return ACTION_FEEDBACK_MODES.has(normalized as ActionFeedbackMode)
    ? (normalized as ActionFeedbackMode)
    : null;
}

export function normalizeActionFeedback(
  value: unknown,
  fallback: ActionFeedbackMode = 'auto',
): ActionFeedbackMode {
  return parseActionFeedback(value) ?? fallback;
}

export function actionFeedbackArgValue(mode: ActionFeedbackMode): string {
  return `${ACTION_FEEDBACK_ARG_PREFIX}${mode}`;
}

export function actionFeedbackFromArgv(argv: readonly string[]): ActionFeedbackMode | null {
  for (const arg of argv) {
    if (arg.startsWith(ACTION_FEEDBACK_ARG_PREFIX)) {
      return parseActionFeedback(arg.slice(ACTION_FEEDBACK_ARG_PREFIX.length));
    }
  }
  return null;
}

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
  const voiceMode = VOICE_MODES.has(input.voiceMode as VoiceMode)
    ? (input.voiceMode as VoiceMode)
    : DEFAULT_SETTINGS.voiceMode;
  const language = isLanguageSetting(input.language)
    ? input.language
    : DEFAULT_SETTINGS.language;

  return {
    version: 1,
    voiceMode,
    liveProvider: asString(input.liveProvider, DEFAULT_SETTINGS.liveProvider).trim().toLowerCase(),
    liveModel: asString(input.liveModel, DEFAULT_SETTINGS.liveModel).trim(),
    liveRegion:
      asString(input.liveRegion, DEFAULT_SETTINGS.liveRegion).trim() || DEFAULT_SETTINGS.liveRegion,
    liveWorkspaceId: asString(input.liveWorkspaceId, DEFAULT_SETTINGS.liveWorkspaceId).trim(),
    liveInputDeviceId: asString(input.liveInputDeviceId, DEFAULT_SETTINGS.liveInputDeviceId).trim(),
    liveVideoEnabled: asBoolean(input.liveVideoEnabled, DEFAULT_SETTINGS.liveVideoEnabled),
    liveSpeakReplies: asBoolean(input.liveSpeakReplies, DEFAULT_SETTINGS.liveSpeakReplies),
    liveFps: asPositiveInt(input.liveFps, DEFAULT_SETTINGS.liveFps),
    plannerBaseUrl:
      asString(input.plannerBaseUrl, DEFAULT_SETTINGS.plannerBaseUrl).trim() ||
      DEFAULT_SETTINGS.plannerBaseUrl,
    plannerModel: asString(input.plannerModel, DEFAULT_SETTINGS.plannerModel).trim(),
    ttsVoice: asString(input.ttsVoice, DEFAULT_SETTINGS.ttsVoice).trim(),
    policy,
    contentProtection: asBoolean(input.contentProtection, DEFAULT_SETTINGS.contentProtection),
    actionFeedback: normalizeActionFeedback(input.actionFeedback, DEFAULT_SETTINGS.actionFeedback),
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
  if (settings.plannerBaseUrl.length > 512 || settings.plannerModel.length > 128 || settings.ttsVoice.length > 128) {
    return translate(locale, 'settings.error.providerSettingsTooLong');
  }
  if (!Number.isFinite(settings.liveFps) || settings.liveFps <= 0 || settings.liveFps > 60) {
    return translate(locale, 'settings.error.liveFpsRange');
  }
  if (settings.voiceMode === 'realtime') {
    if (!settings.liveProvider.trim()) {
      return translate(locale, 'settings.error.realtimeProviderRequired');
    }
    if (settings.liveProvider === 'qwen' && !settings.liveWorkspaceId.trim()) {
      return translate(locale, 'settings.error.qwenWorkspaceRequired');
    }
  }
  return null;
}
