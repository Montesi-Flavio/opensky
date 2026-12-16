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
    this.onboardingComplete = false,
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
    final anthropicVersion = str('anthropicVersion', d.anthropicVersion);

    return AppSettings(
      provider: oneOf('provider', modelProviders, d.provider),
      baseUrl: str('baseUrl', d.baseUrl),
      model: str('model', d.model),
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
      onboardingComplete: flag('onboardingComplete', d.onboardingComplete),
    );
  }

  final String provider;
  final String baseUrl;
  final String model;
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

  /// Set when the first-run setup guide was finished.
  final bool onboardingComplete;

  Map<String, Object> toJson() => {
        'version': 1,
        'provider': provider,
        'baseUrl': baseUrl,
        'model': model,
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
        'onboardingComplete': onboardingComplete,
      };

  AppSettings copyWith({
    String? provider,
    String? baseUrl,
    String? model,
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
    bool? onboardingComplete,
  }) =>
      AppSettings(
        provider: provider ?? this.provider,
        baseUrl: baseUrl ?? this.baseUrl,
        model: model ?? this.model,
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
        onboardingComplete: onboardingComplete ?? this.onboardingComplete,
      );

  @override
  bool operator ==(Object other) =>
      other is AppSettings && jsonEncode(toJson()) == jsonEncode(other.toJson());

  @override
  int get hashCode => jsonEncode(toJson()).hashCode;

  /// Same checks as `validateSettings`; returns an error message or null.
  String? validate() {
    if (!modelProviders.contains(provider)) return 'unsupported provider: $provider';
    if (!sttProviders.contains(sttProvider)) return 'unsupported STT provider: $sttProvider';
    if (!policyModes.contains(policy)) return 'unsupported policy: $policy';
    if (!authSchemes.contains(authScheme)) return 'unsupported auth scheme: $authScheme';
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
    required this.whisper,
    required this.apiKeyConfigured,
  });

  /// What settings.json holds; the sidecar runs with exactly these values.
  final AppSettings settings;
  final WhisperPaths? whisper;

  /// Whether an API key is stored in OS secure storage. The key itself never
  /// leaves the main process's secret store.
  final bool apiKeyConfigured;
}

/// A change to the stored API key that travels with a settings save: a
/// non-empty [apiKey] replaces the stored key, [clear] removes it.
class SecretUpdate {
  const SecretUpdate.replace(String this.apiKey) : clear = false;
  const SecretUpdate.remove()
      : apiKey = null,
        clear = true;

  final String? apiKey;
  final bool clear;
}

AppSettings loadSettingsFile(String path) {
  try {
    final raw = jsonDecode(File(path).readAsStringSync());
    final settings = AppSettings.fromJson(raw);
    // Older builds stored an apiKeyEnv field (and in the worst case a pasted
    // API key). Drop it from disk on load so it never lingers there.
    if (raw is Map && raw.containsKey('apiKeyEnv')) {
      try {
        _writeSettingsSync(path, settings);
      } on Object {
        // Best-effort scrub; the field is already ignored in memory.
      }
    }
    return settings;
  } on Object {
    return const AppSettings();
  }
}

String _encodeSettings(AppSettings settings) =>
    '${const JsonEncoder.withIndent('  ').convert(settings.toJson())}\n';

void _writeSettingsSync(String path, AppSettings settings) {
  Directory(p.dirname(path)).createSync(recursive: true);
  final temp = File('$path.tmp')..writeAsStringSync(_encodeSettings(settings));
  temp.renameSync(path);
}

Future<void> saveSettingsFile(String path, AppSettings settings) async {
  await Directory(p.dirname(path)).create(recursive: true);
  final temp = File('$path.tmp');
  await temp.writeAsString(_encodeSettings(settings));
  await temp.rename(path);
}

/// Like `validateRawSettings`: a max-tokens value the user typed that is not a
/// positive integer is an error rather than silently replaced by the default.
AppSettings validateRawSettings(Map<String, Object?> raw) {
  final maxTokens = raw['maxTokens'];
  if (maxTokens != null &&
      !(maxTokens is int && maxTokens > 0 && maxTokens <= 9007199254740991)) {
    throw SettingsException('maxTokens must be a positive integer');
  }
  final settings = AppSettings.fromJson(raw);
  final error = settings.validate();
  if (error != null) {
    throw SettingsException(error);
  }
  return settings;
}

