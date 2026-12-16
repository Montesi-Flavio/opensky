import 'dart:convert';
import 'dart:ffi' show Abi;
import 'dart:io';

import 'package:path/path.dart' as p;

// Port of desktop/src/shared/settings.ts, desktop/src/main/settings.ts and the
// whisper lookup in desktop/src/main/platform.ts. The settings.json format is
// the same as the Electron shell's.

const modelProviders = ['mock', 'openai-compatible', 'anthropic-compatible'];
const sttProviders = ['auto', 'mock', 'local-whisper', 'openai-compatible'];
const policyModes = ['dry-run', 'review', 'auto'];
const authSchemes = ['x-api-key', 'bearer'];

class SettingsException implements Exception {
  SettingsException(this.message);

  final String message;

  @override
  String toString() => message;
}

class AppSettings {
  const AppSettings({
    this.provider = 'mock',
    this.baseUrl = '',
    this.model = '',
    this.apiKeyEnv = 'ICODE_DIVE_API_KEY',
    this.authScheme = 'x-api-key',
    this.anthropicVersion = '2023-06-01',
    this.maxTokens = 8192,
    this.sttProvider = 'auto',
    this.sttBaseUrl = '',
    this.sttModel = '',
    this.sttLanguage = '',
    this.policy = 'review',
    this.autoSubmitVoice = true,
    this.pttEnabled = true,
    this.contentProtection = true,
  });

  /// Like `normalizeSettings`: unknown or invalid values fall back to defaults.
  factory AppSettings.fromJson(Object? raw) {
    final input = raw is Map ? raw : const {};
    const d = AppSettings();
    String str(String key, String fallback) {
      final value = input[key];
      return value is String ? value.trim() : fallback;
    }

    String oneOf(String key, List<String> allowed, String fallback) {
      final value = input[key];
      return value is String && allowed.contains(value) ? value : fallback;
    }

    bool flag(String key, bool fallback) {
      final value = input[key];
      return value is bool ? value : fallback;
    }

    final rawTokens = input['maxTokens'];
    final tokens = rawTokens is num && rawTokens.isFinite ? rawTokens.truncate() : 0;
    final apiKeyEnv = str('apiKeyEnv', d.apiKeyEnv);
    final anthropicVersion = str('anthropicVersion', d.anthropicVersion);

    return AppSettings(
      provider: oneOf('provider', modelProviders, d.provider),
      baseUrl: str('baseUrl', d.baseUrl),
      model: str('model', d.model),
      apiKeyEnv: apiKeyEnv.isEmpty ? d.apiKeyEnv : apiKeyEnv,
      authScheme: oneOf('authScheme', authSchemes, d.authScheme),
      anthropicVersion: anthropicVersion.isEmpty ? d.anthropicVersion : anthropicVersion,
      maxTokens: tokens > 0 ? tokens : d.maxTokens,
      sttProvider: oneOf('sttProvider', sttProviders, d.sttProvider),
      sttBaseUrl: str('sttBaseUrl', d.sttBaseUrl),
      sttModel: str('sttModel', d.sttModel),
      sttLanguage: str('sttLanguage', d.sttLanguage),
      policy: oneOf('policy', policyModes, d.policy),
      autoSubmitVoice: flag('autoSubmitVoice', d.autoSubmitVoice),
      pttEnabled: flag('pttEnabled', d.pttEnabled),
      contentProtection: flag('contentProtection', d.contentProtection),
    );
  }

  final String provider;
  final String baseUrl;
  final String model;
  final String apiKeyEnv;
  final String authScheme;
  final String anthropicVersion;
  final int maxTokens;
  final String sttProvider;
  final String sttBaseUrl;
  final String sttModel;
  final String sttLanguage;
  final String policy;
  final bool autoSubmitVoice;
  final bool pttEnabled;

  /// Keeps the app's windows out of screenshots and screen sharing.
  final bool contentProtection;

