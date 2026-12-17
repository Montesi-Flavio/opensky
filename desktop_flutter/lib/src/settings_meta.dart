import 'settings.dart';

// Port of desktop/src/renderer/settingsMeta.ts.

enum SettingsGroup {
  model('Model', 'Connect the realtime model that drives iCode Dive.', '◇'),
  approval('Approval & Safety', 'Decide when side-effect actions need confirmation.', '⬡'),
  desktop('Desktop & Bridge', 'Platform and desktop automation bridge in use.', '▤'),
  privacy('Privacy & Logs', 'Screen capture protection and local data location.', '◌'),
  about('About', 'Versions and project information.', 'ⓘ');

  const SettingsGroup(this.label, this.description, this.icon);

  final String label;
  final String description;
  final String icon;
}

/// The realtime-model fields shown in the Model group.
const liveSettingFields = [
  'liveProvider',
  'liveModel',
  'liveRegion',
  'liveWorkspaceId',
  'liveVideoEnabled',
  'liveSpeakReplies',
  'liveFps',
];

const groupFields = {
  SettingsGroup.model: liveSettingFields,
  SettingsGroup.approval: ['policy'],
  SettingsGroup.desktop: <String>[],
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
