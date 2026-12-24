import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;

import 'i18n/i18n.dart';

// Port of desktop/src/shared/settings.ts and desktop/src/main/settings.ts. The
// settings.json format is the same as the Electron shell's. Since upstream
// v0.5.13 there are two voice modes: the turn-based Agent mode (MiniMax) and the
// realtime providers.

const policyModes = ['dry-run', 'review', 'auto'];

/// `agent`: push-to-talk, a MiniMax planner with tools and spoken replies.
/// `realtime`: one continuous session with a realtime provider.
const voiceModes = ['agent', 'realtime'];

const defaultPlannerBaseUrl = 'https://api.minimaxi.com/v1';

/// How much the overlay animates AI actions (ActionFeedbackMode): `auto`
/// follows the OS animation setting.
const actionFeedbackModes = ['auto', 'full', 'subtle', 'off'];

/// The mode, or null when [value] is not one.
String? parseActionFeedback(Object? value) {
  if (value is! String) return null;
  final normalized = value.trim();
  return actionFeedbackModes.contains(normalized) ? normalized : null;
}

class SettingsException implements Exception {
  SettingsException(this.message);

  final String message;

  @override
  String toString() => message;
}

class AppSettings {
  const AppSettings({
    this.voiceMode = 'agent',
    this.liveProvider = '',
    this.liveModel = '',
    this.liveRegion = 'cn-beijing',
    this.liveWorkspaceId = '',
    this.liveInputDeviceId = '',
    this.liveVideoEnabled = true,
    this.liveSpeakReplies = true,
    this.liveFps = 1,
    this.plannerBaseUrl = defaultPlannerBaseUrl,
    this.plannerModel = 'MiniMax-M4',
    this.ttsVoice = 'English_Graceful_Lady',
    this.policy = 'review',
    this.contentProtection = true,
    this.fileSearch = false,
    this.rememberConversations = true,
    this.actionFeedback = 'auto',
    this.onboardingComplete = false,
    this.language = 'system',
  });

  /// Like `normalizeSettings`: unknown or invalid values fall back to defaults.
  factory AppSettings.fromJson(Object? raw) {
    final input = raw is Map ? raw : const {};
    const d = AppSettings();
    String str(String key, String fallback) {
      final value = input[key];
      return value is String ? value.trim() : fallback;
    }

    bool flag(String key, bool fallback) {
      final value = input[key];
      return value is bool ? value : fallback;
    }

    final policy = input['policy'];
    final rawFps = input['liveFps'];
    final fps = rawFps is num && rawFps.isFinite ? rawFps.truncate() : 0;
    final region = str('liveRegion', d.liveRegion);
    final provider = str('liveProvider', d.liveProvider).toLowerCase();
    final plannerBaseUrl = str('plannerBaseUrl', d.plannerBaseUrl);
    final voiceMode = input['voiceMode'];

    return AppSettings(
      // Files from before v0.5.13 have no voice mode. Upstream moves them all to
      // Agent mode; here a configured realtime provider keeps being used, so an
      // update never switches the user to a service without a key.
      voiceMode: voiceModes.contains(voiceMode)
          ? voiceMode as String
          : voiceMode == null && provider.isNotEmpty
              ? 'realtime'
              : d.voiceMode,
      liveProvider: provider,
      liveModel: str('liveModel', d.liveModel),
      liveRegion: region.isEmpty ? d.liveRegion : region,
      liveWorkspaceId: str('liveWorkspaceId', d.liveWorkspaceId),
      liveInputDeviceId: str('liveInputDeviceId', d.liveInputDeviceId),
      liveVideoEnabled: flag('liveVideoEnabled', d.liveVideoEnabled),
      liveSpeakReplies: flag('liveSpeakReplies', d.liveSpeakReplies),
      liveFps: fps > 0 ? fps : d.liveFps,
      plannerBaseUrl: plannerBaseUrl.isEmpty ? d.plannerBaseUrl : plannerBaseUrl,
      plannerModel: str('plannerModel', d.plannerModel),
      ttsVoice: str('ttsVoice', d.ttsVoice),
      policy: policy is String && policyModes.contains(policy) ? policy : d.policy,
      contentProtection: flag('contentProtection', d.contentProtection),
      fileSearch: flag('fileSearch', d.fileSearch),
      rememberConversations: flag('rememberConversations', d.rememberConversations),
      actionFeedback: parseActionFeedback(input['actionFeedback']) ?? d.actionFeedback,
      onboardingComplete: flag('onboardingComplete', d.onboardingComplete),
      language: isLanguageSetting(input['language']) ? input['language'] as String : d.language,
    );
  }

