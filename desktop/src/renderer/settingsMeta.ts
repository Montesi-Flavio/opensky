import type { AppSettings } from '../shared/settings';
import type { MessageKey } from '../shared/i18n';

export type SettingsGroupId = 'model' | 'approval' | 'desktop' | 'privacy' | 'about';

export interface SettingsGroupDef {
  id: SettingsGroupId;
  labelKey: MessageKey;
  descriptionKey: MessageKey;
  icon: string;
}

export const SETTINGS_GROUPS: SettingsGroupDef[] = [
  {
    id: 'model',
    labelKey: 'settings.group.model.label',
    descriptionKey: 'settings.group.model.description',
    icon: '◇',
  },
  {
    id: 'approval',
    labelKey: 'settings.group.approval.label',
    descriptionKey: 'settings.group.approval.description',
    icon: '⬡',
  },
  {
    id: 'desktop',
    labelKey: 'settings.group.desktop.label',
    descriptionKey: 'settings.group.desktop.description',
    icon: '▤',
  },
  {
    id: 'privacy',
    labelKey: 'settings.group.privacy.label',
    descriptionKey: 'settings.group.privacy.description',
    icon: '◌',
  },
  {
    id: 'about',
    labelKey: 'settings.group.about.label',
    descriptionKey: 'settings.group.about.description',
    icon: 'ⓘ',
  },
];

export const GROUP_FIELDS: Record<SettingsGroupId, (keyof AppSettings)[]> = {
  model: [
    'voiceMode',
    'agentProvider',
    'liveProvider',
    'liveModel',
    'liveRegion',
    'liveWorkspaceId',
    'liveInputDeviceId',
    'liveVideoEnabled',
    'liveSpeakReplies',
    'liveFps',
    'plannerBaseUrl',
    'plannerModel',
    'ttsVoice',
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
  ],
  approval: ['policy'],
  desktop: ['actionFeedback'],
  privacy: ['contentProtection'],
  about: ['language'],
};

export function computeDirtyGroups(
  saved: AppSettings,
  form: AppSettings,
): SettingsGroupId[] {
  const dirtyGroups: SettingsGroupId[] = [];
  for (const group of SETTINGS_GROUPS) {
    const fields = GROUP_FIELDS[group.id];
    if (fields.some((field) => saved[field] !== form[field])) {
      dirtyGroups.push(group.id);
    }
  }
  return dirtyGroups;
}
