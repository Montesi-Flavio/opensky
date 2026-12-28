import 'settings.dart';

// Port of desktop/src/renderer/settingsMeta.ts.

enum SettingsGroup {
  model('◇'),
  approval('⬡'),
  desktop('▤'),
  privacy('◌'),
  about('ⓘ');

  const SettingsGroup(this.icon);

  final String icon;

  /// Catalog keys of the group's label and description.
  String get labelKey => 'settings.group.$name.label';
  String get descriptionKey => 'settings.group.$name.description';
}

/// The fields of Agent mode shown in the Model group.
const plannerSettingFields = [
  'plannerBaseUrl',
  'plannerModel',
  'ttsVoice',
  'agentProvider',
  'deepseekBaseUrl',
  'deepseekModel',
  'deepseekTtsVoice',
  'qwenModel',
  'qwenReasoningEffort',
  'qwenAsrModel',
  'qwenTtsModel',
  'qwenTtsVoice',
  'claudeBaseUrl',
  'claudeModel',
  'claudeEffort',
  'speechProvider',
];

/// The realtime-model fields shown in the Model group.
const liveSettingFields = [
  'liveProvider',
  'liveModel',
  'liveRegion',
  'liveWorkspaceId',
  'liveInputDeviceId',
  'liveVideoEnabled',
  'liveSpeakReplies',
  'liveFps',
];

const groupFields = {
  SettingsGroup.model: ['voiceMode', ...liveSettingFields, ...plannerSettingFields],
  SettingsGroup.approval: ['policy'],
  SettingsGroup.desktop: ['actionFeedback'],
  SettingsGroup.privacy: ['contentProtection', 'fileSearch', 'rememberConversations'],
  SettingsGroup.about: ['language'],
};

/// Groups whose fields differ between [saved] and [form].
List<SettingsGroup> computeDirtyGroups(AppSettings saved, AppSettings form) {
  final a = saved.toJson();
  final b = form.toJson();
  return [
    for (final group in SettingsGroup.values)
      if (groupFields[group]!.any((field) => a[field] != b[field])) group,
  ];
}
