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

export type AgentProvider = 'minimax' | 'deepseek' | 'qwen' | 'claude';

export type SpeechProvider = 'minimax' | 'deepseek' | 'qwen';

export type QwenReasoningEffort = 'low' | 'medium' | 'xhigh';

export type ClaudeEffort = 'low' | 'medium' | 'high' | 'xhigh' | 'max';

export interface AppSettings {
  version: 1;
  voiceMode: VoiceMode;
  agentProvider: AgentProvider;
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
  deepseekBaseUrl: string;
  deepseekModel: string;
  deepseekTtsVoice: string;
  qwenModel: string;
  qwenReasoningEffort: QwenReasoningEffort;
  qwenAsrModel: string;
  qwenTtsModel: string;
  qwenTtsVoice: string;
  claudeBaseUrl: string;
  claudeModel: string;
  claudeEffort: ClaudeEffort;
  speechProvider: SpeechProvider;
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
  deepseekApiKeyConfigured: boolean;
  qwenApiKeyConfigured: boolean;
  claudeApiKeyConfigured: boolean;
  dataDir?: string;
}

export interface SaveSecretUpdate {
  /** A non-empty string replaces the stored key; null removes it. */
  liveApiKey?: string | null;
  plannerApiKey?: string | null;
  deepseekApiKey?: string | null;
  qwenApiKey?: string | null;
  claudeApiKey?: string | null;
}

export const DEFAULT_SETTINGS: AppSettings = {
  version: 1,
  voiceMode: 'agent',
  agentProvider: 'minimax',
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
  deepseekBaseUrl: 'https://api.deepseek.com',
  deepseekModel: 'deepseek-flash',
  deepseekTtsVoice: 'stella',
  qwenModel: 'qwen3.8-max',
  qwenReasoningEffort: 'medium',
  qwenAsrModel: 'qwen-audio-3.1-asr-flash',
  qwenTtsModel: 'qwen-audio-3.1-tts-plus',
  qwenTtsVoice: 'longanhuan_v3.1',
  claudeBaseUrl: 'https://api.anthropic.com',
  claudeModel: 'claude-opus-5-6',
  claudeEffort: 'medium',
  speechProvider: 'minimax',
  policy: 'review',
  contentProtection: true,
  actionFeedback: 'auto',
  onboardingComplete: false,
  language: 'system',
};

const POLICY_MODES = new Set<PolicyMode>(['dry-run', 'review', 'auto']);
const ACTION_FEEDBACK_MODES = new Set<ActionFeedbackMode>(['auto', 'full', 'subtle', 'off']);
const VOICE_MODES = new Set<VoiceMode>(['agent', 'realtime']);
const AGENT_PROVIDERS = new Set<AgentProvider>(['minimax', 'deepseek', 'qwen', 'claude']);
const SPEECH_PROVIDERS = new Set<SpeechProvider>(['minimax', 'deepseek', 'qwen']);
const QWEN_REASONING_EFFORTS = new Set<QwenReasoningEffort>(['low', 'medium', 'xhigh']);
const CLAUDE_EFFORTS = new Set<ClaudeEffort>(['low', 'medium', 'high', 'xhigh', 'max']);
const QWEN_WORKSPACE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9-]*$/;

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

export function normalizeQwenReasoningEffort(value: unknown): QwenReasoningEffort {
  if (typeof value !== 'string') {
    return DEFAULT_SETTINGS.qwenReasoningEffort;
  }
  const normalized = value.trim().toLowerCase();
  if (normalized === 'high' || normalized === 'max') {
    return 'xhigh';
  }
  return QWEN_REASONING_EFFORTS.has(normalized as QwenReasoningEffort)
    ? (normalized as QwenReasoningEffort)
    : DEFAULT_SETTINGS.qwenReasoningEffort;
}

export function normalizeClaudeEffort(value: unknown): ClaudeEffort {
  if (typeof value !== 'string') {
    return DEFAULT_SETTINGS.claudeEffort;
  }
  const normalized = value.trim().toLowerCase();
  return CLAUDE_EFFORTS.has(normalized as ClaudeEffort)
    ? (normalized as ClaudeEffort)
    : DEFAULT_SETTINGS.claudeEffort;
}

export function normalizeSpeechProvider(value: unknown): SpeechProvider {
  if (typeof value !== 'string') {
    return DEFAULT_SETTINGS.speechProvider;
  }
  const normalized = value.trim().toLowerCase();
  return SPEECH_PROVIDERS.has(normalized as SpeechProvider)
    ? (normalized as SpeechProvider)
    : DEFAULT_SETTINGS.speechProvider;
}

