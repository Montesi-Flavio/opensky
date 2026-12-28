import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, LiveProviderInfo } from '../shared/rpc';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';
import type { Translate } from '../shared/i18n';
import { localizeErrorMessage } from '../shared/i18n/errors';
import { useI18n } from './i18n/I18nProvider';
import UpdatesCard from './UpdatesCard';
import {
  computeDirtyGroups,
  SETTINGS_GROUPS,
  type SettingsGroupId,
} from './settingsMeta';

interface SettingsViewProps {
  snapshot: SettingsSnapshot | null;
  activeGroup: SettingsGroupId;
  platform: string;
  sidecarAlive: boolean;
  running?: boolean;
  config: ConfigView | null;
  onDirtyGroupsChange: (groups: SettingsGroupId[]) => void;
  onSaved: (snapshot: SettingsSnapshot) => void;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function platformLabel(platform: string): string {
  if (platform === 'win32') return 'Windows';
  if (platform === 'darwin') return 'macOS';
  if (platform === 'linux') return 'Linux';
  return platform;
}

function policyLabel(policy: string | undefined, t: Translate): string {
  switch (policy) {
    case 'review':
      return t('settings.policy.review');
    case 'auto':
      return t('settings.policy.auto');
    case 'dry-run':
      return t('settings.policy.dryRun');
    default:
      return policy ?? '—';
  }
}

const LIVE_SETTING_FIELDS: (keyof AppSettings)[] = [
  'liveProvider',
  'liveModel',
  'liveRegion',
  'liveWorkspaceId',
  'liveInputDeviceId',
  'liveVideoEnabled',
  'liveSpeakReplies',
  'liveFps',
];

function normalizeWorkspaceIdInput(value: string): string {
  const match = value.match(/ws-[A-Za-z0-9-]+/i);
  return match ? match[0] : value;
}

function liveProviderSummary(providerId: string, t: Translate): string {
  if (providerId === 'qwen') return t('provider.summary.qwen');
  if (providerId === 'gemini') return t('provider.summary.gemini');
  if (providerId === 'mock') return t('provider.summary.mock');
  return t('provider.summary.realtimeVoiceVision');
}

function agentProviderName(provider: AppSettings['agentProvider'], t: Translate): string {
  if (provider === 'deepseek') return t('settings.agentProvider.deepseekName');
  if (provider === 'qwen') return t('settings.agentProvider.qwenName');
  if (provider === 'claude') return t('settings.agentProvider.claudeName');
  return t('settings.agentProvider.minimaxName');
}

function agentProviderHint(provider: AppSettings['agentProvider'], t: Translate): string {
  if (provider === 'deepseek') return t('settings.agentProvider.deepseekHint');
  if (provider === 'qwen') return t('settings.agentProvider.qwenHint');
  if (provider === 'claude') return t('settings.agentProvider.claudeHint');
  return t('settings.agentProvider.minimaxHint');
}

interface SettingsFieldProps {
  label: string;
  field?: keyof AppSettings;
  hint?: string;
  children: ReactNode;
}

function SettingsField({ label, field, hint, children }: SettingsFieldProps) {
  return (
    <div className="settings-field" data-field={field}>
      <div className="settings-field-head">
        <span className="settings-field-label">{label}</span>
      </div>
      <div className="settings-control">{children}</div>
      {hint && <div className="settings-field-hint">{hint}</div>}
    </div>
  );
}

function ToggleField({
  label,
  hint,
  checked,
  disabled,
  field,
  onChange,
}: {
  label: string;
  hint?: string;
  checked: boolean;
  disabled?: boolean;
  field: keyof AppSettings;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="settings-toggle-row" data-field={field}>
      <label className="settings-toggle">
        <input
          type="checkbox"
          data-setting={field}
          checked={checked}
          disabled={Boolean(disabled)}
          onChange={(event) => onChange(event.target.checked)}
        />
        <span className="settings-toggle-track" aria-hidden="true">
          <span className="settings-toggle-thumb" />
        </span>
        <span className="settings-toggle-copy">
          <span className="settings-field-label">{label}</span>
          {hint && <span className="settings-field-hint">{hint}</span>}
        </span>
      </label>
    </div>
  );
}

export default function SettingsView({
  snapshot,
  activeGroup,
  platform,
  sidecarAlive,
  running = false,
  config,
  onDirtyGroupsChange,
  onSaved,
}: SettingsViewProps) {
  const { locale, t } = useI18n();
  const [form, setForm] = useState<AppSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveStage, setSaveStage] = useState<SettingsSaveStage | 'idle'>('idle');
  const [saveMessage, setSaveMessage] = useState<string | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const [folderError, setFolderError] = useState<string | null>(null);
  const [logsMessage, setLogsMessage] = useState<string | null>(null);
  const [logsError, setLogsError] = useState<string | null>(null);
  const [exportingLogs, setExportingLogs] = useState(false);
  const [liveKeyInput, setLiveKeyInput] = useState('');
  const [showLiveKey, setShowLiveKey] = useState(false);
  const [clearLiveKey, setClearLiveKey] = useState(false);
  const [plannerKeyInput, setPlannerKeyInput] = useState('');
  const [showPlannerKey, setShowPlannerKey] = useState(false);
  const [clearPlannerKey, setClearPlannerKey] = useState(false);
  const [deepseekKeyInput, setDeepseekKeyInput] = useState('');
  const [showDeepseekKey, setShowDeepseekKey] = useState(false);
  const [clearDeepseekKey, setClearDeepseekKey] = useState(false);
  const [qwenKeyInput, setQwenKeyInput] = useState('');
  const [showQwenKey, setShowQwenKey] = useState(false);
  const [clearQwenKey, setClearQwenKey] = useState(false);
  const [claudeKeyInput, setClaudeKeyInput] = useState('');
  const [showClaudeKey, setShowClaudeKey] = useState(false);
  const [clearClaudeKey, setClearClaudeKey] = useState(false);
  const [liveProviders, setLiveProviders] = useState<LiveProviderInfo[]>([]);
  const [liveProvidersError, setLiveProvidersError] = useState<string | null>(null);
  const [audioInputs, setAudioInputs] = useState<MediaDeviceInfo[]>([]);
  const savingRef = useRef(false);
  const tRef = useRef(t);
  tRef.current = t;

  useEffect(() => {
    if (!snapshot) {
      return;
    }
    setForm({ ...snapshot.settings });
    setLiveKeyInput('');
    setShowLiveKey(false);
    setClearLiveKey(false);
    setPlannerKeyInput('');
    setShowPlannerKey(false);
    setClearPlannerKey(false);
    setDeepseekKeyInput('');
    setShowDeepseekKey(false);
    setClearDeepseekKey(false);
    setQwenKeyInput('');
    setShowQwenKey(false);
    setClearQwenKey(false);
    setClaudeKeyInput('');
    setShowClaudeKey(false);
    setClearClaudeKey(false);
  }, [snapshot]);

  async function loadAudioInputs(requestAccess = false): Promise<void> {
    const media = navigator.mediaDevices;
    if (!media?.enumerateDevices) {
      setAudioInputs([]);
      return;
    }
    const readInputs = async (): Promise<MediaDeviceInfo[]> => {
      const devices = await media.enumerateDevices().catch(() => [] as MediaDeviceInfo[]);
      return devices.filter(
        (device) => device.kind === 'audioinput' && device.deviceId.trim() !== '',
      );
    };
    let inputs = await readInputs();
    if (requestAccess && inputs.some((device) => !device.label)) {
      try {
        const stream = await media.getUserMedia({ audio: true });
        for (const track of stream.getTracks()) {
          track.stop();
        }
      } catch {
        // Keep the device ids we already have; the user can retry later.
      }
      inputs = await readInputs();
    }
    setAudioInputs(inputs);
  }

