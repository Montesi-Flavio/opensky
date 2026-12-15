export type ModelProvider = 'mock' | 'openai-compatible' | 'anthropic-compatible';
export type SttProvider = 'auto' | 'mock' | 'local-whisper' | 'openai-compatible';
export type PolicyMode = 'dry-run' | 'review' | 'auto';
export type AuthScheme = 'x-api-key' | 'bearer';

export interface AppSettings {
  version: 1;
  provider: ModelProvider;
  baseUrl: string;
  model: string;
  authScheme: AuthScheme;
  anthropicVersion: string;
  maxTokens: number;
  sttProvider: SttProvider;
  sttBaseUrl: string;
  sttModel: string;
  sttLanguage: string;
  policy: PolicyMode;
  autoSubmitVoice: boolean;
  pttEnabled: boolean;
  contentProtection: boolean;
  onboardingComplete: boolean;
}

export type SettingsSaveStage = 'saving' | 'restarting' | 'ready' | 'error';

export interface SettingsSaveProgress {
  stage: SettingsSaveStage;
  message?: string;
}

export interface WhisperStatus {
  available: boolean;
  binary?: string;
  model?: string;
}

export interface SettingsSnapshot {
  settings: AppSettings;
  whisper: WhisperStatus;
  apiKeyConfigured: boolean;
  dataDir?: string;
}

export interface SaveSecretUpdate {
  /** A non-empty string replaces the stored key; null removes it. */
  apiKey?: string | null;
}

export const DEFAULT_SETTINGS: AppSettings = {
  version: 1,
  provider: 'mock',
  baseUrl: '',
  model: '',
  authScheme: 'x-api-key',
  anthropicVersion: '2023-06-01',
  maxTokens: 8192,
  sttProvider: 'auto',
  sttBaseUrl: '',
  sttModel: '',
  sttLanguage: '',
  policy: 'review',
  autoSubmitVoice: true,
  pttEnabled: true,
  contentProtection: true,
  onboardingComplete: false,
};

const MODEL_PROVIDERS = new Set<ModelProvider>(['mock', 'openai-compatible', 'anthropic-compatible']);
const STT_PROVIDERS = new Set<SttProvider>(['auto', 'mock', 'local-whisper', 'openai-compatible']);
const POLICY_MODES = new Set<PolicyMode>(['dry-run', 'review', 'auto']);
const AUTH_SCHEMES = new Set<AuthScheme>(['x-api-key', 'bearer']);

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
  const provider = MODEL_PROVIDERS.has(input.provider as ModelProvider)
    ? (input.provider as ModelProvider)
    : DEFAULT_SETTINGS.provider;
  const sttProvider = STT_PROVIDERS.has(input.sttProvider as SttProvider)
    ? (input.sttProvider as SttProvider)
    : DEFAULT_SETTINGS.sttProvider;
  const policy = POLICY_MODES.has(input.policy as PolicyMode)
    ? (input.policy as PolicyMode)
    : DEFAULT_SETTINGS.policy;
  const authScheme = AUTH_SCHEMES.has(input.authScheme as AuthScheme)
    ? (input.authScheme as AuthScheme)
    : DEFAULT_SETTINGS.authScheme;

  return {
    version: 1,
    provider,
    baseUrl: asString(input.baseUrl, DEFAULT_SETTINGS.baseUrl).trim(),
    model: asString(input.model, DEFAULT_SETTINGS.model).trim(),
    authScheme,
    anthropicVersion:
      asString(input.anthropicVersion, DEFAULT_SETTINGS.anthropicVersion).trim() ||
      DEFAULT_SETTINGS.anthropicVersion,
    maxTokens: asPositiveInt(input.maxTokens, DEFAULT_SETTINGS.maxTokens),
    sttProvider,
    sttBaseUrl: asString(input.sttBaseUrl, DEFAULT_SETTINGS.sttBaseUrl).trim(),
    sttModel: asString(input.sttModel, DEFAULT_SETTINGS.sttModel).trim(),
    sttLanguage: asString(input.sttLanguage, DEFAULT_SETTINGS.sttLanguage).trim(),
    policy,
    autoSubmitVoice: asBoolean(input.autoSubmitVoice, DEFAULT_SETTINGS.autoSubmitVoice),
    pttEnabled: asBoolean(input.pttEnabled, DEFAULT_SETTINGS.pttEnabled),
    contentProtection: asBoolean(input.contentProtection, DEFAULT_SETTINGS.contentProtection),
    onboardingComplete: asBoolean(input.onboardingComplete, DEFAULT_SETTINGS.onboardingComplete),
  };
}

export function validateSettings(settings: AppSettings): string | null {
  if (!MODEL_PROVIDERS.has(settings.provider)) {
    return `unsupported provider: ${settings.provider}`;
  }
  if (!STT_PROVIDERS.has(settings.sttProvider)) {
    return `unsupported STT provider: ${settings.sttProvider}`;
  }
  if (!POLICY_MODES.has(settings.policy)) {
    return `unsupported policy: ${settings.policy}`;
  }
  if (!AUTH_SCHEMES.has(settings.authScheme)) {
    return `unsupported auth scheme: ${settings.authScheme}`;
  }
  if (!settings.anthropicVersion.trim()) {
    return 'anthropicVersion must not be empty';
  }
  if (!Number.isInteger(settings.maxTokens) || settings.maxTokens <= 0) {
    return 'maxTokens must be a positive integer';
  }
  if (
    (settings.provider === 'openai-compatible' || settings.provider === 'anthropic-compatible') &&
    (!settings.baseUrl.trim() || !settings.model.trim())
  ) {
    return 'provider requires base URL and model';
  }
  if (
    settings.sttProvider === 'openai-compatible' &&
    (!settings.sttBaseUrl.trim() || !settings.sttModel.trim())
  ) {
    return 'openai-compatible STT requires base URL and model';
  }
  return null;
}

function isLocalHostname(hostname: string): boolean {
  const host = hostname.trim().toLowerCase();
  return host === 'localhost' || host === '127.0.0.1' || host === '::1' || host === '[::1]' || host === '0.0.0.0';
}

export function isLocalEndpoint(baseUrl: string): boolean {
  try {
    return isLocalHostname(new URL(baseUrl.trim()).hostname);
  } catch {
    return false;
  }
}

/**
 * Generic protocol/base-URL/key sanity checks used before saving and testing a
 * model connection. No vendor presets or vendor-specific defaults are applied.
 */
export function modelConnectionError(
  provider: ModelProvider,
  baseUrl: string,
  hasApiKey: boolean,
): string | null {
  if (provider === 'mock') {
    return null;
  }
  const raw = baseUrl.trim();
  if (!raw) {
    return 'Base URL is required.';
  }
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    return 'Base URL must be a valid URL.';
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return 'Base URL must start with http:// or https://.';
  }
  if (
    provider === 'openai-compatible' &&
    /\/anthropic\/?$/i.test(parsed.pathname.replace(/\/+$/, ''))
  ) {
    return 'This Base URL ends with /anthropic. Switch Protocol to Anthropic-compatible, or use the OpenAI-compatible Base URL.';
  }
  if (!hasApiKey && !isLocalHostname(parsed.hostname)) {
    return 'Enter an API key to continue.';
  }
  return null;
}
