import fs from 'node:fs';
import path from 'node:path';
import {
  DEFAULT_SETTINGS,
  normalizeSettings,
  validateSettings,
  type AppSettings,
  type SettingsSnapshot,
  type SttProvider,
  type WhisperStatus,
} from '../shared/settings';
import type { WhisperPaths } from './platform';

export function loadSettingsFile(filePath: string): AppSettings {
  try {
    const raw = JSON.parse(fs.readFileSync(filePath, 'utf8')) as unknown;
    const settings = normalizeSettings(raw);
    // Older builds could store an apiKeyEnv field (and in the worst case a
    // pasted API key). Drop it from disk on load so it never lingers there.
    if (raw && typeof raw === 'object' && 'apiKeyEnv' in raw) {
      try {
        saveSettingsFile(filePath, settings);
      } catch {
        // Best-effort scrub; the field is already ignored in memory.
      }
    }
    return settings;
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

export function buildSettingsSnapshot(
  settings: AppSettings,
  whisperPaths: WhisperPaths | null,
  apiKeyConfigured: boolean,
  liveApiKeyConfigured = false,
): SettingsSnapshot {
  const whisper: WhisperStatus = whisperPaths
    ? { available: true, binary: whisperPaths.binary, model: whisperPaths.model }
    : { available: false };
  return { settings, whisper, apiKeyConfigured, liveApiKeyConfigured };
}

export function validateRawSettings(raw: unknown): AppSettings {
  // normalizeSettings swaps an unusable number for the default, which suits an old
  // settings file but would silently change what the user just typed. A value past
  // the safe integer range is also one the sidecar cannot parse as a flag.
  const maxTokens = (raw as { maxTokens?: unknown } | null | undefined)?.maxTokens;
  if (maxTokens !== undefined && !(Number.isSafeInteger(maxTokens) && Number(maxTokens) > 0)) {
    throw new Error('maxTokens must be a positive integer');
  }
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

  // Test/release-smoke launch switch only; user configuration lives in Settings.
  const sttEnv = options.env.ICODE_DIVE_STT_PROVIDER?.trim().toLowerCase();
  const sttEnvValid =
    sttEnv && ['auto', 'mock', 'local-whisper', 'openai-compatible'].includes(sttEnv)
      ? (sttEnv as SttProvider)
      : undefined;
  let sttProvider = sttEnvValid ?? options.settings.sttProvider;
  if (sttProvider === 'auto') {
    sttProvider = whisper.available ? 'local-whisper' : 'mock';
  }

  const args = [
    '--provider',
    options.settings.provider,
    '--policy',
    options.settings.policy,
    '--data-dir',
    options.dataDir,
    '--bridge',
    options.env.ICODE_DIVE_BRIDGE || 'auto',
    // The API key is injected by the main process into the sidecar's private
    // environment from OS secure storage. There is no user-facing env option.
    '--api-key-env',
    'ICODE_DIVE_API_KEY',
    '--auth-scheme',
    options.settings.authScheme,
    '--anthropic-version',
    options.settings.anthropicVersion,
    '--max-tokens',
    String(options.settings.maxTokens),
  ];
  if (options.settings.baseUrl) {
    args.push('--base-url', options.settings.baseUrl);
  }
  if (options.settings.model) {
    args.push('--model', options.settings.model);
  }
  const pttDisabled = options.env.ICODE_DIVE_PTT?.trim().toLowerCase() === 'off';
  if (options.settings.pttEnabled && !pttDisabled && options.platform === 'win32') {
    args.push('--ptt');
  }
  args.push('--stt-provider', sttProvider);
  if (sttProvider === 'local-whisper' && options.whisperPaths) {
    args.push('--whisper-bin', options.whisperPaths.binary, '--whisper-model', options.whisperPaths.model);
  }
  if (sttProvider === 'openai-compatible') {
    if (options.settings.sttBaseUrl) args.push('--stt-base-url', options.settings.sttBaseUrl);
    if (options.settings.sttModel) args.push('--stt-model', options.settings.sttModel);
  }
  if (options.settings.sttLanguage) {
    args.push('--stt-language', options.settings.sttLanguage);
  }
  return args;
}