  Map<String, Object> toJson() => {
        'version': 1,
        'provider': provider,
        'baseUrl': baseUrl,
        'model': model,
        'apiKeyEnv': apiKeyEnv,
        'authScheme': authScheme,
        'anthropicVersion': anthropicVersion,
        'maxTokens': maxTokens,
        'sttProvider': sttProvider,
        'sttBaseUrl': sttBaseUrl,
        'sttModel': sttModel,
        'sttLanguage': sttLanguage,
        'policy': policy,
        'autoSubmitVoice': autoSubmitVoice,
        'pttEnabled': pttEnabled,
        'contentProtection': contentProtection,
      };

  AppSettings copyWith({
    String? provider,
    String? baseUrl,
    String? model,
    String? apiKeyEnv,
    String? authScheme,
    String? anthropicVersion,
    int? maxTokens,
    String? sttProvider,
    String? sttBaseUrl,
    String? sttModel,
    String? sttLanguage,
    String? policy,
    bool? autoSubmitVoice,
    bool? pttEnabled,
    bool? contentProtection,
  }) =>
      AppSettings(
        provider: provider ?? this.provider,
        baseUrl: baseUrl ?? this.baseUrl,
        model: model ?? this.model,
        apiKeyEnv: apiKeyEnv ?? this.apiKeyEnv,
        authScheme: authScheme ?? this.authScheme,
        anthropicVersion: anthropicVersion ?? this.anthropicVersion,
        maxTokens: maxTokens ?? this.maxTokens,
        sttProvider: sttProvider ?? this.sttProvider,
        sttBaseUrl: sttBaseUrl ?? this.sttBaseUrl,
        sttModel: sttModel ?? this.sttModel,
        sttLanguage: sttLanguage ?? this.sttLanguage,
        policy: policy ?? this.policy,
        autoSubmitVoice: autoSubmitVoice ?? this.autoSubmitVoice,
        pttEnabled: pttEnabled ?? this.pttEnabled,
        contentProtection: contentProtection ?? this.contentProtection,
      );

  /// Same checks as `validateSettings`; returns an error message or null.
  String? validate() {
    if (!modelProviders.contains(provider)) return 'unsupported provider: $provider';
    if (!sttProviders.contains(sttProvider)) return 'unsupported STT provider: $sttProvider';
    if (!policyModes.contains(policy)) return 'unsupported policy: $policy';
    if (!authSchemes.contains(authScheme)) return 'unsupported auth scheme: $authScheme';
    if (apiKeyEnv.trim().isEmpty) return 'apiKeyEnv must not be empty';
    if (anthropicVersion.trim().isEmpty) return 'anthropicVersion must not be empty';
    if (maxTokens <= 0) return 'maxTokens must be a positive integer';
    if (provider != 'mock' && (baseUrl.trim().isEmpty || model.trim().isEmpty)) {
      return 'provider requires base URL and model';
    }
    if (sttProvider == 'openai-compatible' &&
        (sttBaseUrl.trim().isEmpty || sttModel.trim().isEmpty)) {
      return 'openai-compatible STT requires base URL and model';
    }
    return null;
  }
}

class WhisperPaths {
  const WhisperPaths({required this.binary, required this.model});

  final String binary;
  final String model;
}

class SettingsSnapshot {
  const SettingsSnapshot({
    required this.settings,
    required this.effective,
    required this.envOverrides,
    required this.whisper,
  });

  /// What settings.json holds.
  final AppSettings settings;

  /// What the sidecar runs with, after environment overrides.
  final AppSettings effective;
  final List<String> envOverrides;
  final WhisperPaths? whisper;
}

AppSettings loadSettingsFile(String path) {
  try {
    return AppSettings.fromJson(jsonDecode(File(path).readAsStringSync()));
  } on Object {
    return const AppSettings();
  }
}