  useEffect(() => {
    void loadAudioInputs(false);
    const media = navigator.mediaDevices;
    if (!media?.addEventListener) {
      return;
    }
    const onDeviceChange = () => {
      void loadAudioInputs(false);
    };
    media.addEventListener('devicechange', onDeviceChange);
    return () => media.removeEventListener('devicechange', onDeviceChange);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!sidecarAlive) {
      return;
    }
    let active = true;
    window.dive
      .listLiveProviders()
      .then((result) => {
        if (active) {
          setLiveProviders(result.providers ?? []);
          setLiveProvidersError(null);
        }
      })
      .catch((err) => {
        if (active) {
          setLiveProvidersError(errorMessage(err));
        }
      });
    return () => {
      active = false;
    };
  }, [sidecarAlive, snapshot?.settings.liveProvider]);

  useEffect(() => {
    if (!form || form.voiceMode !== 'realtime' || form.liveProvider || liveProviders.length === 0) {
      return;
    }
    const provider =
      [...liveProviders].sort(
        (left, right) => Number(left.id === 'mock') - Number(right.id === 'mock'),
      )[0];
    const model =
      provider.models.find((item) => item.default)?.id ?? provider.models[0]?.id ?? '';
    setForm((previous) =>
      previous && previous.voiceMode === 'realtime' && !previous.liveProvider
        ? { ...previous, liveProvider: provider.id, liveModel: model }
        : previous,
    );
  }, [form, liveProviders]);

  useEffect(() => {
    const off = window.dive.onSettingsSaveProgress((progress: SettingsSaveProgress) => {
      if (!savingRef.current) {
        return;
      }
      if (progress.stage === 'error') {
        setSaveStage('error');
        setSaveMessage(progress.message);
        setError(progress.message ?? tRef.current('settings.save.failed'));
        return;
      }
      setSaveStage(progress.stage);
    });
    return off;
  }, []);

  const liveSecretDirty = liveKeyInput.trim() !== '' || clearLiveKey;
  const plannerSecretDirty = plannerKeyInput.trim() !== '' || clearPlannerKey;
  const deepseekSecretDirty = deepseekKeyInput.trim() !== '' || clearDeepseekKey;
  const qwenSecretDirty = qwenKeyInput.trim() !== '' || clearQwenKey;
  const claudeSecretDirty = claudeKeyInput.trim() !== '' || clearClaudeKey;
  const dirtyGroupList = useMemo(() => {
    if (!form || !snapshot) {
      return [];
    }
    const groups = computeDirtyGroups(snapshot.settings, form);
    if (
      (liveSecretDirty ||
        plannerSecretDirty ||
        deepseekSecretDirty ||
        qwenSecretDirty ||
        claudeSecretDirty) &&
      !groups.includes('model')
    ) {
      groups.push('model');
    }
    return groups;
  }, [
    form,
    snapshot,
    liveSecretDirty,
    plannerSecretDirty,
    deepseekSecretDirty,
    qwenSecretDirty,
    claudeSecretDirty,
  ]);

  useEffect(() => {
    onDirtyGroupsChange(dirtyGroupList);
  }, [dirtyGroupList, onDirtyGroupsChange]);

  if (!snapshot) {
    const group = SETTINGS_GROUPS.find((item) => item.id === activeGroup) ?? SETTINGS_GROUPS[0];
    return (
      <div className="settings-view" data-settings-group={activeGroup}>
        <div className="settings-scroll">
          <header className="settings-content-header">
            <h1>{t(group.labelKey)}</h1>
            <p>{t(group.descriptionKey)}</p>
          </header>
          <div className="panel loading-panel">
            <div className="empty-state">{t('settings.loading')}</div>
          </div>
        </div>
      </div>
    );
  }

  const currentForm = form ?? { ...snapshot.settings };
  const dirty = dirtyGroupList.length > 0;
  const selectedLiveProvider = liveProviders.find(
    (provider) => provider.id === currentForm.liveProvider,
  );
  const liveModels = selectedLiveProvider?.models ?? [];
  const isQwenLive = currentForm.liveProvider === 'qwen';
  const isMockLive = currentForm.liveProvider === 'mock';
  const orderedLiveProviders = [...liveProviders].sort(
    (left, right) => Number(left.id === 'mock') - Number(right.id === 'mock'),
  );
  const liveKeyReady =
    isMockLive ||
    (snapshot.liveApiKeyConfigured && !clearLiveKey) ||
    (liveKeyInput.trim() !== '' && !clearLiveKey);
  const liveWorkspaceReady = !isQwenLive || currentForm.liveWorkspaceId.trim() !== '';
  const liveFormDirty =
    LIVE_SETTING_FIELDS.some((field) => currentForm[field] !== snapshot.settings[field]) ||
    liveKeyInput.trim() !== '' ||
    clearLiveKey;
  const liveStatusTone = !currentForm.liveProvider
    ? 'idle'
    : !liveKeyReady || !liveWorkspaceReady
      ? 'warn'
      : liveFormDirty
        ? 'warn'
        : 'ready';
  const liveStatusText = !currentForm.liveProvider
    ? t('settings.readiness.chooseProvider')
    : isMockLive
      ? liveFormDirty
        ? t('settings.readiness.almostDone')
        : t('settings.readiness.ready')
      : !liveKeyReady
        ? t('settings.readiness.pasteApiKey')
        : !liveWorkspaceReady
          ? t('settings.readiness.addWorkspace')
          : liveFormDirty
            ? t('settings.readiness.almostDone')
            : t('settings.readiness.ready');

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => ({ ...previous, ...currentForm, [key]: value }));
    setSaveStage('idle');
    setSaveMessage(undefined);
    setError(null);
    setFolderError(null);
  }

  function selectVoiceMode(mode: AppSettings['voiceMode']) {
    if (mode === 'realtime' && !currentForm.liveProvider) {
      const provider =
        orderedLiveProviders.find((item) => item.id !== 'mock') ?? orderedLiveProviders[0];
      if (provider) {
        const model =
          provider.models.find((item) => item.default)?.id ?? provider.models[0]?.id ?? '';
        setForm((previous) => ({
          ...(previous ?? currentForm),
          ...currentForm,
          voiceMode: mode,
          liveProvider: provider.id,
          liveModel: model,
        }));
        setSaveStage('idle');
        setSaveMessage(undefined);
        setError(null);
        setFolderError(null);
        return;
      }
    }
    update('voiceMode', mode);
  }

  function selectLiveProvider(providerId: string) {
    const provider = liveProviders.find((item) => item.id === providerId);
    const defaultModel =
      provider?.models.find((model) => model.default)?.id ?? provider?.models[0]?.id ?? '';
    setForm((previous) => ({
      ...(previous ?? currentForm),
      ...currentForm,
      liveProvider: providerId,
      liveModel: defaultModel,
    }));
    setSaveStage('idle');
    setSaveMessage(undefined);
    setError(null);
    setFolderError(null);
  }

  function handleDiscard() {
    if (!snapshot) return;
    setForm({ ...snapshot.settings });
    setLiveKeyInput('');
    setShowLiveKey(false);
    setClearLiveKey(false);
    setPlannerKeyInput('');
    setShowPlannerKey(false);
    setClearPlannerKey(false);
    setDeepseekKeyInput('');
    setShowDeepseekKey(false);
    setClearDeepseekKey(false);
    setQwenKeyInput('');
    setShowQwenKey(false);
    setClearQwenKey(false);
    setClaudeKeyInput('');
    setShowClaudeKey(false);
    setClearClaudeKey(false);
    setError(null);
    setSaveStage('idle');
    setSaveMessage(undefined);
    setFolderError(null);
  }

  function speechProviderConfigured(provider: AppSettings['speechProvider']): boolean {
    switch (provider) {
      case 'minimax':
        return Boolean(snapshot?.plannerApiKeyConfigured) || plannerKeyInput.trim() !== '';
      case 'deepseek':
        return Boolean(snapshot?.deepseekApiKeyConfigured) || deepseekKeyInput.trim() !== '';
      case 'qwen':
        return (
          (Boolean(snapshot?.qwenApiKeyConfigured) || qwenKeyInput.trim() !== '') &&
          currentForm.liveWorkspaceId.trim() !== ''
        );
      default:
        return false;
    }
  }

  function selectAgentProvider(provider: AppSettings['agentProvider']) {
    if (provider === 'claude' && currentForm.agentProvider !== 'claude') {
      const previous = currentForm.agentProvider;
      const candidates: AppSettings['speechProvider'][] = [];
      if (previous === 'minimax' || previous === 'deepseek' || previous === 'qwen') {
        candidates.push(previous);
      }
      candidates.push('qwen', 'minimax', 'deepseek');
      let speechProvider: AppSettings['speechProvider'] =
        previous === 'qwen' || previous === 'deepseek' ? previous : 'minimax';
      for (const candidate of candidates) {
        if (speechProviderConfigured(candidate)) {
          speechProvider = candidate;
          break;
        }
      }
      setForm({ ...currentForm, agentProvider: 'claude', speechProvider });
      setSaveStage('idle');
      setSaveMessage(undefined);
      setError(null);
      setFolderError(null);
      return;
    }
    update('agentProvider', provider);
  }

  async function handleSave() {
    if (!form || saving || running || !dirty) {
      return;
    }
    savingRef.current = true;
    setSaving(true);
    setSaveStage('saving');
    setSaveMessage(undefined);
    setError(null);
    try {
      const secret: {
        liveApiKey?: string | null;
        plannerApiKey?: string | null;
        deepseekApiKey?: string | null;
        qwenApiKey?: string | null;
        claudeApiKey?: string | null;
      } = {};
      const liveKey = liveKeyInput.trim();
      if (clearLiveKey) {
        secret.liveApiKey = null;
      } else if (liveKey) {
        secret.liveApiKey = liveKey;
      }
      const plannerKey = plannerKeyInput.trim();
      if (clearPlannerKey) {
        secret.plannerApiKey = null;
      } else if (plannerKey) {
        secret.plannerApiKey = plannerKey;
      }
      const deepseekKey = deepseekKeyInput.trim();
      if (clearDeepseekKey) {
        secret.deepseekApiKey = null;
      } else if (deepseekKey) {
        secret.deepseekApiKey = deepseekKey;
      }
      const qwenKey = qwenKeyInput.trim();
      if (clearQwenKey) {
        secret.qwenApiKey = null;
      } else if (qwenKey) {
        secret.qwenApiKey = qwenKey;
      }
      const claudeKey = claudeKeyInput.trim();
      if (clearClaudeKey) {
        secret.claudeApiKey = null;
      } else if (claudeKey) {
        secret.claudeApiKey = claudeKey;
      }
      const next = await window.dive.saveSettings(
        form,
        Object.keys(secret).length > 0 ? secret : undefined,
      );
      setForm({ ...next.settings });
      setLiveKeyInput('');
      setShowLiveKey(false);
      setClearLiveKey(false);
      setPlannerKeyInput('');
      setShowPlannerKey(false);
      setClearPlannerKey(false);
      setDeepseekKeyInput('');
      setShowDeepseekKey(false);
      setClearDeepseekKey(false);
      setQwenKeyInput('');
      setShowQwenKey(false);
      setClearQwenKey(false);
      setClaudeKeyInput('');
      setShowClaudeKey(false);
      setClearClaudeKey(false);
      setSaveStage('ready');
      onSaved(next);
    } catch (err) {
      setSaveStage('error');
      setError(errorMessage(err));
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  }

  async function handleOpenDataFolder() {
    setFolderError(null);
    try {
      await window.dive.openDataFolder();
    } catch (err) {
      setFolderError(errorMessage(err));
    }
  }

  async function handleExportLogs() {
    if (exportingLogs) {
      return;
    }
    setLogsError(null);
    setLogsMessage(null);
    setExportingLogs(true);
    try {
      const result = await window.dive.exportLogs();
      if (result.ok && result.path) {
        setLogsMessage(tRef.current('settings.privacy.exportLogsSaved', { path: result.path }));
      }
    } catch (err) {
      setLogsError(errorMessage(err));
    } finally {
      setExportingLogs(false);
    }
  }

  const group = SETTINGS_GROUPS.find((item) => item.id === activeGroup) ?? SETTINGS_GROUPS[0];
  let saveStatusText = t('settings.save.statusDefault');
  if (running) {
    saveStatusText = t('settings.save.statusRunning');
  } else if (saving) {
    saveStatusText =
      saveStage === 'restarting'
        ? t('settings.save.restarting')
        : saveStage === 'saving'
          ? t('settings.save.saving')
          : t('settings.save.savingChanges');
  } else if (saveStage === 'ready') {
    saveStatusText = t('settings.save.ready');
  } else if (saveStage === 'error') {
    saveStatusText = t('settings.save.error');
  } else if (dirty) {
    saveStatusText = t('settings.save.unsaved');
  }
  const saveDisabled = !form || saving || running || !dirty;
  const localizedError = error
    ? localizeErrorMessage(error, locale) || t('settings.save.failed')
    : null;
  const localizedFolderError = folderError ? localizeErrorMessage(folderError, locale) : null;
  const localizedLogsError = logsError ? localizeErrorMessage(logsError, locale) : null;
  const localizedProvidersError = liveProvidersError
    ? localizeErrorMessage(liveProvidersError, locale)
    : null;
  const localizedSaveMessage = saveMessage ? localizeErrorMessage(saveMessage, locale) : undefined;
  const claudeKeyReady =
    (Boolean(snapshot.claudeApiKeyConfigured) && !clearClaudeKey) ||
    (claudeKeyInput.trim() !== '' && !clearClaudeKey);
  const claudeSpeechKeyReady = (() => {
    switch (currentForm.speechProvider) {
      case 'minimax':
        return (
          (Boolean(snapshot.plannerApiKeyConfigured) && !clearPlannerKey) ||
          (plannerKeyInput.trim() !== '' && !clearPlannerKey)
        );
      case 'deepseek':
        return (
          (Boolean(snapshot.deepseekApiKeyConfigured) && !clearDeepseekKey) ||
          (deepseekKeyInput.trim() !== '' && !clearDeepseekKey)
        );
      case 'qwen':
        return (
          ((Boolean(snapshot.qwenApiKeyConfigured) && !clearQwenKey) ||
            (qwenKeyInput.trim() !== '' && !clearQwenKey)) &&
          currentForm.liveWorkspaceId.trim() !== ''
        );
      default:
        return false;
    }
  })();
  const claudeReadinessTone = !claudeKeyReady || !claudeSpeechKeyReady ? 'warn' : 'ready';
  const claudeReadinessText = !claudeKeyReady
    ? t('settings.readiness.claudeKeyMissing')
    : currentForm.speechProvider === 'qwen' && currentForm.liveWorkspaceId.trim() === ''
      ? t('settings.readiness.addWorkspace')
      : !claudeSpeechKeyReady
        ? t('settings.readiness.speechKeyMissing')
        : t('settings.readiness.ready');

  return (
    <div className="settings-view" data-settings-group={activeGroup}>
      <div className="settings-scroll">
        <header className="settings-content-header">
          <div>
            <h1>{t(group.labelKey)}</h1>
            <p>{t(group.descriptionKey)}</p>
          </div>
        </header>

        {localizedError && <div className="error-banner">{localizedError}</div>}

        {activeGroup === 'model' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.mode.cardTitle')}</div>
              <div className="settings-field-hint">{t('settings.mode.cardHint')}</div>
              <div
                className="live-provider-grid"
                role="radiogroup"
                aria-label={t('settings.mode.aria')}
              >
                {(['agent', 'realtime'] as const).map((mode) => {
                  const selected = currentForm.voiceMode === mode;
                  return (
                    <label
                      key={mode}
                      className={`live-provider-card${selected ? ' is-selected' : ''}`}
                    >
                      <input
                        type="radio"
                        name="voiceMode"
                        value={mode}
                        data-setting="voiceMode"
                        checked={selected}
                        onChange={() => selectVoiceMode(mode)}
                      />
                      <span className="live-provider-card-copy">
                        <span className="live-provider-card-name">
                          {mode === 'agent'
                            ? t('settings.mode.agentTitle')
                            : t('settings.mode.realtimeTitle')}
                        </span>
                        <span className="live-provider-card-meta">
                          {mode === 'agent'
                            ? t('settings.mode.agentHint')
                            : t('settings.mode.realtimeHint')}
                        </span>
                      </span>
                      <span className="live-provider-card-radio" aria-hidden="true" />
                    </label>
                  );
                })}
              </div>
            </section>
            {currentForm.voiceMode === 'agent' && (
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.planner.cardTitle')}</div>
              <div className="settings-field-hint">{t('settings.planner.cardHint')}</div>
              <div className="live-provider-section">
                <div className="live-step-label">{t('settings.agentProvider.choose')}</div>
                <div
                  className="live-provider-grid"
                  role="radiogroup"
                  aria-label={t('settings.agentProvider.aria')}
                >
                  {(['minimax', 'deepseek', 'qwen', 'claude'] as const).map((provider) => {
                    const selected = currentForm.agentProvider === provider;
                    return (
                      <label
                        key={provider}
                        className={`live-provider-card${selected ? ' is-selected' : ''}`}
                      >
                        <input
                          type="radio"
                          name="agentProvider"
                          value={provider}
                          data-setting="agentProvider"
                          checked={selected}
                          onChange={() => selectAgentProvider(provider)}
                        />
                        <span className="live-provider-card-copy">
                          <span className="live-provider-card-name">
                            {agentProviderName(provider, t)}
                          </span>
                          <span className="live-provider-card-meta">
                            {agentProviderHint(provider, t)}
                          </span>
                        </span>
                        <span className="live-provider-card-radio" aria-hidden="true" />
                      </label>
                    );
                  })}
                </div>
              </div>
              {currentForm.agentProvider === 'claude' ? (
                <>
                  <div className="settings-field-hint" data-claude-adapter-status="not-live-verified">
                    {t('settings.claude.notLiveVerified')}
                  </div>
                  <SettingsField
                    label={t('settings.field.claudeApiKey')}
                    hint={t('settings.field.claudeApiKeyHint')}
                  >
                    <div
                      className="settings-secret-status"
                      data-claude-api-key-status={
                        clearClaudeKey
                          ? 'clearing'
                          : snapshot.claudeApiKeyConfigured
                            ? 'configured'
                            : 'missing'
                      }
                    >
                      {clearClaudeKey
                        ? t('settings.secret.willRemove')
                        : claudeKeyInput.trim()
                          ? t('settings.secret.newKey')
                          : snapshot.claudeApiKeyConfigured
                            ? t('settings.secret.saved')
                            : t('settings.secret.notConfigured')}
                    </div>
                    <div className="settings-secret-row">
                      <input
                        type={showClaudeKey ? 'text' : 'password'}
                        data-setting="claudeApiKey"
                        value={claudeKeyInput}
                        autoComplete="off"
                        spellCheck={false}
                        placeholder={
                          snapshot.claudeApiKeyConfigured
                            ? t('settings.secret.placeholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => {
                          setClaudeKeyInput(event.target.value);
                          if (event.target.value) setClearClaudeKey(false);
                        }}
                      />
                      <button
                        type="button"
                        className="small-button"
                        data-action="toggle-claude-api-key"
                        onClick={() => setShowClaudeKey((value) => !value)}
                      >
                        {showClaudeKey ? t('common.hide') : t('common.show')}
                      </button>
                      {snapshot.claudeApiKeyConfigured && !clearClaudeKey && (
                        <button
                          type="button"
                          className="small-button"
                          data-action="clear-claude-api-key"
                          onClick={() => {
                            setClearClaudeKey(true);
                            setClaudeKeyInput('');
                          }}
                        >
                          {t('settings.secret.remove')}
                        </button>
                      )}
                    </div>
                  </SettingsField>
                  <div className="settings-form-grid">
                    <SettingsField
                      label={t('settings.field.claudeModel')}
                      field="claudeModel"
                      hint={t('settings.field.claudeModelHint')}
                    >
                      <input
                        type="text"
                        data-setting="claudeModel"
                        value={String(currentForm.claudeModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('claudeModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.claudeEffort')}
                      field="claudeEffort"
                      hint={t('settings.field.claudeEffortHint')}
                    >
                      <select
                        data-setting="claudeEffort"
                        value={String(currentForm.claudeEffort)}
                        onChange={(event) =>
                          update(
                            'claudeEffort',
                            event.target.value as AppSettings['claudeEffort'],
                          )
                        }
                      >
                        <option value="low">low</option>
                        <option value="medium">medium</option>
                        <option value="high">high</option>
                        <option value="xhigh">xhigh</option>
                        <option value="max">max</option>
                      </select>
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.claudeBaseUrl')}
                      field="claudeBaseUrl"
                      hint={t('settings.field.claudeBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="claudeBaseUrl"
                        value={String(currentForm.claudeBaseUrl)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('claudeBaseUrl', event.target.value)}
                      />
                    </SettingsField>
                  </div>
                  <SettingsField
                    label={t('settings.field.speechProvider')}
                    field="speechProvider"
                    hint={t('settings.field.speechProviderHint')}
                  >
                    <select
                      data-setting="speechProvider"
                      value={String(currentForm.speechProvider)}
                      onChange={(event) =>
                        update(
                          'speechProvider',
                          event.target.value as AppSettings['speechProvider'],
                        )
                      }
                    >
                      <option value="minimax">
                        {t('settings.speechProvider.minimaxOption')}
                      </option>
                      <option value="qwen">{t('settings.speechProvider.qwenOption')}</option>
                      <option value="deepseek">
                        {t('settings.speechProvider.deepseekOption')}
                      </option>
                    </select>
                  </SettingsField>
                  {currentForm.speechProvider === 'minimax' && (
                    <SettingsField
                      label={t('settings.field.plannerApiKey')}
                      hint={t('settings.field.plannerApiKeyHint')}
                    >
                      <div
                        className="settings-secret-status"
                        data-planner-api-key-status={
                          clearPlannerKey
                            ? 'clearing'
                            : snapshot.plannerApiKeyConfigured
                              ? 'configured'
                              : 'missing'
                        }
                      >
                        {clearPlannerKey
                          ? t('settings.secret.willRemove')
                          : plannerKeyInput.trim()
                            ? t('settings.secret.newKey')
                            : snapshot.plannerApiKeyConfigured
                              ? t('settings.secret.saved')
                              : t('settings.secret.notConfigured')}
                      </div>
                      <div className="settings-secret-row">
                        <input
                          type={showPlannerKey ? 'text' : 'password'}
                          data-setting="plannerApiKey"
                          value={plannerKeyInput}
                          autoComplete="off"
                          spellCheck={false}
                          placeholder={
                            snapshot.plannerApiKeyConfigured
                              ? t('settings.secret.placeholderSaved')
                              : t('onboarding.field.apiKeyPlaceholder')
                          }
                          onChange={(event) => {
                            setPlannerKeyInput(event.target.value);
                            if (event.target.value) setClearPlannerKey(false);
                          }}
                        />
                        <button
                          type="button"
                          className="small-button"
                          data-action="toggle-planner-api-key"
                          onClick={() => setShowPlannerKey((value) => !value)}
                        >
                          {showPlannerKey ? t('common.hide') : t('common.show')}
                        </button>
                        {snapshot.plannerApiKeyConfigured && !clearPlannerKey && (
                          <button
                            type="button"
                            className="small-button"
                            data-action="clear-planner-api-key"
                            onClick={() => {
                              setClearPlannerKey(true);
                              setPlannerKeyInput('');
                            }}
                          >
                            {t('settings.secret.remove')}
                          </button>
                        )}
                      </div>
                    </SettingsField>
                  )}
                  {currentForm.speechProvider === 'minimax' && (
                    <SettingsField
                      label={t('settings.field.plannerBaseUrl')}
                      field="plannerBaseUrl"
                      hint={t('settings.field.plannerBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="plannerBaseUrl"
                        value={String(currentForm.plannerBaseUrl)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('plannerBaseUrl', event.target.value)}
                      />
                    </SettingsField>
                  )}
                  {currentForm.speechProvider === 'deepseek' && (
                    <SettingsField
                      label={t('settings.field.deepseekApiKey')}
                      hint={t('settings.field.deepseekApiKeyHint')}
                    >
                      <div
                        className="settings-secret-status"
                        data-deepseek-api-key-status={
                          clearDeepseekKey
                            ? 'clearing'
                            : snapshot.deepseekApiKeyConfigured
                              ? 'configured'
                              : 'missing'
                        }
                      >
                        {clearDeepseekKey
                          ? t('settings.secret.willRemove')
                          : deepseekKeyInput.trim()
                            ? t('settings.secret.newKey')
                            : snapshot.deepseekApiKeyConfigured
                              ? t('settings.secret.saved')
                              : t('settings.secret.notConfigured')}
                      </div>
                      <div className="settings-secret-row">
                        <input
                          type={showDeepseekKey ? 'text' : 'password'}
                          data-setting="deepseekApiKey"
                          value={deepseekKeyInput}
                          autoComplete="off"
                          spellCheck={false}
                          placeholder={
                            snapshot.deepseekApiKeyConfigured
                              ? t('settings.secret.placeholderSaved')
                              : t('onboarding.field.apiKeyPlaceholder')
                          }
                          onChange={(event) => {
                            setDeepseekKeyInput(event.target.value);
                            if (event.target.value) setClearDeepseekKey(false);
                          }}
                        />
                        <button
                          type="button"
                          className="small-button"
                          data-action="toggle-deepseek-api-key"
                          onClick={() => setShowDeepseekKey((value) => !value)}
                        >
                          {showDeepseekKey ? t('common.hide') : t('common.show')}
                        </button>
                        {snapshot.deepseekApiKeyConfigured && !clearDeepseekKey && (
                          <button
                            type="button"
                            className="small-button"
                            data-action="clear-deepseek-api-key"
                            onClick={() => {
                              setClearDeepseekKey(true);
                              setDeepseekKeyInput('');
                            }}
                          >
                            {t('settings.secret.remove')}
                          </button>
                        )}
                      </div>
                    </SettingsField>
                  )}
                  {currentForm.speechProvider === 'deepseek' && (
                    <SettingsField
                      label={t('settings.field.deepseekBaseUrl')}
                      field="deepseekBaseUrl"
                      hint={t('settings.field.deepseekBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="deepseekBaseUrl"
                        value={String(currentForm.deepseekBaseUrl)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('deepseekBaseUrl', event.target.value)}
                      />
                    </SettingsField>
                  )}
                  {currentForm.speechProvider === 'qwen' && (
                    <>
                      <SettingsField
                        label={t('settings.field.qwenApiKey')}
                        hint={t('settings.field.qwenApiKeyHint')}
                      >
                        <div
                          className="settings-secret-status"
                          data-qwen-api-key-status={
                            clearQwenKey
                              ? 'clearing'
                              : snapshot.qwenApiKeyConfigured
                                ? 'configured'
                                : 'missing'
                          }
                        >
                          {clearQwenKey
                            ? t('settings.secret.willRemove')
                            : qwenKeyInput.trim()
                              ? t('settings.secret.newKey')
                              : snapshot.qwenApiKeyConfigured
                                ? t('settings.secret.saved')
                                : t('settings.secret.notConfigured')}
                        </div>
                        <div className="settings-secret-row">
                          <input
                            type={showQwenKey ? 'text' : 'password'}
                            data-setting="qwenApiKey"
                            value={qwenKeyInput}
                            autoComplete="off"
                            spellCheck={false}
                            placeholder={
                              snapshot.qwenApiKeyConfigured
                                ? t('settings.secret.placeholderSaved')
                                : t('onboarding.field.apiKeyPlaceholder')
                            }
                            onChange={(event) => {
                              setQwenKeyInput(event.target.value);
                              if (event.target.value) setClearQwenKey(false);
                            }}
                          />
                          <button
                            type="button"
                            className="small-button"
                            data-action="toggle-qwen-api-key"
                            onClick={() => setShowQwenKey((value) => !value)}
                          >
                            {showQwenKey ? t('common.hide') : t('common.show')}
                          </button>
                          {snapshot.qwenApiKeyConfigured && !clearQwenKey && (
                            <button
                              type="button"
                              className="small-button"
                              data-action="clear-qwen-api-key"
                              onClick={() => {
                                setClearQwenKey(true);
                                setQwenKeyInput('');
                              }}
                            >
                              {t('settings.secret.remove')}
                            </button>
                          )}
                        </div>
                      </SettingsField>
                      <div className="settings-form-grid">
                        <SettingsField
                          label={t('settings.field.workspaceId')}
                          field="liveWorkspaceId"
                          hint={t('settings.field.qwenWorkspaceHint')}
                        >
                          <input
                            type="text"
                            data-setting="liveWorkspaceId"
                            value={String(currentForm.liveWorkspaceId)}
                            placeholder="ws-xxxxxxxx"
                            autoComplete="off"
                            spellCheck={false}
                            onChange={(event) =>
                              update(
                                'liveWorkspaceId',
                                normalizeWorkspaceIdInput(event.target.value),
                              )
                            }
                          />
                        </SettingsField>
                        <SettingsField label={t('settings.field.region')} field="liveRegion">
                          <select
                            data-setting="liveRegion"
                            value={String(currentForm.liveRegion)}
                            onChange={(event) => update('liveRegion', event.target.value)}
                          >
                            <option value="cn-beijing">{t('region.cnBeijing')}</option>
                            <option value="cn-singapore">{t('region.cnSingapore')}</option>
                          </select>
                        </SettingsField>
                      </div>
                    </>
                  )}
                  <div
                    className={`live-readiness is-${claudeReadinessTone}`}
                    data-claude-readiness={claudeReadinessTone}
                  >
                    <span className="live-readiness-dot" aria-hidden="true" />
                    <span>{claudeReadinessText}</span>
                  </div>
                </>
              ) : currentForm.agentProvider === 'qwen' ? (
                <>
                  <div className="settings-form-grid">
                    <SettingsField
                      label={t('settings.field.qwenModel')}
                      field="qwenModel"
                      hint={t('settings.field.qwenModelHint')}
                    >
                      <input
                        type="text"
                        data-setting="qwenModel"
                        value={String(currentForm.qwenModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('qwenModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.qwenReasoningEffort')}
                      field="qwenReasoningEffort"
                      hint={t('settings.field.qwenReasoningEffortHint')}
                    >
                      <select
                        data-setting="qwenReasoningEffort"
                        value={String(currentForm.qwenReasoningEffort)}
                        onChange={(event) =>
                          update(
                            'qwenReasoningEffort',
                            event.target.value as AppSettings['qwenReasoningEffort'],
                          )
                        }
                      >
                        <option value="low">low</option>
                        <option value="medium">medium</option>
                        <option value="xhigh">xhigh</option>
                      </select>
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.qwenAsrModel')}
                      field="qwenAsrModel"
                      hint={t('settings.field.qwenAsrModelHint')}
                    >
                      <input
                        type="text"
                        data-setting="qwenAsrModel"
                        value={String(currentForm.qwenAsrModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('qwenAsrModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.qwenTtsModel')}
                      field="qwenTtsModel"
                      hint={t('settings.field.qwenTtsModelHint')}
                    >
                      <input
                        type="text"
                        data-setting="qwenTtsModel"
                        value={String(currentForm.qwenTtsModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('qwenTtsModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.qwenTtsVoice')}
                      field="qwenTtsVoice"
                      hint={t('settings.field.qwenTtsVoiceHint')}
                    >
                      <input
                        type="text"
                        data-setting="qwenTtsVoice"
                        value={String(currentForm.qwenTtsVoice)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('qwenTtsVoice', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.workspaceId')}
                      field="liveWorkspaceId"
                      hint={t('settings.field.qwenWorkspaceHint')}
                    >
                      <input
                        type="text"
                        data-setting="liveWorkspaceId"
                        value={String(currentForm.liveWorkspaceId)}
                        placeholder="ws-xxxxxxxx"
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) =>
                          update('liveWorkspaceId', normalizeWorkspaceIdInput(event.target.value))
                        }
                      />
                    </SettingsField>
                    <SettingsField label={t('settings.field.region')} field="liveRegion">
                      <select
                        data-setting="liveRegion"
                        value={String(currentForm.liveRegion)}
                        onChange={(event) => update('liveRegion', event.target.value)}
                      >
                        <option value="cn-beijing">{t('region.cnBeijing')}</option>
                        <option value="cn-singapore">{t('region.cnSingapore')}</option>
                      </select>
                    </SettingsField>
                  </div>
                  <SettingsField
                    label={t('settings.field.qwenApiKey')}
                    hint={t('settings.field.qwenApiKeyHint')}
                  >
                    <div
                      className="settings-secret-status"
                      data-qwen-api-key-status={
                        clearQwenKey
                          ? 'clearing'
                          : snapshot.qwenApiKeyConfigured
                            ? 'configured'
                            : 'missing'
                      }
                    >
                      {clearQwenKey
                        ? t('settings.secret.willRemove')
                        : qwenKeyInput.trim()
                          ? t('settings.secret.newKey')
                          : snapshot.qwenApiKeyConfigured
                            ? t('settings.secret.saved')
                            : t('settings.secret.notConfigured')}
                    </div>
                    <div className="settings-secret-row">
                      <input
                        type={showQwenKey ? 'text' : 'password'}
                        data-setting="qwenApiKey"
                        value={qwenKeyInput}
                        autoComplete="off"
                        spellCheck={false}
                        placeholder={
                          snapshot.qwenApiKeyConfigured
                            ? t('settings.secret.placeholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => {
                          setQwenKeyInput(event.target.value);
                          if (event.target.value) setClearQwenKey(false);
                        }}
                      />
                      <button
                        type="button"
                        className="small-button"
                        data-action="toggle-qwen-api-key"
                        onClick={() => setShowQwenKey((value) => !value)}
                      >
                        {showQwenKey ? t('common.hide') : t('common.show')}
                      </button>
                      {snapshot.qwenApiKeyConfigured && !clearQwenKey && (
                        <button
                          type="button"
                          className="small-button"
                          data-action="clear-qwen-api-key"
                          onClick={() => {
                            setClearQwenKey(true);
                            setQwenKeyInput('');
                          }}
                        >
                          {t('settings.secret.remove')}
                        </button>
                      )}
                    </div>
                  </SettingsField>
                </>
              ) : currentForm.agentProvider === 'deepseek' ? (
                <>
                  <div className="settings-form-grid">
                    <SettingsField
                      label={t('settings.field.deepseekBaseUrl')}
                      field="deepseekBaseUrl"
                      hint={t('settings.field.deepseekBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="deepseekBaseUrl"
                        value={String(currentForm.deepseekBaseUrl)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('deepseekBaseUrl', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.deepseekModel')}
                      field="deepseekModel"
                      hint={t('settings.field.deepseekModelHint')}
                    >
                      <input
                        type="text"
                        data-setting="deepseekModel"
                        value={String(currentForm.deepseekModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('deepseekModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField
                      label={t('settings.field.deepseekTtsVoice')}
                      field="deepseekTtsVoice"
                      hint={t('settings.field.deepseekTtsVoiceHint')}
                    >
                      <input
                        type="text"
                        data-setting="deepseekTtsVoice"
                        value={String(currentForm.deepseekTtsVoice)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('deepseekTtsVoice', event.target.value)}
                      />
                    </SettingsField>
                  </div>
                  <SettingsField
                    label={t('settings.field.deepseekApiKey')}
                    hint={t('settings.field.deepseekApiKeyHint')}
                  >
                    <div
                      className="settings-secret-status"
                      data-deepseek-api-key-status={
                        clearDeepseekKey
                          ? 'clearing'
                          : snapshot.deepseekApiKeyConfigured
                            ? 'configured'
                            : 'missing'
                      }
                    >
                      {clearDeepseekKey
                        ? t('settings.secret.willRemove')
                        : deepseekKeyInput.trim()
                          ? t('settings.secret.newKey')
                          : snapshot.deepseekApiKeyConfigured
                            ? t('settings.secret.saved')
                            : t('settings.secret.notConfigured')}
                    </div>
                    <div className="settings-secret-row">
                      <input
                        type={showDeepseekKey ? 'text' : 'password'}
                        data-setting="deepseekApiKey"
                        value={deepseekKeyInput}
                        autoComplete="off"
                        spellCheck={false}
                        placeholder={
                          snapshot.deepseekApiKeyConfigured
                            ? t('settings.secret.placeholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => {
                          setDeepseekKeyInput(event.target.value);
                          if (event.target.value) setClearDeepseekKey(false);
                        }}
                      />
                      <button
                        type="button"
                        className="small-button"
                        data-action="toggle-deepseek-api-key"
                        onClick={() => setShowDeepseekKey((value) => !value)}
                      >
                        {showDeepseekKey ? t('common.hide') : t('common.show')}
                      </button>
                      {snapshot.deepseekApiKeyConfigured && !clearDeepseekKey && (
                        <button
                          type="button"
                          className="small-button"
                          data-action="clear-deepseek-api-key"
                          onClick={() => {
                            setClearDeepseekKey(true);
                            setDeepseekKeyInput('');
                          }}
                        >
                          {t('settings.secret.remove')}
                        </button>
                      )}
                    </div>
                  </SettingsField>
                </>
              ) : (
                <>
                  <div className="settings-form-grid">
                    <SettingsField
                      label={t('settings.field.plannerBaseUrl')}
                      field="plannerBaseUrl"
                      hint={t('settings.field.plannerBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="plannerBaseUrl"
                        value={String(currentForm.plannerBaseUrl)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('plannerBaseUrl', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField label={t('settings.field.plannerModel')} field="plannerModel">
                      <input
                        type="text"
                        data-setting="plannerModel"
                        value={String(currentForm.plannerModel)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('plannerModel', event.target.value)}
                      />
                    </SettingsField>
                    <SettingsField label={t('settings.field.ttsVoice')} field="ttsVoice">
                      <input
                        type="text"
                        data-setting="ttsVoice"
                        value={String(currentForm.ttsVoice)}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('ttsVoice', event.target.value)}
                      />
                    </SettingsField>
                  </div>
                  <SettingsField
                    label={t('settings.field.plannerApiKey')}
                    hint={t('settings.field.plannerApiKeyHint')}
                  >
                    <div
                      className="settings-secret-status"
                      data-planner-api-key-status={
                        clearPlannerKey
                          ? 'clearing'
                          : snapshot.plannerApiKeyConfigured
                            ? 'configured'
                            : 'missing'
                      }
                    >
                      {clearPlannerKey
                        ? t('settings.secret.willRemove')
                        : plannerKeyInput.trim()
                          ? t('settings.secret.newKey')
                          : snapshot.plannerApiKeyConfigured
                            ? t('settings.secret.saved')
                            : t('settings.secret.notConfigured')}
                    </div>
                    <div className="settings-secret-row">
                      <input
                        type={showPlannerKey ? 'text' : 'password'}
                        data-setting="plannerApiKey"
                        value={plannerKeyInput}
                        autoComplete="off"
                        spellCheck={false}
                        placeholder={
                          snapshot.plannerApiKeyConfigured
                            ? t('settings.secret.placeholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => {
                          setPlannerKeyInput(event.target.value);
                          if (event.target.value) setClearPlannerKey(false);
                        }}
                      />
                      <button
                        type="button"
                        className="small-button"
                        data-action="toggle-planner-api-key"
                        onClick={() => setShowPlannerKey((value) => !value)}
                      >
                        {showPlannerKey ? t('common.hide') : t('common.show')}
                      </button>
                      {snapshot.plannerApiKeyConfigured && !clearPlannerKey && (
                        <button
                          type="button"
                          className="small-button"
                          data-action="clear-planner-api-key"
                          onClick={() => {
                            setClearPlannerKey(true);
                            setPlannerKeyInput('');
                          }}
                        >
                          {t('settings.secret.remove')}
                        </button>
                      )}
                    </div>
                  </SettingsField>
                </>
              )}
            </section>
            )}
            {currentForm.voiceMode === 'realtime' && (
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.model.cardTitle')}</div>
              <div className="settings-field-hint">{t('settings.model.cardHint')}</div>
              {localizedProvidersError && (
                <div className="error-banner">{localizedProvidersError}</div>
              )}

              <div className="live-provider-section">
                <div className="live-step-label">{t('settings.model.stepChooseProvider')}</div>
                <div
                  className="live-provider-grid"
                  role="radiogroup"
                  aria-label={t('settings.provider.groupAria')}
                >
                  {orderedLiveProviders.map((provider) => {
                    const selected = currentForm.liveProvider === provider.id;
                    return (
                      <label
                        key={provider.id}
                        className={`live-provider-card${selected ? ' is-selected' : ''}`}
                      >
                        <input
                          type="radio"
                          name="liveProvider"
                          value={provider.id}
                          data-setting="liveProvider"
                          checked={selected}
                          onChange={() => selectLiveProvider(provider.id)}
                        />
                        <span className="live-provider-card-copy">
                          <span className="live-provider-card-name">{provider.name}</span>
                          <span className="live-provider-card-meta">
                            {liveProviderSummary(provider.id, t)}
                          </span>
                        </span>
                        <span className="live-provider-card-radio" aria-hidden="true" />
                      </label>
                    );
                  })}
                  {currentForm.liveProvider && !selectedLiveProvider && (
                    <div className="live-provider-card is-selected is-unknown">
                      <span className="live-provider-card-copy">
                        <span className="live-provider-card-name">
                          {String(currentForm.liveProvider)}
                        </span>
                        <span className="live-provider-card-meta">
                          {t('settings.unknownProvider')}
                        </span>
                      </span>
                      <button
                        type="button"
                        className="small-button"
                        onClick={() => selectLiveProvider('')}
                      >
                        {t('common.clear')}
                      </button>
                    </div>
                  )}
                </div>
                {liveProviders.length === 0 && sidecarAlive && !liveProvidersError && (
                  <div className="settings-field-hint">{t('settings.providersLoading')}</div>
                )}
              </div>

              {selectedLiveProvider && (
                <>
                  <div className="live-setup-guide">
                    <div className="live-setup-guide-head">
                      <span className="live-setup-guide-title">
                        {t('settings.model.howToConnect', { name: selectedLiveProvider.name })}
                      </span>
                      <div className="live-setup-guide-links">
                        {selectedLiveProvider.consoleUrl && (
                          <button
                            type="button"
                            className="settings-link-button"
                            data-action="open-live-console"
                            onClick={() =>
                              void window.dive.openExternal(
                                selectedLiveProvider.consoleUrl as string,
                              )
                            }
                          >
                            {t('common.openConsole')}
                          </button>
                        )}
                        {selectedLiveProvider.docsUrl && (
                          <button
                            type="button"
                            className="settings-link-button"
                            data-action="open-live-docs"
                            onClick={() =>
                              void window.dive.openExternal(
                                selectedLiveProvider.docsUrl as string,
                              )
                            }
                          >
                            {t('common.setupDocs')}
                          </button>
                        )}
                      </div>
                    </div>
                    {isMockLive ? (
                      <ol className="live-setup-steps">
                        <li>{t('settings.model.stepMock1')}</li>
                        <li>{t('settings.model.stepMock2')}</li>
                      </ol>
                    ) : isQwenLive ? (
                      <ol className="live-setup-steps">
                        <li>
                          {t('settings.model.qwenStep1Prefix')}
                          <strong>{t('settings.model.qwenStep1Strong')}</strong>
                          {t('settings.model.qwenStep1Suffix')}
                        </li>
                        <li>
                          {t('settings.model.qwenStep2Prefix')}
                          <strong>{t('settings.model.qwenStep2Strong')}</strong>
                          {t('settings.model.qwenStep2Mid')}
                          <span className="ev-mono">ws-</span>
                          {t('settings.model.qwenStep2Suffix')}
                        </li>
                        <li>
                          {t('settings.model.qwenStep3Prefix')}
                          <strong>{t('settings.model.qwenStep3Strong')}</strong>
                          {t('settings.model.qwenStep3Suffix')}
                        </li>
                      </ol>
                    ) : (
                      <ol className="live-setup-steps">
                        <li>{t('settings.model.geminiStep1')}</li>
                        <li>{t('settings.model.geminiStep2')}</li>
                      </ol>
                    )}
                  </div>

                  <div className="live-credentials">
                    {isMockLive && (
                      <div className="settings-field-hint">{t('settings.mockNoCreds')}</div>
                    )}
                    {!isMockLive && (
                      <SettingsField
                        label={t('settings.field.apiKey')}
                        hint={t('settings.field.apiKeyHint')}
                      >
                        <div
                          className="settings-secret-status"
                          data-live-api-key-status={
                            clearLiveKey
                              ? 'clearing'
                              : snapshot.liveApiKeyConfigured
                                ? 'configured'
                                : 'missing'
                          }
                        >
                          {clearLiveKey
                            ? t('settings.secret.willRemove')
                            : liveKeyInput.trim()
                              ? t('settings.secret.newKey')
                              : snapshot.liveApiKeyConfigured
                                ? t('settings.secret.saved')
                                : t('settings.secret.notConfigured')}
                        </div>
                        <div className="settings-secret-row">
                          <input
                            type={showLiveKey ? 'text' : 'password'}
                            data-setting="liveApiKey"
                            value={liveKeyInput}
                            autoComplete="off"
                            spellCheck={false}
                            placeholder={
                              snapshot.liveApiKeyConfigured
                                ? t('settings.secret.placeholderSaved')
                                : t('onboarding.field.apiKeyPlaceholder')
                            }
                            onChange={(event) => {
                              setLiveKeyInput(event.target.value);
                              if (event.target.value) setClearLiveKey(false);
                            }}
                          />
                          <button
                            type="button"
                            className="small-button"
                            data-action="toggle-live-api-key"
                            onClick={() => setShowLiveKey((value) => !value)}
                          >
                            {showLiveKey ? t('common.hide') : t('common.show')}
                          </button>
                          {snapshot.liveApiKeyConfigured && !clearLiveKey && (
                            <button
                              type="button"
                              className="small-button"
                              data-action="clear-live-api-key"
                              onClick={() => {
                                setClearLiveKey(true);
                                setLiveKeyInput('');
                              }}
                            >
                              {t('settings.secret.remove')}
                            </button>
                          )}
                        </div>
                      </SettingsField>
                    )}

                    {isQwenLive && (
                      <SettingsField
                        label={t('settings.field.workspaceId')}
                        field="liveWorkspaceId"
                        hint={t('settings.field.workspaceIdHint')}
                      >
                        <input
                          type="text"
                          data-setting="liveWorkspaceId"
                          value={String(currentForm.liveWorkspaceId)}
                          placeholder="ws-xxxxxxxx"
                          autoComplete="off"
                          spellCheck={false}
                          onChange={(event) =>
                            update('liveWorkspaceId', normalizeWorkspaceIdInput(event.target.value))
                          }
                        />
                      </SettingsField>
                    )}
                  </div>

                  <SettingsField
                    label={t('settings.field.microphone')}
                    field="liveInputDeviceId"
                    hint={t('settings.field.microphoneHint')}
                  >
                    <div className="settings-secret-row">
                      <select
                        data-setting="liveInputDeviceId"
                        value={String(currentForm.liveInputDeviceId)}
                        onChange={(event) => update('liveInputDeviceId', event.target.value)}
                      >
                        <option value="">{t('settings.mic.systemDefault')}</option>
                        {currentForm.liveInputDeviceId &&
                          !audioInputs.some(
                            (device) => device.deviceId === currentForm.liveInputDeviceId,
                          ) && (
                            <option value={String(currentForm.liveInputDeviceId)}>
                              {t('settings.mic.unavailable', {
                                id: String(currentForm.liveInputDeviceId),
                              })}
                            </option>
                          )}
                        {audioInputs.map((device, index) => (
                          <option key={device.deviceId || `mic-${index}`} value={device.deviceId}>
                            {device.label || t('settings.mic.unnamed', { index: index + 1 })}
                          </option>
                        ))}
                      </select>
                      <button
                        type="button"
                        className="small-button"
                        data-action="refresh-microphones"
                        onClick={() => void loadAudioInputs(true)}
                      >
                        {t('settings.mic.refresh')}
                      </button>
                    </div>
                  </SettingsField>

                  <div
                    className={`live-readiness is-${liveStatusTone}`}
                    data-live-readiness={liveStatusTone}
                  >
                    <span className="live-readiness-dot" aria-hidden="true" />
                    <span>{liveStatusText}</span>
                  </div>

                  <details className="live-advanced">
                    <summary>
                      {isQwenLive
                        ? t('settings.advanced.summaryModelRegion')
                        : t('settings.advanced.summaryModel')}
                    </summary>
                    <div className="settings-form-grid">
                      <SettingsField label={t('settings.field.model')} field="liveModel">
                        <select
                          data-setting="liveModel"
                          value={String(currentForm.liveModel)}
                          disabled={liveModels.length === 0}
                          onChange={(event) => update('liveModel', event.target.value)}
                        >
                          {liveModels.length === 0 && (
                            <option value={String(currentForm.liveModel)}>
                              {currentForm.liveModel || t('settings.field.selectProviderFirst')}
                            </option>
                          )}
                          {currentForm.liveModel &&
                            liveModels.length > 0 &&
                            !liveModels.some((model) => model.id === currentForm.liveModel) && (
                              <option value={String(currentForm.liveModel)}>
                                {String(currentForm.liveModel)}
                              </option>
                            )}
                          {liveModels.map((model) => (
                            <option key={model.id} value={model.id}>
                              {model.label || model.id}
                            </option>
                          ))}
                        </select>
                      </SettingsField>
                      {isQwenLive && (
                        <SettingsField label={t('settings.field.region')} field="liveRegion">
                          <select
                            data-setting="liveRegion"
                            value={String(currentForm.liveRegion)}
                            onChange={(event) => update('liveRegion', event.target.value)}
                          >
                            <option value="cn-beijing">{t('region.cnBeijing')}</option>
                            <option value="cn-singapore">{t('region.cnSingapore')}</option>
                          </select>
                        </SettingsField>
                      )}
                    </div>
                  </details>

                  <div className="settings-live-options">
                    <ToggleField
                      field="liveSpeakReplies"
                      label={t('settings.toggle.speakReplies')}
                      hint={t('settings.toggle.speakRepliesHint')}
                      checked={Boolean(currentForm.liveSpeakReplies)}
                      disabled={!selectedLiveProvider.capabilities.audioOut}
                      onChange={(checked) => update('liveSpeakReplies', checked)}
                    />
                    <ToggleField
                      field="liveVideoEnabled"
                      label={t('settings.toggle.seeScreen')}
                      hint={t('settings.toggle.seeScreenHint')}
                      checked={Boolean(currentForm.liveVideoEnabled)}
                      disabled={selectedLiveProvider.capabilities.videoMode === 'none'}
                      onChange={(checked) => update('liveVideoEnabled', checked)}
                    />
                  </div>
                </>
              )}
            </section>
            )}
          </div>
        )}

        {activeGroup === 'approval' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.approval.cardTitle')}</div>
              <SettingsField label={t('settings.approval.policyLabel')} field="policy">
                <select
                  data-setting="policy"
                  value={String(currentForm.policy)}
                  onChange={(event) => update('policy', event.target.value as AppSettings['policy'])}
                >
                  <option value="review">{t('settings.approval.policyReview')}</option>
                  <option value="auto">{t('settings.approval.policyAuto')}</option>
                  <option value="dry-run">{t('settings.approval.policyDryRun')}</option>
                </select>
              </SettingsField>
              <div className="settings-field-hint">{t('settings.approval.hint')}</div>
            </section>
          </div>
        )}

        {activeGroup === 'desktop' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.desktop.cardTitle')}</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">{t('settings.desktop.platform')}</span>
                  <span>{platformLabel(platform)}</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.desktop.bridge')}</span>
                  <span>{config?.bridge ?? 'auto'}</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.desktop.captureSource')}</span>
                  <span>{t('settings.desktop.captureSourceValue')}</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.desktop.policy')}</span>
                  <span>{policyLabel(config?.policy ?? currentForm.policy, t)}</span>
                </div>
              </div>
            </section>
            <section className="settings-card">
              <div className="settings-card-title">
                {t('settings.desktop.actionFeedbackTitle')}
              </div>
              <SettingsField
                label={t('settings.desktop.actionFeedbackLabel')}
                field="actionFeedback"
                hint={t('settings.desktop.actionFeedbackHint')}
              >
                <select
                  data-setting="actionFeedback"
                  value={String(currentForm.actionFeedback)}
                  onChange={(event) =>
                    update(
                      'actionFeedback',
                      event.target.value as AppSettings['actionFeedback'],
                    )
                  }
                >
                  <option value="auto">{t('settings.desktop.actionFeedbackAuto')}</option>
                  <option value="full">{t('settings.desktop.actionFeedbackFull')}</option>
                  <option value="subtle">{t('settings.desktop.actionFeedbackSubtle')}</option>
                  <option value="off">{t('settings.desktop.actionFeedbackOff')}</option>
                </select>
              </SettingsField>
            </section>
          </div>
        )}

        {activeGroup === 'privacy' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.privacy.protectionTitle')}</div>
              <ToggleField
                field="contentProtection"
                label={t('settings.privacy.protectionLabel')}
                hint={t('settings.privacy.protectionHint')}
                checked={Boolean(currentForm.contentProtection)}
                onChange={(checked) => update('contentProtection', checked)}
              />
            </section>
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.privacy.dataTitle')}</div>
              <div className="settings-field">
                <div className="settings-field-head">
                  <span className="settings-field-label">{t('settings.privacy.dataDir')}</span>
                </div>
                <div className="settings-path ev-mono">{snapshot.dataDir ?? '—'}</div>
                <div className="settings-check-row">
                  <button
                    type="button"
                    className="small-button"
                    data-action="open-data-folder"
                    onClick={() => void handleOpenDataFolder()}
                  >
                    {t('settings.privacy.openDataFolder')}
                  </button>
                  <button
                    type="button"
                    className="small-button"
                    data-action="export-logs"
                    disabled={exportingLogs}
                    onClick={() => void handleExportLogs()}
                  >
                    {t('settings.privacy.exportLogs')}
                  </button>
                </div>
                {localizedFolderError && (
                  <div className="error-banner">{localizedFolderError}</div>
                )}
                {localizedLogsError && <div className="error-banner">{localizedLogsError}</div>}
                {logsMessage && <div className="settings-field-hint">{logsMessage}</div>}
                <div className="settings-field-hint">{t('settings.privacy.exportLogsHint')}</div>
                <div className="settings-field-hint">{t('settings.privacy.dataHint')}</div>
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'about' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.about.languageTitle')}</div>
              <SettingsField
                label={t('settings.about.languageLabel')}
                field="language"
                hint={t('settings.about.languageHint')}
              >
                <select
                  data-setting="language"
                  value={String(currentForm.language)}
                  onChange={(event) =>
                    update('language', event.target.value as AppSettings['language'])
                  }
                >
                  <option value="system">{t('settings.about.languageSystem')}</option>
                  <option value="en">{t('settings.about.languageEn')}</option>
                  <option value="zh-CN">{t('settings.about.languageZh')}</option>
                </select>
              </SettingsField>
            </section>
            <section className="settings-card">
              <div className="settings-card-title">{t('settings.about.cardTitle')}</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">{t('settings.about.runtimeVersion')}</span>
                  <span className="ev-mono">{config?.version ?? '—'}</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.about.desktopShell')}</span>
                  <span>Electron + React</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.about.release')}</span>
                  <span>v0.5.19</span>
                </div>
                <div>
                  <span className="task-meta-label">{t('settings.about.repository')}</span>
                  <button
                    type="button"
                    className="settings-link-button ev-mono"
                    data-action="open-repository"
                    onClick={() =>
                      void window.dive.openExternal('https://github.com/icodehq/icode-dive')
                    }
                  >
                    icodehq/icode-dive
                  </button>
                </div>
              </div>
              <div className="settings-field-hint">{t('settings.about.hint')}</div>
              <div className="settings-check-row">
                <button
                  type="button"
                  className="small-button"
                  data-action="open-onboarding"
                  disabled={running}
                  onClick={() => window.dive.openOnboarding()}
                >
                  {t('settings.about.openOnboarding')}
                </button>
              </div>
            </section>
            <UpdatesCard />
          </div>
        )}
      </div>

      <footer className="settings-save-bar">
        <div
          className={`settings-save-status ${saveStage === 'error' ? 'is-error' : ''} ${
            saveStage === 'ready' ? 'is-ready' : ''
          }`}
          role="status"
        >
          {saveStatusText}
          {saveStage === 'error' && localizedSaveMessage ? ` · ${localizedSaveMessage}` : ''}
        </div>
        <div className="settings-save-actions">
          <button
            type="button"
            className="small-button"
            data-action="discard-settings"
            onClick={handleDiscard}
            disabled={!dirty || saving}
          >
            {t('settings.discard')}
          </button>
          <button
            type="button"
            className="primary-button"
            data-action="save-settings"
            onClick={() => void handleSave()}
            disabled={saveDisabled}
          >
            {saving ? t('settings.save.saving') : t('settings.saveChanges')}
          </button>
        </div>
      </footer>
    </div>
  );
}