  /// `agent` or `realtime` ([voiceModes]).
  final String voiceMode;
  bool get agentMode => voiceMode == 'agent';

  /// Realtime provider id (`qwen`, `gemini`, `mock`, …); empty until chosen.
  final String liveProvider;
  final String liveModel;

  /// Qwen region (`cn-beijing` or `cn-singapore`).
  final String liveRegion;

  /// Qwen (Bailian) workspace, `ws-…`.
  final String liveWorkspaceId;

  /// Microphone for realtime voice sessions (a `record` input device id);
  /// empty follows the OS default input device.
  final String liveInputDeviceId;

  /// Shares the active window with the model while a session runs.
  final bool liveVideoEnabled;

  /// Plays the model's spoken replies.
  final bool liveSpeakReplies;
  final int liveFps;

  /// Agent mode: the MiniMax endpoint (planner, speech-to-text and
  /// text-to-speech), the planner model and the voice of the replies.
  final String plannerBaseUrl;
  final String plannerModel;
  final String ttsVoice;
  final String policy;

  /// Keeps the app's windows out of screenshots and screen sharing.
  final bool contentProtection;

  /// Lets the model search file and folder names on the local disks
  /// (`find_files`). Off until the user turns it on.
  final bool fileSearch;

  /// Saves what is said in a session and gives it to the next one when that
  /// starts shortly after (fork addition).
  final bool rememberConversations;

  /// Overlay feedback for AI actions: `auto`, `full`, `subtle` or `off`.
  final String actionFeedback;

  /// Set when the first-run setup guide was finished.
  final bool onboardingComplete;

  /// UI language: `system` (follow the OS), `en`, `zh-CN` or `it`.
  final String language;

  Map<String, Object> toJson() => {
        'version': 1,
        'voiceMode': voiceMode,
        'liveProvider': liveProvider,
        'liveModel': liveModel,
        'liveRegion': liveRegion,
        'liveWorkspaceId': liveWorkspaceId,
        'liveInputDeviceId': liveInputDeviceId,
        'liveVideoEnabled': liveVideoEnabled,
        'liveSpeakReplies': liveSpeakReplies,
        'liveFps': liveFps,
        'plannerBaseUrl': plannerBaseUrl,
        'plannerModel': plannerModel,
        'ttsVoice': ttsVoice,
        'policy': policy,
        'contentProtection': contentProtection,
        'fileSearch': fileSearch,
        'rememberConversations': rememberConversations,
        'actionFeedback': actionFeedback,
        'onboardingComplete': onboardingComplete,
        'language': language,
      };

