import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;

import 'i18n/i18n.dart';

// Port of desktop/src/shared/settings.ts and desktop/src/main/settings.ts. The
// settings.json format is the same as the Electron shell's. Since upstream
// v0.5.13 there are two voice modes: the turn-based Agent mode and the realtime
// providers. Since v0.5.19 Agent mode has a provider preset (MiniMax, DeepSeek,
// Qwen or Claude).

const policyModes = ['dry-run', 'review', 'auto'];

/// `agent`: push-to-talk, a planner with tools and spoken replies.
/// `realtime`: one continuous session with a realtime provider.
const voiceModes = ['agent', 'realtime'];

/// Who plans, transcribes and speaks in Agent mode. Claude only plans; its voice
/// comes from one of the [speechProviders].
const agentProviders = ['minimax', 'deepseek', 'qwen', 'claude'];
const speechProviders = ['minimax', 'qwen', 'deepseek'];

const qwenReasoningEfforts = ['low', 'medium', 'xhigh'];
const claudeEfforts = ['low', 'medium', 'high', 'xhigh', 'max'];

const defaultPlannerBaseUrl = 'https://api.minimaxi.com/v1';
const defaultDeepseekBaseUrl = 'https://api.deepseek.com';
const defaultClaudeBaseUrl = 'https://api.anthropic.com';

/// The API keys kept in OS secure storage. Each has its entry in secrets.json
/// and the environment variable that hands it to the sidecar.
enum ApiKeyKind {
  /// The realtime provider's.
  live('liveApiKey', 'ICODE_DIVE_LIVE_API_KEY'),

  /// MiniMax: planner, speech-to-text and text-to-speech.
  planner('plannerApiKey', 'ICODE_DIVE_PLANNER_API_KEY'),
  deepseek('deepseekApiKey', 'ICODE_DIVE_DEEPSEEK_API_KEY'),

  /// Qwen in Agent mode; Qwen realtime uses [live].
  qwen('qwenApiKey', 'ICODE_DIVE_QWEN_API_KEY'),

  /// Claude as the planner; Claude realtime uses [live].
  claude('claudeApiKey', 'ICODE_DIVE_CLAUDE_API_KEY');

  const ApiKeyKind(this.entry, this.env);

  final String entry;
  final String env;

  /// The key of an agent or speech provider.
  static ApiKeyKind of(String provider) => switch (provider) {
        'deepseek' => deepseek,
        'qwen' => qwen,
        'claude' => claude,
        _ => planner,
      };
}

/// The effort, or null when [value] is not one. `high` and `max` mean `xhigh`.
String? parseQwenReasoningEffort(Object? value) {
  if (value is! String) return null;
  final normalized = value.trim().toLowerCase();
  if (normalized == 'high' || normalized == 'max') return 'xhigh';
  return qwenReasoningEfforts.contains(normalized) ? normalized : null;
}

/// A Bailian workspace id: the host label of the Qwen endpoints.
final _qwenWorkspacePattern = RegExp(r'^[A-Za-z0-9][A-Za-z0-9-]*$');

