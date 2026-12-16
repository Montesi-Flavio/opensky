import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type {
  ConfigView,
  ModelCheckResult,
  PreviewEndPayload,
  VoiceState,
} from '../shared/rpc';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';
import { describeApprovalAction } from '../shared/runModel';
import { modelConnectionError } from '../shared/settings';
import { VoiceController } from './voice/voiceController';

const STEPS = ['Model', 'Environment', 'Voice', 'Safety', 'Done'];

const POLICIES: {
  id: AppSettings['policy'];
  title: string;
  description: string;
}[] = [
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

interface PreviewAction {
  id: string;
  name: string;
  input?: unknown;
}

function lowerFirst(value: string): string {
  return value ? value.charAt(0).toLowerCase() + value.slice(1) : value;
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
  switch (state) {
    case 'checking':
      return '…';
    case 'ok':
      return '✓';
    case 'warn':
      return '!';
    default:
      return '✕';
  }
}

export default function OnboardingApp() {
  const [snapshot, setSnapshot] = useState<SettingsSnapshot | null>(null);
  const [form, setForm] = useState<AppSettings | null>(null);
  const [config, setConfig] = useState<ConfigView | null>(null);
  const [sidecarAlive, setSidecarAlive] = useState(false);
  const [step, setStep] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveStage, setSaveStage] = useState<SettingsSaveStage | 'idle'>('idle');
  const [checking, setChecking] = useState(false);
  const [checkResult, setCheckResult] = useState<ModelCheckResult | null>(null);
  const [checkError, setCheckError] = useState<string | null>(null);
  const [finishing, setFinishing] = useState(false);
  const [envCheckRunning, setEnvCheckRunning] = useState(false);
  const [envChecks, setEnvChecks] = useState<Record<'runtime' | 'screen' | 'microphone', CheckState>>({
    runtime: { state: 'checking', detail: 'Not checked yet' },
    screen: { state: 'checking', detail: 'Not checked yet' },
    microphone: { state: 'checking', detail: 'Not checked yet' },
  });
  const [voiceState, setVoiceState] = useState<VoiceState>('idle');
  const [voiceError, setVoiceError] = useState<string | null>(null);
  const [transcript, setTranscript] = useState('');
  const [voiceLatencyMs, setVoiceLatencyMs] = useState<number | undefined>(undefined);
  const [voiceDurationMs, setVoiceDurationMs] = useState<number | undefined>(undefined);
  const [voiceMode, setVoiceMode] = useState<'none' | 'voice' | 'text'>('none');
  const [previewState, setPreviewState] = useState<'idle' | 'running' | 'done' | 'error'>('idle');
  const [previewResult, setPreviewResult] = useState<PreviewEndPayload | null>(null);
  const [previewActions, setPreviewActions] = useState<PreviewAction[]>([]);
  const [apiKeyInput, setApiKeyInput] = useState('');
  const [showApiKey, setShowApiKey] = useState(false);

  const savingRef = useRef(false);
  const stepRef = useRef(step);
  const sidecarAliveRef = useRef(sidecarAlive);
  const voiceRef = useRef<VoiceController | null>(null);
  const voiceReleaseAtRef = useRef<number | null>(null);
  const envCheckBusyRef = useRef(false);
  const previewIdRef = useRef<string | null>(null);
  const previewRunningRef = useRef(false);
  const previewFinishedRef = useRef(false);

  stepRef.current = step;
  sidecarAliveRef.current = sidecarAlive;

  async function startVoiceTest(): Promise<void> {
    if (!sidecarAliveRef.current) {
      setVoiceError('Runtime is offline');
      return;
    }
    if (voiceRef.current?.currentState !== 'idle') {
      return;
    }
    setVoiceError(null);
    setTranscript('');
    setVoiceLatencyMs(undefined);
    setVoiceDurationMs(undefined);
    voiceReleaseAtRef.current = null;
    await voiceRef.current?.start();
  }

  function stopVoiceTest(): void {
    if (voiceRef.current?.currentState === 'listening') {
      voiceReleaseAtRef.current = Date.now();
      void voiceRef.current.stop();
    }
  }

  useEffect(() => {
    let mounted = true;
    window.dive
      .getSettings()
      .then((value) => {
        if (!mounted) return;
        setSnapshot(value);
        const initial = { ...value.settings };
        if (initial.provider === 'mock') {
          initial.provider = 'openai-compatible';
        }
        setForm(initial);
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

    const offStatus = window.dive.onStatus((status) => {
      if (mounted) setSidecarAlive(status.alive);
    });
    const offSave = window.dive.onSettingsSaveProgress((progress: SettingsSaveProgress) => {
      if (!savingRef.current) return;
      if (progress.stage === 'error') {
        setSaveStage('error');
        setError(progress.message ?? 'Failed to save settings');
      } else {
        setSaveStage(progress.stage);
      }
    });

    const controller = new VoiceController({
      onState: (next) => setVoiceState(next),
      onTranscript: (text, event) => {
        setVoiceMode('voice');
        setTranscript(text);
        setVoiceError(null);
        const latency =
          event.processingMs ??
          (voiceReleaseAtRef.current !== null ? Date.now() - voiceReleaseAtRef.current : undefined);
        setVoiceLatencyMs(latency);
        setVoiceDurationMs(event.durationMs);
      },
      onError: (message) => setVoiceError(message),
    });
    voiceRef.current = controller;
    const offPreviewEvent = window.dive.onPreviewEvent((payload) => {
      if (!mounted) return;
      if (previewIdRef.current && payload.previewId !== previewIdRef.current) return;
      const event = payload.event;
      if (event.type === 'tool_call' && event.planned) {
        const id = event.toolCallId?.trim() || `preview-step-${Date.now()}`;
        setPreviewActions((previous) => [
          ...previous,
          { id, name: event.name?.trim() || 'tool', input: event.input },
        ]);
      }
    });
    const offPreviewEnd = window.dive.onPreviewEnd((payload) => {
      if (!mounted) return;
      if (previewIdRef.current && payload.previewId !== previewIdRef.current) return;
      previewFinishedRef.current = true;
      previewRunningRef.current = false;
      previewIdRef.current = null;
      setPreviewResult(payload);
      setPreviewState(payload.error && !payload.cancelled ? 'error' : 'done');
    });
    const offVoice = window.dive.onVoiceEvent((event) => controller.handleEvent(event));
    const offPtt = window.dive.onPttEvent((event) => {
      if (stepRef.current !== 2) return;
      if (event.action === 'pressed') {
        void startVoiceTest();
      } else if (event.action === 'released') {
        stopVoiceTest();
      } else if (event.action === 'stop') {
        void controller.cancel();
      }
    });

    return () => {
      mounted = false;
      offStatus();
      offSave();
      offPreviewEvent();
      offPreviewEnd();
      offVoice();
      offPtt();
      controller.dispose();
      if (voiceRef.current === controller) {
        voiceRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (step === 1) {
      void runEnvironmentChecks();
    }
    if (step !== 2 && voiceRef.current && voiceRef.current.currentState !== 'idle') {
      void voiceRef.current.cancel();
    }
  }, [step]);

  useEffect(() => {
    if (step !== 3 || (previewState !== 'done' && previewState !== 'error')) {
      return;
    }
    const target =
      document.querySelector('.onboarding-dryrun-result') ??
      document.querySelector('.onboarding-dryrun [data-dryrun-state="error"]');
    target?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }, [step, previewState]);

  if (!form || !snapshot) {
    return (
      <div className="onboarding-shell">
        <div className="onboarding-loading">
          {error ? `Could not load settings: ${error}` : 'Loading setup…'}
        </div>
      </div>
    );
  }

  const dirty = JSON.stringify(form) !== JSON.stringify(snapshot.settings) || apiKeyInput.trim() !== '';

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => (previous ? { ...previous, [key]: value } : previous));
    setError(null);
    setCheckError(null);
    setCheckResult(null);
    setSaveStage('idle');
  }

  function saveStageLabel(): string {
    if (saveStage === 'restarting') return 'Restarting runtime…';
    if (saveStage === 'saving') return 'Saving…';
    return 'Applying settings…';
  }

  async function applySettings(
    nextForm: AppSettings,
    secret?: { apiKey: string },
  ): Promise<SettingsSnapshot> {
    savingRef.current = true;
    setSaving(true);
    setSaveStage('saving');
    setError(null);
    try {
      const next = await window.dive.saveSettings(nextForm, secret);
      setSnapshot(next);
      setForm({ ...next.settings });
      if (secret?.apiKey) {
        setApiKeyInput('');
        setShowApiKey(false);
      }
      setSaveStage('ready');
      return next;
    } catch (err) {
      setSaveStage('error');
      const message = errorMessage(err);
      setError(message);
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

  function modelFormError(nextForm: AppSettings, keyInput: string): string | null {
    if (!nextForm.model.trim()) {
      return 'Model is required.';
    }
    return modelConnectionError(
      nextForm.provider,
      nextForm.baseUrl,
      Boolean(snapshot?.apiKeyConfigured || keyInput.trim()),
    );
  }

  async function handleCheckConnection(): Promise<void> {
    if (!form || checking || saving) {
      return;
    }
    const key = apiKeyInput.trim();
    const validationError = modelFormError(form, key);
    if (validationError) {
      setCheckResult(null);
      setCheckError(validationError);
      return;
    }
    setChecking(true);
    setCheckResult(null);
    setCheckError(null);
    setError(null);
    try {
      if (dirty || key) {
        await applySettings(form, key ? { apiKey: key } : undefined);
      }
      await waitForRuntime();
      const result = await window.dive.checkModel();
      setCheckResult(result);
    } catch (err) {
      setCheckError(errorMessage(err));
    } finally {
      setChecking(false);
    }
  }

  async function handleModelContinue(): Promise<void> {
    if (!form || saving) {
      return;
    }
    setError(null);
    const key = apiKeyInput.trim();
    const validationError = modelFormError(form, key);
    if (validationError) {
      setCheckError(validationError);
      return;
    }
    try {
      if (dirty || key) {
        await applySettings(form, key ? { apiKey: key } : undefined);
      }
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
      const platform = window.dive.platform;
      if (platform === 'win32' || platform === 'linux' || platform === 'darwin') {
        const bridge =
          nextConfig.bridge ??
          (platform === 'win32' ? 'windows' : platform === 'linux' ? 'linux' : 'macos');
        const label = platform === 'win32' ? 'Windows' : platform === 'linux' ? 'Linux' : 'macOS';
        screen = {
          state: 'ok',
          detail:
            bridge === 'mock'
              ? `${label} bridge ready (mock test bridge)`
              : `Active-window capture via ${bridge} bridge`,
        };
      } else {
        screen = {
          state: 'warn',
          detail: `No native desktop bridge for ${window.dive.platform}`,
        };
      }
    } catch (err) {
      screen = { state: 'warn', detail: errorMessage(err) };
    }

    let microphone: CheckState = { state: 'warn', detail: 'Microphone unavailable' };
    try {
      if (!navigator.mediaDevices?.getUserMedia) {
        throw new Error('No microphone API');
      }
      const streamPromise = navigator.mediaDevices.getUserMedia({ audio: true });
      let timeoutId: number | undefined;
      const timeoutPromise = new Promise<never>((_resolve, reject) => {
        timeoutId = window.setTimeout(() => reject(new Error('microphone check timed out')), 3000);
      });
      try {
        const stream = await Promise.race([streamPromise, timeoutPromise]);
        for (const track of stream.getTracks()) {
          track.stop();
        }
        microphone = { state: 'ok', detail: 'Microphone is available' };
      } catch (err) {
        void streamPromise
          .then((stream) => {
            for (const track of stream.getTracks()) {
              track.stop();
            }
          })
          .catch(() => undefined);
        microphone = {
          state: 'warn',
          detail: `Microphone unavailable — text input still works (${errorMessage(err)})`,
        };
      } finally {
        if (timeoutId !== undefined) {
          window.clearTimeout(timeoutId);
        }
      }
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

  async function handleRunDryRun(): Promise<void> {
    if (previewRunningRef.current) {
      return;
    }
    previewRunningRef.current = true;
    previewFinishedRef.current = false;
    previewIdRef.current = null;
    setPreviewState('running');
    setPreviewResult(null);
    setPreviewActions([]);
    setError(null);
    try {
      const result = await window.dive.startDryRunPreview(
        'Look at the current window and show what you would do next. Do not change anything.',
      );
      if (!previewFinishedRef.current) {
        previewIdRef.current = result.previewId;
      }
    } catch (err) {
      if (!previewFinishedRef.current) {
        previewRunningRef.current = false;
        setPreviewState('error');
        setPreviewResult({
          previewId: '',
          dryRun: true,
          plannedCount: 0,
          error: errorMessage(err),
          finishReason: 'error',
        });
      }
    }
  }

  function handleUseTextOnly(): void {
    void voiceRef.current?.cancel();
    setVoiceMode('text');
    setStep(3);
  }

  function handleVoiceContinue(): void {
    if (!transcript) {
      return;
    }
    setStep(3);
  }

  async function handleFinish(): Promise<void> {
    if (!form || finishing) {
      return;
    }
    setFinishing(true);
    setError(null);
    void voiceRef.current?.cancel();
    try {
      await applySettings({ ...form, onboardingComplete: true });
      window.dive.finishOnboarding();
    } catch {
      setFinishing(false);
    }
  }

  const provider = String(form.provider);
  const policy = String(form.policy);
  const progressPercent = ((step + 1) / STEPS.length) * 100;
  const statusClass = saveStage === 'ready' ? 'ok' : saveStage === 'error' ? 'fail' : '';
  const voiceResultLabel =
    voiceMode === 'voice' && transcript
      ? `${transcript}`
      : voiceMode === 'text'
        ? 'Text input only'
        : 'Not tested yet';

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
              Choose the planning model that will see the screen and decide what to do.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Model connection</div>
              <div className="onboarding-form-grid">
                <Field label="Protocol">
                  <select
                    data-setting="provider"
                    value={provider}
                    onChange={(event) =>
                      update('provider', event.target.value as AppSettings['provider'])
                    }
                  >
                    <option value="openai-compatible">OpenAI-compatible</option>
                    <option value="anthropic-compatible">Anthropic-compatible</option>
                  </select>
                </Field>
                <Field label="Base URL">
                  <input
                    type="text"
                    data-setting="baseUrl"
                    value={String(form.baseUrl)}
                    placeholder="https://api.example.com/v1"
                    onChange={(event) => update('baseUrl', event.target.value)}
                  />
                </Field>
                <Field label="Model">
                  <input
                    type="text"
                    data-setting="model"
                    value={String(form.model)}
                    placeholder="model-name"
                    onChange={(event) => update('model', event.target.value)}
                  />
                </Field>
                <Field
                  label="API key"
                  hint={
                    snapshot.apiKeyConfigured
                      ? 'A key is saved securely on this device. Enter a new key to replace it.'
                      : 'Stored securely on this device with OS encryption. Never written to settings.json or logs.'
                  }
                >
                  <div className="onboarding-secret-row">
                    <input
                      type={showApiKey ? 'text' : 'password'}
                      data-setting="apiKey"
                      value={apiKeyInput}
                      autoComplete="off"
                      placeholder={snapshot.apiKeyConfigured ? '•••••••• saved securely' : 'Paste your API key'}
                      onChange={(event) => setApiKeyInput(event.target.value)}
                    />
                    <button
                      type="button"
                      className="onboarding-button secondary"
                      data-action="toggle-api-key"
                      onClick={() => setShowApiKey((value) => !value)}
                    >
                      {showApiKey ? 'Hide' : 'Show'}
                    </button>
                  </div>
                </Field>
                {provider === 'anthropic-compatible' && (
                  <>
                    <Field label="Auth scheme">
                      <select
                        data-setting="authScheme"
                        value={String(form.authScheme)}
                        onChange={(event) =>
                          update('authScheme', event.target.value as AppSettings['authScheme'])
                        }
                      >
                        <option value="x-api-key">x-api-key</option>
                        <option value="bearer">bearer</option>
                      </select>
                    </Field>
                    <Field label="Anthropic version">
                      <input
                        type="text"
                        data-setting="anthropicVersion"
                        value={String(form.anthropicVersion)}
                        onChange={(event) => update('anthropicVersion', event.target.value)}
                      />
                    </Field>
                  </>
                )}
              </div>
              <div className="onboarding-inline">
                <button
                  type="button"
                  className="onboarding-button"
                  data-action="check-connection"
                  onClick={() => void handleCheckConnection()}
                  disabled={checking || saving}
                >
                  {checking ? 'Checking…' : saving ? saveStageLabel() : 'Check connection'}
                </button>
                {checkResult && (
                  <span
                    className={`onboarding-check-result ${checkResult.ok && checkResult.available ? 'ok' : 'fail'}`}
                    title={checkResult.detail ?? ''}
                  >
                    {formatCheck(checkResult)}
                  </span>
                )}
                {checkError && (
                  <span className="onboarding-check-result fail">{checkError}</span>
                )}
                {saveStage === 'ready' && !checkResult && !checkError && (
                  <span className="onboarding-check-result ok">Settings saved</span>
                )}
              </div>
              <div className="onboarding-hint">
                Check connection saves these fields and restarts the runtime before testing the
                currently selected model.
              </div>
            </section>
          </>
        )}

        {step === 1 && (
          <>
            <p className="onboarding-lead">
              Check that the runtime can run and see the desktop. Nothing is clicked or typed here.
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
              <div className="onboarding-hint">
                Local tests use a controlled fixture window. Microphone is optional; you can use
                text input instead.
              </div>
            </section>
          </>
        )}

        {step === 2 && (
          <>
            <p className="onboarding-lead">
              Hold push-to-talk and say “Ready”. You can also hold the button below.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Voice test</div>
              <div className="onboarding-keycaps">
                <kbd>Ctrl</kbd>
                <span>+</span>
                <kbd>Shift</kbd>
                <span>+</span>
                <kbd>Space</kbd>
              </div>
              <button
                type="button"
                className={`onboarding-voice-button ${voiceState === 'listening' ? 'listening' : ''} ${voiceState === 'processing' ? 'processing' : ''}`}
                data-action="hold-to-talk"
                onPointerDown={(event) => {
                  event.preventDefault();
                  event.currentTarget.setPointerCapture(event.pointerId);
                  void startVoiceTest();
                }}
                onPointerUp={() => stopVoiceTest()}
                onPointerCancel={() => void voiceRef.current?.cancel()}
              >
                <span className="onboarding-wave" aria-hidden="true">
                  {[0, 1, 2, 3, 4].map((index) => (
                    <span key={index} style={{ animationDelay: `${index * 90}ms` }} />
                  ))}
                </span>
                <span>
                  {voiceState === 'listening'
                    ? 'Listening… release to finish'
                    : voiceState === 'processing'
                      ? 'Transcribing…'
                      : 'Hold to talk'}
                </span>
              </button>
              {voiceError && (
                <div className="onboarding-error" role="alert">
                  {voiceError}
                </div>
              )}
              {transcript && (
                <div className="onboarding-voice-result">
                  <div className="onboarding-field-label">Transcript</div>
                  <div className="onboarding-transcript">“{transcript}”</div>
                  <div className="onboarding-hint">
                    {voiceDurationMs !== undefined ? `${(voiceDurationMs / 1000).toFixed(1)}s audio` : ''}
                    {voiceDurationMs !== undefined && voiceLatencyMs !== undefined ? ' · ' : ''}
                    {voiceLatencyMs !== undefined ? `${voiceLatencyMs}ms processing` : ''}
                  </div>
                </div>
              )}
              {!transcript && !voiceError && (
                <div className="onboarding-hint">
                  Local STT: {snapshot.whisper.available ? 'whisper.cpp available' : 'mock / external STT'}.
                  You can skip this step and use text input only.
                </div>
              )}
            </section>
          </>
        )}

        {step === 3 && (
          <>
            <p className="onboarding-lead">
              Decide how iCode Dive should handle actions that change your desktop.
            </p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">Approval &amp; safety</div>
              <div className="onboarding-policy-list">
                {POLICIES.map((option) => {
                  const active = policy === option.id;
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
                Review is recommended for a new install. Side-effect actions will wait for Allow in
                the Confirm Pill or Dive Bar, and timeout automatically. You can change this later in
                Settings.
              </div>
            </section>
            <section className="onboarding-card onboarding-dryrun">
              <div className="onboarding-card-title">Try a dry run</div>
              <div className="onboarding-hint">
                This setup window hides briefly, the foreground window is observed once, and{' '}
                <span className="ev-mono">{provider}</span> plans what it would do. Planned clicks
                are marked on the target; nothing is clicked or typed, and nothing is saved to
                history.
              </div>
              <div className="onboarding-inline">
                <button
                  type="button"
                  className="onboarding-button"
                  data-action="run-dry-run"
                  onClick={() => void handleRunDryRun()}
                  disabled={previewState === 'running' || saving || finishing}
                >
                  {previewState === 'running'
                    ? 'Planning dry run…'
                    : previewState === 'done'
                      ? 'Run dry run again'
                      : 'Run a dry run'}
                </button>
                {previewState === 'running' && (
                  <span className="onboarding-hint">
                    Waiting for the model · this window returns when the plan is ready
                  </span>
                )}
              </div>
              {previewState === 'done' && previewResult && (
                <div className="onboarding-dryrun-result" data-dryrun-state="done">
                  <div className="onboarding-dryrun-summary">
                    ✓{' '}
                    {previewResult.summary ||
                      `Planned ${previewResult.plannedCount} ${previewResult.plannedCount === 1 ? 'step' : 'steps'}. Nothing was clicked or typed.`}
                  </div>
                  {previewActions.length > 0 && (
                    <ol className="onboarding-dryrun-list">
                      {previewActions.map((action) => (
                        <li key={action.id}>
                          Would {lowerFirst(describeApprovalAction(action.name, action.input))}
                        </li>
                      ))}
                    </ol>
                  )}
                  {previewResult.plannedCount === 0 && (
                    <div className="onboarding-hint">
                      The model did not plan any side-effect actions.
                    </div>
                  )}
                </div>
              )}
              {previewState === 'error' && (
                <div className="onboarding-error" data-dryrun-state="error" role="alert">
                  Dry run failed: {previewResult?.error || 'unknown error'}
                </div>
              )}
              <div className="onboarding-hint">
                The foreground window is sent to your selected model for this check only.
              </div>
            </section>
          </>
        )}

        {step === 4 && (
          <>
            <section className="onboarding-card onboarding-done">
              <div className="onboarding-done-mark">✓</div>
              <div className="onboarding-done-title">Ready to dive</div>
              <div className="onboarding-done-subtitle">
                Setup is complete. iCode Dive will start as the floating Dive Bar with a tray icon.
              </div>
              <div className="onboarding-summary">
                <div className="onboarding-summary-row">
                  <span className="onboarding-summary-label">Model</span>
                  <span className="onboarding-summary-value ev-mono">
                    {provider} · {String(form.model || 'default')}
                  </span>
                </div>
                <div className="onboarding-summary-row">
                  <span className="onboarding-summary-label">Voice</span>
                  <span className="onboarding-summary-value">{voiceResultLabel}</span>
                </div>
                <div className="onboarding-summary-row">
                  <span className="onboarding-summary-label">Approval</span>
                  <span className="onboarding-summary-value ev-mono">{policy}</span>
                </div>
                <div className="onboarding-summary-row">
                  <span className="onboarding-summary-label">Shortcuts</span>
                  <span className="onboarding-summary-value">
                    <kbd>Ctrl</kbd> <kbd>Alt</kbd> <kbd>Space</kbd> Dive Bar ·{' '}
                    <kbd>Ctrl</kbd> <kbd>Shift</kbd> <kbd>Space</kbd> Push to talk
                  </span>
                </div>
              </div>
              <div className="onboarding-hint">
                Open Console from the Dive Bar or tray for task history, provider settings and
                privacy controls.
              </div>
            </section>
          </>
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
            disabled={saving || finishing || previewState === 'running'}
          >
            Back
          </button>
        ) : (
          <span className="onboarding-footer-hint">Settings stay local · API keys encrypted on this device</span>
        )}

        <div className="onboarding-footer-actions">
          {step === 0 && (
            <>
              {saving && (
                <span className={`onboarding-save-status ${statusClass}`}>
                  {saveStageLabel()}
                </span>
              )}
              <button
                type="button"
                className="onboarding-button primary"
                data-action="model-continue"
                onClick={() => void handleModelContinue()}
                disabled={saving || checking}
              >
                Continue
              </button>
            </>
          )}
          {step === 1 && (
            <button
              type="button"
              className="onboarding-button primary"
              data-action="environment-continue"
              onClick={() => setStep(2)}
            >
              Continue
            </button>
          )}
          {step === 2 && (
            <>
              <button
                type="button"
                className="onboarding-button secondary"
                data-action="use-text-only"
                onClick={handleUseTextOnly}
                disabled={finishing}
              >
                Use text only
              </button>
              <button
                type="button"
                className="onboarding-button primary"
                data-action="voice-continue"
                onClick={handleVoiceContinue}
                disabled={!transcript || voiceState !== 'idle'}
              >
                {voiceState === 'listening'
                  ? 'Listening…'
                  : voiceState === 'processing'
                    ? 'Transcribing…'
                    : 'Continue'}
              </button>
            </>
          )}
          {step === 3 && (
            <button
              type="button"
              className="onboarding-button primary"
              data-action="safety-continue"
              onClick={() => setStep(4)}
              disabled={previewState === 'running' || saving || finishing}
            >
              Continue
            </button>
          )}
          {step === 4 && (
            <button
              type="button"
              className="onboarding-button primary"
              data-action="finish-onboarding"
              onClick={() => void handleFinish()}
              disabled={finishing || saving}
            >
              {finishing || saving ? saveStageLabel() : 'Start using iCode Dive'}
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
