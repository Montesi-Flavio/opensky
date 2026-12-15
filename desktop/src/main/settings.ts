import fs from 'node:fs';
import path from 'node:path';
import {
  DEFAULT_SETTINGS,
  normalizeSettings,
  validateSettings,
  type AppSettings,
  type SettingsSnapshot,
  type WhisperStatus,
} from '../shared/settings';
import type { WhisperPaths } from './platform';

export function loadSettingsFile(filePath: string): AppSettings {
  try {
    return normalizeSettings(JSON.parse(fs.readFileSync(filePath, 'utf8')));
  } catch {
    return { ...DEFAULT_SETTINGS };
  }
}

export function saveSettingsFile(filePath: string, settings: AppSettings): void {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const temp = `${filePath}.tmp`;
  fs.writeFileSync(temp, `${JSON.stringify(settings, null, 2)}\n`, 'utf8');
  fs.renameSync(temp, filePath);
}

function envString(env: NodeJS.ProcessEnv, name: string): string | undefined {
  const value = env[name];
  if (typeof value !== 'string') {
    return undefined;
  }
  const trimmed = value.trim();
  return trimmed ? trimmed : undefined;
}

function envInt(env: NodeJS.ProcessEnv, name: string): number | undefined {
  const raw = envString(env, name);
  if (!raw) return undefined;
  const parsed = Number.parseInt(raw, 10);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

export function resolveEffectiveSettings(
  settings: AppSettings,
  env: NodeJS.ProcessEnv,
  whisper: WhisperStatus,
): { effective: AppSettings; envOverrides: string[] } {
  const effective: AppSettings = { ...settings };
  const overrides: string[] = [];
  const useEnv = (name: string): string | undefined => {
    const value = envString(env, name);
    if (value !== undefined) {
      overrides.push(name);
    }
    return value;
  };

  const provider = useEnv('ICODE_DIVE_PROVIDER');
  if (provider && ['mock', 'openai-compatible', 'anthropic-compatible'].includes(provider)) {
    effective.provider = provider as AppSettings['provider'];
  }
  const baseUrl = useEnv('ICODE_DIVE_BASE_URL');
  if (baseUrl !== undefined) effective.baseUrl = baseUrl;
  const model = useEnv('ICODE_DIVE_MODEL');
  if (model !== undefined) effective.model = model;
  const apiKeyEnv = useEnv('ICODE_DIVE_API_KEY_ENV');
  if (apiKeyEnv !== undefined) effective.apiKeyEnv = apiKeyEnv;
  const authScheme = useEnv('ICODE_DIVE_AUTH_SCHEME');
  if (authScheme && ['x-api-key', 'bearer'].includes(authScheme.toLowerCase())) {
    effective.authScheme = authScheme.toLowerCase() as AppSettings['authScheme'];
  }
  const anthropicVersion = useEnv('ICODE_DIVE_ANTHROPIC_VERSION');
  if (anthropicVersion !== undefined) effective.anthropicVersion = anthropicVersion;
  const maxTokens = envInt(env, 'ICODE_DIVE_MAX_TOKENS');
  if (maxTokens !== undefined) {
    effective.maxTokens = maxTokens;
    overrides.push('ICODE_DIVE_MAX_TOKENS');
  }
  const sttProviderEnv = useEnv('ICODE_DIVE_STT_PROVIDER');
  if (sttProviderEnv && ['auto', 'mock', 'local-whisper', 'openai-compatible'].includes(sttProviderEnv)) {
    effective.sttProvider = sttProviderEnv as AppSettings['sttProvider'];
  }
  const sttBaseUrl = useEnv('ICODE_DIVE_STT_BASE_URL');
  if (sttBaseUrl !== undefined) effective.sttBaseUrl = sttBaseUrl;
  const sttModel = useEnv('ICODE_DIVE_STT_MODEL');
  if (sttModel !== undefined) effective.sttModel = sttModel;
  const sttLanguage = useEnv('ICODE_DIVE_STT_LANGUAGE');
  if (sttLanguage !== undefined) effective.sttLanguage = sttLanguage;
  const policy = useEnv('ICODE_DIVE_POLICY');
  if (policy && ['dry-run', 'review', 'auto'].includes(policy)) {
    effective.policy = policy as AppSettings['policy'];
  }
  const pttEnv = envString(env, 'ICODE_DIVE_PTT');
  if (pttEnv !== undefined) {
    effective.pttEnabled = pttEnv.toLowerCase() !== 'off';
    overrides.push('ICODE_DIVE_PTT');
  }
  const disableCaptureEnv = envString(env, 'ICODE_DIVE_DISABLE_CONTENT_PROTECTION');
  if (disableCaptureEnv !== undefined) {
    effective.contentProtection = disableCaptureEnv !== '1';
    overrides.push('ICODE_DIVE_DISABLE_CONTENT_PROTECTION');
  }

  if (effective.sttProvider === 'auto') {
    effective.sttProvider = whisper.available ? 'local-whisper' : 'mock';
  }
  return { effective, envOverrides: overrides };
}

export function buildSettingsSnapshot(
  settings: AppSettings,
  env: NodeJS.ProcessEnv,
  whisperPaths: WhisperPaths | null,
): SettingsSnapshot {
  const whisper: WhisperStatus = whisperPaths
    ? { available: true, binary: whisperPaths.binary, model: whisperPaths.model }
    : { available: false };
  const { effective, envOverrides } = resolveEffectiveSettings(settings, env, whisper);
  return { settings, effective, envOverrides, whisper };
}

export function validateRawSettings(raw: unknown): AppSettings {
  const settings = normalizeSettings(raw);
  const error = validateSettings(settings);
  if (error) {
    throw new Error(error);
  }
  return settings;
}

export function buildSidecarArgs(options: {
  settings: AppSettings;
  env: NodeJS.ProcessEnv;
  dataDir: string;
  whisperPaths: WhisperPaths | null;
  platform: string;
}): string[] {
  const whisper: WhisperStatus = options.whisperPaths
    ? { available: true, binary: options.whisperPaths.binary, model: options.whisperPaths.model }
    : { available: false };
  const { effective } = resolveEffectiveSettings(options.settings, options.env, whisper);
  const args = [
    '--provider',
    effective.provider,
    '--policy',
    effective.policy,
    '--data-dir',
    options.dataDir,
    '--bridge',
    options.env.ICODE_DIVE_BRIDGE || 'auto',
    '--api-key-env',
    effective.apiKeyEnv,
    '--auth-scheme',
    effective.authScheme,
    '--anthropic-version',
    effective.anthropicVersion,
    '--max-tokens',
    String(effective.maxTokens),
  ];
  if (effective.baseUrl) {
    args.push('--base-url', effective.baseUrl);
  }
  if (effective.model) {
    args.push('--model', effective.model);
  }
  if (effective.pttEnabled && options.platform === 'win32') {
    args.push('--ptt');
  }
  args.push('--stt-provider', effective.sttProvider);
  if (effective.sttProvider === 'local-whisper' && options.whisperPaths) {
    args.push('--whisper-bin', options.whisperPaths.binary, '--whisper-model', options.whisperPaths.model);
  }
  if (effective.sttProvider === 'openai-compatible') {
    if (effective.sttBaseUrl) args.push('--stt-base-url', effective.sttBaseUrl);
    if (effective.sttModel) args.push('--stt-model', effective.sttModel);
  }
  if (effective.sttLanguage) {
    args.push('--stt-language', effective.sttLanguage);
  }
  return args;
}