String? _env(Map<String, String> env, String name) {
  final value = env[name]?.trim();
  return value == null || value.isEmpty ? null : value;
}

/// The environment variable through which the main process hands the stored
/// API key to the sidecar.
const sidecarApiKeyEnv = 'ICODE_DIVE_API_KEY';

/// Content protection can be switched off for a single launch with
/// `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1`.
bool settingsContentProtection(AppSettings settings, Map<String, String> env) {
  if (env['ICODE_DIVE_DISABLE_CONTENT_PROTECTION'] == '1') {
    return false;
  }
  return settings.contentProtection;
}

List<String> buildSidecarArgs({
  required AppSettings settings,
  required Map<String, String> env,
  required String dataDir,
  required WhisperPaths? whisper,
  required bool isWindows,
}) {
  final s = settings;
  // Test/release-smoke launch switch only; user configuration lives in Settings.
  final sttEnv = _env(env, 'ICODE_DIVE_STT_PROVIDER')?.toLowerCase();
  var sttProvider = sttEnv != null && sttProviders.contains(sttEnv) ? sttEnv : s.sttProvider;
  if (sttProvider == 'auto') {
    sttProvider = whisper != null ? 'local-whisper' : 'mock';
  }
  final pttDisabled = _env(env, 'ICODE_DIVE_PTT')?.toLowerCase() == 'off';
  return [
    '--provider', s.provider,
    '--policy', s.policy,
    '--data-dir', dataDir,
    '--bridge', _env(env, 'ICODE_DIVE_BRIDGE') ?? 'auto',
    // The key is injected into the sidecar's private environment from OS
    // secure storage; there is no user-facing variable name any more.
    '--api-key-env', sidecarApiKeyEnv,
    '--auth-scheme', s.authScheme,
    '--anthropic-version', s.anthropicVersion,
    '--max-tokens', '${s.maxTokens}',
    if (s.baseUrl.isNotEmpty) ...['--base-url', s.baseUrl],
    if (s.model.isNotEmpty) ...['--model', s.model],
    if (s.pttEnabled && !pttDisabled && isWindows) '--ptt',
    '--stt-provider', sttProvider,
    if (sttProvider == 'local-whisper' && whisper != null) ...[
      '--whisper-bin', whisper.binary,
      '--whisper-model', whisper.model,
    ],
    if (sttProvider == 'openai-compatible') ...[
      if (s.sttBaseUrl.isNotEmpty) ...['--stt-base-url', s.sttBaseUrl],
      if (s.sttModel.isNotEmpty) ...['--stt-model', s.sttModel],
    ],
    if (s.sttLanguage.isNotEmpty) ...['--stt-language', s.sttLanguage],
  ];
}

/// The sidecar's environment: the app's own, with [sidecarApiKeyEnv] set to the
/// stored key or removed when there is none.
Map<String, String> buildSidecarEnvironment(Map<String, String> env, String? apiKey) {
  final next = Map<String, String>.of(env)..remove(sidecarApiKeyEnv);
  if (apiKey != null && apiKey.isNotEmpty) {
    next[sidecarApiKeyEnv] = apiKey;
  }
  return next;
}

List<int>? _parseIPv4(String host) {
  final parts = host.split('.');
  if (parts.length != 4) return null;
  final octets = <int>[];
  for (final part in parts) {
    if (!RegExp(r'^(0|[1-9]\d{0,2})$').hasMatch(part)) return null;
    final value = int.parse(part);
    if (value > 255) return null;
    octets.add(value);
  }
  return octets;
}

bool _isPrivateIPv4(List<int> o) {
  final [a, b, c, d] = o;
  return (a == 0 && b == 0 && c == 0 && d == 0) ||
      a == 10 ||
      a == 127 ||
      (a == 100 && b >= 64 && b <= 127) ||
      (a == 169 && b == 254) ||
      (a == 172 && b >= 16 && b <= 31) ||
      (a == 192 && b == 168);
}

