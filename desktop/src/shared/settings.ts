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
  liveProvider: string;
  liveModel: string;
  liveRegion: string;
  liveWorkspaceId: string;
  liveVideoEnabled: boolean;
  liveOutputAudio: boolean;
  liveFps: number;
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
  liveApiKeyConfigured: boolean;
  dataDir?: string;
}

export interface SaveSecretUpdate {
  /** A non-empty string replaces the stored key; null removes it. */
  apiKey?: string | null;
  /** Optional live-provider API key (same set/clear semantics as apiKey). */
  liveApiKey?: string | null;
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
  liveProvider: '',
  liveModel: '',
  liveRegion: 'cn-beijing',
  liveWorkspaceId: '',
  liveVideoEnabled: false,
  liveOutputAudio: false,
  liveFps: 1,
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
    liveProvider: asString(input.liveProvider, DEFAULT_SETTINGS.liveProvider).trim().toLowerCase(),
    liveModel: asString(input.liveModel, DEFAULT_SETTINGS.liveModel).trim(),
    liveRegion: asString(input.liveRegion, DEFAULT_SETTINGS.liveRegion).trim() || DEFAULT_SETTINGS.liveRegion,
    liveWorkspaceId: asString(input.liveWorkspaceId, DEFAULT_SETTINGS.liveWorkspaceId).trim(),
    liveVideoEnabled: asBoolean(input.liveVideoEnabled, DEFAULT_SETTINGS.liveVideoEnabled),
    liveOutputAudio: asBoolean(input.liveOutputAudio, DEFAULT_SETTINGS.liveOutputAudio),
    liveFps: asPositiveInt(input.liveFps, DEFAULT_SETTINGS.liveFps),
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
  if (settings.liveProvider.length > 64 || settings.liveWorkspaceId.length > 128) {
    return 'live provider settings are too long';
  }
  if (!Number.isFinite(settings.liveFps) || settings.liveFps <= 0 || settings.liveFps > 60) {
    return 'liveFps must be between 0 and 60';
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

function parseIPv4(host: string): number[] | null {
  const parts = host.split('.');
  if (parts.length !== 4) {
    return null;
  }
  const octets: number[] = [];
  for (const part of parts) {
    if (!/^(0|[1-9]\d{0,2})$/.test(part)) {
      return null;
    }
    const value = Number(part);
    if (value > 255) {
      return null;
    }
    octets.push(value);
  }
  return octets;
}

function isPrivateIPv4([a, b, c, d]: number[]): boolean {
  return (
    (a === 0 && b === 0 && c === 0 && d === 0) ||
    a === 10 ||
    a === 127 ||
    (a === 100 && b >= 64 && b <= 127) ||
    (a === 169 && b === 254) ||
    (a === 172 && b >= 16 && b <= 31) ||
    (a === 192 && b === 168)
  );
}

function parseIPv6(host: string): number[] | null {
  let value = host.trim().toLowerCase();
  if (value.startsWith('[') && value.endsWith(']')) {
    value = value.slice(1, -1);
  }
  const zone = value.indexOf('%');
  if (zone >= 0) {
    value = value.slice(0, zone);
  }
  if (!value.includes(':')) {
    return null;
  }
  const lastColon = value.lastIndexOf(':');
  const tail = value.slice(lastColon + 1);
  if (tail.includes('.')) {
    const octets = parseIPv4(tail);
    if (!octets) {
      return null;
    }
    const high = ((octets[0] << 8) | octets[1]).toString(16);
    const low = ((octets[2] << 8) | octets[3]).toString(16);
    value = `${value.slice(0, lastColon + 1)}${high}:${low}`;
  }
  const firstDouble = value.indexOf('::');
  if (firstDouble >= 0 && value.indexOf('::', firstDouble + 1) >= 0) {
    return null;
  }
  let groups: string[];
  if (firstDouble >= 0) {
    const left = value.slice(0, firstDouble);
    const right = value.slice(firstDouble + 2);
    const leftGroups = left ? left.split(':') : [];
    const rightGroups = right ? right.split(':') : [];
    const missing = 8 - leftGroups.length - rightGroups.length;
    if (missing < 1) {
      return null;
    }
    groups = [...leftGroups, ...Array<string>(missing).fill('0'), ...rightGroups];
  } else {
    groups = value.split(':');
    if (groups.length !== 8) {
      return null;
    }
  }
  const hextets: number[] = [];
  for (const group of groups) {
    if (!/^[0-9a-f]{1,4}$/.test(group)) {
      return null;
    }
    hextets.push(parseInt(group, 16));
  }
  return hextets;
}

function isPrivateIPv6(hextets: number[]): boolean {
  if (hextets.length !== 8) {
    return false;
  }
  if (hextets.slice(0, 7).every((part) => part === 0) && hextets[7] === 1) {
    return true;
  }
  if ((hextets[0] & 0xfe00) === 0xfc00) {
    return true;
  }
  if ((hextets[0] & 0xffc0) === 0xfe80) {
    return true;
  }
  if (hextets.slice(0, 5).every((part) => part === 0) && hextets[5] === 0xffff) {
    const mapped = [hextets[6] >> 8, hextets[6] & 0xff, hextets[7] >> 8, hextets[7] & 0xff];
    return isPrivateIPv4(mapped);
  }
  return false;
}

function isLocalHostname(hostname: string): boolean {
  let host = hostname.trim().toLowerCase();
  if (host.endsWith('.')) {
    host = host.slice(0, -1);
  }
  if (host.includes(':')) {
    const hextets = parseIPv6(host);
    return hextets !== null && isPrivateIPv6(hextets);
  }
  const octets = parseIPv4(host);
  if (octets) {
    return isPrivateIPv4(octets);
  }
  return host === 'localhost' || host.endsWith('.localhost') || host.endsWith('.local');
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