Future<void> saveSettingsFile(String path, AppSettings settings) async {
  await Directory(p.dirname(path)).create(recursive: true);
  final temp = File('$path.tmp');
  await temp.writeAsString('${const JsonEncoder.withIndent('  ').convert(settings.toJson())}\n');
  await temp.rename(path);
}

String? _env(Map<String, String> env, String name) {
  final value = env[name]?.trim();
  return value == null || value.isEmpty ? null : value;
}

/// Applies `ICODE_DIVE_*` environment overrides, then resolves `auto` STT.
(AppSettings, List<String>) resolveEffectiveSettings(
  AppSettings settings,
  Map<String, String> env,
  WhisperPaths? whisper,
) {
  final overrides = <String>[];
  String? use(String name) {
    final value = _env(env, name);
    if (value != null) {
      overrides.add(name);
    }
    return value;
  }

  var effective = settings;
  final provider = use('ICODE_DIVE_PROVIDER');
  if (provider != null && modelProviders.contains(provider)) {
    effective = effective.copyWith(provider: provider);
  }
  effective = effective.copyWith(
    baseUrl: use('ICODE_DIVE_BASE_URL'),
    model: use('ICODE_DIVE_MODEL'),
    apiKeyEnv: use('ICODE_DIVE_API_KEY_ENV'),
  );
  final authScheme = use('ICODE_DIVE_AUTH_SCHEME')?.toLowerCase();
  if (authScheme != null && authSchemes.contains(authScheme)) {
    effective = effective.copyWith(authScheme: authScheme);
  }
  effective = effective.copyWith(anthropicVersion: use('ICODE_DIVE_ANTHROPIC_VERSION'));
  final maxTokens = int.tryParse(_env(env, 'ICODE_DIVE_MAX_TOKENS') ?? '');
  if (maxTokens != null && maxTokens > 0) {
    effective = effective.copyWith(maxTokens: maxTokens);
    overrides.add('ICODE_DIVE_MAX_TOKENS');
  }
  final sttProvider = use('ICODE_DIVE_STT_PROVIDER');
  if (sttProvider != null && sttProviders.contains(sttProvider)) {
    effective = effective.copyWith(sttProvider: sttProvider);
  }
  effective = effective.copyWith(
    sttBaseUrl: use('ICODE_DIVE_STT_BASE_URL'),
    sttModel: use('ICODE_DIVE_STT_MODEL'),
    sttLanguage: use('ICODE_DIVE_STT_LANGUAGE'),
  );
  final policy = use('ICODE_DIVE_POLICY');
  if (policy != null && policyModes.contains(policy)) {
    effective = effective.copyWith(policy: policy);
  }
  final ptt = _env(env, 'ICODE_DIVE_PTT');
  if (ptt != null) {
    effective = effective.copyWith(pttEnabled: ptt.toLowerCase() != 'off');
    overrides.add('ICODE_DIVE_PTT');
  }
  final disableCapture = _env(env, 'ICODE_DIVE_DISABLE_CONTENT_PROTECTION');
  if (disableCapture != null) {
    effective = effective.copyWith(contentProtection: disableCapture != '1');
    overrides.add('ICODE_DIVE_DISABLE_CONTENT_PROTECTION');
  }
  if (effective.sttProvider == 'auto') {
    effective = effective.copyWith(sttProvider: whisper != null ? 'local-whisper' : 'mock');
  }
  return (effective, overrides);
}

SettingsSnapshot buildSettingsSnapshot(
  AppSettings settings,
  Map<String, String> env,
  WhisperPaths? whisper,
) {
  final (effective, overrides) = resolveEffectiveSettings(settings, env, whisper);
  return SettingsSnapshot(
    settings: settings,
    effective: effective,
    envOverrides: overrides,
    whisper: whisper,
  );
}

