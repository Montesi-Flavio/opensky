import type { AppSettings } from '../shared/settings';

export type SettingsGroupId =
  | 'general'
  | 'model'
  | 'voice'
  | 'approval'
  | 'desktop'
  | 'shortcuts'
  | 'privacy'
  | 'about';

export interface SettingsGroupDef {
  id: SettingsGroupId;
  label: string;
  description: string;
  icon: string;
}

export const SETTINGS_GROUPS: SettingsGroupDef[] = [
  {
    id: 'general',
    label: 'General',
    description: 'Everyday behavior and a quick view of the active runtime.',
    icon: '◎',
  },
  {
    id: 'model',
    label: 'Model & Protocol',
    description: 'Choose the planning model endpoint and streaming protocol.',
    icon: '◇',
  },
  {
    id: 'voice',
    label: 'Voice',
    description: 'Speech-to-text provider and local whisper settings.',
    icon: '◉',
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
    id: 'shortcuts',
    label: 'Shortcuts',
    description: 'Push-to-talk and keyboard shortcuts.',
    icon: '⌘',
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

export const FIELD_ENV: Partial<Record<keyof AppSettings, string>> = {
  provider: 'ICODE_DIVE_PROVIDER',
  baseUrl: 'ICODE_DIVE_BASE_URL',
  model: 'ICODE_DIVE_MODEL',
  apiKeyEnv: 'ICODE_DIVE_API_KEY_ENV',
  authScheme: 'ICODE_DIVE_AUTH_SCHEME',
  anthropicVersion: 'ICODE_DIVE_ANTHROPIC_VERSION',
  maxTokens: 'ICODE_DIVE_MAX_TOKENS',
  sttProvider: 'ICODE_DIVE_STT_PROVIDER',
  sttBaseUrl: 'ICODE_DIVE_STT_BASE_URL',
  sttModel: 'ICODE_DIVE_STT_MODEL',
  sttLanguage: 'ICODE_DIVE_STT_LANGUAGE',
  policy: 'ICODE_DIVE_POLICY',
  pttEnabled: 'ICODE_DIVE_PTT',
  contentProtection: 'ICODE_DIVE_DISABLE_CONTENT_PROTECTION',
};

export const GROUP_FIELDS: Record<SettingsGroupId, (keyof AppSettings)[]> = {
  general: ['autoSubmitVoice'],
  model: [
    'provider',
    'baseUrl',
    'model',
    'apiKeyEnv',
    'authScheme',
    'anthropicVersion',
    'maxTokens',
  ],
  voice: ['sttProvider', 'sttLanguage', 'sttBaseUrl', 'sttModel'],
  approval: ['policy'],
  desktop: [],
  shortcuts: ['pttEnabled'],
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

export function isFieldLocked(field: keyof AppSettings, envOverrides: string[]): boolean {
  const envVar = FIELD_ENV[field];
  return Boolean(envVar && envOverrides.includes(envVar));
}
