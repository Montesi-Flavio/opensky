import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, ModelCheckResult } from '../shared/rpc';
import { DEFAULT_SETTINGS } from '../shared/settings';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';
import {
  computeDirtyGroups,
  FIELD_ENV,
  isFieldLocked,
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

function LockIcon() {
  return (
    <svg className="lock-icon" viewBox="0 0 16 16" aria-hidden="true">
      <rect x="3.5" y="7" width="9" height="6.5" rx="1.6" />
      <path d="M5.5 7V5.2a2.5 2.5 0 0 1 5 0V7" />
    </svg>
  );
}

interface SettingsFieldProps {
  label: string;
  field?: keyof AppSettings;
  locked?: boolean;
  envVar?: string;
  hint?: string;
  children: ReactNode;
}

function SettingsField({ label, field, locked, envVar, hint, children }: SettingsFieldProps) {
  return (
    <div
      className={`settings-field ${locked ? 'is-locked' : ''}`}
      data-field={field}
    >
      <div className="settings-field-head">
        <span className="settings-field-label">{label}</span>
        {locked && envVar && (
          <span className="env-lock" title={`Overridden by ${envVar}`}>
            <LockIcon />
            Set by environment · <span className="ev-mono">{envVar}</span>
          </span>
        )}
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
  locked,
  envVar,
  field,
  onChange,
}: {
  label: string;
  hint?: string;
  checked: boolean;
  disabled?: boolean;
  locked?: boolean;
  envVar?: string;
  field: keyof AppSettings;
  onChange: (checked: boolean) => void;
}) {
  const isDisabled = Boolean(disabled || locked);
  return (
    <div className={`settings-toggle-row ${locked ? 'is-locked' : ''}`} data-field={field}>
      <label className="settings-toggle">
        <input
          type="checkbox"
          data-setting={field}
          checked={checked}
          disabled={isDisabled}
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
      {locked && envVar && (
        <span className="env-lock" title={`Overridden by ${envVar}`}>
          <LockIcon />
          Set by environment · <span className="ev-mono">{envVar}</span>
        </span>
      )}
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
  const savingRef = useRef(false);

  useEffect(() => {
    if (!snapshot) {
      return;
    }
    setForm({ ...snapshot.settings });
  }, [snapshot]);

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

  const dirtyGroupList = useMemo(
    () => (form && snapshot ? computeDirtyGroups(snapshot.settings, form) : []),
    [form, snapshot],
  );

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
  const envOverrides = snapshot.envOverrides;
  const whisperAvailable = snapshot.whisper.available;
  const pttSupported = platform === 'win32';
  const dirty = dirtyGroupList.length > 0;

  function isLocked(field: keyof AppSettings): boolean {
    return isFieldLocked(field, envOverrides);
  }

  function valueOf<K extends keyof AppSettings>(field: K): AppSettings[K] {
    if (isLocked(field)) {
      return snapshot!.effective[field];
    }
    return currentForm[field];
  }

  function envVarOf(field: keyof AppSettings): string | undefined {
    return FIELD_ENV[field];
  }

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => ({ ...previous, ...currentForm, [key]: value }));
    setSaveStage('idle');
    setSaveMessage(undefined);
    setError(null);
    setFolderError(null);
  }

  function handleDiscard() {
    setForm({ ...snapshot!.settings });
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
      const next = await window.dive.saveSettings(form);
      setForm({ ...next.settings });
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
    if (!sidecarAlive || checking) {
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
          {envOverrides.length > 0 && (
            <span className="settings-env-summary" title={envOverrides.join(', ')}>
              <LockIcon />
              {envOverrides.length} env override{envOverrides.length === 1 ? '' : 's'}
            </span>
          )}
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
                checked={Boolean(valueOf('autoSubmitVoice'))}
                locked={isLocked('autoSubmitVoice')}
                envVar={envVarOf('autoSubmitVoice')}
                onChange={(checked) => update('autoSubmitVoice', checked)}
              />
            </section>
            <section className="settings-card">
              <div className="settings-card-title">Runtime at a glance</div>
              <div className="settings-summary-grid">
                <div>
                  <span className="task-meta-label">Protocol</span>
                  <span>{snapshot.effective.provider}</span>
                </div>
                <div>
                  <span className="task-meta-label">Model</span>
                  <span>{snapshot.effective.model || '—'}</span>
                </div>
                <div>
                  <span className="task-meta-label">Policy</span>
                  <span>{snapshot.effective.policy}</span>
                </div>
                <div>
                  <span className="task-meta-label">Speech-to-text</span>
                  <span>{snapshot.effective.sttProvider}</span>
                </div>
              </div>
              <div className="settings-field-hint">
                Effective values after environment overrides. Secrets stay in environment variables.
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
                <SettingsField
                  label="Protocol"
                  field="provider"
                  locked={isLocked('provider')}
                  envVar={envVarOf('provider')}
                >
                  <select
                    data-setting="provider"
                    value={String(valueOf('provider'))}
                    disabled={isLocked('provider')}
                    onChange={(event) =>
                      update('provider', event.target.value as AppSettings['provider'])
                    }
                  >
                    <option value="mock">mock</option>
                    <option value="openai-compatible">openai-compatible (Chat Completions)</option>
                    <option value="anthropic-compatible">
                      anthropic-compatible (Messages)
                    </option>
                  </select>
                </SettingsField>
                <SettingsField
                  label="Base URL"
                  field="baseUrl"
                  locked={isLocked('baseUrl')}
                  envVar={envVarOf('baseUrl')}
                >
                  <input
                    type="text"
                    data-setting="baseUrl"
                    value={String(valueOf('baseUrl'))}
                    disabled={isLocked('baseUrl')}
                    placeholder="https://api.deepseek.com/v1"
                    onChange={(event) => update('baseUrl', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="Model"
                  field="model"
                  locked={isLocked('model')}
                  envVar={envVarOf('model')}
                >
                  <input
                    type="text"
                    data-setting="model"
                    value={String(valueOf('model'))}
                    disabled={isLocked('model')}
                    placeholder="deepseek-flash"
                    onChange={(event) => update('model', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="API key environment variable"
                  field="apiKeyEnv"
                  locked={isLocked('apiKeyEnv')}
                  envVar={envVarOf('apiKeyEnv')}
                  hint="Only the variable name is stored here. The key itself is read from the environment and never exposed to the UI or logs."
                >
                  <input
                    type="text"
                    data-setting="apiKeyEnv"
                    value={String(valueOf('apiKeyEnv'))}
                    disabled={isLocked('apiKeyEnv')}
                    placeholder="ICODE_DIVE_API_KEY"
                    onChange={(event) => update('apiKeyEnv', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="Auth scheme (Anthropic)"
                  field="authScheme"
                  locked={isLocked('authScheme')}
                  envVar={envVarOf('authScheme')}
                >
                  <select
                    data-setting="authScheme"
                    value={String(valueOf('authScheme'))}
                    disabled={isLocked('authScheme')}
                    onChange={(event) =>
                      update('authScheme', event.target.value as AppSettings['authScheme'])
                    }
                  >
                    <option value="x-api-key">x-api-key</option>
                    <option value="bearer">bearer</option>
                  </select>
                </SettingsField>
                <SettingsField
                  label="Anthropic version"
                  field="anthropicVersion"
                  locked={isLocked('anthropicVersion')}
                  envVar={envVarOf('anthropicVersion')}
                >
                  <input
                    type="text"
                    data-setting="anthropicVersion"
                    value={String(valueOf('anthropicVersion'))}
                    disabled={isLocked('anthropicVersion')}
                    onChange={(event) => update('anthropicVersion', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="Max output tokens"
                  field="maxTokens"
                  locked={isLocked('maxTokens')}
                  envVar={envVarOf('maxTokens')}
                >
                  <input
                    type="number"
                    min={1}
                    data-setting="maxTokens"
                    value={Number(valueOf('maxTokens'))}
                    disabled={isLocked('maxTokens')}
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
                  locked={isLocked('sttProvider')}
                  envVar={envVarOf('sttProvider')}
                >
                  <select
                    data-setting="sttProvider"
                    value={String(valueOf('sttProvider'))}
                    disabled={isLocked('sttProvider')}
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
                  locked={isLocked('sttLanguage')}
                  envVar={envVarOf('sttLanguage')}
                  hint="auto, zh, en, or another language code supported by the STT model."
                >
                  <input
                    type="text"
                    data-setting="sttLanguage"
                    value={String(valueOf('sttLanguage'))}
                    disabled={isLocked('sttLanguage')}
                    placeholder="auto / zh / en"
                    onChange={(event) => update('sttLanguage', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="STT base URL"
                  field="sttBaseUrl"
                  locked={isLocked('sttBaseUrl')}
                  envVar={envVarOf('sttBaseUrl')}
                  hint="Only used for the openai-compatible STT provider."
                >
                  <input
                    type="text"
                    data-setting="sttBaseUrl"
                    value={String(valueOf('sttBaseUrl'))}
                    disabled={isLocked('sttBaseUrl')}
                    placeholder="http://127.0.0.1:8080/v1"
                    onChange={(event) => update('sttBaseUrl', event.target.value)}
                  />
                </SettingsField>
                <SettingsField
                  label="STT model"
                  field="sttModel"
                  locked={isLocked('sttModel')}
                  envVar={envVarOf('sttModel')}
                  hint="Only used for the openai-compatible STT provider."
                >
                  <input
                    type="text"
                    data-setting="sttModel"
                    value={String(valueOf('sttModel'))}
                    disabled={isLocked('sttModel')}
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
                  locked={isLocked('policy')}
                  envVar={envVarOf('policy')}
                >
                  <select
                    data-setting="policy"
                    value={String(valueOf('policy'))}
                    disabled={isLocked('policy')}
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
                <div className={`policy-option ${valueOf('policy') === 'review' ? 'active' : ''}`}>
                  <strong>review</strong>
                  <span>Every side-effect action waits for Allow in the Confirm Pill or Dive Bar.</span>
                </div>
                <div className={`policy-option ${valueOf('policy') === 'auto' ? 'active' : ''}`}>
                  <strong>auto</strong>
                  <span>Routine actions run; sensitive shortcuts such as Win or Alt+F4 still ask first.</span>
                </div>
                <div className={`policy-option ${valueOf('policy') === 'dry-run' ? 'active' : ''}`}>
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
              <div className="settings-field-hint">
                The bridge can be overridden at launch with{' '}
                <span className="ev-mono">ICODE_DIVE_BRIDGE</span> (auto, windows, or mock).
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
                    : 'Global push-to-talk is currently Windows-only.'
                }
                checked={Boolean(valueOf('pttEnabled'))}
                disabled={!pttSupported}
                locked={isLocked('pttEnabled')}
                envVar={envVarOf('pttEnabled')}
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
                checked={Boolean(valueOf('contentProtection'))}
                locked={isLocked('contentProtection')}
                envVar={envVarOf('contentProtection')}
                onChange={(checked) => update('contentProtection', checked)}
              />
              <div className="settings-field-hint">
                The environment variable <span className="ev-mono">ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1</span>{' '}
                also disables capture protection for a single launch.
              </div>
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
                  <span className="task-meta-label">Phase</span>
                  <span>Phase 3C · pre-1.0</span>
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
                Open-source, local-first computer-use runtime for Windows. Secrets stay in
                environment variables; settings are stored in userData/settings.json.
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