List<int>? _parseIPv6(String host) {
  var value = host.trim().toLowerCase();
  if (value.startsWith('[') && value.endsWith(']')) {
    value = value.substring(1, value.length - 1);
  }
  final zone = value.indexOf('%');
  if (zone >= 0) value = value.substring(0, zone);
  if (!value.contains(':')) return null;
  final lastColon = value.lastIndexOf(':');
  final tail = value.substring(lastColon + 1);
  if (tail.contains('.')) {
    final octets = _parseIPv4(tail);
    if (octets == null) return null;
    final high = ((octets[0] << 8) | octets[1]).toRadixString(16);
    final low = ((octets[2] << 8) | octets[3]).toRadixString(16);
    value = '${value.substring(0, lastColon + 1)}$high:$low';
  }
  final firstDouble = value.indexOf('::');
  if (firstDouble >= 0 && value.indexOf('::', firstDouble + 1) >= 0) return null;
  List<String> groups;
  if (firstDouble >= 0) {
    final left = value.substring(0, firstDouble);
    final right = value.substring(firstDouble + 2);
    final leftGroups = left.isEmpty ? <String>[] : left.split(':');
    final rightGroups = right.isEmpty ? <String>[] : right.split(':');
    final missing = 8 - leftGroups.length - rightGroups.length;
    if (missing < 1) return null;
    groups = [...leftGroups, ...List.filled(missing, '0'), ...rightGroups];
  } else {
    groups = value.split(':');
    if (groups.length != 8) return null;
  }
  final hextets = <int>[];
  for (final group in groups) {
    if (!RegExp(r'^[0-9a-f]{1,4}$').hasMatch(group)) return null;
    hextets.add(int.parse(group, radix: 16));
  }
  return hextets;
}

bool _isPrivateIPv6(List<int> h) {
  if (h.length != 8) return false;
  if (h.take(7).every((part) => part == 0) && h[7] == 1) return true;
  if ((h[0] & 0xfe00) == 0xfc00) return true;
  if ((h[0] & 0xffc0) == 0xfe80) return true;
  if (h.take(5).every((part) => part == 0) && h[5] == 0xffff) {
    return _isPrivateIPv4([h[6] >> 8, h[6] & 0xff, h[7] >> 8, h[7] & 0xff]);
  }
  return false;
}

bool _isLocalHostname(String hostname) {
  var host = hostname.trim().toLowerCase();
  if (host.endsWith('.')) host = host.substring(0, host.length - 1);
  if (host.contains(':')) {
    final hextets = _parseIPv6(host);
    return hextets != null && _isPrivateIPv6(hextets);
  }
  final octets = _parseIPv4(host);
  if (octets != null) return _isPrivateIPv4(octets);
  return host == 'localhost' || host.endsWith('.localhost') || host.endsWith('.local');
}

/// Whether [baseUrl] points at this machine or a private network, where a model
/// server may run without an API key.
bool isLocalEndpoint(String baseUrl) {
  final uri = Uri.tryParse(baseUrl.trim());
  return uri != null && uri.hasScheme && _isLocalHostname(uri.host);
}

/// Generic protocol/base-URL/key checks run before saving and testing a model
/// connection. No vendor presets or vendor-specific defaults are applied.
String? modelConnectionError(String provider, String baseUrl, {required bool hasApiKey}) {
  if (provider == 'mock') return null;
  final raw = baseUrl.trim();
  if (raw.isEmpty) return 'Base URL is required.';
  final parsed = Uri.tryParse(raw);
  if (parsed == null || !parsed.hasScheme) {
    return 'Base URL must be a valid URL.';
  }
  if (parsed.scheme != 'http' && parsed.scheme != 'https') {
    return 'Base URL must start with http:// or https://.';
  }
  if (parsed.host.isEmpty) {
    return 'Base URL must be a valid URL.';
  }
  final path = parsed.path.replaceAll(RegExp(r'/+$'), '');
  if (provider == 'openai-compatible' && RegExp(r'/anthropic/?$', caseSensitive: false).hasMatch(path)) {
    return 'This Base URL ends with /anthropic. Switch Protocol to Anthropic-compatible, or use the OpenAI-compatible Base URL.';
  }
  if (!hasApiKey && !_isLocalHostname(parsed.host)) {
    return 'Enter an API key to continue.';
  }
  return null;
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
