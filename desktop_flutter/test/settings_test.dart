import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/services.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/paths.dart';
import 'package:icode_dive_desktop/src/secrets.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:path/path.dart' as p;

void main() {
  test('--user-data-dir selects a separate profile, as in Electron', () {
    expect(userDataDirFromArgs(const []), isNull);
    expect(userDataDirFromArgs(const ['--show-console']), isNull);
    expect(userDataDirFromArgs(const ['--user-data-dir=']), isNull);
    expect(userDataDirFromArgs(const ['--user-data-dir=C:/tmp/smoke profile']), 'C:/tmp/smoke profile');
  });

  group('AppSettings.fromJson', () {
    test('fills defaults and drops invalid values', () {
      final settings = AppSettings.fromJson({
        'liveProvider': '  QWEN ',
        'liveRegion': '  ',
        'liveFps': -5,
        'policy': 'auto',
        'liveVideoEnabled': 'yes',
        // Fields of the removed planning-model path are ignored.
        'provider': 'openai-compatible',
        'baseUrl': 'https://x/v1',
      });
      expect(settings.liveProvider, 'qwen');
      expect(settings.liveRegion, 'cn-beijing');
      expect(settings.liveFps, 1);
      expect(settings.policy, 'auto');
      expect(settings.liveVideoEnabled, isTrue);
      expect(settings.liveSpeakReplies, isTrue);
      expect(settings.onboardingComplete, isFalse);
      expect(settings.toJson().containsKey('provider'), isFalse);
      expect(AppSettings.fromJson('garbage').toJson(), const AppSettings().toJson());
      expect(settings.liveInputDeviceId, '', reason: 'empty follows the system default microphone');
      expect(AppSettings.fromJson({'liveInputDeviceId': '  mic-1 '}).liveInputDeviceId, 'mic-1');
      expect(AppSettings.fromJson({'liveInputDeviceId': 42}).liveInputDeviceId, '');
    });

    test('round-trips through toJson', () {
      const settings = AppSettings(
        voiceMode: 'realtime',
        plannerBaseUrl: 'https://api.minimax.io/v1',
        plannerModel: 'MiniMax-M5',
        ttsVoice: 'Italian_Narrator',
        agentProvider: 'claude',
        deepseekBaseUrl: 'https://deepseek.example',
        deepseekModel: 'deepseek-pro',
        deepseekTtsVoice: 'tide',
        qwenModel: 'qwen-x',
        qwenReasoningEffort: 'xhigh',
        qwenAsrModel: 'asr-x',
        qwenTtsModel: 'tts-x',
        qwenTtsVoice: 'voice-x',
        claudeBaseUrl: 'https://claude.example',
        claudeModel: 'claude-opus-5-5',
        claudeEffort: 'max',
        speechProvider: 'deepseek',
        liveProvider: 'qwen',
        liveModel: 'qwen-omni',
        liveRegion: 'cn-singapore',
        liveWorkspaceId: 'ws-123',
        liveInputDeviceId: 'mic-7',
        liveVideoEnabled: false,
        liveSpeakReplies: false,
        liveFps: 2,
        policy: 'dry-run',
        contentProtection: false,
        onboardingComplete: true,
      );
      expect(AppSettings.fromJson(settings.toJson()).toJson(), settings.toJson());
      expect(settings.toJson()['version'], 1);
    });
  });

  test('voice mode: Agent by default, a configured realtime provider stays', () {
    expect(const AppSettings().voiceMode, 'agent');
    String mode(Map<String, Object?> json) => AppSettings.fromJson(json).voiceMode;
    expect(mode(const {}), 'agent');
    // A file from before v0.5.13: the provider the user set up keeps working.
    expect(mode(const {'liveProvider': 'gemini'}), 'realtime');
    expect(mode(const {'liveProvider': 'gemini', 'voiceMode': 'agent'}), 'agent');
    expect(mode(const {'voiceMode': 'realtime'}), 'realtime');
    expect(mode(const {'voiceMode': 'telepathy'}), 'agent');
  });

  test('planner fields fall back to the defaults', () {
    const defaults = AppSettings();
    expect(defaults.plannerBaseUrl, 'https://api.minimaxi.com/v1');
    expect(defaults.plannerModel, 'MiniMax-M4');
    expect(defaults.ttsVoice, 'English_Graceful_Lady');
    final odd = AppSettings.fromJson(const {'plannerBaseUrl': '  ', 'plannerModel': 7, 'ttsVoice': ' v '});
    expect(odd.plannerBaseUrl, defaults.plannerBaseUrl);
    expect(odd.plannerModel, defaults.plannerModel);
    expect(odd.ttsVoice, 'v');
  });

  // Port of desktop/tests/settings.test.ts (agent providers).
  group('agent providers', () {
    test('defaults, and fallbacks for odd values', () {
      const d = AppSettings();
      expect(d.agentProvider, 'minimax');
      expect(d.deepseekBaseUrl, 'https://api.deepseek.com');
      expect(d.deepseekModel, 'deepseek-flash');
      expect(d.qwenModel, 'qwen3.8-max');
      expect(d.claudeBaseUrl, 'https://api.anthropic.com');
      expect(d.claudeModel, 'claude-opus-5-6');
      expect(d.speechProvider, 'minimax');
      final odd = AppSettings.fromJson({
        'agentProvider': 'openai',
        'speechProvider': 'claude',
        'claudeEffort': 'extreme',
        'qwenReasoningEffort': 3,
        for (final field in [
          'deepseekBaseUrl', 'qwenModel', 'qwenAsrModel', 'qwenTtsModel', 'qwenTtsVoice', //
          'claudeBaseUrl', 'claudeModel',
        ])
          field: '  ',
      });
      expect(odd, d);
      final blank = AppSettings.fromJson(const {'deepseekModel': ' ', 'deepseekTtsVoice': ''});
      expect((blank.deepseekModel, blank.deepseekTtsVoice), ('', ''), reason: 'the sidecar has its own defaults');
    });

    test('efforts and the speech provider ignore case', () {
      final settings = AppSettings.fromJson(const {
        'claudeEffort': ' XHigh ',
        'qwenReasoningEffort': 'LOW',
        'speechProvider': ' Qwen ',
      });
      expect(settings.claudeEffort, 'xhigh');
      expect(settings.qwenReasoningEffort, 'low');
      expect(settings.speechProvider, 'qwen');
      for (final value in ['high', 'MAX']) {
        expect(AppSettings.fromJson({'qwenReasoningEffort': value}).qwenReasoningEffort, 'xhigh');
      }
    });

    test('model, voice and keys follow the provider', () {
      AppSettings on(String provider) => AppSettings(agentProvider: provider, speechProvider: 'deepseek');
      expect([for (final id in agentProviders) on(id).agentModel],
          ['MiniMax-M4', 'deepseek-flash', 'qwen3.8-max', 'claude-opus-5-6']);
      expect([for (final id in agentProviders) on(id).effectiveSpeechProvider],
          ['minimax', 'deepseek', 'qwen', 'deepseek'], reason: 'only Claude uses speechProvider');
      expect(on('minimax').neededKeys, {ApiKeyKind.planner});
      expect(on('qwen').neededKeys, {ApiKeyKind.qwen});
      expect(on('claude').neededKeys, {ApiKeyKind.claude, ApiKeyKind.deepseek});
      expect(on('claude').copyWith(voiceMode: 'realtime').neededKeys, {ApiKeyKind.live});
    });

    test('Claude starts with a voice provider that is ready', () {
      String speech(AppSettings from, Set<ApiKeyKind> keys) =>
          from.withAgentProvider('claude', keys.contains).speechProvider;
      const all = {ApiKeyKind.planner, ApiKeyKind.deepseek, ApiKeyKind.qwen};
      expect(speech(const AppSettings(), all), 'minimax');
      expect(speech(const AppSettings(), {ApiKeyKind.deepseek}), 'deepseek');
      expect(speech(const AppSettings(), {ApiKeyKind.qwen}), 'minimax', reason: 'Qwen lacks a workspace');
      expect(speech(const AppSettings(liveWorkspaceId: 'ws-1'), {ApiKeyKind.qwen}), 'qwen');
      expect(speech(const AppSettings(agentProvider: 'deepseek'), const {}), 'deepseek');
      const claude = AppSettings(agentProvider: 'claude', speechProvider: 'qwen');
      expect(speech(claude, {ApiKeyKind.planner}), 'qwen', reason: 'already on Claude: the choice stays');
    });

    test('validation', () {
      const required = 'Qwen requires a Workspace ID (starts with ws-).';
      const qwen = AppSettings(agentProvider: 'qwen');
      expect(qwen.validate(), required);
      expect(qwen.copyWith(liveWorkspaceId: 'ws_1').validate(), contains('letters, digits and hyphens'));
      expect(qwen.copyWith(liveWorkspaceId: 'ws-1').validate(), isNull);
      const claude = AppSettings(agentProvider: 'claude', speechProvider: 'qwen');
      expect(claude.validate(), required);
      expect(claude.copyWith(speechProvider: 'minimax').validate(), isNull);
      expect(const AppSettings(speechProvider: 'qwen').validate(), isNull, reason: 'unused without Claude');
      expect(const AppSettings(claudeBaseUrl: 'ftp://x').validate(), 'Claude base URL must be a valid http(s) URL.');
      expect(const AppSettings(deepseekBaseUrl: 'api.deepseek.com').validate(), contains('DeepSeek base URL'));
      expect(const AppSettings(deepseekBaseUrl: '', claudeBaseUrl: '').validate(), isNull);
      expect(AppSettings(qwenTtsVoice: 'v' * 129).validate(), 'provider settings are too long');
      expect(AppSettings(claudeBaseUrl: 'https://${'x' * 512}').validate(), 'provider settings are too long');
    });
  });

  test('conversations are remembered unless switched off', () {
    expect(AppSettings.fromJson(const {}).rememberConversations, isTrue);
    final off = const AppSettings().copyWith(rememberConversations: false);
    expect(AppSettings.fromJson(off.toJson()).rememberConversations, isFalse);
  });

  test('file search is off by default and round-trips', () {
    expect(const AppSettings().fileSearch, isFalse);
    expect(AppSettings.fromJson(const {}).fileSearch, isFalse);
    expect(AppSettings.fromJson(const {'fileSearch': 'yes'}).fileSearch, isFalse);
    final on = const AppSettings().copyWith(fileSearch: true);
    expect(on.toJson()['fileSearch'], isTrue);
    expect(AppSettings.fromJson(on.toJson()).fileSearch, isTrue);
    expect(const LiveStartParams(provider: 'gemini').toJson().containsKey('fileSearch'), isFalse);
    expect(const LiveStartParams(provider: 'gemini', fileSearch: true).toJson()['fileSearch'], isTrue);
  });

  test('validate matches the Electron rules', () {
    expect(const AppSettings().validate(), isNull);
    expect(const AppSettings(policy: 'nope').validate(), 'unsupported policy: nope');
    expect(const AppSettings(liveFps: 61).validate(), 'liveFps must be between 0 and 60');
    const realtime = AppSettings(voiceMode: 'realtime');
    expect(realtime.validate(), 'Choose a realtime provider for Realtime mode.');
    final qwen = realtime.copyWith(liveProvider: 'qwen');
    expect(qwen.validate(), startsWith('Qwen requires'));
    expect(qwen.copyWith(liveWorkspaceId: 'ws-1').validate(), isNull);
    expect(qwen.copyWith(voiceMode: 'agent').validate(), isNull, reason: 'unused in Agent mode');
    expect(AppSettings(plannerModel: 'm' * 129).validate(), 'provider settings are too long');
    for (final url in ['api.minimax.io/v1', 'ftp://x/v1', 'https://', 'not a url']) {
      expect(AppSettings(plannerBaseUrl: url).validate(), contains('base URL'), reason: url);
    }
    expect(const AppSettings(plannerBaseUrl: 'http://127.0.0.1:8080/v1').validate(), isNull);
    expect(AppSettings(liveProvider: 'x' * 65).validate(), 'provider settings are too long');
    expect(AppSettings(liveInputDeviceId: 'm' * 256).validate(), isNull);
    expect(AppSettings(liveInputDeviceId: 'm' * 257).validate(), 'microphone device id is too long');
    expect(() => validateRawSettings({'liveProvider': 'qwen'}), throwsA(isA<SettingsException>()));
    expect(validateRawSettings({'liveProvider': 'gemini'}).liveProvider, 'gemini');
  });

  test('buildSidecarArgs passes policy, data folder, bridge and the planner', () {
    const url = 'https://api.minimaxi.com/v1';
    expect(
      buildSidecarArgs(
        settings: const AppSettings(policy: 'auto', liveWorkspaceId: ' ws-1 '),
        env: const {},
        dataDir: 'D',
      ),
      [
        '--policy', 'auto', '--data-dir', 'D', '--bridge', 'auto', //
        '--agent-provider', 'minimax', '--speech-provider', 'minimax', //
        '--planner-base-url', url, '--stt-base-url', url, '--tts-base-url', url, //
        '--planner-model', 'MiniMax-M4', '--tts-voice', 'English_Graceful_Lady', //
        '--deepseek-base-url', 'https://api.deepseek.com', '--deepseek-model', 'deepseek-flash', //
        '--deepseek-tts-voice', 'stella', //
        '--qwen-workspace-id', 'ws-1', '--qwen-region', 'cn-beijing', '--qwen-model', 'qwen3.8-max', //
        '--qwen-reasoning-effort', 'medium', '--qwen-asr-model', 'qwen-audio-3.1-asr-flash', //
        '--qwen-tts-model', 'qwen-audio-3.1-tts-plus', '--qwen-tts-voice', 'longanhuan_v3.1', //
        '--claude-base-url', 'https://api.anthropic.com', '--claude-model', 'claude-opus-5-6', //
        '--claude-effort', 'medium',
      ],
    );
    final claude = buildSidecarArgs(
      settings: const AppSettings(agentProvider: 'claude', speechProvider: 'deepseek', liveWorkspaceId: 'my space'),
      env: const {},
      dataDir: 'D',
    );
    expect(claude.join(' '), contains('--agent-provider claude --speech-provider deepseek'));
    expect(claude, isNot(contains('--qwen-workspace-id')), reason: 'the sidecar would exit on a malformed one');
    expect(
      buildSidecarArgs(
        settings: const AppSettings(
          plannerBaseUrl: ' ', plannerModel: '', ttsVoice: '', liveRegion: '', //
          deepseekBaseUrl: '', deepseekModel: '', deepseekTtsVoice: ' ',
          qwenModel: '', qwenReasoningEffort: '', qwenAsrModel: '', qwenTtsModel: '', qwenTtsVoice: '',
          claudeBaseUrl: '', claudeModel: '', claudeEffort: '',
        ),
        env: const {'ICODE_DIVE_BRIDGE': 'mock', 'ICODE_DIVE_POLICY': 'auto'},
        dataDir: 'D',
      ).join(' '),
      '--policy review --data-dir D --bridge mock --agent-provider minimax --speech-provider minimax',
    );
  });

  test('the sidecar gets the stored keys and never inherited ones', () {
    const names = [
      'ICODE_DIVE_LIVE_API_KEY', 'ICODE_DIVE_PLANNER_API_KEY', 'ICODE_DIVE_DEEPSEEK_API_KEY', //
      'ICODE_DIVE_QWEN_API_KEY', 'ICODE_DIVE_CLAUDE_API_KEY',
    ];
    final env = {'PATH': 'x', for (final name in names) name: 'inherited'};
    expect(buildSidecarEnvironment(env, const {}), {'PATH': 'x'});
    expect(buildSidecarEnvironment(env, const {ApiKeyKind.live: 'live', ApiKeyKind.qwen: ''}),
        {'PATH': 'x', 'ICODE_DIVE_LIVE_API_KEY': 'live'});
    expect(buildSidecarEnvironment(env, {for (final kind in ApiKeyKind.values) kind: kind.name}), {
      'PATH': 'x',
      for (final (index, kind) in ApiKeyKind.values.indexed) names[index]: kind.name,
    });
  });

  test('normalizeWorkspaceIdInput keeps the ws- id of a pasted URL', () {
    expect(normalizeWorkspaceIdInput('https://bailian.console.aliyun.com/?ws=ws-ab12-cd#/x'), 'ws-ab12-cd');
    expect(normalizeWorkspaceIdInput('my workspace'), 'my workspace');
  });

  test('settings file save and load, including overwrite', () async {
    final dir = await Directory.systemTemp.createTemp('dive-settings-');
    addTearDown(() => dir.delete(recursive: true));
    final path = p.join(dir.path, 'nested', 'settings.json');

    expect(loadSettingsFile(path).toJson(), const AppSettings().toJson());
    await saveSettingsFile(path, const AppSettings(liveModel: 'one'));
    await saveSettingsFile(path, const AppSettings(liveModel: 'two', liveSpeakReplies: false));
    final loaded = loadSettingsFile(path);
    expect(loaded.liveModel, 'two');
    expect(loaded.liveSpeakReplies, isFalse);
    expect(jsonDecode(File(path).readAsStringSync())['version'], 1);
    expect(File('$path.tmp').existsSync(), isFalse);
  });

  test('loading drops a legacy apiKeyEnv field from disk', () async {
    final dir = await Directory.systemTemp.createTemp('dive-settings-');
    addTearDown(() => dir.delete(recursive: true));
    final path = p.join(dir.path, 'settings.json');
    File(path).writeAsStringSync(jsonEncode({'liveModel': 'm', 'apiKeyEnv': 'sk-pasted-by-mistake'}));
    expect(loadSettingsFile(path).liveModel, 'm');
    expect(File(path).readAsStringSync(), isNot(contains('apiKeyEnv')));
  });

  test('SecretStore keeps only ciphertext on disk', () async {
    final dir = await Directory.systemTemp.createTemp('dive-secrets-');
    addTearDown(() => dir.delete(recursive: true));
    final store = SecretStore(p.join(dir.path, 'secrets.json'), _XorCipher());
    expect(store.stored, isEmpty);
    expect(await store.get(ApiKeyKind.live), isNull);
    await store.set(ApiKeyKind.live, '  sk-secret  ');
    expect(store.stored, {ApiKeyKind.live});
    final raw = File(store.filePath).readAsStringSync();
    expect(raw, isNot(contains('sk-secret')));
    expect(jsonDecode(raw), contains('liveApiKey'));
    expect(await store.get(ApiKeyKind.live), 'sk-secret');
    expect(() => store.set(ApiKeyKind.live, ' '), throwsA(isA<SecretStoreException>()));
    await store.clear(ApiKeyKind.live);
    expect(store.stored, isEmpty);
  });

  test('SecretStore keeps the keys apart', () async {
    final dir = await Directory.systemTemp.createTemp('dive-secrets-');
    addTearDown(() => dir.delete(recursive: true));
    final store = SecretStore(p.join(dir.path, 'secrets.json'), _XorCipher());
    for (final kind in ApiKeyKind.values) {
      await store.set(kind, 'key of ${kind.name}');
    }
    final raw = jsonDecode(File(store.filePath).readAsStringSync()) as Map;
    expect(raw.keys, [
      'version', 'liveApiKey', 'plannerApiKey', 'deepseekApiKey', 'qwenApiKey', 'claudeApiKey', //
    ]);
    for (final kind in ApiKeyKind.values) {
      expect(await store.get(kind), 'key of ${kind.name}');
    }
    await store.clear(ApiKeyKind.planner);
    expect(store.stored, ApiKeyKind.values.toSet()..remove(ApiKeyKind.planner));
    await store.set(ApiKeyKind.live, 'live-2');
    expect(await store.get(ApiKeyKind.live), 'live-2');
    expect(await store.get(ApiKeyKind.claude), 'key of claude');
  });

  test('SecretUpdate is empty only when it changes nothing', () {
    expect(const SecretUpdate(keys: {ApiKeyKind.live: ' ', ApiKeyKind.planner: ''}).orNull, isNull);
    expect(const SecretUpdate(keys: {ApiKeyKind.claude: 'k'}).orNull, isNotNull);
    expect(const SecretUpdate(clear: {ApiKeyKind.live}).orNull, isNotNull);
  });

  // Port of desktop/tests/settings.test.ts (language setting).
  group('language setting', () {
    test('defaults to system, also for legacy files without it', () {
      expect(const AppSettings().language, 'system');
      final legacy = AppSettings.fromJson({
        'version': 1,
        'liveProvider': 'mock',
        'liveModel': 'mock-live',
        'liveFps': 2,
        'policy': 'auto',
        'contentProtection': false,
        'onboardingComplete': true,
      });
      expect(legacy.language, 'system');
      expect(legacy.liveProvider, 'mock');
      expect(legacy.liveFps, 2);
      expect(legacy.policy, 'auto');
      expect(legacy.onboardingComplete, isTrue);
    });

    test('accepts supported values and falls back on invalid ones', () {
      for (final value in ['en', 'zh-CN', 'system', 'it']) {
        expect(AppSettings.fromJson({'language': value}).language, value);
      }
      for (final value in ['zh', 'fr-FR', 123]) {
        expect(AppSettings.fromJson({'language': value}).language, 'system', reason: '$value');
      }
    });

    test('round-trips through the settings file', () async {
      final dir = await Directory.systemTemp.createTemp('dive-settings-lang-');
      addTearDown(() => dir.delete(recursive: true));
      final path = p.join(dir.path, 'settings.json');
      const saved = AppSettings(
        voiceMode: 'realtime',
        liveProvider: 'qwen',
        liveWorkspaceId: 'ws-demo',
        language: 'zh-CN',
        onboardingComplete: true,
      );
      await saveSettingsFile(path, saved);
      expect(loadSettingsFile(path).toJson(), saved.toJson());
      expect(jsonDecode(File(path).readAsStringSync())['language'], 'zh-CN');

      File(path).writeAsStringSync(jsonEncode({'version': 1, 'liveProvider': 'mock', 'policy': 'review'}));
      final loaded = loadSettingsFile(path);
      expect(loaded.language, 'system');
      expect(loaded.liveProvider, 'mock');
      expect(loaded.liveModel, '');
    });

    test('validateRawSettings keeps the language', () {
      expect(validateRawSettings({'version': 1, 'liveProvider': 'mock', 'policy': 'review', 'language': 'en'}).language,
          'en');
      expect(validateRawSettings({'version': 1, 'liveProvider': 'mock'}).language, 'system');
    });

    test('validation errors are localized', () {
      const qwen = AppSettings(voiceMode: 'realtime', liveProvider: 'qwen');
      expect(qwen.validate(), 'Qwen requires a Workspace ID (starts with ws-).');
      expect(qwen.validate(DiveLocale.zhCn), 'Qwen 需要 Workspace ID（以 ws- 开头）。');
      expect(const AppSettings(liveFps: 0).validate(DiveLocale.zhCn), 'liveFps 必须在 0 到 60 之间');
    });
  });
}

class _XorCipher implements SecretCipher {
  Uint8List _xor(Uint8List data) => Uint8List.fromList([for (final b in data) b ^ 0x5a]);

  @override
  Future<Uint8List> protect(Uint8List data) async => _xor(data);

  @override
  Future<Uint8List> unprotect(Uint8List data) async => _xor(data);
}