bool _isHttpUrl(String value) {
  final uri = Uri.tryParse(value);
  return uri != null && const {'http', 'https'}.contains(uri.scheme) && uri.host.isNotEmpty;
}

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
    this.agentProvider = 'minimax',
    this.deepseekBaseUrl = defaultDeepseekBaseUrl,
    this.deepseekModel = 'deepseek-flash',
    this.deepseekTtsVoice = 'stella',
    this.qwenModel = 'qwen3.8-max',
    this.qwenReasoningEffort = 'medium',
    this.qwenAsrModel = 'qwen-audio-3.1-asr-flash',
    this.qwenTtsModel = 'qwen-audio-3.1-tts-plus',
    this.qwenTtsVoice = 'longanhuan_v3.1',
    this.claudeBaseUrl = defaultClaudeBaseUrl,
    this.claudeModel = 'claude-opus-5-6',
    this.claudeEffort = 'medium',
    this.speechProvider = 'minimax',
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

    String nonEmpty(String key, String fallback) {
      final value = str(key, fallback);
      return value.isEmpty ? fallback : value;
    }

    String oneOf(String key, List<String> options, String fallback) {
      final value = str(key, fallback).toLowerCase();
      return options.contains(value) ? value : fallback;
    }

    bool flag(String key, bool fallback) {
      final value = input[key];
      return value is bool ? value : fallback;
    }

    final policy = input['policy'];
    final rawFps = input['liveFps'];
    final fps = rawFps is num && rawFps.isFinite ? rawFps.truncate() : 0;
    final provider = str('liveProvider', d.liveProvider).toLowerCase();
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
      liveRegion: nonEmpty('liveRegion', d.liveRegion),
      liveWorkspaceId: str('liveWorkspaceId', d.liveWorkspaceId),
      liveInputDeviceId: str('liveInputDeviceId', d.liveInputDeviceId),
      liveVideoEnabled: flag('liveVideoEnabled', d.liveVideoEnabled),
      liveSpeakReplies: flag('liveSpeakReplies', d.liveSpeakReplies),
      liveFps: fps > 0 ? fps : d.liveFps,
      plannerBaseUrl: nonEmpty('plannerBaseUrl', d.plannerBaseUrl),
      plannerModel: str('plannerModel', d.plannerModel),
      ttsVoice: str('ttsVoice', d.ttsVoice),
      agentProvider: agentProviders.contains(input['agentProvider']) ? input['agentProvider'] as String : d.agentProvider,
      deepseekBaseUrl: nonEmpty('deepseekBaseUrl', d.deepseekBaseUrl),
      deepseekModel: str('deepseekModel', d.deepseekModel),
      deepseekTtsVoice: str('deepseekTtsVoice', d.deepseekTtsVoice),
      qwenModel: nonEmpty('qwenModel', d.qwenModel),
      qwenReasoningEffort: parseQwenReasoningEffort(input['qwenReasoningEffort']) ?? d.qwenReasoningEffort,
      qwenAsrModel: nonEmpty('qwenAsrModel', d.qwenAsrModel),
      qwenTtsModel: nonEmpty('qwenTtsModel', d.qwenTtsModel),
      qwenTtsVoice: nonEmpty('qwenTtsVoice', d.qwenTtsVoice),
      claudeBaseUrl: nonEmpty('claudeBaseUrl', d.claudeBaseUrl),
      claudeModel: nonEmpty('claudeModel', d.claudeModel),
      claudeEffort: oneOf('claudeEffort', claudeEfforts, d.claudeEffort),
      speechProvider: oneOf('speechProvider', speechProviders, d.speechProvider),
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

  /// Qwen region (`cn-beijing` or `cn-singapore`), in both voice modes.
  final String liveRegion;

  /// Qwen (Bailian) workspace, `ws-…`, in both voice modes.
  final String liveWorkspaceId;

  /// Microphone for realtime voice sessions (a `record` input device id);
  /// empty follows the OS default input device.
  final String liveInputDeviceId;

  /// Shares the active window with the model while a session runs.
  final bool liveVideoEnabled;

  /// Plays the model's spoken replies.
  final bool liveSpeakReplies;
  final int liveFps;

  /// Agent mode with MiniMax: the endpoint (planner, speech-to-text and
  /// text-to-speech), the planner model and the voice of the replies.
  final String plannerBaseUrl;
  final String plannerModel;
  final String ttsVoice;

  /// Agent mode's provider ([agentProviders]).
  final String agentProvider;
  final String deepseekBaseUrl;
  final String deepseekModel;
  final String deepseekTtsVoice;
  final String qwenModel;

  /// One of [qwenReasoningEfforts].
  final String qwenReasoningEffort;
  final String qwenAsrModel;
  final String qwenTtsModel;
  final String qwenTtsVoice;
  final String claudeBaseUrl;
  final String claudeModel;

  /// One of [claudeEfforts].
  final String claudeEffort;

  /// Who transcribes and speaks when Claude plans ([speechProviders]).
  final String speechProvider;

  /// Who transcribes and speaks in Agent mode (`effectiveSpeechProvider`).
  String get effectiveSpeechProvider => agentProvider == 'claude' ? speechProvider : agentProvider;

  /// The API keys the selected voice mode and providers need.
  Set<ApiKeyKind> get neededKeys => agentMode
      ? {ApiKeyKind.of(agentProvider), ApiKeyKind.of(effectiveSpeechProvider)}
      : const {ApiKeyKind.live};

  /// These settings with another [agentProvider]. Going to Claude also picks who
  /// speaks: the previous provider when it is ready ([hasKey], and a workspace
  /// for Qwen), else the first one that is.
  AppSettings withAgentProvider(String provider, bool Function(ApiKeyKind kind) hasKey) {
    if (provider != 'claude' || agentProvider == 'claude') return copyWith(agentProvider: provider);
    bool ready(String speech) =>
        hasKey(ApiKeyKind.of(speech)) && (speech != 'qwen' || liveWorkspaceId.trim().isNotEmpty);
    return copyWith(
      agentProvider: provider,
      speechProvider: [agentProvider, 'qwen', 'minimax', 'deepseek'].firstWhere(ready, orElse: () => agentProvider),
    );
  }

  /// The planner model of [agentProvider]; may be empty (the sidecar's default).
  String get agentModel => switch (agentProvider) {
        'deepseek' => deepseekModel,
        'qwen' => qwenModel,
        'claude' => claudeModel,
        _ => plannerModel,
      }
          .trim();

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
        'agentProvider': agentProvider,
        'deepseekBaseUrl': deepseekBaseUrl,
        'deepseekModel': deepseekModel,
        'deepseekTtsVoice': deepseekTtsVoice,
        'qwenModel': qwenModel,
        'qwenReasoningEffort': qwenReasoningEffort,
        'qwenAsrModel': qwenAsrModel,
        'qwenTtsModel': qwenTtsModel,
        'qwenTtsVoice': qwenTtsVoice,
        'claudeBaseUrl': claudeBaseUrl,
        'claudeModel': claudeModel,
        'claudeEffort': claudeEffort,
        'speechProvider': speechProvider,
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
    String? agentProvider,
    String? deepseekBaseUrl,
    String? deepseekModel,
    String? deepseekTtsVoice,
    String? qwenModel,
    String? qwenReasoningEffort,
    String? qwenAsrModel,
    String? qwenTtsModel,
    String? qwenTtsVoice,
    String? claudeBaseUrl,
    String? claudeModel,
    String? claudeEffort,
    String? speechProvider,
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
        agentProvider: agentProvider ?? this.agentProvider,
        deepseekBaseUrl: deepseekBaseUrl ?? this.deepseekBaseUrl,
        deepseekModel: deepseekModel ?? this.deepseekModel,
        deepseekTtsVoice: deepseekTtsVoice ?? this.deepseekTtsVoice,
        qwenModel: qwenModel ?? this.qwenModel,
        qwenReasoningEffort: qwenReasoningEffort ?? this.qwenReasoningEffort,
        qwenAsrModel: qwenAsrModel ?? this.qwenAsrModel,
        qwenTtsModel: qwenTtsModel ?? this.qwenTtsModel,
        qwenTtsVoice: qwenTtsVoice ?? this.qwenTtsVoice,
        claudeBaseUrl: claudeBaseUrl ?? this.claudeBaseUrl,
        claudeModel: claudeModel ?? this.claudeModel,
        claudeEffort: claudeEffort ?? this.claudeEffort,
        speechProvider: speechProvider ?? this.speechProvider,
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
    const maxUrl = 512, maxName = 128;
    if ([plannerBaseUrl, deepseekBaseUrl, claudeBaseUrl].any((url) => url.length > maxUrl) ||
        [
          plannerModel, ttsVoice, deepseekModel, deepseekTtsVoice, //
          qwenModel, qwenAsrModel, qwenTtsModel, qwenTtsVoice, claudeModel,
        ].any((name) => name.length > maxName)) {
      return t('settings.error.providerSettingsTooLong');
    }
    // The sidecar refuses to start with a bad URL, whichever provider is
    // selected. Empty ones mean the default.
    for (final (url, error) in [
      (plannerBaseUrl, 'flutter.error.plannerBaseUrl'),
      (deepseekBaseUrl, 'flutter.error.deepseekBaseUrl'),
      (claudeBaseUrl, 'settings.error.claudeBaseUrlInvalid'),
    ]) {
      if (url.trim().isNotEmpty && !_isHttpUrl(url.trim())) return t(error);
    }
    if (liveFps <= 0 || liveFps > 60) return t('settings.error.liveFpsRange');
    if (!agentMode && liveProvider.trim().isEmpty) return t('settings.error.realtimeProviderRequired');
    // Claude with Qwen speech needs the workspace too.
    if (agentMode ? effectiveSpeechProvider == 'qwen' : liveProvider == 'qwen') {
      final workspace = liveWorkspaceId.trim();
      if (workspace.isEmpty) return t('settings.error.qwenWorkspaceRequired');
      if (!_qwenWorkspacePattern.hasMatch(workspace)) return t('settings.error.qwenWorkspaceInvalid');
    }
    return null;
  }
}