  AppSettings copyWith({
    String? voiceMode,
    String? liveProvider,
    String? liveModel,
    String? liveRegion,
    String? liveWorkspaceId,
    String? liveInputDeviceId,
    bool? liveVideoEnabled,
    bool? liveSpeakReplies,
    int? liveFps,
    String? plannerBaseUrl,
    String? plannerModel,
    String? ttsVoice,
    String? policy,
    bool? contentProtection,
    bool? fileSearch,
    bool? rememberConversations,
    String? actionFeedback,
    bool? onboardingComplete,
    String? language,
  }) =>
      AppSettings(
        voiceMode: voiceMode ?? this.voiceMode,
        liveProvider: liveProvider ?? this.liveProvider,
        liveModel: liveModel ?? this.liveModel,
        liveRegion: liveRegion ?? this.liveRegion,
        liveWorkspaceId: liveWorkspaceId ?? this.liveWorkspaceId,
        liveInputDeviceId: liveInputDeviceId ?? this.liveInputDeviceId,
        liveVideoEnabled: liveVideoEnabled ?? this.liveVideoEnabled,
        liveSpeakReplies: liveSpeakReplies ?? this.liveSpeakReplies,
        liveFps: liveFps ?? this.liveFps,
        plannerBaseUrl: plannerBaseUrl ?? this.plannerBaseUrl,
        plannerModel: plannerModel ?? this.plannerModel,
        ttsVoice: ttsVoice ?? this.ttsVoice,
        policy: policy ?? this.policy,
        contentProtection: contentProtection ?? this.contentProtection,
        fileSearch: fileSearch ?? this.fileSearch,
        rememberConversations: rememberConversations ?? this.rememberConversations,
        actionFeedback: actionFeedback ?? this.actionFeedback,
        onboardingComplete: onboardingComplete ?? this.onboardingComplete,
        language: language ?? this.language,
      );

  @override
  bool operator ==(Object other) =>
      other is AppSettings && jsonEncode(toJson()) == jsonEncode(other.toJson());

  @override
  int get hashCode => jsonEncode(toJson()).hashCode;

  /// Same checks as `validateSettings`; returns an error message in [locale]
  /// or null.
  String? validate([DiveLocale locale = DiveLocale.en]) {
    String t(String key, [MessageParams? params]) => translate(locale, key, params);
    if (!policyModes.contains(policy)) return t('settings.error.unsupportedPolicy', {'policy': policy});
    if (liveProvider.length > 64 || liveWorkspaceId.length > 128) {
      return t('settings.error.providerSettingsTooLong');
    }
    if (liveInputDeviceId.length > 256) return t('settings.error.inputDeviceIdTooLong');
    if (plannerBaseUrl.length > 512 || plannerModel.length > 128 || ttsVoice.length > 128) {
      return t('settings.error.providerSettingsTooLong');
    }
    final baseUrl = plannerBaseUrl.trim();
    final uri = Uri.tryParse(baseUrl);
    if (baseUrl.isNotEmpty && (uri == null || !const {'http', 'https'}.contains(uri.scheme) || uri.host.isEmpty)) {
      // The sidecar refuses to start with it.
      return t('flutter.error.plannerBaseUrl');
    }
    if (liveFps <= 0 || liveFps > 60) return t('settings.error.liveFpsRange');
    if (!agentMode) {
      if (liveProvider.trim().isEmpty) return t('settings.error.realtimeProviderRequired');
      if (liveProvider == 'qwen' && liveWorkspaceId.trim().isEmpty) {
        return t('settings.error.qwenWorkspaceRequired');
      }
    }
    return null;
  }
}

class SettingsSnapshot {
  const SettingsSnapshot({
    required this.settings,
    required this.liveApiKeyConfigured,
    this.plannerApiKeyConfigured = false,
    this.dataDir,
  });

  /// What settings.json holds; the sidecar runs with exactly these values.
  final AppSettings settings;

  /// Whether a realtime provider API key is stored in OS secure storage. The
  /// key itself never leaves the main engine's secret store.
  final bool liveApiKeyConfigured;

  /// The same for the MiniMax key of Agent mode.
  final bool plannerApiKeyConfigured;
  final String? dataDir;
}

/// Changes to the stored API keys that travel with a settings save. For each
/// key a non-empty value replaces the stored one and `clear…` removes it; a key
/// that is not mentioned stays as it is.
class SecretUpdate {
  const SecretUpdate({
    this.liveApiKey,
    this.clearLiveApiKey = false,
    this.plannerApiKey,
    this.clearPlannerApiKey = false,
  });

  final String? liveApiKey;
  final bool clearLiveApiKey;
  final String? plannerApiKey;
  final bool clearPlannerApiKey;

