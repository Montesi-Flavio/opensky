import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:path/path.dart' as p;

void main() {
  group('AppSettings.fromJson', () {
    test('fills defaults and drops invalid values', () {
      final settings = AppSettings.fromJson({
        'provider': 'nope',
        'baseUrl': '  https://x/v1  ',
        'apiKeyEnv': '   ',
        'maxTokens': -5,
        'policy': 'auto',
        'pttEnabled': 'yes',
      });
      expect(settings.provider, 'mock');
      expect(settings.baseUrl, 'https://x/v1');
      expect(settings.apiKeyEnv, 'ICODE_DIVE_API_KEY');
      expect(settings.maxTokens, 8192);
      expect(settings.policy, 'auto');
      expect(settings.pttEnabled, isTrue);
      expect(AppSettings.fromJson('garbage').toJson(), const AppSettings().toJson());
    });

    test('round-trips through toJson', () {
      const settings = AppSettings(
        provider: 'anthropic-compatible',
        baseUrl: 'https://api.example.com',
        model: 'm',
        authScheme: 'bearer',
        maxTokens: 1024,
        sttProvider: 'openai-compatible',
        sttBaseUrl: 'http://127.0.0.1:8080/v1',
        sttModel: 'whisper',
        autoSubmitVoice: false,
      );
      expect(AppSettings.fromJson(settings.toJson()).toJson(), settings.toJson());
      expect(settings.toJson()['version'], 1);
    });
  });

  test('validate matches the Electron rules', () {
    expect(const AppSettings().validate(), isNull);
    expect(const AppSettings(provider: 'openai-compatible').validate(),
        'provider requires base URL and model');
    expect(const AppSettings(sttProvider: 'openai-compatible').validate(),
        'openai-compatible STT requires base URL and model');
    expect(const AppSettings(maxTokens: 0).validate(), 'maxTokens must be a positive integer');
    expect(const AppSettings(apiKeyEnv: ' ').validate(), 'apiKeyEnv must not be empty');
  });

  test('environment overrides win and are reported', () {
    final (effective, overrides) = resolveEffectiveSettings(
      const AppSettings(model: 'saved', policy: 'review'),
      {
        'ICODE_DIVE_MODEL': 'from-env',
        'ICODE_DIVE_POLICY': 'auto',
        'ICODE_DIVE_PTT': 'off',
        'ICODE_DIVE_MAX_TOKENS': 'abc',
        'ICODE_DIVE_BASE_URL': '   ',
      },
      null,
    );
    expect(effective.model, 'from-env');
    expect(effective.policy, 'auto');
    expect(effective.pttEnabled, isFalse);
    expect(effective.maxTokens, 8192);
    expect(effective.sttProvider, 'mock', reason: 'auto falls back to mock without whisper');
    expect(overrides, ['ICODE_DIVE_MODEL', 'ICODE_DIVE_POLICY', 'ICODE_DIVE_PTT']);
  });

  test('buildSidecarArgs', () {
    const whisper = WhisperPaths(binary: 'w.exe', model: 'm.bin');
    final args = buildSidecarArgs(
      settings: const AppSettings(sttLanguage: 'it'),
      env: const {'ICODE_DIVE_BRIDGE': 'mock'},
      dataDir: 'D',
      whisper: whisper,
      isWindows: true,
    );
    expect(args.join(' '),
        '--provider mock --policy review --data-dir D --bridge mock --api-key-env ICODE_DIVE_API_KEY '
        '--auth-scheme x-api-key --anthropic-version 2023-06-01 --max-tokens 8192 --ptt '
        '--stt-provider local-whisper --whisper-bin w.exe --whisper-model m.bin --stt-language it');

    final linux = buildSidecarArgs(
      settings: const AppSettings(
        provider: 'openai-compatible',
        baseUrl: 'B',
        model: 'M',
        sttProvider: 'openai-compatible',
        sttBaseUrl: 'SB',
        sttModel: 'SM',
      ),
      env: const {},
      dataDir: 'D',
      whisper: null,
      isWindows: false,
    );
    expect(linux, containsAllInOrder(['--base-url', 'B', '--model', 'M']));
    expect(linux, containsAllInOrder(['--stt-provider', 'openai-compatible', '--stt-base-url', 'SB']));
    expect(linux, isNot(contains('--ptt')));
  });

  test('settings file save and load, including overwrite', () async {
    final dir = await Directory.systemTemp.createTemp('dive-settings-');
    addTearDown(() => dir.delete(recursive: true));
    final path = p.join(dir.path, 'nested', 'settings.json');

    expect(loadSettingsFile(path).toJson(), const AppSettings().toJson());
    await saveSettingsFile(path, const AppSettings(model: 'one'));
    await saveSettingsFile(path, const AppSettings(model: 'two', autoSubmitVoice: false));
    final loaded = loadSettingsFile(path);
    expect(loaded.model, 'two');
    expect(loaded.autoSubmitVoice, isFalse);
    expect(jsonDecode(File(path).readAsStringSync())['version'], 1);
    expect(File('$path.tmp').existsSync(), isFalse);
  });

  test('resolveWhisperPaths reads the manifest', () async {
    final dir = await Directory.systemTemp.createTemp('dive-whisper-');
    addTearDown(() => dir.delete(recursive: true));
    File(p.join(dir.path, 'manifest.json')).writeAsStringSync(jsonEncode({
      'defaultModel': 'base',
      'binaries': {
        'win32-x64': {'path': 'bin/whisper-server.exe'},
      },
      'models': {
        'base': {'path': 'models/ggml-base.bin'},
      },
    }));

    expect(resolveWhisperPaths(baseDir: dir.path, env: const {}, platformKey: 'win32-x64'), isNull,
        reason: 'files do not exist yet');

    File(p.join(dir.path, 'bin', 'whisper-server.exe')).createSync(recursive: true);
    File(p.join(dir.path, 'models', 'ggml-base.bin')).createSync(recursive: true);
    final found = resolveWhisperPaths(baseDir: dir.path, env: const {}, platformKey: 'win32-x64');
    expect(found?.binary, p.join(dir.path, 'bin', 'whisper-server.exe'));
    expect(found?.model, p.join(dir.path, 'models', 'ggml-base.bin'));

    // Manifest entries pointing outside the whisper folder are ignored.
    File(p.join(dir.path, 'manifest.json')).writeAsStringSync(jsonEncode({
      'binaries': {
        'win32-x64': {'path': r'C:\Windows\System32\cmd.exe'},
      },
      'models': {
        'base': {'path': '../outside.bin'},
      },
    }));
    File(p.join(dir.path, '..', 'outside.bin')).createSync();
    addTearDown(() => File(p.join(dir.path, '..', 'outside.bin')).deleteSync());
    expect(resolveWhisperPaths(baseDir: dir.path, env: const {}, platformKey: 'win32-x64'), isNull);

    final fromEnv = resolveWhisperPaths(
      baseDir: null,
      env: const {'ICODE_DIVE_WHISPER_BIN': 'x', 'ICODE_DIVE_WHISPER_MODEL': 'y'},
    );
    expect(fromEnv?.binary, 'x');
    expect(currentPlatformKey(), matches(RegExp(r'^[a-z0-9]+-[a-z0-9]+$')));
  });
}