export function effectiveSpeechProvider(
  settings: Pick<AppSettings, 'agentProvider' | 'speechProvider'>,
): SpeechProvider {
  if (settings.agentProvider === 'claude') {
    return normalizeSpeechProvider(settings.speechProvider);
  }
  switch (settings.agentProvider) {
    case 'qwen':
      return 'qwen';
    case 'deepseek':
      return 'deepseek';
    default:
      return 'minimax';
  }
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
  const agentProvider = AGENT_PROVIDERS.has(input.agentProvider as AgentProvider)
    ? (input.agentProvider as AgentProvider)
    : DEFAULT_SETTINGS.agentProvider;
  const language = isLanguageSetting(input.language)
    ? input.language
    : DEFAULT_SETTINGS.language;

  return {
    version: 1,
    voiceMode,
    agentProvider,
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
    deepseekBaseUrl:
      asString(input.deepseekBaseUrl, DEFAULT_SETTINGS.deepseekBaseUrl).trim() ||
      DEFAULT_SETTINGS.deepseekBaseUrl,
    deepseekModel: asString(input.deepseekModel, DEFAULT_SETTINGS.deepseekModel).trim(),
    deepseekTtsVoice: asString(input.deepseekTtsVoice, DEFAULT_SETTINGS.deepseekTtsVoice).trim(),
    qwenModel: asString(input.qwenModel, DEFAULT_SETTINGS.qwenModel).trim() || DEFAULT_SETTINGS.qwenModel,
    qwenReasoningEffort: normalizeQwenReasoningEffort(input.qwenReasoningEffort),
    qwenAsrModel:
      asString(input.qwenAsrModel, DEFAULT_SETTINGS.qwenAsrModel).trim() ||
      DEFAULT_SETTINGS.qwenAsrModel,
    qwenTtsModel:
      asString(input.qwenTtsModel, DEFAULT_SETTINGS.qwenTtsModel).trim() ||
      DEFAULT_SETTINGS.qwenTtsModel,
    qwenTtsVoice:
      asString(input.qwenTtsVoice, DEFAULT_SETTINGS.qwenTtsVoice).trim() ||
      DEFAULT_SETTINGS.qwenTtsVoice,
    claudeBaseUrl:
      asString(input.claudeBaseUrl, DEFAULT_SETTINGS.claudeBaseUrl).trim() ||
      DEFAULT_SETTINGS.claudeBaseUrl,
    claudeModel:
      asString(input.claudeModel, DEFAULT_SETTINGS.claudeModel).trim() ||
      DEFAULT_SETTINGS.claudeModel,
    claudeEffort: normalizeClaudeEffort(input.claudeEffort),
    speechProvider: normalizeSpeechProvider(input.speechProvider),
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
  if (
    settings.plannerBaseUrl.length > 512 ||
    settings.plannerModel.length > 128 ||
    settings.ttsVoice.length > 128 ||
    settings.deepseekBaseUrl.length > 512 ||
    settings.deepseekModel.length > 128 ||
    settings.deepseekTtsVoice.length > 128 ||
    settings.qwenModel.length > 128 ||
    settings.qwenAsrModel.length > 128 ||
    settings.qwenTtsModel.length > 128 ||
    settings.qwenTtsVoice.length > 128 ||
    settings.claudeBaseUrl.length > 512 ||
    settings.claudeModel.length > 128
  ) {
    return translate(locale, 'settings.error.providerSettingsTooLong');
  }
  if (!Number.isFinite(settings.liveFps) || settings.liveFps <= 0 || settings.liveFps > 60) {
    return translate(locale, 'settings.error.liveFpsRange');
  }
  try {
    const claudeUrl = new URL(settings.claudeBaseUrl);
    if (
      (claudeUrl.protocol !== 'http:' && claudeUrl.protocol !== 'https:') ||
      !claudeUrl.host
    ) {
      return translate(locale, 'settings.error.claudeBaseUrlInvalid');
    }
  } catch {
    return translate(locale, 'settings.error.claudeBaseUrlInvalid');
  }
  const agentUsesQwen =
    settings.voiceMode === 'agent' &&
    (settings.agentProvider === 'qwen' ||
      (settings.agentProvider === 'claude' && normalizeSpeechProvider(settings.speechProvider) === 'qwen'));
  if (settings.voiceMode === 'realtime') {
    if (!settings.liveProvider.trim()) {
      return translate(locale, 'settings.error.realtimeProviderRequired');
    }
  }
  const usesQwenWorkspace =
    agentUsesQwen || (settings.voiceMode === 'realtime' && settings.liveProvider === 'qwen');
  if (usesQwenWorkspace) {
    const workspaceId = settings.liveWorkspaceId.trim();
    if (!workspaceId) {
      return translate(locale, 'settings.error.qwenWorkspaceRequired');
    }
    if (!QWEN_WORKSPACE_PATTERN.test(workspaceId)) {
      return translate(locale, 'settings.error.qwenWorkspaceInvalid');
    }
  }
  return null;
}
