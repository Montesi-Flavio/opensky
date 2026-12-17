import type { AppSettings } from '../shared/settings';

export type SettingsGroupId = 'model' | 'approval' | 'desktop' | 'privacy' | 'about';

export interface SettingsGroupDef {
  id: SettingsGroupId;
  label: string;
  description: string;
  icon: string;
}

export const SETTINGS_GROUPS: SettingsGroupDef[] = [
  {
    id: 'model',
    label: 'Model',
    description: 'Connect the realtime model that drives iCode Dive.',
    icon: '◇',
  },
  {
    id: 'approval',
    label: 'Approval & Safety',
    description: 'Decide when side-effect actions need confirmation.',
    icon: '⬡',
  },
  {
    id: 'desktop',
    label: 'Desktop & Bridge',
    description: 'Platform and desktop automation bridge in use.',
    icon: '▤',
  },
  {
    id: 'privacy',
    label: 'Privacy & Logs',
    description: 'Screen capture protection and local data location.',
    icon: '◌',
  },
  {
    id: 'about',
    label: 'About',
    description: 'Versions and project information.',
    icon: 'ⓘ',
  },
];

export const GROUP_FIELDS: Record<SettingsGroupId, (keyof AppSettings)[]> = {
  model: [
    'liveProvider',
    'liveModel',
    'liveRegion',
    'liveWorkspaceId',
    'liveVideoEnabled',
    'liveSpeakReplies',
    'liveFps',
  ],
  approval: ['policy'],
  desktop: [],
  privacy: ['contentProtection'],
  about: [],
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
