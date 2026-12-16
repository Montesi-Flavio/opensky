import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, LiveProviderInfo } from '../shared/rpc';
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

const LIVE_SETTING_FIELDS: (keyof AppSettings)[] = [
  'liveProvider',
  'liveModel',
  'liveRegion',
  'liveWorkspaceId',
  'liveVideoEnabled',
  'liveSpeakReplies',
  'liveFps',
];

function normalizeWorkspaceIdInput(value: string): string {
  const match = value.match(/ws-[A-Za-z0-9-]+/i);
  return match ? match[0] : value;
}

function liveProviderSummary(providerId: string): string {
  if (providerId === 'qwen') return 'Alibaba Cloud · API key + Workspace ID';
  if (providerId === 'gemini') return 'Google AI Studio · API key only';
  if (providerId === 'mock') return 'Built-in offline test provider · no key needed';
  return 'Realtime voice + vision model';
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
  const [form, setForm] = useState<AppSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveStage, setSaveStage] = useState<SettingsSaveStage | 'idle'>('idle');
  const [saveMessage, setSaveMessage] = useState<string | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const [folderError, setFolderError] = useState<string | null>(null);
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
  }, [sidecarAlive, snapshot?.settings.liveProvider]);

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

  const liveSecretDirty = liveKeyInput.trim() !== '' || clearLiveKey;
  const dirtyGroupList = useMemo(() => {
    if (!form || !snapshot) {
      return [];
    }
    const groups = computeDirtyGroups(snapshot.settings, form);
    if (liveSecretDirty && !groups.includes('model')) {
      groups.push('model');
    }
    return groups;
  }, [form, snapshot, liveSecretDirty]);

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
    ? 'Choose a provider to get started.'
    : isMockLive
      ? liveFormDirty
        ? 'Almost done — click Save changes at the bottom to apply this setup.'
        : 'Ready. Open the Dive Bar and press the mic.'
      : !liveKeyReady
      ? 'Paste your API key below to continue.'
      : !liveWorkspaceReady
        ? 'Add your Workspace ID from Bailian — it starts with ws-.'
        : liveFormDirty
          ? 'Almost done — click Save changes at the bottom to apply this setup.'
          : 'Ready. Open the Dive Bar and press the mic.';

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
    if (!snapshot) return;
    setForm({ ...snapshot.settings });
    setLiveKeyInput('');
    setShowLiveKey(false);
    setClearLiveKey(false);
    setError(null);
    setSaveStage('idle');
    setSaveMessage(undefined);
    setFolderError(null);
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
      const secret: { liveApiKey?: string | null } = {};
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
      setLiveKeyInput('');
      setShowLiveKey(false);
      setClearLiveKey(false);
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

  const group = SETTINGS_GROUPS.find((item) => item.id === activeGroup) ?? SETTINGS_GROUPS[0];
  let saveStatusText = 'Changes are saved. Saving restarts the sidecar.';
  if (running) {
    saveStatusText = 'Wait for the active realtime session to finish before saving.';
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
  const saveDisabled = !form || saving || running || !dirty;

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

        {activeGroup === 'model' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Realtime model</div>
              <div className="settings-field-hint">
                One realtime model drives everything: audio, optional active-window frames and
                policy-gated tool calls. There is no separate whisper or text-planning model.
              </div>
              {liveProvidersError && <div className="error-banner">{liveProvidersError}</div>}

              <div className="live-provider-section">
                <div className="live-step-label">1. Choose a provider</div>
                <div className="live-provider-grid" role="radiogroup" aria-label="Realtime provider">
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
                            {liveProviderSummary(provider.id)}
                          </span>
                        </span>
                        <span className="live-provider-card-radio" aria-hidden="true" />
                      </label>
                    );
                  })}
                  {currentForm.liveProvider && !selectedLiveProvider && (
                    <div className="live-provider-card is-selected is-unknown">
                      <span className="live-provider-card-copy">
                        <span className="live-provider-card-name">{String(currentForm.liveProvider)}</span>
                        <span className="live-provider-card-meta">Saved provider (unavailable)</span>
                      </span>
                      <button
                        type="button"
                        className="small-button"
                        onClick={() => selectLiveProvider('')}
                      >
                        Clear
                      </button>
                    </div>
                  )}
                </div>
                {liveProviders.length === 0 && sidecarAlive && !liveProvidersError && (
                  <div className="settings-field-hint">Loading providers…</div>
                )}
              </div>

              {selectedLiveProvider && (
                <>
                  <div className="live-setup-guide">
                    <div className="live-setup-guide-head">
                      <span className="live-setup-guide-title">
                        How to connect {selectedLiveProvider.name}
                      </span>
                      <div className="live-setup-guide-links">
                        {selectedLiveProvider.consoleUrl && (
                          <button
                            type="button"
                            className="settings-link-button"
                            data-action="open-live-console"
                            onClick={() =>
                              void window.dive.openExternal(selectedLiveProvider.consoleUrl as string)
                            }
                          >
                            Open console ↗
                          </button>
                        )}
                        {selectedLiveProvider.docsUrl && (
                          <button
                            type="button"
                            className="settings-link-button"
                            data-action="open-live-docs"
                            onClick={() =>
                              void window.dive.openExternal(selectedLiveProvider.docsUrl as string)
                            }
                          >
                            Setup docs ↗
                          </button>
                        )}
                      </div>
                    </div>
                    {isMockLive ? (
                      <ol className="live-setup-steps">
                        <li>Built-in offline provider for development and smoke tests.</li>
                        <li>No API key, workspace or network needed — just press the mic or type in the Dive Bar.</li>
                      </ol>
                    ) : isQwenLive ? (
                      <ol className="live-setup-steps">
                        <li>Open the Bailian console, go to <strong>API Key</strong>, and copy a key.</li>
                        <li>
                          Copy your <strong>Workspace ID</strong> — it starts with{' '}
                          <span className="ev-mono">ws-</span> and appears in the console URL or
                          workspace selector.
                        </li>
                        <li>
                          Paste both below. Region stays <strong>Beijing</strong> unless your
                          workspace is in Singapore (change it under Advanced).
                        </li>
                      </ol>
                    ) : (
                      <ol className="live-setup-steps">
                        <li>Open Google AI Studio, create an API key, and copy it.</li>
                        <li>Paste it below. No workspace ID or region is needed.</li>
                      </ol>
                    )}
                  </div>

                  <div className="live-credentials">
                    {isMockLive && (
                      <div className="settings-field-hint">
                        No credentials are needed for Mock Live. Select Qwen or Gemini when you are ready to connect a real model.
                      </div>
                    )}
                    {!isMockLive && (
                    <SettingsField
                      label="API key"
                      hint="Encrypted and stored on this device. Only sent to the selected provider during a session."
                    >
                      <div
                        className="settings-secret-status"
                        data-live-api-key-status={
                          clearLiveKey ? 'clearing' : snapshot.liveApiKeyConfigured ? 'configured' : 'missing'
                        }
                      >
                        {clearLiveKey
                          ? 'Saved key will be removed when you save.'
                          : liveKeyInput.trim()
                            ? 'New key — click Save changes to store it.'
                            : snapshot.liveApiKeyConfigured
                              ? 'Saved securely'
                              : 'Not configured yet'}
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
                              ? '•••••••• saved securely — enter a new key to replace'
                              : 'Paste your API key'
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

                    {isQwenLive && (
                      <SettingsField
                        label="Workspace ID"
                        field="liveWorkspaceId"
                        hint="Starts with ws-. Copy it from Bailian; you can also paste the workspace URL."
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

                  <div className={`live-readiness is-${liveStatusTone}`} data-live-readiness={liveStatusTone}>
                    <span className="live-readiness-dot" aria-hidden="true" />
                    <span>{liveStatusText}</span>
                  </div>

                  <details className="live-advanced">
                    <summary>Advanced options — model{isQwenLive ? ' & region' : ''}</summary>
                    <div className="settings-form-grid">
                      <SettingsField label="Model" field="liveModel">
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
                      )}
                    </div>
                  </details>

                  <div className="settings-live-options">
                    <ToggleField
                      field="liveSpeakReplies"
                      label="Speak replies aloud"
                      hint="Streams the model's voice answer through your speakers. Use headphones if you hear echo."
                      checked={Boolean(currentForm.liveSpeakReplies)}
                      disabled={!selectedLiveProvider.capabilities.audioOut}
                      onChange={(checked) => update('liveSpeakReplies', checked)}
                    />
                    <ToggleField
                      field="liveVideoEnabled"
                      label="Let the model see my screen"
                      hint="Sends the active window at about 1 FPS while a session is running. Frames are not written to disk."
                      checked={Boolean(currentForm.liveVideoEnabled)}
                      disabled={selectedLiveProvider.capabilities.videoMode === 'none'}
                      onChange={(checked) => update('liveVideoEnabled', checked)}
                    />
                  </div>
                </>
              )}
            </section>
          </div>
        )}

        {activeGroup === 'approval' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Side-effect policy</div>
              <SettingsField label="Policy mode" field="policy">
                <select
                  data-setting="policy"
                  value={String(currentForm.policy)}
                  onChange={(event) => update('policy', event.target.value as AppSettings['policy'])}
                >
                  <option value="review">Review — ask before side effects</option>
                  <option value="auto">Auto — run routine actions</option>
                  <option value="dry-run">Dry-run — plan without acting</option>
                </select>
              </SettingsField>
              <div className="settings-field-hint">
                Every tool call from the realtime model goes through this policy, the approval
                card/Confirm Pill, action limits and the local journal.
              </div>
            </section>
          </div>
        )}

        {activeGroup === 'desktop' && (
          <div className="settings-stack">
            <section className="settings-card">
              <div className="settings-card-title">Runtime</div>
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
                  <span className="task-meta-label">Policy</span>
                  <span>{config?.policy ?? currentForm.policy}</span>
                </div>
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
                hint="Keeps Dive Bar, Console, Dive Overlay and Confirm Pill out of model screenshots and screen-sharing tools."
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
                  Session metadata, journals and frames stay on this machine. Clear history from the
                  Tasks sidebar when you want to remove saved sessions.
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
                  <span>v0.3.0</span>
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
              </div>
              <div className="settings-field-hint">
                Realtime-only computer-use harness: one realtime model handles audio, screen frames
                and tools; the sidecar keeps policy, approvals and local history.
              </div>
              <div className="settings-check-row">
                <button
                  type="button"
                  className="small-button"
                  data-action="open-onboarding"
                  disabled={running}
                  onClick={() => window.dive.openOnboarding()}
                >
                  Open setup guide
                </button>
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
