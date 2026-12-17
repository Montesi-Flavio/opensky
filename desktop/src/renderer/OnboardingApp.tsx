import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, LiveProviderInfo } from '../shared/rpc';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';

const STEPS = ['Model', 'Environment', 'Safety', 'Done'];

const POLICIES: { id: AppSettings['policy']; title: string; description: string }[] = [
  {
    id: 'review',
    title: 'Review side effects',
    description: 'Ask before every click, scroll, drag, type or other side-effect action.',
  },
  {
    id: 'auto',
    title: 'Auto-run routine actions',
    description: 'Run normal actions automatically; sensitive shortcuts still require approval.',
  },
  {
    id: 'dry-run',
    title: 'Dry-run only',
    description: 'Observe and plan without clicking or typing. Useful for safe inspection.',
  },
];

interface CheckState {
  state: 'checking' | 'ok' | 'warn' | 'fail';
  detail: string;
}

function errorMessage(error: unknown): string {
  const raw = error instanceof Error ? error.message : String(error);
  return raw
    .replace(/^Error invoking remote method '[^']+': Error: /, '')
    .replace(/^Error: /, '');
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

function normalizeWorkspaceIdInput(value: string): string {
  const match = value.match(/ws-[A-Za-z0-9-]+/i);
  return match ? match[0] : value;
}

function providerSummary(providerId: string): string {
  if (providerId === 'qwen') return 'Alibaba Cloud · API key + Workspace ID';
  if (providerId === 'gemini') return 'Google AI Studio · API key only';
  if (providerId === 'mock') return 'Built-in offline test provider · no key needed';
  return 'Realtime model';
}

function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <div className="onboarding-field">
      <div className="onboarding-field-head">
        <span className="onboarding-field-label">{label}</span>
      </div>
      {children}
      {hint && <div className="onboarding-hint">{hint}</div>}
    </div>
  );
}

function checkGlyph(state: CheckState['state']): string {
  if (state === 'checking') return '…';
  if (state === 'ok') return '✓';
  if (state === 'warn') return '!';
  return '✕';
}

