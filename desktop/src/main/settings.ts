import fs from 'node:fs';
import path from 'node:path';
import {
  DEFAULT_SETTINGS,
  effectiveSpeechProvider,
  normalizeSettings,
  validateSettings,
  type AppSettings,
  type SettingsSnapshot,
} from '../shared/settings';
import type { Locale } from '../shared/i18n';

export function loadSettingsFile(filePath: string): AppSettings {
  try {
    const raw = JSON.parse(fs.readFileSync(filePath, 'utf8')) as unknown;
    const settings = normalizeSettings(raw);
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
  liveApiKeyConfigured = false,
  plannerApiKeyConfigured = false,
  deepseekApiKeyConfigured = false,
  qwenApiKeyConfigured = false,
  claudeApiKeyConfigured = false,
): SettingsSnapshot {
  return {
    settings,
    liveApiKeyConfigured,
    plannerApiKeyConfigured,
    deepseekApiKeyConfigured,
    qwenApiKeyConfigured,
    claudeApiKeyConfigured,
  };
}

export function validateRawSettings(raw: unknown, locale: Locale = 'en'): AppSettings {
  const settings = normalizeSettings(raw);
  const error = validateSettings(settings, locale);
  if (error) {
    throw new Error(error);
  }
  return settings;
}

export function buildSidecarArgs(options: {
  settings: AppSettings;
  env: NodeJS.ProcessEnv;
  dataDir: string;
}): string[] {
  const agentProvider = options.settings.agentProvider;
  const speechProvider = effectiveSpeechProvider(options.settings);
  const args = [
    '--policy',
    options.settings.policy,
    '--data-dir',
    options.dataDir,
    '--bridge',
    options.env.ICODE_DIVE_BRIDGE || 'auto',
    '--agent-provider',
    agentProvider,
    '--speech-provider',
    speechProvider,
    '--enable-mock-provider',
  ];
  const plannerBaseUrl = options.settings.plannerBaseUrl.trim();
  if (plannerBaseUrl) {
    args.push(
      '--planner-base-url',
      plannerBaseUrl,
      '--stt-base-url',
      plannerBaseUrl,
      '--tts-base-url',
      plannerBaseUrl,
    );
  }
  const plannerModel = options.settings.plannerModel.trim();
  if (plannerModel) {
    args.push('--planner-model', plannerModel);
  }
  const ttsVoice = options.settings.ttsVoice.trim();
  if (ttsVoice) {
    args.push('--tts-voice', ttsVoice);
  }
  const deepseekBaseUrl = options.settings.deepseekBaseUrl.trim();
  if (deepseekBaseUrl) {
    args.push('--deepseek-base-url', deepseekBaseUrl);
  }
  const deepseekModel = options.settings.deepseekModel.trim();
  if (deepseekModel) {
    args.push('--deepseek-model', deepseekModel);
  }
  const deepseekTtsVoice = options.settings.deepseekTtsVoice.trim();
  if (deepseekTtsVoice) {
    args.push('--deepseek-tts-voice', deepseekTtsVoice);
  }
  const qwenWorkspaceId = options.settings.liveWorkspaceId.trim();
  if (qwenWorkspaceId) {
    args.push('--qwen-workspace-id', qwenWorkspaceId);
  }
  const qwenRegion = options.settings.liveRegion.trim();
  if (qwenRegion) {
    args.push('--qwen-region', qwenRegion);
  }
  const qwenModel = options.settings.qwenModel.trim();
  if (qwenModel) {
    args.push('--qwen-model', qwenModel);
  }
  const qwenReasoningEffort = options.settings.qwenReasoningEffort.trim();
  if (qwenReasoningEffort) {
    args.push('--qwen-reasoning-effort', qwenReasoningEffort);
  }
  const qwenAsrModel = options.settings.qwenAsrModel.trim();
  if (qwenAsrModel) {
    args.push('--qwen-asr-model', qwenAsrModel);
  }
  const qwenTtsModel = options.settings.qwenTtsModel.trim();
  if (qwenTtsModel) {
    args.push('--qwen-tts-model', qwenTtsModel);
  }
  const qwenTtsVoice = options.settings.qwenTtsVoice.trim();
  if (qwenTtsVoice) {
    args.push('--qwen-tts-voice', qwenTtsVoice);
  }
  const claudeBaseUrl = options.settings.claudeBaseUrl.trim();
  if (claudeBaseUrl) {
    args.push('--claude-base-url', claudeBaseUrl);
  }
  const claudeModel = options.settings.claudeModel.trim();
  if (claudeModel) {
    args.push('--claude-model', claudeModel);
  }
  const claudeEffort = options.settings.claudeEffort.trim();
  if (claudeEffort) {
    args.push('--claude-effort', claudeEffort);
  }
  return args;
}