List<String> buildSidecarArgs({
  required AppSettings settings,
  required Map<String, String> env,
  required String dataDir,
  required WhisperPaths? whisper,
  required bool isWindows,
}) {
  final (e, _) = resolveEffectiveSettings(settings, env, whisper);
  return [
    '--provider', e.provider,
    '--policy', e.policy,
    '--data-dir', dataDir,
    '--bridge', _env(env, 'ICODE_DIVE_BRIDGE') ?? 'auto',
    '--api-key-env', e.apiKeyEnv,
    '--auth-scheme', e.authScheme,
    '--anthropic-version', e.anthropicVersion,
    '--max-tokens', '${e.maxTokens}',
    if (e.baseUrl.isNotEmpty) ...['--base-url', e.baseUrl],
    if (e.model.isNotEmpty) ...['--model', e.model],
    if (e.pttEnabled && isWindows) '--ptt',
    '--stt-provider', e.sttProvider,
    if (e.sttProvider == 'local-whisper' && whisper != null) ...[
      '--whisper-bin', whisper.binary,
      '--whisper-model', whisper.model,
    ],
    if (e.sttProvider == 'openai-compatible') ...[
      if (e.sttBaseUrl.isNotEmpty) ...['--stt-base-url', e.sttBaseUrl],
      if (e.sttModel.isNotEmpty) ...['--stt-model', e.sttModel],
    ],
    if (e.sttLanguage.isNotEmpty) ...['--stt-language', e.sttLanguage],
  ];
}

/// Node-style platform key, e.g. `win32-x64`, used by the whisper manifest.
String currentPlatformKey() {
  final os = Platform.isWindows
      ? 'win32'
      : Platform.isMacOS
          ? 'darwin'
          : Platform.operatingSystem;
  final arch = Abi.current().toString().split('_').last;
  return '$os-$arch';
}

/// Finds whisper-server and its model in [baseDir] (`sidecar/bin/whisper` in
/// development), honouring `ICODE_DIVE_WHISPER_BIN` / `ICODE_DIVE_WHISPER_MODEL`.
WhisperPaths? resolveWhisperPaths({
  required String? baseDir,
  required Map<String, String> env,
  String? platformKey,
}) {
  final key = platformKey ?? currentPlatformKey();
  final exe = key.startsWith('win32') ? 'whisper-server.exe' : 'whisper-server';
  Map<dynamic, dynamic>? manifest;
  if (baseDir != null) {
    try {
      final decoded = jsonDecode(File(p.join(baseDir, 'manifest.json')).readAsStringSync());
      manifest = decoded is Map ? decoded : null;
    } on Object {
      manifest = null;
    }
  }

  // Manifest entries must stay inside the whisper folder.
  String? manifestPath(Object? entry) {
    final value = entry is Map ? entry['path'] : null;
    if (value is! String || value.isEmpty || baseDir == null) {
      return null;
    }
    final resolved = p.normalize(p.join(baseDir, value));
    return p.isWithin(p.normalize(p.absolute(baseDir)), p.absolute(resolved)) ? resolved : null;
  }

  final binaries = manifest?['binaries'];
  final models = manifest?['models'];
  final defaultModel = manifest?['defaultModel'] is String ? manifest!['defaultModel'] as String : 'base';
  final manifestBinary = manifestPath(binaries is Map ? binaries[key] : null) ??
      (baseDir != null ? p.join(baseDir, key, exe) : '');
  final manifestModel = manifestPath(models is Map ? models[defaultModel] : null) ?? '';

  final envBin = _env(env, 'ICODE_DIVE_WHISPER_BIN');
  final envModel = _env(env, 'ICODE_DIVE_WHISPER_MODEL');
  final binary = envBin ?? manifestBinary;
  final model = envModel ?? manifestModel;
  if (binary.isEmpty || model.isEmpty) {
    return null;
  }
  if (envBin != null || envModel != null) {
    return WhisperPaths(binary: binary, model: model);
  }
  if (File(binary).existsSync() && File(model).existsSync()) {
    return WhisperPaths(binary: binary, model: model);
  }
  return null;
}
