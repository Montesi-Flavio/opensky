import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ConfigView, LiveProviderInfo } from '../shared/rpc';
import type {
  AppSettings,
  SettingsSaveProgress,
  SettingsSaveStage,
  SettingsSnapshot,
} from '../shared/settings';
import type { MessageKey, Translate } from '../shared/i18n';
import { resolveLocale } from '../shared/i18n';
import { localizeErrorMessage } from '../shared/i18n/errors';
import { useI18n } from './i18n/I18nProvider';

const STEPS: MessageKey[] = [
  'onboarding.step.model',
  'onboarding.step.environment',
  'onboarding.step.safety',
  'onboarding.step.done',
];

const POLICIES: {
  id: AppSettings['policy'];
  titleKey: MessageKey;
  descriptionKey: MessageKey;
}[] = [
  {
    id: 'review',
    titleKey: 'onboarding.policy.review.title',
    descriptionKey: 'onboarding.policy.review.description',
  },
  {
    id: 'auto',
    titleKey: 'onboarding.policy.auto.title',
    descriptionKey: 'onboarding.policy.auto.description',
  },
  {
    id: 'dry-run',
    titleKey: 'onboarding.policy.dryRun.title',
    descriptionKey: 'onboarding.policy.dryRun.description',
  },
];

interface CheckState {
  state: 'checking' | 'ok' | 'warn' | 'fail';
  detail: string;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

function normalizeWorkspaceIdInput(value: string): string {
  const match = value.match(/ws-[A-Za-z0-9-]+/i);
  return match ? match[0] : value;
}

function providerSummary(providerId: string, t: Translate): string {
  if (providerId === 'qwen') return t('provider.summary.qwen');
  if (providerId === 'gemini') return t('provider.summary.gemini');
  if (providerId === 'mock') return t('provider.summary.mock');
  return t('provider.summary.realtimeModel');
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

function speechProviderName(provider: AppSettings['speechProvider'], t: Translate): string {
  if (provider === 'qwen') return t('settings.speechProvider.qwenName');
  if (provider === 'deepseek') return t('settings.speechProvider.deepseekName');
  return t('settings.speechProvider.minimaxName');
}

function isValidQwenWorkspaceId(value: string): boolean {
  return /^[A-Za-z0-9][A-Za-z0-9-]*$/.test(value.trim());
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
  const { locale, t, setLocale } = useI18n();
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
    runtime: { state: 'checking', detail: t('onboarding.check.notChecked') },
    screen: { state: 'checking', detail: t('onboarding.check.notChecked') },
    microphone: { state: 'checking', detail: t('onboarding.check.notChecked') },
  });
  const [liveKeyInput, setLiveKeyInput] = useState('');
  const [showLiveKey, setShowLiveKey] = useState(false);
  const [plannerKeyInput, setPlannerKeyInput] = useState('');
  const [showPlannerKey, setShowPlannerKey] = useState(false);
  const [deepseekKeyInput, setDeepseekKeyInput] = useState('');
  const [showDeepseekKey, setShowDeepseekKey] = useState(false);
  const [qwenKeyInput, setQwenKeyInput] = useState('');
  const [showQwenKey, setShowQwenKey] = useState(false);
  const [claudeKeyInput, setClaudeKeyInput] = useState('');
  const [showClaudeKey, setShowClaudeKey] = useState(false);

  const savingRef = useRef(false);
  const envCheckBusyRef = useRef(false);
  const tRef = useRef(t);
  tRef.current = t;

