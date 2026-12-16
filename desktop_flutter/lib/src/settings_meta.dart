import 'settings.dart';

// Port of desktop/src/renderer/settingsMeta.ts.

enum SettingsGroup {
  general('General', 'Everyday behavior and a quick view of the active runtime.', '◎'),
  model('Model & Protocol', 'Choose the planning model endpoint and streaming protocol.', '◇'),
  voice('Voice', 'Speech-to-text provider and local whisper settings.', '◉'),
  approval('Approval & Safety', 'Decide when side-effect actions need confirmation.', '⬡'),
  desktop('Desktop & Bridge', 'Platform and desktop automation bridge in use.', '▤'),
  shortcuts('Shortcuts', 'Push-to-talk and keyboard shortcuts.', '⌘'),
  privacy('Privacy & Logs', 'Screen capture protection and local data location.', '◌'),
  about('About', 'Versions and project information.', 'ⓘ');

  const SettingsGroup(this.label, this.description, this.icon);

  final String label;
  final String description;
  final String icon;
}

/// The environment variable that overrides each settings.json field.
const fieldEnv = {
  'provider': 'ICODE_DIVE_PROVIDER',
  'baseUrl': 'ICODE_DIVE_BASE_URL',
  'model': 'ICODE_DIVE_MODEL',
  'apiKeyEnv': 'ICODE_DIVE_API_KEY_ENV',
  'authScheme': 'ICODE_DIVE_AUTH_SCHEME',
  'anthropicVersion': 'ICODE_DIVE_ANTHROPIC_VERSION',
  'maxTokens': 'ICODE_DIVE_MAX_TOKENS',
  'sttProvider': 'ICODE_DIVE_STT_PROVIDER',
  'sttBaseUrl': 'ICODE_DIVE_STT_BASE_URL',
  'sttModel': 'ICODE_DIVE_STT_MODEL',
  'sttLanguage': 'ICODE_DIVE_STT_LANGUAGE',
  'policy': 'ICODE_DIVE_POLICY',
  'pttEnabled': 'ICODE_DIVE_PTT',
  'contentProtection': 'ICODE_DIVE_DISABLE_CONTENT_PROTECTION',
};

const groupFields = {
  SettingsGroup.general: ['autoSubmitVoice'],
  SettingsGroup.model: [
    'provider',
    'baseUrl',
    'model',
    'apiKeyEnv',
    'authScheme',
    'anthropicVersion',
    'maxTokens',
  ],
  SettingsGroup.voice: ['sttProvider', 'sttLanguage', 'sttBaseUrl', 'sttModel'],
  SettingsGroup.approval: ['policy'],
  SettingsGroup.desktop: <String>[],
  SettingsGroup.shortcuts: ['pttEnabled'],
  SettingsGroup.privacy: ['contentProtection'],
  SettingsGroup.about: <String>[],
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

bool isFieldLocked(String field, List<String> envOverrides) {
  final envVar = fieldEnv[field];
  return envVar != null && envOverrides.contains(envVar);
}