export default function OnboardingApp() {
  const [snapshot, setSnapshot] = useState<SettingsSnapshot | null>(null);
  const [form, setForm] = useState<AppSettings | null>(null);
  const [config, setConfig] = useState<ConfigView | null>(null);
  const [providers, setProviders] = useState<LiveProviderInfo[]>([]);
  const [providersError, setProvidersError] = useState<string | null>(null);
  const [sidecarAlive, setSidecarAlive] = useState(false);
  const [step, setStep] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveStage, setSaveStage] = useState<SettingsSaveStage | 'idle'>('idle');
  const [finishing, setFinishing] = useState(false);
  const [envCheckRunning, setEnvCheckRunning] = useState(false);
  const [envChecks, setEnvChecks] = useState<Record<'runtime' | 'screen' | 'microphone', CheckState>>({
    runtime: { state: 'checking', detail: 'Not checked yet' },
    screen: { state: 'checking', detail: 'Not checked yet' },
    microphone: { state: 'checking', detail: 'Not checked yet' },
  });
  const [liveKeyInput, setLiveKeyInput] = useState('');
  const [showLiveKey, setShowLiveKey] = useState(false);

  const savingRef = useRef(false);
  const envCheckBusyRef = useRef(false);

  useEffect(() => {
    let mounted = true;
    window.dive
      .getSettings()
      .then((value) => {
        if (!mounted) return;
        setSnapshot(value);
        setForm({ ...value.settings });
      })
      .catch((err) => {
        if (mounted) setError(errorMessage(err));
      });
    window.dive
      .getConfig()
      .then((value) => {
        if (mounted) setConfig(value);
      })
      .catch(() => undefined);
    window.dive
      .getStatus()
      .then((status) => {
        if (mounted) setSidecarAlive(status.alive);
      })
      .catch(() => undefined);
    window.dive
      .ping()
      .then(() => {
        if (mounted) setSidecarAlive(true);
      })
      .catch(() => undefined);
    const loadProviders = () => {
      window.dive
        .listLiveProviders()
        .then((result) => {
          if (mounted) {
            setProviders(result.providers ?? []);
            setProvidersError(null);
          }
        })
        .catch((err) => {
          if (mounted) setProvidersError(errorMessage(err));
        });
    };
    loadProviders();

    const offStatus = window.dive.onStatus((status) => {
      if (status.alive) {
        loadProviders();
      }
      if (mounted) setSidecarAlive(status.alive);
    });
    const offSave = window.dive.onSettingsSaveProgress((progress: SettingsSaveProgress) => {
      if (!savingRef.current) return;
      if (progress.stage === 'error') {
        setError(progress.message ?? 'Failed to save settings');
      }
      setSaveStage(progress.stage);
    });

    return () => {
      mounted = false;
      offStatus();
      offSave();
    };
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
          setProviders(result.providers ?? []);
          setProvidersError(null);
        }
      })
      .catch((err) => {
        if (active) setProvidersError(errorMessage(err));
      });
    return () => {
      active = false;
    };
  }, [sidecarAlive]);

  useEffect(() => {
    if (!form || providers.length === 0 || form.liveProvider) {
      return;
    }
    const first = providers.find((provider) => provider.id !== 'mock') ?? providers[0];
    const model = first.models.find((item) => item.default)?.id ?? first.models[0]?.id ?? '';
    setForm((previous) =>
      previous ? { ...previous, liveProvider: first.id, liveModel: model } : previous,
    );
  }, [providers, form]);

  useEffect(() => {
    if (step === 1) {
      void runEnvironmentChecks();
    }
  }, [step]);

  if (!form || !snapshot) {
    return (
      <div className="onboarding-shell">
        <div className="onboarding-loading">
          {error ? `Could not load settings: ${error}` : 'Loading setup…'}
        </div>
      </div>
    );
  }

  const orderedProviders = [...providers].sort(
    (left, right) => Number(left.id === 'mock') - Number(right.id === 'mock'),
  );
  const selectedProvider = providers.find((provider) => provider.id === form.liveProvider);
  const isQwen = form.liveProvider === 'qwen';
  const isMock = form.liveProvider === 'mock';

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => (previous ? { ...previous, [key]: value } : previous));
    setError(null);
    setSaveStage('idle');
  }

  function selectProvider(providerId: string) {
    const provider = providers.find((item) => item.id === providerId);
    const model = provider?.models.find((item) => item.default)?.id ?? provider?.models[0]?.id ?? '';
    setForm((previous) =>
      previous ? { ...previous, liveProvider: providerId, liveModel: model } : previous,
    );
    setError(null);
  }

  function saveStageLabel(): string {
    if (saveStage === 'restarting') return 'Restarting runtime…';
    if (saveStage === 'saving') return 'Saving…';
    return 'Applying settings…';
  }

  async function applySettings(
    nextForm: AppSettings,
    secret?: { liveApiKey: string },
  ): Promise<SettingsSnapshot> {
    savingRef.current = true;
    setSaving(true);
    setSaveStage('saving');
    setError(null);
    try {
      const next = await window.dive.saveSettings(nextForm, secret);
      setSnapshot(next);
      setForm({ ...next.settings });
      if (secret?.liveApiKey) {
        setLiveKeyInput('');
        setShowLiveKey(false);
      }
      setSaveStage('ready');
      return next;
    } catch (err) {
      setSaveStage('error');
      setError(errorMessage(err));
      throw err;
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  }

  async function waitForRuntime(ms = 8000): Promise<void> {
    const deadline = Date.now() + ms;
    let lastError: unknown = null;
    while (Date.now() < deadline) {
      try {
        await window.dive.ping();
        setSidecarAlive(true);
        return;
      } catch (err) {
        lastError = err;
        await sleep(250);
      }
    }
    throw new Error(errorMessage(lastError) || 'runtime did not respond');
  }

  function modelFormError(): string | null {
    if (!form || !snapshot) {
      return 'Settings are still loading.';
    }
    if (!form.liveProvider) {
      return 'Choose a provider to continue.';
    }
    if (!isMock && !snapshot.liveApiKeyConfigured && !liveKeyInput.trim()) {
      return 'Paste your API key to continue.';
    }
    if (form.liveProvider === 'qwen' && !form.liveWorkspaceId.trim()) {
      return 'Add your Workspace ID from Bailian (starts with ws-).';
    }
    return null;
  }

  async function handleModelContinue(): Promise<void> {
    if (saving || !form) return;
    const validationError = modelFormError();
    if (validationError) {
      setError(validationError);
      return;
    }
    try {
      const key = liveKeyInput.trim();
      await applySettings(form, key ? { liveApiKey: key } : undefined);
      await waitForRuntime();
      setStep(1);
    } catch {
      // Error banner is set by applySettings.
    }
  }

  async function runEnvironmentChecks(): Promise<void> {
    if (envCheckBusyRef.current) {
      return;
    }
    envCheckBusyRef.current = true;
    setEnvCheckRunning(true);
    setEnvChecks({
      runtime: { state: 'checking', detail: 'Checking runtime…' },
      screen: { state: 'checking', detail: 'Checking screen capture…' },
      microphone: { state: 'checking', detail: 'Requesting microphone…' },
    });

    let runtime: CheckState = { state: 'fail', detail: 'Runtime did not respond' };
    try {
      await waitForRuntime(8000);
      const status = await window.dive.getStatus().catch(() => null);
      runtime = {
        state: 'ok',
        detail: status?.pid ? `Sidecar online · pid ${status.pid}` : 'Sidecar online',
      };
    } catch (err) {
      runtime = { state: 'fail', detail: errorMessage(err) };
    }

    let screen: CheckState = { state: 'warn', detail: 'Screen capture could not be checked' };
    try {
      const nextConfig = await window.dive.getConfig();
      setConfig(nextConfig);
      const bridge = nextConfig.bridge ?? 'auto';
      screen = {
        state: 'ok',
        detail: bridge === 'mock' ? 'Desktop bridge ready (mock)' : `Active-window capture via ${bridge} bridge`,
      };
    } catch (err) {
      screen = { state: 'warn', detail: errorMessage(err) };
    }

    let microphone: CheckState = { state: 'warn', detail: 'Microphone unavailable' };
    try {
      if (!navigator.mediaDevices?.getUserMedia) {
        throw new Error('No microphone API');
      }
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      for (const track of stream.getTracks()) {
        track.stop();
      }
      microphone = { state: 'ok', detail: 'Microphone is available' };
    } catch (err) {
      microphone = {
        state: 'warn',
        detail: `Microphone unavailable — text input still works (${errorMessage(err)})`,
      };
    }

    setEnvChecks({ runtime, screen, microphone });
    setEnvCheckRunning(false);
    envCheckBusyRef.current = false;
  }

  async function handleFinish(): Promise<void> {
    if (finishing || !form) return;
    setFinishing(true);
    setError(null);
    try {
      await applySettings({ ...form, onboardingComplete: true });
      window.dive.finishOnboarding();
    } catch {
      setFinishing(false);
    }
  }

  const progressPercent = ((step + 1) / STEPS.length) * 100;

  return (
    <div className="onboarding-shell" data-onboarding-step={step + 1}>
      <header
        className="onboarding-header"
        style={window.dive.platform === 'darwin' ? { paddingLeft: 78 } : undefined}
      >
        <div className="onboarding-brand">
          <div className="onboarding-mark">↗</div>
          <div>
            <div className="onboarding-title">iCode Dive Setup</div>
            <div className="onboarding-subtitle">{STEPS[step]}</div>
          </div>
        </div>
        <div className="onboarding-header-actions">
          <div className="onboarding-step-count">
            Step {step + 1} of {STEPS.length}
          </div>
          {window.dive.platform !== 'darwin' && (
            <button
              type="button"
              className="onboarding-window-close"
              data-action="close-window"
              aria-label="Close"
              title="Close"
              onClick={() => window.dive.windowControls.close()}
            >
              <svg width="12" height="12" viewBox="0 0 10 10" aria-hidden="true">
                <path
                  d="M2.2 2.2l5.6 5.6M7.8 2.2L2.2 7.8"
                  stroke="currentColor"
                  strokeWidth="1.2"
                  strokeLinecap="round"
                />
              </svg>
            </button>
          )}
        </div>
      </header>
      <div className="onboarding-progress">
        <div className="onboarding-progress-fill" style={{ width: `${progressPercent}%` }} />
      </div>

      <main className="onboarding-body">
        {error && (
          <div className="onboarding-error" role="alert">
            {error}
          </div>
        )}

        {step === 0 && (
          <>
            <p className="onboarding-lead">
              Connect one realtime model. It listens to your voice, sees shared screen frames and
              calls harness tools.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Realtime model</div>
              {providersError && <div className="onboarding-error">{providersError}</div>}
              <div className="onboarding-form-grid">
                {orderedProviders.map((provider) => {
                  const selected = form.liveProvider === provider.id;
                  return (
                    <button
                      type="button"
                      key={provider.id}
                      className={`onboarding-policy ${selected ? 'active' : ''}`}
                      data-provider={provider.id}
                      onClick={() => selectProvider(provider.id)}
                    >
                      <span className="onboarding-policy-radio" aria-hidden="true" />
                      <span className="onboarding-policy-copy">
                        <span className="onboarding-policy-title">{provider.name}</span>
                        <span className="onboarding-policy-description">
                          {providerSummary(provider.id)}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>

              {selectedProvider && (
                <div className="onboarding-hint">
                  {isMock ? (
                    <>Mock Live is built in for offline testing — no credentials or network needed.</>
                  ) : isQwen ? (
                    <>In Alibaba Cloud Bailian, copy an API key and your Workspace ID (starts with ws-).</>
                  ) : (
                    <>Create an API key in Google AI Studio. No workspace or region is needed.</>
                  )}{' '}
                  {selectedProvider.consoleUrl && (
                    <button
                      type="button"
                      className="settings-link-button"
                      onClick={() => void window.dive.openExternal(selectedProvider.consoleUrl as string)}
                    >
                      Open console ↗
                    </button>
                  )}
                  {selectedProvider.docsUrl && (
                    <>
                      {' '}
                      <button
                        type="button"
                        className="settings-link-button"
                        onClick={() => void window.dive.openExternal(selectedProvider.docsUrl as string)}
                      >
                        Setup docs ↗
                      </button>
                    </>
                  )}
                </div>
              )}

              {selectedProvider && !isMock && (
                <div className="onboarding-form-grid">
                  <Field
                    label="API key"
                    hint={
                      snapshot.liveApiKeyConfigured
                        ? 'A key is saved securely on this device. Enter a new key to replace it.'
                        : 'Stored securely on this device with OS encryption.'
                    }
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showLiveKey ? 'text' : 'password'}
                        data-setting="liveApiKey"
                        value={liveKeyInput}
                        autoComplete="off"
                        placeholder={snapshot.liveApiKeyConfigured ? '•••••••• saved securely' : 'Paste your API key'}
                        onChange={(event) => setLiveKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-api-key"
                        onClick={() => setShowLiveKey((value) => !value)}
                      >
                        {showLiveKey ? 'Hide' : 'Show'}
                      </button>
                    </div>
                  </Field>

                  {isQwen && (
                    <Field
                      label="Workspace ID"
                      hint="Starts with ws-. You can also paste the workspace URL."
                    >
                      <input
                        type="text"
                        data-setting="liveWorkspaceId"
                        value={form.liveWorkspaceId}
                        placeholder="ws-xxxxxxxx"
                        onChange={(event) =>
                          update('liveWorkspaceId', normalizeWorkspaceIdInput(event.target.value))
                        }
                      />
                    </Field>
                  )}

                  {isQwen && (
                    <Field label="Region">
                      <select
                        data-setting="liveRegion"
                        value={form.liveRegion}
                        onChange={(event) => update('liveRegion', event.target.value)}
                      >
                        <option value="cn-beijing">Beijing (cn-beijing)</option>
                        <option value="cn-singapore">Singapore (cn-singapore)</option>
                      </select>
                    </Field>
                  )}
                </div>
              )}

              {selectedProvider && selectedProvider.capabilities.videoMode !== 'none' && (
                <label className={`onboarding-toggle ${form.liveVideoEnabled ? 'active' : ''}`}>
                  <input
                    type="checkbox"
                    data-setting="liveVideoEnabled"
                    checked={form.liveVideoEnabled}
                    onChange={(event) => update('liveVideoEnabled', event.target.checked)}
                  />
                  <span className="onboarding-toggle-track" aria-hidden="true">
                    <span className="onboarding-toggle-thumb" />
                  </span>
                  <span className="onboarding-policy-copy">
                    <span className="onboarding-policy-title">Let the model see my screen</span>
                    <span className="onboarding-policy-description">
                      Sends the active window to the realtime model at about {form.liveFps} FPS while
                      a session is running. Frames are not saved to disk. You can change this later
                      in Settings → Model.
                    </span>
                  </span>
                </label>
              )}
            </section>
          </>
        )}

        {step === 1 && (
          <>
            <p className="onboarding-lead">
              Check that the runtime can run, see the desktop and hear your microphone.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Runtime &amp; permissions</div>
              <div className="onboarding-check-list">
                {(
                  [
                    ['runtime', 'Runtime'],
                    ['screen', 'Screen capture'],
                    ['microphone', 'Microphone'],
                  ] as const
                ).map(([key, label]) => {
                  const check = envChecks[key];
                  return (
                    <div className="onboarding-check-row" key={key} data-check={key}>
                      <span className={`onboarding-check-glyph check-${check.state}`}>
                        {checkGlyph(check.state)}
                      </span>
                      <div className="onboarding-check-copy">
                        <div className="onboarding-check-label">{label}</div>
                        <div className="onboarding-check-detail">{check.detail}</div>
                      </div>
                    </div>
                  );
                })}
              </div>
              <div className="onboarding-inline">
                <button
                  type="button"
                  className="onboarding-button"
                  data-action="check-all"
                  onClick={() => void runEnvironmentChecks()}
                  disabled={envCheckRunning}
                >
                  {envCheckRunning ? 'Checking…' : 'Check all'}
                </button>
                {config && (
                  <span className="onboarding-hint">
                    Platform: {window.dive.platform} · bridge: {config.bridge ?? 'auto'}
                  </span>
                )}
              </div>
            </section>
          </>
        )}

        {step === 2 && (
          <>
            <p className="onboarding-lead">
              Decide how iCode Dive should handle actions that change your desktop.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Approval &amp; safety</div>
              <div className="onboarding-policy-list">
                {POLICIES.map((option) => {
                  const active = form.policy === option.id;
                  return (
                    <button
                      type="button"
                      key={option.id}
                      className={`onboarding-policy ${active ? 'active' : ''}`}
                      data-policy={option.id}
                      onClick={() => update('policy', option.id)}
                    >
                      <span className="onboarding-policy-radio" aria-hidden="true" />
                      <span className="onboarding-policy-copy">
                        <span className="onboarding-policy-title">{option.title}</span>
                        <span className="onboarding-policy-description">{option.description}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
              <div className="onboarding-hint">
                Review is recommended for a new install. Side-effect actions wait for Allow in the
                Dive Bar approval card or Confirm Pill.
              </div>
            </section>
          </>
        )}

        {step === 3 && (
          <section className="onboarding-card onboarding-done">
            <div className="onboarding-done-mark">✓</div>
            <div className="onboarding-done-title">Ready to dive</div>
            <div className="onboarding-done-subtitle">
              Setup is complete. iCode Dive starts as the floating Dive Bar with a tray icon.
            </div>
            <div className="onboarding-summary">
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">Model</span>
                <span className="onboarding-summary-value ev-mono">
                  {selectedProvider?.name ?? form.liveProvider} · {form.liveModel || 'default'}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">Voice</span>
                <span className="onboarding-summary-value">
                  {form.liveSpeakReplies ? 'Spoken replies on' : 'Text replies only'}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">Screen</span>
                <span className="onboarding-summary-value">
                  {form.liveVideoEnabled ? 'Active window shared' : 'Screen sharing off'}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">Approval</span>
                <span className="onboarding-summary-value ev-mono">{form.policy}</span>
              </div>
            </div>
            <div className="onboarding-hint">
              Press the mic in the Dive Bar to start a realtime session, or type in the bar.
            </div>
          </section>
        )}
      </main>

      <footer className="onboarding-footer">
        {step > 0 ? (
          <button
            type="button"
            className="onboarding-button secondary"
            onClick={() => {
              setError(null);
              setStep((value) => Math.max(0, value - 1));
            }}
            disabled={saving || finishing}
          >
            Back
          </button>
        ) : (
          <span className="onboarding-footer-hint">
            Settings stay local · API keys encrypted on this device
          </span>
        )}

        <div className="onboarding-footer-actions">
          {saving && (
            <span className="onboarding-save-status">{saveStageLabel()}</span>
          )}
          {step === 0 && (
            <button
              type="button"
              className="onboarding-button primary"
              data-action="model-continue"
              onClick={() => void handleModelContinue()}
              disabled={saving || !form.liveProvider}
            >
              {saving ? saveStageLabel() : 'Continue'}
            </button>
          )}
          {step === 1 && (
            <button
              type="button"
              className="onboarding-button primary"
              onClick={() => setStep(2)}
            >
              Continue
            </button>
          )}
          {step === 2 && (
            <button
              type="button"
              className="onboarding-button primary"
              onClick={() => setStep(3)}
            >
              Continue
            </button>
          )}
          {step === 3 && (
            <button
              type="button"
              className="onboarding-button primary"
              data-action="finish-onboarding"
              onClick={() => void handleFinish()}
              disabled={finishing || saving}
            >
              {finishing ? 'Finishing…' : 'Finish'}
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
