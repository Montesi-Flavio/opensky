import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:flutter/services.dart';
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
        'provider': 'nope',
        'baseUrl': '  https://x/v1  ',
        'maxTokens': -5,
        'policy': 'auto',
        'pttEnabled': 'yes',
      });
      expect(settings.provider, 'mock');
      expect(settings.baseUrl, 'https://x/v1');
      expect(settings.onboardingComplete, isFalse);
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
  });

  test('validateRawSettings rejects a typed max-tokens value it cannot use', () {
    final base = const AppSettings().toJson();
    expect(() => validateRawSettings({...base, 'maxTokens': 0}), throwsA(isA<SettingsException>()));
    expect(() => validateRawSettings({...base, 'maxTokens': 1.5}), throwsA(isA<SettingsException>()));
    expect(validateRawSettings({...base, 'maxTokens': 2048}).maxTokens, 2048);
  });

  test('model settings no longer come from the environment', () {
    final args = buildSidecarArgs(
      settings: const AppSettings(model: 'saved', policy: 'review'),
      env: const {
        'ICODE_DIVE_MODEL': 'from-env',
        'ICODE_DIVE_POLICY': 'auto',
        'ICODE_DIVE_PTT': 'off',
        'ICODE_DIVE_STT_PROVIDER': 'mock',
      },
      dataDir: 'D',
      whisper: const WhisperPaths(binary: 'w', model: 'm'),
      isWindows: true,
    );
    expect(args, containsAllInOrder(['--model', 'saved']));
    expect(args, containsAllInOrder(['--policy', 'review']));
    expect(args, isNot(contains('--ptt')), reason: 'ICODE_DIVE_PTT=off still disables it');
    expect(args, containsAllInOrder(['--stt-provider', 'mock']));
  });

  test('the sidecar gets the stored key and never an inherited one', () {
    final env = {'PATH': 'x', sidecarApiKeyEnv: 'inherited'};
    expect(buildSidecarEnvironment(env, null), {'PATH': 'x'});
    expect(buildSidecarEnvironment(env, 'stored')[sidecarApiKeyEnv], 'stored');
  });

  test('modelConnectionError and isLocalEndpoint', () {
    expect(modelConnectionError('mock', '', hasApiKey: false), isNull);
    expect(modelConnectionError('openai-compatible', ' ', hasApiKey: true), 'Base URL is required.');
    expect(modelConnectionError('openai-compatible', 'ftp://x', hasApiKey: true),
        'Base URL must start with http:// or https://.');
    expect(modelConnectionError('openai-compatible', 'https://api.x.com/anthropic/', hasApiKey: true),
        startsWith('This Base URL ends with /anthropic'));
    expect(modelConnectionError('anthropic-compatible', 'https://api.x.com/anthropic', hasApiKey: true),
        isNull);
    expect(modelConnectionError('openai-compatible', 'https://api.x.com/v1', hasApiKey: false),
        'Enter an API key to continue.');
    for (final local in [
      'http://localhost:11434/v1',
      'http://127.0.0.1:8080',
      'http://192.168.1.20/v1',
      'http://10.0.0.5',
      'http://[::1]:8080',
      'http://[fd00::1]/v1',
      'http://box.local/v1',
    ]) {
      expect(isLocalEndpoint(local), isTrue, reason: local);
      expect(modelConnectionError('openai-compatible', local, hasApiKey: false), isNull, reason: local);
    }
    expect(isLocalEndpoint('http://8.8.8.8'), isFalse);
    expect(isLocalEndpoint('http://172.32.0.1'), isFalse);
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

  test('loading drops a legacy apiKeyEnv field from disk', () async {
    final dir = await Directory.systemTemp.createTemp('dive-settings-');
    addTearDown(() => dir.delete(recursive: true));
    final path = p.join(dir.path, 'settings.json');
    File(path).writeAsStringSync(jsonEncode({'model': 'm', 'apiKeyEnv': 'sk-pasted-by-mistake'}));
    expect(loadSettingsFile(path).model, 'm');
    expect(File(path).readAsStringSync(), isNot(contains('apiKeyEnv')));
  });

  test('SecretStore keeps only ciphertext on disk', () async {
    final dir = await Directory.systemTemp.createTemp('dive-secrets-');
    addTearDown(() => dir.delete(recursive: true));
    final store = SecretStore(p.join(dir.path, 'secrets.json'), _XorCipher());
    expect(store.hasApiKey(), isFalse);
    expect(await store.getApiKey(), isNull);
    await store.setApiKey('  sk-secret  ');
    expect(store.hasApiKey(), isTrue);
    expect(File(store.filePath).readAsStringSync(), isNot(contains('sk-secret')));
    expect(await store.getApiKey(), 'sk-secret');
    expect(() => store.setApiKey(' '), throwsA(isA<SecretStoreException>()));
    await store.clearApiKey();
    expect(store.hasApiKey(), isFalse);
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

class _XorCipher implements SecretCipher {
  Uint8List _xor(Uint8List data) => Uint8List.fromList([for (final b in data) b ^ 0x5a]);

  @override
  Future<Uint8List> protect(Uint8List data) async => _xor(data);

  @override
  Future<Uint8List> unprotect(Uint8List data) async => _xor(data);
}