  useEffect(() => {
    let mounted = true;
    window.dive
      .getSettings()
      .then((value) => {
        if (!mounted) return;
        setSnapshot(value);
        setForm({ ...value.settings });
        setLocale(resolveLocale(value.settings.language, navigator.language));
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
        setError(progress.message ?? tRef.current('onboarding.save.failed'));
      }
      setSaveStage(progress.stage);
    });

    return () => {
      mounted = false;
      offStatus();
      offSave();
    };
  }, [setLocale]);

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
    if (form.voiceMode !== 'realtime' && !snapshot?.liveApiKeyConfigured) {
      return;
    }
    const first = providers.find((provider) => provider.id !== 'mock') ?? providers[0];
    const model = first.models.find((item) => item.default)?.id ?? first.models[0]?.id ?? '';
    setForm((previous) =>
      previous ? { ...previous, liveProvider: first.id, liveModel: model } : previous,
    );
  }, [providers, form, snapshot?.liveApiKeyConfigured]);

  useEffect(() => {
    if (step === 1) {
      void runEnvironmentChecks();
    }
  }, [step]);

  if (!form || !snapshot) {
    const loadError = error ? localizeErrorMessage(error, locale) : null;
    return (
      <div className="onboarding-shell">
        <div className="onboarding-loading">
          {loadError
            ? t('onboarding.loadError', { detail: loadError })
            : t('onboarding.loading')}
        </div>
      </div>
    );
  }

  const orderedProviders = providers.filter((provider) => provider.id !== 'mock');
  const selectedProvider = providers.find((provider) => provider.id === form.liveProvider);
  const isQwen = form.liveProvider === 'qwen';
  const isMock = form.liveProvider === 'mock';
  const selectedAgentProviderName = agentProviderName(form.agentProvider, t);
  const selectedSpeechProviderName =
    form.agentProvider === 'claude'
      ? speechProviderName(form.speechProvider, t)
      : selectedAgentProviderName;
  const agentModel =
    form.agentProvider === 'deepseek'
      ? form.deepseekModel
      : form.agentProvider === 'qwen'
        ? form.qwenModel
        : form.agentProvider === 'claude'
          ? form.claudeModel
          : form.plannerModel;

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

  function selectAgentProvider(provider: AppSettings['agentProvider']) {
    setForm((previous) => {
      if (!previous) return previous;
      if (provider !== 'claude' || previous.agentProvider === 'claude') {
        return { ...previous, agentProvider: provider };
      }
      const previousProvider = previous.agentProvider;
      const configured = (candidate: AppSettings['speechProvider']): boolean => {
        switch (candidate) {
          case 'minimax':
            return (
              Boolean(snapshot?.plannerApiKeyConfigured) ||
              (previousProvider === 'minimax' && plannerKeyInput.trim() !== '')
            );
          case 'deepseek':
            return (
              Boolean(snapshot?.deepseekApiKeyConfigured) ||
              (previousProvider === 'deepseek' && deepseekKeyInput.trim() !== '')
            );
          case 'qwen':
            return (
              (Boolean(snapshot?.qwenApiKeyConfigured) ||
                (previousProvider === 'qwen' && qwenKeyInput.trim() !== '')) &&
              previous.liveWorkspaceId.trim() !== ''
            );
          default:
            return false;
        }
      };
      const candidates: AppSettings['speechProvider'][] = [];
      if (
        previousProvider === 'minimax' ||
        previousProvider === 'deepseek' ||
        previousProvider === 'qwen'
      ) {
        candidates.push(previousProvider);
      }
      candidates.push('qwen', 'minimax', 'deepseek');
      let speechProvider: AppSettings['speechProvider'] =
        previousProvider === 'qwen' || previousProvider === 'deepseek'
          ? previousProvider
          : 'minimax';
      for (const candidate of candidates) {
        if (configured(candidate)) {
          speechProvider = candidate;
          break;
        }
      }
      return { ...previous, agentProvider: 'claude', speechProvider };
    });
    setError(null);
    setSaveStage('idle');
  }

  function saveStageLabel(): string {
    if (saveStage === 'restarting') return t('onboarding.save.restarting');
    if (saveStage === 'saving') return t('onboarding.save.saving');
    return t('onboarding.save.applying');
  }

  async function applySettings(
    nextForm: AppSettings,
    secret?: {
      liveApiKey?: string;
      plannerApiKey?: string;
      deepseekApiKey?: string;
      qwenApiKey?: string;
      claudeApiKey?: string;
    },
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
      if (secret?.plannerApiKey) {
        setPlannerKeyInput('');
        setShowPlannerKey(false);
      }
      if (secret?.deepseekApiKey) {
        setDeepseekKeyInput('');
        setShowDeepseekKey(false);
      }
      if (secret?.qwenApiKey) {
        setQwenKeyInput('');
        setShowQwenKey(false);
      }
      if (secret?.claudeApiKey) {
        setClaudeKeyInput('');
        setShowClaudeKey(false);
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
    throw new Error(localizeErrorMessage(lastError, locale) || t('onboarding.runtimeDidNotRespond'));
  }

  function modelFormError(): string | null {
    if (!form || !snapshot) {
      return t('onboarding.error.stillLoading');
    }
    if (form.voiceMode === 'realtime') {
      if (!form.liveProvider.trim()) {
        return t('onboarding.error.chooseProvider');
      }
      if (form.liveProvider !== 'mock') {
        const hasLiveKey =
          snapshot.liveApiKeyConfigured || Boolean(liveKeyInput.trim());
        if (!hasLiveKey) {
          return t('onboarding.error.pasteApiKey');
        }
      }
      if (form.liveProvider === 'qwen' && !form.liveWorkspaceId.trim()) {
        return t('onboarding.error.workspaceId');
      }
      return null;
    }
    if (form.agentProvider === 'claude') {
      if (!(snapshot.claudeApiKeyConfigured || Boolean(claudeKeyInput.trim()))) {
        return t('onboarding.error.pasteApiKey');
      }
      if (form.speechProvider === 'qwen') {
        if (!(snapshot.qwenApiKeyConfigured || Boolean(qwenKeyInput.trim()))) {
          return t('onboarding.error.pasteApiKey');
        }
        if (!form.liveWorkspaceId.trim()) {
          return t('onboarding.error.workspaceId');
        }
        if (!isValidQwenWorkspaceId(form.liveWorkspaceId)) {
          return t('settings.error.qwenWorkspaceInvalid');
        }
      } else if (form.speechProvider === 'deepseek') {
        if (!(snapshot.deepseekApiKeyConfigured || Boolean(deepseekKeyInput.trim()))) {
          return t('onboarding.error.pasteApiKey');
        }
      } else if (!(snapshot.plannerApiKeyConfigured || Boolean(plannerKeyInput.trim()))) {
        return t('onboarding.error.pasteApiKey');
      }
      return null;
    }
    const hasPlannerKey =
      form.agentProvider === 'deepseek'
        ? snapshot.deepseekApiKeyConfigured || Boolean(deepseekKeyInput.trim())
        : form.agentProvider === 'qwen'
          ? snapshot.qwenApiKeyConfigured || Boolean(qwenKeyInput.trim())
          : snapshot.plannerApiKeyConfigured || Boolean(plannerKeyInput.trim());
    if (!hasPlannerKey) {
      return t('onboarding.error.pasteApiKey');
    }
    if (form.agentProvider === 'qwen') {
      if (!form.liveWorkspaceId.trim()) {
        return t('onboarding.error.workspaceId');
      }
      if (!isValidQwenWorkspaceId(form.liveWorkspaceId)) {
        return t('settings.error.qwenWorkspaceInvalid');
      }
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
      const secret: {
        liveApiKey?: string;
        plannerApiKey?: string;
        deepseekApiKey?: string;
        qwenApiKey?: string;
        claudeApiKey?: string;
      } = {};
      if (form.voiceMode === 'realtime') {
        const key = liveKeyInput.trim();
        if (key) secret.liveApiKey = key;
      } else if (form.agentProvider === 'claude') {
        const claudeKey = claudeKeyInput.trim();
        if (claudeKey) secret.claudeApiKey = claudeKey;
        if (form.speechProvider === 'qwen') {
          const qwenKey = qwenKeyInput.trim();
          if (qwenKey) secret.qwenApiKey = qwenKey;
        } else if (form.speechProvider === 'deepseek') {
          const deepseekKey = deepseekKeyInput.trim();
          if (deepseekKey) secret.deepseekApiKey = deepseekKey;
        } else {
          const plannerKey = plannerKeyInput.trim();
          if (plannerKey) secret.plannerApiKey = plannerKey;
        }
      } else if (form.agentProvider === 'deepseek') {
        const deepseekKey = deepseekKeyInput.trim();
        if (deepseekKey) secret.deepseekApiKey = deepseekKey;
      } else if (form.agentProvider === 'qwen') {
        const qwenKey = qwenKeyInput.trim();
        if (qwenKey) secret.qwenApiKey = qwenKey;
      } else {
        const plannerKey = plannerKeyInput.trim();
        if (plannerKey) secret.plannerApiKey = plannerKey;
      }
      await applySettings(form, Object.keys(secret).length > 0 ? secret : undefined);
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
    const translate = tRef.current;
    setEnvChecks({
      runtime: { state: 'checking', detail: translate('onboarding.env.checkingRuntime') },
      screen: { state: 'checking', detail: translate('onboarding.env.checkingScreen') },
      microphone: { state: 'checking', detail: translate('onboarding.env.requestingMic') },
    });

    let runtime: CheckState = {
      state: 'fail',
      detail: translate('onboarding.env.runtimeFailed'),
    };
    try {
      await waitForRuntime(8000);
      const status = await window.dive.getStatus().catch(() => null);
      runtime = {
        state: 'ok',
        detail: status?.pid
          ? translate('onboarding.env.runtimeOkPid', { pid: status.pid })
          : translate('onboarding.env.runtimeOk'),
      };
    } catch (err) {
      runtime = { state: 'fail', detail: localizeErrorMessage(err, locale) };
    }

    let screen: CheckState = {
      state: 'warn',
      detail: translate('onboarding.env.screenCouldNotCheck'),
    };
    try {
      const nextConfig = await window.dive.getConfig();
      setConfig(nextConfig);
      const bridge = nextConfig.bridge ?? 'auto';
      screen = {
        state: 'ok',
        detail:
          bridge === 'mock'
            ? translate('onboarding.env.screenMock')
            : translate('onboarding.env.screenBridge', { bridge }),
      };
    } catch (err) {
      screen = { state: 'warn', detail: localizeErrorMessage(err, locale) };
    }

    let microphone: CheckState = {
      state: 'warn',
      detail: translate('onboarding.env.micUnavailable'),
    };
    try {
      if (!navigator.mediaDevices?.getUserMedia) {
        throw new Error(translate('onboarding.env.micNoApi'));
      }
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      for (const track of stream.getTracks()) {
        track.stop();
      }
      microphone = { state: 'ok', detail: translate('onboarding.env.micAvailable') };
    } catch (err) {
      const detail = localizeErrorMessage(err, locale) || errorMessage(err);
      microphone = {
        state: 'warn',
        detail: translate('onboarding.env.micUnavailableDetail', { detail }),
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
  const localizedError = error ? localizeErrorMessage(error, locale) : null;
  const localizedProvidersError = providersError
    ? localizeErrorMessage(providersError, locale)
    : null;

  return (
    <div className="onboarding-shell" data-onboarding-step={step + 1}>
      <header
        className="onboarding-header"
        style={window.dive.platform === 'darwin' ? { paddingLeft: 78 } : undefined}
      >
        <div className="onboarding-brand">
          <div className="onboarding-mark">↗</div>
          <div>
            <div className="onboarding-title">{t('app.title.setup')}</div>
            <div className="onboarding-subtitle">{t(STEPS[step])}</div>
          </div>
        </div>
        <div className="onboarding-header-actions">
          <select
            className="onboarding-language-select"
            data-setting="language"
            aria-label={t('settings.about.languageLabel')}
            title={t('settings.about.languageLabel')}
            value={form.language}
            onChange={(event) => {
              const nextLanguage = event.target.value as AppSettings['language'];
              update('language', nextLanguage);
              setLocale(resolveLocale(nextLanguage, navigator.language));
            }}
          >
            <option value="system">{t('settings.about.languageSystem')}</option>
            <option value="en">{t('settings.about.languageEn')}</option>
            <option value="zh-CN">{t('settings.about.languageZh')}</option>
          </select>
          <div className="onboarding-step-count">
            {t('onboarding.stepCount', { current: step + 1, total: STEPS.length })}
          </div>
          {window.dive.platform !== 'darwin' && (
            <button
              type="button"
              className="onboarding-window-close"
              data-action="close-window"
              aria-label={t('common.close')}
              title={t('common.close')}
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
        {localizedError && (
          <div className="onboarding-error" role="alert">
            {localizedError}
          </div>
        )}

        {step === 0 && (
          <>
            <p className="onboarding-lead">{t('onboarding.model.lead')}</p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">{t('settings.mode.cardTitle')}</div>
              <div className="onboarding-policy-list" role="radiogroup" aria-label={t('settings.mode.aria')}>
                {(['agent', 'realtime'] as const).map((mode) => {
                  const active = form.voiceMode === mode;
                  return (
                    <button
                      type="button"
                      key={mode}
                      className={`onboarding-policy ${active ? 'active' : ''}`}
                      data-mode={mode}
                      role="radio"
                      aria-checked={active}
                      onClick={() => update('voiceMode', mode)}
                    >
                      <span className="onboarding-policy-radio" aria-hidden="true" />
                      <span className="onboarding-policy-copy">
                        <span className="onboarding-policy-title">
                          {mode === 'agent'
                            ? t('settings.mode.agentTitle')
                            : t('settings.mode.realtimeTitle')}
                        </span>
                        <span className="onboarding-policy-description">
                          {mode === 'agent'
                            ? t('settings.mode.agentHint')
                            : t('settings.mode.realtimeHint')}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>
            </section>
            {form.voiceMode === 'agent' && (
            <section className="onboarding-card">
              <div className="onboarding-card-title">{t('settings.planner.cardTitle')}</div>
              <div className="onboarding-hint">{t('settings.planner.cardHint')}</div>
              <div
                className="onboarding-form-grid"
                role="radiogroup"
                aria-label={t('settings.agentProvider.aria')}
              >
                {(['minimax', 'deepseek', 'qwen', 'claude'] as const).map((provider) => {
                  const active = form.agentProvider === provider;
                  return (
                    <button
                      type="button"
                      key={provider}
                      className={`onboarding-policy ${active ? 'active' : ''}`}
                      data-agent-provider={provider}
                      role="radio"
                      aria-checked={active}
                      onClick={() => selectAgentProvider(provider)}
                    >
                      <span className="onboarding-policy-radio" aria-hidden="true" />
                      <span className="onboarding-policy-copy">
                        <span className="onboarding-policy-title">
                          {agentProviderName(provider, t)}
                        </span>
                        <span className="onboarding-policy-description">
                          {agentProviderHint(provider, t)}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>
              {form.agentProvider === 'claude' ? (
                <>
                  <div className="onboarding-hint" data-claude-adapter-status="not-live-verified">
                    {t('settings.claude.notLiveVerified')}
                  </div>
                  <Field
                    label={t('settings.field.claudeApiKey')}
                    hint={t('settings.field.claudeApiKeyHint')}
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showClaudeKey ? 'text' : 'password'}
                        data-setting="claudeApiKey"
                        value={claudeKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.claudeApiKeyConfigured
                            ? t('onboarding.field.apiKeyPlaceholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => setClaudeKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-claude-api-key"
                        onClick={() => setShowClaudeKey((value) => !value)}
                      >
                        {showClaudeKey ? t('common.hide') : t('common.show')}
                      </button>
                    </div>
                  </Field>
                  <Field
                    label={t('settings.field.claudeModel')}
                    hint={t('settings.field.claudeModelHint')}
                  >
                    <select
                      data-setting="claudeModel"
                      value={form.claudeModel}
                      onChange={(event) => update('claudeModel', event.target.value)}
                    >
                      <option value="claude-opus-5-6">claude-opus-5-6</option>
                      <option value="claude-opus-5-5">claude-opus-5-5 (ZDR)</option>
                      <option value="claude-sonnet-5-6">claude-sonnet-5-6</option>
                      {!['claude-opus-5-6', 'claude-opus-5-5', 'claude-sonnet-5-6'].includes(
                        form.claudeModel,
                      ) && <option value={form.claudeModel}>{form.claudeModel}</option>}
                    </select>
                  </Field>
                  <Field
                    label={t('settings.field.speechProvider')}
                    hint={t('settings.field.speechProviderHint')}
                  >
                    <select
                      data-setting="speechProvider"
                      value={form.speechProvider}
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
                  </Field>
                  {form.speechProvider === 'minimax' && (
                    <Field
                      label={t('settings.field.plannerApiKey')}
                      hint={t('settings.field.plannerApiKeyHint')}
                    >
                      <div className="onboarding-secret-row">
                        <input
                          type={showPlannerKey ? 'text' : 'password'}
                          data-setting="plannerApiKey"
                          value={plannerKeyInput}
                          autoComplete="off"
                          placeholder={
                            snapshot.plannerApiKeyConfigured
                              ? t('onboarding.field.apiKeyPlaceholderSaved')
                              : t('onboarding.field.apiKeyPlaceholder')
                          }
                          onChange={(event) => setPlannerKeyInput(event.target.value)}
                        />
                        <button
                          type="button"
                          className="onboarding-button secondary"
                          data-action="toggle-planner-api-key"
                          onClick={() => setShowPlannerKey((value) => !value)}
                        >
                          {showPlannerKey ? t('common.hide') : t('common.show')}
                        </button>
                      </div>
                    </Field>
                  )}
                  {form.speechProvider === 'minimax' && (
                    <Field
                      label={t('settings.field.plannerBaseUrl')}
                      hint={t('settings.field.plannerBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="plannerBaseUrl"
                        value={form.plannerBaseUrl}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('plannerBaseUrl', event.target.value)}
                      />
                    </Field>
                  )}
                  {form.speechProvider === 'deepseek' && (
                    <Field
                      label={t('settings.field.deepseekApiKey')}
                      hint={t('settings.field.deepseekApiKeyHint')}
                    >
                      <div className="onboarding-secret-row">
                        <input
                          type={showDeepseekKey ? 'text' : 'password'}
                          data-setting="deepseekApiKey"
                          value={deepseekKeyInput}
                          autoComplete="off"
                          placeholder={
                            snapshot.deepseekApiKeyConfigured
                              ? t('onboarding.field.apiKeyPlaceholderSaved')
                              : t('onboarding.field.apiKeyPlaceholder')
                          }
                          onChange={(event) => setDeepseekKeyInput(event.target.value)}
                        />
                        <button
                          type="button"
                          className="onboarding-button secondary"
                          data-action="toggle-deepseek-api-key"
                          onClick={() => setShowDeepseekKey((value) => !value)}
                        >
                          {showDeepseekKey ? t('common.hide') : t('common.show')}
                        </button>
                      </div>
                    </Field>
                  )}
                  {form.speechProvider === 'deepseek' && (
                    <Field
                      label={t('settings.field.deepseekBaseUrl')}
                      hint={t('settings.field.deepseekBaseUrlHint')}
                    >
                      <input
                        type="text"
                        data-setting="deepseekBaseUrl"
                        value={form.deepseekBaseUrl}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => update('deepseekBaseUrl', event.target.value)}
                      />
                    </Field>
                  )}
                  {form.speechProvider === 'qwen' && (
                    <>
                      <Field
                        label={t('settings.field.qwenApiKey')}
                        hint={t('settings.field.qwenApiKeyHint')}
                      >
                        <div className="onboarding-secret-row">
                          <input
                            type={showQwenKey ? 'text' : 'password'}
                            data-setting="qwenApiKey"
                            value={qwenKeyInput}
                            autoComplete="off"
                            placeholder={
                              snapshot.qwenApiKeyConfigured
                                ? t('onboarding.field.apiKeyPlaceholderSaved')
                                : t('onboarding.field.apiKeyPlaceholder')
                            }
                            onChange={(event) => setQwenKeyInput(event.target.value)}
                          />
                          <button
                            type="button"
                            className="onboarding-button secondary"
                            data-action="toggle-qwen-api-key"
                            onClick={() => setShowQwenKey((value) => !value)}
                          >
                            {showQwenKey ? t('common.hide') : t('common.show')}
                          </button>
                        </div>
                      </Field>
                      <Field
                        label={t('settings.field.workspaceId')}
                        hint={t('onboarding.field.qwenWorkspaceHint')}
                      >
                        <input
                          type="text"
                          data-setting="liveWorkspaceId"
                          value={form.liveWorkspaceId}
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
                      </Field>
                      <Field label={t('onboarding.field.region')}>
                        <select
                          data-setting="liveRegion"
                          value={form.liveRegion}
                          onChange={(event) => update('liveRegion', event.target.value)}
                        >
                          <option value="cn-beijing">{t('region.cnBeijing')}</option>
                          <option value="cn-singapore">{t('region.cnSingapore')}</option>
                        </select>
                      </Field>
                    </>
                  )}
                </>
              ) : form.agentProvider === 'qwen' ? (
                <>
                  <Field
                    label={t('settings.field.qwenApiKey')}
                    hint={t('settings.field.qwenApiKeyHint')}
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showQwenKey ? 'text' : 'password'}
                        data-setting="qwenApiKey"
                        value={qwenKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.qwenApiKeyConfigured
                            ? t('onboarding.field.apiKeyPlaceholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => setQwenKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-qwen-api-key"
                        onClick={() => setShowQwenKey((value) => !value)}
                      >
                        {showQwenKey ? t('common.hide') : t('common.show')}
                      </button>
                    </div>
                  </Field>
                  <Field
                    label={t('settings.field.workspaceId')}
                    hint={t('onboarding.field.qwenWorkspaceHint')}
                  >
                    <input
                      type="text"
                      data-setting="liveWorkspaceId"
                      value={form.liveWorkspaceId}
                      placeholder="ws-xxxxxxxx"
                      autoComplete="off"
                      spellCheck={false}
                      onChange={(event) =>
                        update('liveWorkspaceId', normalizeWorkspaceIdInput(event.target.value))
                      }
                    />
                  </Field>
                  <Field label={t('onboarding.field.region')}>
                    <select
                      data-setting="liveRegion"
                      value={form.liveRegion}
                      onChange={(event) => update('liveRegion', event.target.value)}
                    >
                      <option value="cn-beijing">{t('region.cnBeijing')}</option>
                      <option value="cn-singapore">{t('region.cnSingapore')}</option>
                    </select>
                  </Field>
                </>
              ) : form.agentProvider === 'deepseek' ? (
                <>
                  <Field
                    label={t('settings.field.deepseekApiKey')}
                    hint={t('settings.field.deepseekApiKeyHint')}
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showDeepseekKey ? 'text' : 'password'}
                        data-setting="deepseekApiKey"
                        value={deepseekKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.deepseekApiKeyConfigured
                            ? t('onboarding.field.apiKeyPlaceholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => setDeepseekKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-deepseek-api-key"
                        onClick={() => setShowDeepseekKey((value) => !value)}
                      >
                        {showDeepseekKey ? t('common.hide') : t('common.show')}
                      </button>
                    </div>
                  </Field>
                  <Field
                    label={t('settings.field.deepseekBaseUrl')}
                    hint={t('settings.field.deepseekBaseUrlHint')}
                  >
                    <input
                      type="text"
                      data-setting="deepseekBaseUrl"
                      value={form.deepseekBaseUrl}
                      autoComplete="off"
                      spellCheck={false}
                      onChange={(event) => update('deepseekBaseUrl', event.target.value)}
                    />
                  </Field>
                </>
              ) : (
                <>
                  <Field
                    label={t('settings.field.plannerApiKey')}
                    hint={t('settings.field.plannerApiKeyHint')}
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showPlannerKey ? 'text' : 'password'}
                        data-setting="plannerApiKey"
                        value={plannerKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.plannerApiKeyConfigured
                            ? t('onboarding.field.apiKeyPlaceholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => setPlannerKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-planner-api-key"
                        onClick={() => setShowPlannerKey((value) => !value)}
                      >
                        {showPlannerKey ? t('common.hide') : t('common.show')}
                      </button>
                    </div>
                  </Field>
                  <Field
                    label={t('settings.field.plannerBaseUrl')}
                    hint={t('settings.field.plannerBaseUrlHint')}
                  >
                    <input
                      type="text"
                      data-setting="plannerBaseUrl"
                      value={form.plannerBaseUrl}
                      autoComplete="off"
                      spellCheck={false}
                      onChange={(event) => update('plannerBaseUrl', event.target.value)}
                    />
                  </Field>
                </>
              )}
            </section>
            )}
            {form.voiceMode === 'realtime' && (
            <section className="onboarding-card">
              <div className="onboarding-card-title">{t('onboarding.model.cardTitle')}</div>
              <div className="onboarding-hint">{t('settings.mode.realtimeHint')}</div>
              {localizedProvidersError && (
                <div className="onboarding-error">{localizedProvidersError}</div>
              )}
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
                          {providerSummary(provider.id, t)}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>

              {selectedProvider && (
                <div className="onboarding-hint">
                  {isMock ? (
                    <>{t('onboarding.model.mockHint')}</>
                  ) : isQwen ? (
                    <>{t('onboarding.model.qwenHint')}</>
                  ) : (
                    <>{t('onboarding.model.geminiHint')}</>
                  )}{' '}
                  {selectedProvider.consoleUrl && (
                    <button
                      type="button"
                      className="settings-link-button"
                      onClick={() =>
                        void window.dive.openExternal(selectedProvider.consoleUrl as string)
                      }
                    >
                      {t('common.openConsole')}
                    </button>
                  )}
                  {selectedProvider.docsUrl && (
                    <>
                      {' '}
                      <button
                        type="button"
                        className="settings-link-button"
                        onClick={() =>
                          void window.dive.openExternal(selectedProvider.docsUrl as string)
                        }
                      >
                        {t('common.setupDocs')}
                      </button>
                    </>
                  )}
                </div>
              )}

              {selectedProvider && !isMock && (
                <div className="onboarding-form-grid">
                  <Field
                    label={t('onboarding.field.apiKey')}
                    hint={
                      snapshot.liveApiKeyConfigured
                        ? t('onboarding.field.apiKeySavedHint')
                        : t('onboarding.field.apiKeyHint')
                    }
                  >
                    <div className="onboarding-secret-row">
                      <input
                        type={showLiveKey ? 'text' : 'password'}
                        data-setting="liveApiKey"
                        value={liveKeyInput}
                        autoComplete="off"
                        placeholder={
                          snapshot.liveApiKeyConfigured
                            ? t('onboarding.field.apiKeyPlaceholderSaved')
                            : t('onboarding.field.apiKeyPlaceholder')
                        }
                        onChange={(event) => setLiveKeyInput(event.target.value)}
                      />
                      <button
                        type="button"
                        className="onboarding-button secondary"
                        data-action="toggle-api-key"
                        onClick={() => setShowLiveKey((value) => !value)}
                      >
                        {showLiveKey ? t('common.hide') : t('common.show')}
                      </button>
                    </div>
                  </Field>

                  {isQwen && (
                    <Field
                      label={t('onboarding.field.workspaceId')}
                      hint={t('onboarding.field.workspaceIdHint')}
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
                    <Field label={t('onboarding.field.region')}>
                      <select
                        data-setting="liveRegion"
                        value={form.liveRegion}
                        onChange={(event) => update('liveRegion', event.target.value)}
                      >
                        <option value="cn-beijing">{t('region.cnBeijing')}</option>
                        <option value="cn-singapore">{t('region.cnSingapore')}</option>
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
                    <span className="onboarding-policy-title">{t('onboarding.video.title')}</span>
                    <span className="onboarding-policy-description">
                      {t('onboarding.video.description', { fps: form.liveFps })}
                    </span>
                  </span>
                </label>
              )}
            </section>
            )}
          </>
        )}

        {step === 1 && (
          <>
            <p className="onboarding-lead">{t('onboarding.env.lead')}</p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">{t('onboarding.env.cardTitle')}</div>
              <div className="onboarding-check-list">
                {(
                  [
                    ['runtime', 'onboarding.check.runtime'],
                    ['screen', 'onboarding.check.screen'],
                    ['microphone', 'onboarding.check.microphone'],
                  ] as const
                ).map(([key, labelKey]) => {
                  const check = envChecks[key];
                  return (
                    <div className="onboarding-check-row" key={key} data-check={key}>
                      <span className={`onboarding-check-glyph check-${check.state}`}>
                        {checkGlyph(check.state)}
                      </span>
                      <div className="onboarding-check-copy">
                        <div className="onboarding-check-label">{t(labelKey)}</div>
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
                  {envCheckRunning ? t('onboarding.env.checking') : t('onboarding.env.checkAll')}
                </button>
                {config && (
                  <span className="onboarding-hint">
                    {t('onboarding.env.platformBridge', {
                      platform: window.dive.platform,
                      bridge: config.bridge ?? 'auto',
                    })}
                  </span>
                )}
              </div>
            </section>
          </>
        )}

        {step === 2 && (
          <>
            <p className="onboarding-lead">{t('onboarding.safety.lead')}</p>
            <section className="onboarding-card">
              <div className="onboarding-card-title">{t('onboarding.safety.cardTitle')}</div>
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
                        <span className="onboarding-policy-title">{t(option.titleKey)}</span>
                        <span className="onboarding-policy-description">
                          {t(option.descriptionKey)}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>
              <div className="onboarding-hint">{t('onboarding.safety.hint')}</div>
            </section>
          </>
        )}

        {step === 3 && (
          <section className="onboarding-card onboarding-done">
            <div className="onboarding-done-mark">✓</div>
            <div className="onboarding-done-title">{t('onboarding.done.title')}</div>
            <div className="onboarding-done-subtitle">{t('onboarding.done.subtitle')}</div>
            <div className="onboarding-summary">
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">{t('onboarding.summary.mode')}</span>
                <span className="onboarding-summary-value">
                  {form.voiceMode === 'agent'
                    ? t('onboarding.summary.modeAgent', { provider: selectedAgentProviderName })
                    : t('onboarding.summary.modeRealtime')}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">{t('onboarding.summary.model')}</span>
                <span className="onboarding-summary-value ev-mono">
                  {form.voiceMode === 'agent'
                    ? `${agentModel || t('onboarding.summary.defaultModel')} · ${t('onboarding.summary.speechStack', { provider: selectedSpeechProviderName })}`
                    : `${selectedProvider?.name ?? form.liveProvider} · ${
                        form.liveModel || t('onboarding.summary.defaultModel')
                      }`}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">{t('onboarding.summary.voice')}</span>
                <span className="onboarding-summary-value">
                  {form.liveSpeakReplies
                    ? t('onboarding.summary.voiceOn')
                    : t('onboarding.summary.voiceOff')}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">{t('onboarding.summary.screen')}</span>
                <span className="onboarding-summary-value">
                  {form.liveVideoEnabled
                    ? t('onboarding.summary.screenOn')
                    : t('onboarding.summary.screenOff')}
                </span>
              </div>
              <div className="onboarding-summary-row">
                <span className="onboarding-summary-label">
                  {t('onboarding.summary.approval')}
                </span>
                <span className="onboarding-summary-value ev-mono">
                  {policyLabel(form.policy, t)}
                </span>
              </div>
            </div>
            <div className="onboarding-hint">{t('onboarding.done.hint')}</div>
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
            {t('common.back')}
          </button>
        ) : (
          <span className="onboarding-footer-hint">{t('onboarding.footer.hint')}</span>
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
              disabled={saving || (form.voiceMode === 'realtime' && !form.liveProvider)}
            >
              {saving ? saveStageLabel() : t('common.continue')}
            </button>
          )}
          {step === 1 && (
            <button
              type="button"
              className="onboarding-button primary"
              onClick={() => setStep(2)}
            >
              {t('common.continue')}
            </button>
          )}
          {step === 2 && (
            <button
              type="button"
              className="onboarding-button primary"
              onClick={() => setStep(3)}
            >
              {t('common.continue')}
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
              {finishing ? t('onboarding.finishing') : t('onboarding.finish')}
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
