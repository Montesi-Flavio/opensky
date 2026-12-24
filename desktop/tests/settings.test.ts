import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
  DEFAULT_SETTINGS,
  actionFeedbackArgValue,
  actionFeedbackFromArgv,
  normalizeActionFeedback,
  normalizeSettings,
  parseActionFeedback,
  validateSettings,
} from '../src/shared/settings';
import {
  buildSidecarArgs,
  loadSettingsFile,
  saveSettingsFile,
  validateRawSettings,
} from '../src/main/settings';

function tempDir(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'icode-dive-settings-'));
}

test('default settings include language system and normalize missing fields', () => {
  assert.equal(DEFAULT_SETTINGS.language, 'system');
  assert.deepEqual(normalizeSettings({}), DEFAULT_SETTINGS);
  assert.deepEqual(normalizeSettings(null), DEFAULT_SETTINGS);
});

test('legacy settings without language load with the default language', () => {
  const legacy = {
    version: 1,
    liveProvider: 'mock',
    liveModel: 'mock-live',
    liveRegion: 'cn-beijing',
    liveWorkspaceId: '',
    liveVideoEnabled: false,
    liveSpeakReplies: true,
    liveFps: 2,
    policy: 'auto',
    contentProtection: false,
    onboardingComplete: true,
  };
  const normalized = normalizeSettings(legacy);
  assert.equal(normalized.language, 'system');
  assert.equal(normalized.voiceMode, 'agent');
  assert.equal(normalized.actionFeedback, 'auto');
  assert.equal(normalized.liveProvider, 'mock');
  assert.equal(normalized.liveFps, 2);
  assert.equal(normalized.policy, 'auto');
  assert.equal(normalized.onboardingComplete, true);
});

test('language normalization accepts supported values and falls back on invalid ones', () => {
  assert.equal(normalizeSettings({ language: 'en' }).language, 'en');
  assert.equal(normalizeSettings({ language: 'zh-CN' }).language, 'zh-CN');
  assert.equal(normalizeSettings({ language: 'system' }).language, 'system');
  assert.equal(normalizeSettings({ language: 'zh' }).language, 'system');
  assert.equal(normalizeSettings({ language: 'fr-FR' }).language, 'system');
  assert.equal(normalizeSettings({ language: 123 }).language, 'system');
});

test('settings file round-trips language and old files are upgraded in memory', () => {
  const dir = tempDir();
  try {
    const file = path.join(dir, 'settings.json');
    const saved = {
      ...DEFAULT_SETTINGS,
      liveProvider: 'qwen',
      liveWorkspaceId: 'ws-demo',
      language: 'zh-CN' as const,
      onboardingComplete: true,
    };
    saveSettingsFile(file, saved);
    assert.deepEqual(loadSettingsFile(file), saved);
    const onDisk = JSON.parse(fs.readFileSync(file, 'utf8')) as { language?: string };
    assert.equal(onDisk.language, 'zh-CN');

    fs.writeFileSync(
      file,
      JSON.stringify({ version: 1, liveProvider: 'mock', policy: 'review' }),
      'utf8',
    );
    const loaded = loadSettingsFile(file);
    assert.equal(loaded.language, 'system');
    assert.equal(loaded.liveProvider, 'mock');
    assert.equal(loaded.liveModel, '');
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('missing settings file returns defaults including language', () => {
  const dir = tempDir();
  try {
    const loaded = loadSettingsFile(path.join(dir, 'does-not-exist.json'));
    assert.deepEqual(loaded, DEFAULT_SETTINGS);
    assert.equal(loaded.language, 'system');
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('validateRawSettings normalizes old payloads and preserves language', () => {
  const next = validateRawSettings({
    version: 1,
    liveProvider: 'mock',
    policy: 'review',
    language: 'en',
  });
  assert.equal(next.language, 'en');
  const legacy = validateRawSettings({ version: 1, liveProvider: 'mock' });
  assert.equal(legacy.language, 'system');
});

test('validateSettings reports localized validation errors', () => {
  const qwenWithoutWorkspace = {
    ...DEFAULT_SETTINGS,
    voiceMode: 'realtime' as const,
    liveProvider: 'qwen',
    liveWorkspaceId: '',
  };
  assert.equal(
    validateSettings(qwenWithoutWorkspace),
    'Qwen-Omni-Realtime requires a Workspace ID (starts with ws-).',
  );
  assert.equal(
    validateSettings(qwenWithoutWorkspace, 'zh-CN'),
    'Qwen-Omni-Realtime 需要 Workspace ID（以 ws- 开头）。',
  );
  const invalidFps = { ...DEFAULT_SETTINGS, liveFps: 0 };
  assert.equal(validateSettings(invalidFps, 'zh-CN'), 'liveFps 必须在 0 到 60 之间');
  const realtimeWithoutProvider = {
    ...DEFAULT_SETTINGS,
    voiceMode: 'realtime' as const,
    liveProvider: '',
  };
  assert.equal(
    validateSettings(realtimeWithoutProvider),
    'Choose a realtime provider for Realtime mode.',
  );
  assert.equal(
    validateSettings(realtimeWithoutProvider, 'zh-CN'),
    '实时模式需要选择一个实时模型提供商。',
  );
});

test('voice mode normalizes to agent by default and accepts realtime', () => {
  assert.equal(DEFAULT_SETTINGS.voiceMode, 'agent');
  assert.equal(normalizeSettings({}).voiceMode, 'agent');
  assert.equal(normalizeSettings({ voiceMode: 'realtime' }).voiceMode, 'realtime');
  assert.equal(normalizeSettings({ voiceMode: 'bogus' }).voiceMode, 'agent');
});

test('action feedback mode accepts supported values and ignores invalid ones', () => {
  assert.equal(DEFAULT_SETTINGS.actionFeedback, 'auto');
  for (const mode of ['auto', 'full', 'subtle', 'off'] as const) {
    assert.equal(parseActionFeedback(mode), mode);
    assert.equal(normalizeActionFeedback(mode), mode);
    assert.equal(normalizeSettings({ actionFeedback: mode }).actionFeedback, mode);
  }
  assert.equal(parseActionFeedback('fancy'), null);
  assert.equal(parseActionFeedback(42), null);
  assert.equal(normalizeActionFeedback('fancy', 'auto'), 'auto');
  assert.equal(normalizeSettings({ actionFeedback: 'fancy' }).actionFeedback, 'auto');
  assert.equal(actionFeedbackFromArgv(['electron', actionFeedbackArgValue('full')]), 'full');
  assert.equal(actionFeedbackFromArgv(['electron', '--icode-dive-action-feedback=off']), 'off');
  assert.equal(actionFeedbackFromArgv(['electron']), null);
});

test('desktop sidecar args enable the built-in mock provider for demo mode', () => {
  const args = buildSidecarArgs({
    settings: { ...DEFAULT_SETTINGS, policy: 'review' },
    env: {},
    dataDir: '/tmp/icode-dive',
  });
  assert.ok(args.includes('--enable-mock-provider'));
  assert.ok(args.includes('--bridge'));
});