  bool get isEmpty =>
      !clearLiveApiKey &&
      !clearPlannerApiKey &&
      (liveApiKey ?? '').trim().isEmpty &&
      (plannerApiKey ?? '').trim().isEmpty;

  /// This update, or null when it changes nothing.
  SecretUpdate? get orNull => isEmpty ? null : this;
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

/// Like `validateRawSettings`: normalizes [raw] and throws on invalid values.
AppSettings validateRawSettings(Map<String, Object?> raw, [DiveLocale locale = DiveLocale.en]) {
  final settings = AppSettings.fromJson(raw);
  final error = settings.validate(locale);
  if (error != null) {
    throw SettingsException(error);
  }
  return settings;
}

String? _env(Map<String, String> env, String name) {
  final value = env[name]?.trim();
  return value == null || value.isEmpty ? null : value;
}

/// The environment variable through which the main engine hands the stored
/// realtime API key to the sidecar.
const sidecarLiveApiKeyEnv = 'ICODE_DIVE_LIVE_API_KEY';

/// The same for the MiniMax key of Agent mode (planner, speech-to-text and
/// text-to-speech).
const sidecarPlannerApiKeyEnv = 'ICODE_DIVE_PLANNER_API_KEY';

/// Content protection can be switched off for a single launch with
/// `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1`.
bool settingsContentProtection(AppSettings settings, Map<String, String> env) {
  if (env['ICODE_DIVE_DISABLE_CONTENT_PROTECTION'] == '1') {
    return false;
  }
  return settings.contentProtection;
}

/// The sidecar's flags. The realtime provider is chosen per session
/// (`live.start`); the Agent mode's endpoint, model and voice are fixed at start.
List<String> buildSidecarArgs({
  required AppSettings settings,
  required Map<String, String> env,
  required String dataDir,
}) {
  final baseUrl = settings.plannerBaseUrl.trim();
  final model = settings.plannerModel.trim();
  final voice = settings.ttsVoice.trim();
  return [
    '--policy', settings.policy,
    '--data-dir', dataDir,
    '--bridge', _env(env, 'ICODE_DIVE_BRIDGE') ?? 'auto',
    if (baseUrl.isNotEmpty) ...[
      '--planner-base-url', baseUrl, //
      '--stt-base-url', baseUrl,
      '--tts-base-url', baseUrl,
    ],
    if (model.isNotEmpty) ...['--planner-model', model],
    if (voice.isNotEmpty) ...['--tts-voice', voice],
  ];
}

/// The sidecar's environment: the app's own, with [sidecarLiveApiKeyEnv] and
/// [sidecarPlannerApiKeyEnv] set to the stored keys or removed when there is
/// none.
Map<String, String> buildSidecarEnvironment(Map<String, String> env, String? liveApiKey, [String? plannerApiKey]) {
  final next = Map<String, String>.of(env);
  for (final (name, key) in [(sidecarLiveApiKeyEnv, liveApiKey), (sidecarPlannerApiKeyEnv, plannerApiKey)]) {
    next.remove(name);
    if (key != null && key.isNotEmpty) next[name] = key;
  }
  return next;
}

/// Keeps the `ws-…` id when a whole Bailian workspace URL is pasted.
String normalizeWorkspaceIdInput(String value) {
  final match = RegExp(r'ws-[A-Za-z0-9-]+', caseSensitive: false).firstMatch(value);
  return match != null ? match.group(0)! : value;
}

/// One line about what a realtime provider needs, in [locale]; [fallback]
/// (default: "Realtime voice + vision model") for providers without one.
String liveProviderSummary(String providerId, {DiveLocale locale = DiveLocale.en, String? fallback}) =>
    switch (providerId) {
      'qwen' || 'gemini' || 'claude' || 'mock' => translate(locale, 'provider.summary.$providerId'),
      _ => fallback ?? translate(locale, 'provider.summary.realtimeVoiceVision'),
    };
