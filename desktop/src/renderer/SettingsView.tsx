import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, LiveProviderInfo, ModelCheckResult } from '../shared/rpc';
import { modelConnectionError } from '../shared/settings';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';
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
  running: boolean;
  voiceBusy: boolean;
  config: ConfigView | null;
  onDirtyGroupsChange: (groups: SettingsGroupId[]) => void;
  onSaved: (snapshot: SettingsSnapshot) => void;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function formatCheck(result: ModelCheckResult): string {
  if (!result.ok) {
    return result.detail ? `check failed · ${result.detail}` : 'check failed';
  }
  const parts = [result.available ? 'available' : 'unavailable'];
  parts.push(
    result.vision === true ? 'vision' : result.vision === false ? 'no vision' : 'vision unknown',
  );
  parts.push(`${result.latencyMs}ms`);
  return parts.join(' · ');
}

function platformLabel(platform: string): string {
  if (platform === 'win32') return 'Windows';
  if (platform === 'darwin') return 'macOS';
  if (platform === 'linux') return 'Linux';
  return platform;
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

const SHORTCUTS: { keys: string[]; label: string; note?: string }[] = [
  { keys: ['Ctrl', 'Shift', 'Space'], label: 'Push to talk', note: 'Windows global hook' },
  { keys: ['Ctrl', 'Alt', 'Space'], label: 'Show and focus the Dive Bar' },
  { keys: ['Enter'], label: 'Allow', note: 'Confirm Pill focused' },
  { keys: ['Esc'], label: 'Deny', note: 'Confirm Pill focused' },
  { keys: ['Esc', 'Esc'], label: 'Emergency stop', note: 'Double-press while running' },
];

export default function SettingsView({
  snapshot,
  activeGroup,
  platform,
  sidecarAlive,
  running,
  voiceBusy,
  config,
  onDirtyGroupsChange,
  onSaved,
}: SettingsViewProps) {
  const [form, setForm] = useState<AppSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveStage, setSaveStage] = useState<SettingsSaveStage | 'idle'>('idle');
  const [saveMessage, setSaveMessage] = useState<string | undefined>(undefined);
  const [checking, setChecking] = useState(false);
  const [checkResult, setCheckResult] = useState<ModelCheckResult | null>(null);
  const [checkError, setCheckError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [folderError, setFolderError] = useState<string | null>(null);
  const [apiKeyInput, setApiKeyInput] = useState('');
  const [showApiKey, setShowApiKey] = useState(false);
  const [clearApiKey, setClearApiKey] = useState(false);
  const [liveKeyInput, setLiveKeyInput] = useState('');
  const [showLiveKey, setShowLiveKey] = useState(false);
  const [clearLiveKey, setClearLiveKey] = useState(false);
  const [liveProviders, setLiveProviders] = useState<LiveProviderInfo[]>([]);
  const [liveProvidersError, setLiveProvidersError] = useState<string | null>(null);
  const savingRef = useRef(false);

  useEffect(() => {
    if (!snapshot) {
      return;
    }
    setForm({ ...snapshot.settings });
    setApiKeyInput('');
    setShowApiKey(false);
    setClearApiKey(false);
    setLiveKeyInput('');
    setShowLiveKey(false);
    setClearLiveKey(false);
  }, [snapshot]);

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
  }, [sidecarAlive]);

  useEffect(() => {
    const off = window.dive.onSettingsSaveProgress((progress: SettingsSaveProgress) => {
      if (!savingRef.current) {
        return;
      }
      if (progress.stage === 'error') {
        setSaveStage('error');
        setSaveMessage(progress.message);
        setError(progress.message ?? 'Failed to save settings');
        return;
      }
      setSaveStage(progress.stage);
    });
    return off;
  }, []);

  const secretDirty = apiKeyInput.trim() !== '' || clearApiKey;
  const liveSecretDirty = liveKeyInput.trim() !== '' || clearLiveKey;
  const dirtyGroupList = useMemo(() => {
    if (!form || !snapshot) {
      return [];
    }
    const groups = computeDirtyGroups(snapshot.settings, form);
    if (secretDirty && !groups.includes('model')) {
      groups.push('model');
    }
    if (liveSecretDirty && !groups.includes('voice')) {
      groups.push('voice');
    }
    return groups;
  }, [form, snapshot, secretDirty, liveSecretDirty]);

  useEffect(() => {
    onDirtyGroupsChange(dirtyGroupList);
  }, [dirtyGroupList, onDirtyGroupsChange]);

  if (!snapshot) {
    const group = SETTINGS_GROUPS.find((item) => item.id === activeGroup) ?? SETTINGS_GROUPS[0];
    return (
      <div className="settings-view" data-settings-group={activeGroup}>
        <div className="settings-scroll">
          <header className="settings-content-header">
            <h1>{group.label}</h1>
            <p>{group.description}</p>
          </header>
          <div className="panel loading-panel">
            <div className="empty-state">Loading settings…</div>
          </div>
        </div>
      </div>
    );
  }

  const currentForm = form ?? { ...snapshot.settings };
  const whisperAvailable = snapshot.whisper.available;
  const pttSupported = platform === 'win32';
  const dirty = dirtyGroupList.length > 0;
  const selectedLiveProvider = liveProviders.find(
    (provider) => provider.id === currentForm.liveProvider,
  );
  const liveModels = selectedLiveProvider?.models ?? [];
  const isQwenLive = currentForm.liveProvider === 'qwen';

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => ({ ...previous, ...currentForm, [key]: value }));
    setSaveStage('idle');
    setSaveMessage(undefined);
    setError(null);
    setFolderError(null);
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
    setForm({ ...snapshot!.settings });
    setApiKeyInput('');
    setShowApiKey(false);
    setClearApiKey(false);
    setLiveKeyInput('');
    setShowLiveKey(false);
    setClearLiveKey(false);
    setError(null);
    setSaveStage('idle');
    setSaveMessage(undefined);
    setCheckError(null);
    setFolderError(null);
  }

  async function handleSave() {
    if (!form || saving || running || voiceBusy || !dirty) {
      return;
    }
    savingRef.current = true;
    setSaving(true);
    setSaveStage('saving');
    setSaveMessage(undefined);
    setError(null);
    try {
      const secret: { apiKey?: string | null; liveApiKey?: string | null } = {};
      const key = apiKeyInput.trim();
      if (clearApiKey) {
        secret.apiKey = null;
      } else if (key) {
        secret.apiKey = key;
      }
      const liveKey = liveKeyInput.trim();
      if (clearLiveKey) {
        secret.liveApiKey = null;
      } else if (liveKey) {
        secret.liveApiKey = liveKey;
      }
      const next = await window.dive.saveSettings(
        form,
        Object.keys(secret).length > 0 ? secret : undefined,
      );
      setForm({ ...next.settings });
      setApiKeyInput('');
      setShowApiKey(false);
      setClearApiKey(false);
      setLiveKeyInput('');
      setShowLiveKey(false);
      setClearLiveKey(false);
      setCheckResult(null);
      setCheckError(null);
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

  async function handleCheck() {
    if (!sidecarAlive || checking || !snapshot) {
      return;
    }
    const connectionError = modelConnectionError(
      snapshot.settings.provider,
      snapshot.settings.baseUrl,
      snapshot.apiKeyConfigured,
    );
    if (connectionError) {
      setCheckResult(null);
      setCheckError(connectionError);
      return;
    }
    setChecking(true);
    setCheckError(null);
    try {
      setCheckResult(await window.dive.checkModel());
    } catch (err) {
      setCheckResult(null);
      setCheckError(errorMessage(err));
    } finally {
      setChecking(false);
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

  const group = SETTINGS_GROUPS.find((item) => item.id === activeGroup) ?? SETTINGS_GROUPS[0];

  let saveStatusText = 'Changes are saved. Saving restarts the sidecar.';
  if (running || voiceBusy) {
    saveStatusText = 'Wait for the active task or voice session to finish before saving.';
  } else if (saving) {
    saveStatusText =
      saveStage === 'restarting'
        ? 'Restarting runtime…'
        : saveStage === 'saving'
          ? 'Saving…'
          : 'Saving changes…';
  } else if (saveStage === 'ready') {
    saveStatusText = 'Saved · runtime restarted';
  } else if (saveStage === 'error') {
    saveStatusText = 'Save failed';
  } else if (dirty) {
    saveStatusText = 'Unsaved changes';
  }
  const saveDisabled = !form || saving || running || voiceBusy || !dirty;
  const checkBlockedByDirty = dirty;

  return (
    <div className="settings-view" data-settings-group={activeGroup}>
      <div className="settings-scroll">
        <header className="settings-content-header">
          <div>
            <h1>{group.label}</h1>
            <p>{group.description}</p>
          </div>
        </header>

        {error && <div className="error-banner">{error}</div>}

        {activeGroup === 'general' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Behavior</div>
              <ToggleField
                field="autoSubmitVoice"
                label="Automatically submit voice transcripts"
                hint="Send a finished voice transcript to the harness as soon as recording stops."
                checked={Boolean(currentForm.autoSubmitVoice)}
                onChange={(checked) => update('autoSubmitVoice', checked)}
              />
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Runtime at a glance</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">Protocol</span>
                  <span>{snapshot.settings.provider}</span>
                </div>
                <div>
                  <span className="task-meta-label">Model</span>
                  <span>{snapshot.settings.model || '—'}</span>
                </div>
                <div>
                  <span className="task-meta-label">Policy</span>
                  <span>{snapshot.settings.policy}</span>
                </div>
                <div>
                  <span className="task-meta-label">Speech-to-text</span>
                  <span>{snapshot.settings.sttProvider}</span>
                </div>
              </div>
              <div className="settings-field-hint">
                Current saved runtime configuration. API keys are stored with OS encryption, never in settings.json.
              </div>
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Setup guide</div>
              <div className="settings-field-hint">
                Re-run the model, environment, voice and safety walkthrough. Finishing returns to
                the Dive Bar.
              </div>
              <div className="settings-check-row">
                <button
                  type="button"
                  className="small-button"
                  data-action="open-onboarding"
                  disabled={running || voiceBusy}
                  onClick={() => window.dive.openOnboarding()}
                >
                  Open setup guide
                </button>
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'model' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Provider</div>
              <div className="settings-form-grid">
                <SettingsField label="Protocol" field="provider">
                  <select
                    data-setting="provider"
                    value={currentForm.provider === 'mock' ? '' : String(currentForm.provider)}
                    onChange={(event) =>
                      update('provider', event.target.value as AppSettings['provider'])
                    }
                  >
                    {currentForm.provider === 'mock' && (
                      <option value="" disabled>
                        Select protocol
                      </option>
                    )}
                    <option value="openai-compatible">OpenAI-compatible</option>
                    <option value="anthropic-compatible">Anthropic-compatible</option>
                  </select>
                </SettingsField>
                <SettingsField label="Base URL" field="baseUrl">
                  <input
                    type="text"
                    data-setting="baseUrl"
                    value={String(currentForm.baseUrl)}
                    placeholder="https://api.example.com/v1"
                    onChange={(event) => update('baseUrl', event.target.value)}
                  />
                </SettingsField>
                <SettingsField label="Model" field="model">
                  <input
                    type="text"
                    data-setting="model"
                    value={String(currentForm.model)}
                    placeholder="model-name"
                    onChange={(event) => update('model', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="API key"
                  hint="Encrypted with OS secure storage on this device. Never written to settings.json, logs, or shown again."
                >
                  <div className="settings-secret-status" data-api-key-status={clearApiKey ? 'clearing' : snapshot.apiKeyConfigured ? 'configured' : 'missing'}>
                    {clearApiKey
                      ? 'Saved key will be removed when you save.'
                      : snapshot.apiKeyConfigured
                        ? 'Configured securely'
                        : 'Not configured'}
                  </div>
                  <div className="settings-secret-row">
                    <input
                      type={showApiKey ? 'text' : 'password'}
                      data-setting="apiKey"
                      value={apiKeyInput}
                      autoComplete="off"
                      placeholder={
                        snapshot.apiKeyConfigured
                          ? '•••••••• saved securely — enter a new key to replace'
                          : 'Paste your API key'
                      }
                      onChange={(event) => {
                        setApiKeyInput(event.target.value);
                        if (event.target.value) setClearApiKey(false);
                      }}
                    />
                    <button
                      type="button"
                      className="small-button"
                      data-action="toggle-api-key"
                      onClick={() => setShowApiKey((value) => !value)}
                    >
                      {showApiKey ? 'Hide' : 'Show'}
                    </button>
                    {snapshot.apiKeyConfigured && !clearApiKey && (
                      <button
                        type="button"
                        className="small-button"
                        data-action="clear-api-key"
                        onClick={() => {
                          setClearApiKey(true);
                          setApiKeyInput('');
                        }}
                      >
                        Remove
                      </button>
                    )}
                  </div>
                </SettingsField>
                {currentForm.provider === 'anthropic-compatible' && (
                  <>
                    <SettingsField label="Auth scheme (Anthropic)" field="authScheme">
                      <select
                        data-setting="authScheme"
                        value={String(currentForm.authScheme)}
                        onChange={(event) =>
                          update('authScheme', event.target.value as AppSettings['authScheme'])
                        }
                      >
                        <option value="x-api-key">x-api-key</option>
                        <option value="bearer">bearer</option>
                      </select>
                    </SettingsField>
                    <SettingsField label="Anthropic version" field="anthropicVersion">
                      <input
                        type="text"
                        data-setting="anthropicVersion"
                        value={String(currentForm.anthropicVersion)}
                        onChange={(event) => update('anthropicVersion', event.target.value)}
                      />
                    </SettingsField>
                  </>
                )}
                <SettingsField label="Max output tokens" field="maxTokens">
                  <input
                    type="number"
                    min={1}
                    data-setting="maxTokens"
                    value={Number(currentForm.maxTokens)}
                    onChange={(event) => update('maxTokens', Number(event.target.value))}
                  />
                </SettingsField>
              </div>
            </section>

            <section className="settings-card">
              <div className="settings-card-title">Connection check</div>
              <div className="settings-check-row">
                <button
                  type="button"
                  className="small-button"
                  data-action="check-model"
                  onClick={() => void handleCheck()}
                  disabled={!sidecarAlive || checking || saving}
                >
                  {checking ? 'Checking…' : 'Check current model'}
                </button>
                {checkResult && (
                  <span
                    className={`model-check-result ${checkResult.ok && checkResult.available ? 'ok' : 'fail'}`}
                    title={checkResult.detail ?? ''}
                  >
                    {formatCheck(checkResult)}
                  </span>
                )}
                {checkError && <span className="model-check-result fail">{checkError}</span>}
              </div>
              <div className="settings-field-hint">
                {checkBlockedByDirty
                  ? 'Save changes first to test the new settings. Check tests the currently running runtime.'
                  : 'Checks the currently running runtime configuration without saving.'}
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'voice' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Speech-to-text</div>
              <div className="settings-form-grid">
                <SettingsField
                  label="STT provider"
                  field="sttProvider"
                >
                  <select
                    data-setting="sttProvider"
                    value={String(currentForm.sttProvider)}
                    onChange={(event) =>
                      update('sttProvider', event.target.value as AppSettings['sttProvider'])
                    }
                  >
                    <option value="auto">auto (local whisper when available)</option>
                    <option value="mock">mock</option>
                    <option value="local-whisper" disabled={!whisperAvailable}>
                      local-whisper{whisperAvailable ? '' : ' (not installed)'}
                    </option>
                    <option value="openai-compatible">openai-compatible</option>
                  </select>
                </SettingsField>
                <SettingsField
                  label="Language"
                  field="sttLanguage"
                  hint="auto, zh, en, or another language code supported by the STT model."
                >
                  <input
                    type="text"
                    data-setting="sttLanguage"
                    value={String(currentForm.sttLanguage)}
                    placeholder="auto / zh / en"
                    onChange={(event) => update('sttLanguage', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="STT base URL"
                  field="sttBaseUrl"
                  hint="Only used for the openai-compatible STT provider."
                >
                  <input
                    type="text"
                    data-setting="sttBaseUrl"
                    value={String(currentForm.sttBaseUrl)}
                    placeholder="http://127.0.0.1:8080/v1"
                    onChange={(event) => update('sttBaseUrl', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="STT model"
                  field="sttModel"
                  hint="Only used for the openai-compatible STT provider."
                >
                  <input
                    type="text"
                    data-setting="sttModel"
                    value={String(currentForm.sttModel)}
                    placeholder="whisper-large-v3-turbo"
                    onChange={(event) => update('sttModel', event.target.value)}
                  />
                </SettingsField>
              </div>
            </section>

            <section className="settings-card">
              <div className="settings-card-title">Local whisper.cpp</div>
              {snapshot.whisper.available ? (
                <div className="settings-summary-grid">
                  <div>
                    <span className="task-meta-label">Status</span>
                    <span className="ev-ok">available</span>
                  </div>
                  <div>
                    <span className="task-meta-label">Model</span>
                    <span className="ev-mono">{snapshot.whisper.model ?? '—'}</span>
                  </div>
                  <div className="settings-summary-wide">
                    <span className="task-meta-label">Binary</span>
                    <span className="ev-mono">{snapshot.whisper.binary ?? '—'}</span>
                  </div>
                </div>
              ) : (
                <div className="settings-field-hint">
                  Not installed. Run <span className="ev-mono">node sidecar/scripts/fetch-whisper.mjs --model base</span>{' '}
                  to download the managed whisper.cpp server and model.
                </div>
              )}
            </section>

            <section className="settings-card">
              <div className="settings-card-title">Live mode (realtime)</div>
              <div className="settings-field-hint">
                Live mode streams microphone audio to a realtime model for low-latency
                conversation. P1 sends audio and text only; screen frames and desktop actions
                are not enabled yet. Microphone audio leaves this machine while Live is running.
              </div>
              {liveProvidersError && <div className="error-banner">{liveProvidersError}</div>}
              <div className="settings-form-grid">
                <SettingsField
                  label="Live provider"
                  field="liveProvider"
                  hint="Providers come from the running sidecar (live.providers.list)."
                >
                  <select
                    data-setting="liveProvider"
                    value={String(currentForm.liveProvider)}
                    onChange={(event) => selectLiveProvider(event.target.value)}
                  >
                    <option value="">Not configured</option>
                    {currentForm.liveProvider &&
                      !liveProviders.some((provider) => provider.id === currentForm.liveProvider) && (
                        <option value={String(currentForm.liveProvider)}>
                          {String(currentForm.liveProvider)}
                        </option>
                      )}
                    {liveProviders.map((provider) => (
                      <option key={provider.id} value={provider.id}>
                        {provider.name}
                      </option>
                    ))}
                  </select>
                </SettingsField>
                <SettingsField label="Live model" field="liveModel">
                  <select
                    data-setting="liveModel"
                    value={String(currentForm.liveModel)}
                    disabled={liveModels.length === 0}
                    onChange={(event) => update('liveModel', event.target.value)}
                  >
                    {liveModels.length === 0 && (
                      <option value={String(currentForm.liveModel)}>
                        {currentForm.liveModel || 'Select a provider first'}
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
                  <>
                    <SettingsField label="Region" field="liveRegion">
                      <select
                        data-setting="liveRegion"
                        value={String(currentForm.liveRegion)}
                        onChange={(event) => update('liveRegion', event.target.value)}
                      >
                        <option value="cn-beijing">Beijing (cn-beijing)</option>
                        <option value="cn-singapore">Singapore (cn-singapore)</option>
                      </select>
                    </SettingsField>
                    <SettingsField
                      label="Workspace ID"
                      field="liveWorkspaceId"
                      hint="Required for Qwen-Omni-Realtime. Use the workspace-specific domain from the Bailian console."
                    >
                      <input
                        type="text"
                        data-setting="liveWorkspaceId"
                        value={String(currentForm.liveWorkspaceId)}
                        placeholder="ws-xxxxxxxx"
                        onChange={(event) => update('liveWorkspaceId', event.target.value)}
                      />
                    </SettingsField>
                  </>
                )}
                {selectedLiveProvider && (
                  <SettingsField
                    label="Live API key"
                    hint="Encrypted with OS secure storage. Injected into the sidecar as ICODE_DIVE_LIVE_API_KEY; never written to settings.json or logs."
                  >
                    <div
                      className="settings-secret-status"
                      data-live-api-key-status={
                        clearLiveKey ? 'clearing' : snapshot.liveApiKeyConfigured ? 'configured' : 'missing'
                      }
                    >
                      {clearLiveKey
                        ? 'Saved live key will be removed when you save.'
                        : snapshot.liveApiKeyConfigured
                          ? 'Configured securely'
                          : 'Not configured'}
                    </div>
                    <div className="settings-secret-row">
                      <input
                        type={showLiveKey ? 'text' : 'password'}
                        data-setting="liveApiKey"
                        value={liveKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.liveApiKeyConfigured
                            ? '•••••••• saved securely — enter a new key to replace'
                            : 'Paste the live provider API key'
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
                        {showLiveKey ? 'Hide' : 'Show'}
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
                          Remove
                        </button>
                      )}
                    </div>
                  </SettingsField>
                )}
              </div>
              {selectedLiveProvider && (
                <div className="settings-live-video">
                  <ToggleField
                    field="liveVideoEnabled"
                    label="Share active window with the Live model"
                    hint="When enabled, the sidecar captures the active window at about 1 FPS and sends JPEG frames to the provider. Frames are not written to disk. Screen content leaves this machine while Live is active."
                    checked={Boolean(currentForm.liveVideoEnabled)}
                    disabled={selectedLiveProvider.capabilities.videoMode === 'none'}
                    onChange={(checked) => update('liveVideoEnabled', checked)}
                  />
                </div>
              )}
              {selectedLiveProvider && (
                <div className="settings-field-hint">
                  Capabilities: {selectedLiveProvider.capabilities.videoMode || 'audio only'} ·{' '}
                  {selectedLiveProvider.capabilities.toolCalling ? 'tools enabled' : 'audio + text (P1)'}.
                  {selectedLiveProvider.docsUrl && (
                    <>
                      {' '}
                      <button
                        type="button"
                        className="settings-link-button"
                        data-action="open-live-docs"
                        onClick={() => void window.dive.openExternal(selectedLiveProvider.docsUrl as string)}
                      >
                        Open docs
                      </button>
                    </>
                  )}
                  {selectedLiveProvider.consoleUrl && (
                    <>
                      {' '}
                      <button
                        type="button"
                        className="settings-link-button"
                        data-action="open-live-console"
                        onClick={() => void window.dive.openExternal(selectedLiveProvider.consoleUrl as string)}
                      >
                        Open console
                      </button>
                    </>
                  )}
                </div>
              )}
            </section>
          </div>
        )}

        {activeGroup === 'approval' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Side-effect policy</div>
              <div className="settings-form-grid">
                <SettingsField
                  label="Policy mode"
                  field="policy"
                >
                  <select
                    data-setting="policy"
                    value={String(currentForm.policy)}
                    onChange={(event) =>
                      update('policy', event.target.value as AppSettings['policy'])
                    }
                  >
                    <option value="review">review — ask before every side-effect action</option>
                    <option value="auto">
                      auto — run safe actions, ask for sensitive ones
                    </option>
                    <option value="dry-run">dry-run — plan only, never act</option>
                  </select>
                </SettingsField>
              </div>
              <div className="policy-explainer">
                <div className={`policy-option ${currentForm.policy === 'review' ? 'active' : ''}`}>
                  <strong>review</strong>
                  <span>Every side-effect action waits for Allow in the Confirm Pill or Dive Bar.</span>
                </div>
                <div className={`policy-option ${currentForm.policy === 'auto' ? 'active' : ''}`}>
                  <strong>auto</strong>
                  <span>Routine actions run; sensitive shortcuts such as Win or Alt+F4 still ask first.</span>
                </div>
                <div className={`policy-option ${currentForm.policy === 'dry-run' ? 'active' : ''}`}>
                  <strong>dry-run</strong>
                  <span>The harness plans and observes, but side-effect actions are always denied.</span>
                </div>
              </div>
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Confirmation surfaces</div>
              <div className="settings-field-hint">
                Approvals appear in the target-anchored Confirm Pill, inline in the Dive Bar, and as a
                fallback card in the Console. The Confirm Pill countdown defaults to 30 seconds and
                pauses while hovered.
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'desktop' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Runtime environment</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">Platform</span>
                  <span>{platformLabel(platform)}</span>
                </div>
                <div>
                  <span className="task-meta-label">Desktop bridge</span>
                  <span>{config?.bridge ?? 'auto'}</span>
                </div>
                <div>
                  <span className="task-meta-label">Capture source</span>
                  <span>Active window (foreground)</span>
                </div>
                <div>
                  <span className="task-meta-label">Runtime mode</span>
                  <span>{config?.mode ?? '—'}</span>
                </div>
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'shortcuts' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Push to talk</div>
              <ToggleField
                field="pttEnabled"
                label="Enable global push-to-talk"
                hint={
                  pttSupported
                    ? 'Hold Ctrl+Shift+Space to record from anywhere.'
                    : 'Global push-to-talk is available when the desktop bridge supports it.'
                }
                checked={Boolean(currentForm.pttEnabled)}
                disabled={!pttSupported}
                onChange={(checked) => update('pttEnabled', checked)}
              />
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Keyboard reference</div>
              <div className="shortcut-list">
                {SHORTCUTS.map((shortcut) => (
                  <div className="shortcut-row" key={shortcut.label}>
                    <span className="shortcut-label">
                      {shortcut.label}
                      {shortcut.note && (
                        <span className="shortcut-note">{shortcut.note}</span>
                      )}
                    </span>
                    <span className="shortcut-keys">
                      {shortcut.keys.map((key) => (
                        <kbd key={key}>{key}</kbd>
                      ))}
                    </span>
                  </div>
                ))}
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'privacy' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Screen capture protection</div>
              <ToggleField
                field="contentProtection"
                label="Exclude iCode Dive windows from screen capture"
                hint="Keeps Dive Bar, Console, Dive Overlay and Confirm Pill out of model screenshots and screen-sharing tools. Turn off for demos, recording, or remote troubleshooting."
                checked={Boolean(currentForm.contentProtection)}
                onChange={(checked) => update('contentProtection', checked)}
              />
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Local data</div>
              <div className="settings-field">
                <div className="settings-field-head">
                  <span className="settings-field-label">Data directory</span>
                </div>
                <div className="settings-path ev-mono">{snapshot.dataDir ?? '—'}</div>
                <div className="settings-check-row">
                  <button
                    type="button"
                    className="small-button"
                    data-action="open-data-folder"
                    onClick={() => void handleOpenDataFolder()}
                  >
                    Open data folder
                  </button>
                </div>
                {folderError && <div className="error-banner">{folderError}</div>}
                <div className="settings-field-hint">
                  Run metadata, journals and screenshots stay on this machine. Clear history from the
                  Tasks sidebar when you want to remove saved runs.
                </div>
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'about' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">iCode Dive</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">Runtime version</span>
                  <span className="ev-mono">{config?.version ?? '—'}</span>
                </div>
                <div>
                  <span className="task-meta-label">Desktop shell</span>
                  <span>Electron + React</span>
                </div>
                <div>
                  <span className="task-meta-label">Release</span>
                  <span>v0.2.0</span>
                </div>
                <div>
                  <span className="task-meta-label">Repository</span>
                  <button
                    type="button"
                    className="settings-link-button ev-mono"
                    data-action="open-repository"
                    onClick={() => void window.dive.openExternal('https://github.com/icodehq/icode-dive')}
                  >
                    icodehq/icode-dive
                  </button>
                </div>
                <div>
                  <span className="task-meta-label">Website</span>
                  <button
                    type="button"
                    className="settings-link-button"
                    data-action="open-website"
                    onClick={() => void window.dive.openExternal('https://icodehq.vercel.app/')}
                  >
                    icodehq.vercel.app
                  </button>
                </div>
              </div>
              <div className="settings-field-hint">
                Local-first, cross-platform computer-use runtime. API keys are encrypted with OS
                secure storage; settings are stored in userData/settings.json.
              </div>
            </section>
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
          {saveStage === 'error' && saveMessage ? ` · ${saveMessage}` : ''}
        </div>
        <div className="settings-save-actions">
          <button
            type="button"
            className="small-button"
            data-action="discard-settings"
            onClick={handleDiscard}
            disabled={!dirty || saving}
          >
            Discard
          </button>
          <button
            type="button"
            className="primary-button"
            data-action="save-settings"
            onClick={() => void handleSave()}
            disabled={saveDisabled}
          >
            {saving ? 'Saving…' : 'Save changes'}
          </button>
        </div>
      </footer>
    </div>
  );
}