class SettingsSnapshot {
  const SettingsSnapshot({
    required this.settings,
    this.configuredKeys = const {},
    this.dataDir,
  });

  /// What settings.json holds; the sidecar runs with exactly these values.
  final AppSettings settings;

  /// Which API keys are stored in OS secure storage. The keys themselves never
  /// leave the main engine's secret store.
  final Set<ApiKeyKind> configuredKeys;
  final String? dataDir;
}

/// Changes to the stored API keys that travel with a settings save. A non-empty
/// value in [keys] replaces the stored one and [clear] removes it; a key that is
/// not mentioned stays as it is.
class SecretUpdate {
  const SecretUpdate({this.keys = const {}, this.clear = const {}});

  final Map<ApiKeyKind, String> keys;
  final Set<ApiKeyKind> clear;

  bool get isEmpty => clear.isEmpty && keys.values.every((key) => key.trim().isEmpty);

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

/// Content protection can be switched off for a single launch with
/// `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1`.
bool settingsContentProtection(AppSettings settings, Map<String, String> env) {
  if (env['ICODE_DIVE_DISABLE_CONTENT_PROTECTION'] == '1') {
    return false;
  }
  return settings.contentProtection;
}

/// The sidecar's flags. The realtime provider is chosen per session
/// (`live.start`); the Agent mode's providers, endpoints, models and voices are
/// fixed at start.
List<String> buildSidecarArgs({
  required AppSettings settings,
  required Map<String, String> env,
  required String dataDir,
}) {
  final baseUrl = settings.plannerBaseUrl.trim();
  final workspace = settings.liveWorkspaceId.trim();
  final optional = {
    '--planner-model': settings.plannerModel,
    '--tts-voice': settings.ttsVoice,
    '--deepseek-base-url': settings.deepseekBaseUrl,
    '--deepseek-model': settings.deepseekModel,
    '--deepseek-tts-voice': settings.deepseekTtsVoice,
    // The sidecar exits on a malformed workspace even when Qwen is not used.
    if (_qwenWorkspacePattern.hasMatch(workspace)) '--qwen-workspace-id': workspace,
    '--qwen-region': settings.liveRegion,
    '--qwen-model': settings.qwenModel,
    '--qwen-reasoning-effort': settings.qwenReasoningEffort,
    '--qwen-asr-model': settings.qwenAsrModel,
    '--qwen-tts-model': settings.qwenTtsModel,
    '--qwen-tts-voice': settings.qwenTtsVoice,
    '--claude-base-url': settings.claudeBaseUrl,
    '--claude-model': settings.claudeModel,
    '--claude-effort': settings.claudeEffort,
  };
  return [
    '--policy', settings.policy,
    '--data-dir', dataDir,
    '--bridge', _env(env, 'ICODE_DIVE_BRIDGE') ?? 'auto',
    '--agent-provider', settings.agentProvider,
    '--speech-provider', settings.effectiveSpeechProvider,
    if (baseUrl.isNotEmpty) ...[
      '--planner-base-url', baseUrl, //
      '--stt-base-url', baseUrl,
      '--tts-base-url', baseUrl,
    ],
    for (final MapEntry(key: flag, :value) in optional.entries)
      if (value.trim().isNotEmpty) ...[flag, value.trim()],
  ];
}

/// The sidecar's environment: the app's own, with the variable of every
/// [ApiKeyKind] set to the stored key or removed when there is none.
Map<String, String> buildSidecarEnvironment(Map<String, String> env, Map<ApiKeyKind, String> keys) {
  final next = Map<String, String>.of(env);
  for (final kind in ApiKeyKind.values) {
    next.remove(kind.env);
    final key = keys[kind] ?? '';
    if (key.isNotEmpty) next[kind.env] = key;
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
