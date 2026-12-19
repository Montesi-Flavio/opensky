import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type {
  FormEvent,
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
} from 'react';
import type { BarAnchor, BarState, ConsoleSection } from '../shared/bar';
import type { LiveEvent, LiveState } from '../shared/rpc';
import type { Translate } from '../shared/i18n';
import {
  localizeErrorMessage,
  localizeLiveEventError,
  localizeSidecarMessage,
  localizeStatusMessage,
} from '../shared/i18n/errors';
import { isListeningToggleKey, listeningToggleLabel } from '../shared/shortcuts';
import { useI18n } from './i18n/I18nProvider';
import { LiveController } from './live/liveController';

type OrbVisualState =
  | 'idle'
  | 'listening'
  | 'thinking'
  | 'acting'
  | 'speaking'
  | 'approval'
  | 'error'
  | 'offline';

type PanelPhase = 'closed' | 'open' | 'closing';

function MicIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="9" y="3" width="6" height="12" rx="3" />
      <path d="M5 11a7 7 0 0 0 14 0M12 18v3" />
    </svg>
  );
}

function ArrowUpIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 20V4m-7 7 7-7 7 7" />
    </svg>
  );
}

function HistoryIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M4 12a8 8 0 1 0 2.3-5.6L4 8" />
      <path d="M4 4v4h4M12 8v4l3 2" />
    </svg>
  );
}

function SettingsIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M4 7h7m4 0h5M4 17h3m4 0h9" />
      <circle cx="13" cy="7" r="2.5" />
      <circle cx="9" cy="17" r="2.5" />
    </svg>
  );
}

function StopIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="7" y="7" width="10" height="10" rx="2" fill="currentColor" stroke="none" />
    </svg>
  );
}

function OrbArrowIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M7.5 16.5 16.5 7.5M9.5 7.5h7v7" />
    </svg>
  );
}

function OrbActingIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M6.2 4.6 18.6 10.8l-5.3 1.6-2.2 5.2z" />
      <path d="M15.5 15.5c1.3.4 2.2 1.3 2.6 2.6" opacity="0.55" />
    </svg>
  );
}

function OrbAlertIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 7.2v6" />
      <circle cx="12" cy="16.6" r="1" fill="currentColor" stroke="none" />
    </svg>
  );
}

function OrbEqualizer({ speaking = false }: { speaking?: boolean }) {
  return (
    <span className={`orb-eq${speaking ? ' orb-eq-speaking' : ''}`} aria-hidden="true">
      <i />
      <i />
      <i />
      <i />
      <i />
    </span>
  );
}

function OrbGlyph({ state }: { state: OrbVisualState }) {
  switch (state) {
    case 'listening':
      return <OrbEqualizer />;
    case 'speaking':
      return <OrbEqualizer speaking />;
    case 'thinking':
      return <span className="orb-spinner" aria-hidden="true" />;
    case 'acting':
      return <OrbActingIcon />;
    case 'approval':
    case 'error':
    case 'offline':
      return <OrbAlertIcon />;
    default:
      return <OrbArrowIcon />;
  }
}

function liveStateLabel(state: LiveState, t: Translate): string {
  switch (state) {
    case 'connecting':
      return t('live.state.connecting');
    case 'ready':
      return t('live.state.ready');
    case 'thinking':
      return t('live.state.thinking');
    case 'acting':
      return t('live.state.acting');
    case 'speaking':
      return t('live.state.speaking');
    case 'closing':
      return t('live.state.closing');
    default:
      return t('live.state.listening');
  }
}

export default function BarApp() {
  const { locale, t } = useI18n();
  const [barState, setBarState] = useState<BarState | null>(null);
  const [liveState, setLiveState] = useState<LiveState>('idle');
  const [liveTranscript, setLiveTranscript] = useState('');
  const [liveReply, setLiveReply] = useState('');
  const [liveToolStatus, setLiveToolStatus] = useState<string | null>(null);
  const [liveApproval, setLiveApproval] = useState<{
    requestId: string;
    callId?: string;
    name: string;
    input?: unknown;
    reason?: string;
  } | null>(null);
  const [confirmingLiveApproval, setConfirmingLiveApproval] = useState(false);
  const [input, setInput] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [localError, setLocalError] = useState<string | null>(null);
  const [panelPhase, setPanelPhase] = useState<PanelPhase>('closed');

  const liveRef = useRef<LiveController | null>(null);
  const liveStateRef = useRef<LiveState>('idle');
  const panelPhaseRef = useRef<PanelPhase>('closed');
  const focusInputPendingRef = useRef(false);
  const approvalAutoOpenRef = useRef(false);
  const toggleListeningRef = useRef<() => void>(() => undefined);
  const lastToggleAtRef = useRef(0);
  const toggleInFlightRef = useRef(false);
  const liveInputRef = useRef('');
  const inputRef = useRef<HTMLInputElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const dragRef = useRef<{
    id: number;
    startX: number;
    startY: number;
    started: boolean;
    dragging: boolean;
  } | null>(null);
  const suppressClickRef = useRef(false);
  const tRef = useRef(t);
  const localeRef = useRef(locale);
  tRef.current = t;
  localeRef.current = locale;

  const liveActive = liveState !== 'idle' && liveState !== 'closed';
  liveStateRef.current = liveState;
  panelPhaseRef.current = panelPhase;

  function focusInputNow(): void {
    requestAnimationFrame(() => {
      inputRef.current?.focus();
    });
  }

  function openPanel(focus = false): void {
    if (panelPhaseRef.current === 'open') {
      if (focus) {
        focusInputNow();
      }
      return;
    }
    focusInputPendingRef.current = focus;
    approvalAutoOpenRef.current = false;
    setPanelPhase('open');
  }

  function closePanel(): void {
    approvalAutoOpenRef.current = false;
    if (panelPhaseRef.current === 'open') {
      setPanelPhase('closing');
    }
  }

  function focusInput(): void {
    openPanel(true);
  }

  useEffect(() => {
    const controller = new LiveController({
      onState: (next) => {
        setLiveState(next);
        if (next === 'listening') {
          setLocalError(null);
        }
        if (next === 'idle' || next === 'closed') {
          liveInputRef.current = '';
          setLiveApproval(null);
        }
      },
      onEvent: (event) => handleLiveEvent(event),
      onError: (message) => setLocalError(message),
      translate: (key, params) => tRef.current(key, params),
      localizeError: (error) => localizeErrorMessage(error, localeRef.current),
      formatLiveError: (code, message) =>
        localizeLiveEventError(code, message, localeRef.current),
    });
    liveRef.current = controller;

    const offState = window.diveBar.onState((next) => setBarState(next));
    const offFocus = window.diveBar.onFocusInput(() => focusInput());
    const offToggle = window.diveBar.onToggleListening(() => toggleListeningRef.current());
    const offLive = window.dive.onLiveEvent((event) => controller.handleEvent(event));
    void window.diveBar
      .getState()
      .then((initial) => setBarState(initial))
      .catch(() => undefined);

    return () => {
      offState();
      offFocus();
      offToggle();
      offLive();
      controller.dispose();
      if (liveRef.current === controller) {
        liveRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (panelPhase === 'open' && focusInputPendingRef.current) {
      focusInputPendingRef.current = false;
      focusInputNow();
    }
  }, [panelPhase]);

  useEffect(() => {
    if (panelPhase !== 'closing') {
      return;
    }
    const timer = window.setTimeout(() => {
      setPanelPhase((phase) => (phase === 'closing' ? 'closed' : phase));
    }, 150);
    return () => window.clearTimeout(timer);
  }, [panelPhase]);

  useEffect(() => {
    if (panelPhase !== 'open') {
      return;
    }
    const onBlur = () => {
      setPanelPhase((phase) => (phase === 'open' ? 'closing' : phase));
    };
    window.addEventListener('blur', onBlur);
    return () => window.removeEventListener('blur', onBlur);
  }, [panelPhase]);

  useLayoutEffect(() => {
    const element = stageRef.current;
    if (!element) {
      return;
    }
    const report = () => {
      const width = Math.ceil(element.offsetWidth);
      const height = Math.ceil(element.offsetHeight);
      if (width > 0 && height > 0) {
        window.diveBar.resize(width, height);
      }
    };
    report();
    const observer = new ResizeObserver(report);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const element = stageRef.current;
    if (!element) {
      return;
    }
    const width = Math.ceil(element.offsetWidth);
    const height = Math.ceil(element.offsetHeight);
    if (width > 0 && height > 0) {
      window.diveBar.resize(width, height);
    }
  }, [panelPhase, barState?.anchor]);

  async function ensureSession(captureAudio = true): Promise<boolean> {
    if (!barState?.sidecarAlive) {
      setLocalError(tRef.current('bar.error.runtimeOffline'));
      return false;
    }
    if (liveStateRef.current !== 'idle' && liveStateRef.current !== 'closed') {
      return true;
    }
    setLocalError(null);
    setLiveTranscript('');
    setLiveReply('');
    setLiveToolStatus(null);
    setLiveApproval(null);
    liveInputRef.current = '';
    try {
      const snapshot = await window.dive.getSettings();
      const provider = snapshot.settings.liveProvider.trim();
      if (!provider) {
        setLocalError(tRef.current('bar.error.noProvider'));
        return false;
      }
      await liveRef.current?.start(
        {
          provider,
          model: snapshot.settings.liveModel || undefined,
          region: snapshot.settings.liveRegion || undefined,
          workspaceId: snapshot.settings.liveWorkspaceId || undefined,
          vadMode:
            !captureAudio && snapshot.settings.liveVideoEnabled ? 'manual' : undefined,
          outputAudio: snapshot.settings.liveSpeakReplies !== false,
          video: {
            enabled: snapshot.settings.liveVideoEnabled,
            fps: snapshot.settings.liveFps,
          },
        },
        { captureAudio, inputDeviceId: snapshot.settings.liveInputDeviceId || undefined },
      );
      return true;
    } catch (error) {
      setLocalError(localizeErrorMessage(error, localeRef.current));
      return false;
    }
  }

  async function startVoice(): Promise<void> {
    if (liveActive) {
      await liveRef.current?.interrupt();
      return;
    }
    await ensureSession();
  }

  async function stopLive(): Promise<void> {
    setLocalError(null);
    setLiveToolStatus(null);
    setLiveApproval(null);
    await liveRef.current?.stop();
  }

  async function interruptLive(): Promise<void> {
    await liveRef.current?.interrupt();
  }

  async function toggleListening(): Promise<void> {
    const now = Date.now();
    if (now - lastToggleAtRef.current < 250) {
      return;
    }
    lastToggleAtRef.current = now;
    if (toggleInFlightRef.current) {
      return;
    }
    toggleInFlightRef.current = true;
    try {
      if (liveStateRef.current !== 'idle' && liveStateRef.current !== 'closed') {
        await stopLive();
      } else {
        await ensureSession();
      }
    } finally {
      toggleInFlightRef.current = false;
    }
  }

  toggleListeningRef.current = () => {
    void toggleListening();
  };

  async function handleSubmit(event: FormEvent): Promise<void> {
    event.preventDefault();
    const text = input.trim();
    if (!text || submitting) {
      return;
    }
    setSubmitting(true);
    setLocalError(null);
    try {
      const ready = await ensureSession(false);
      if (ready) {
        await liveRef.current?.sendText(text);
        setInput('');
      }
    } finally {
      setSubmitting(false);
    }
  }

  async function handleLiveApproval(allow: boolean): Promise<void> {
    const approval = liveApproval;
    if (!approval || confirmingLiveApproval) {
      return;
    }
    setConfirmingLiveApproval(true);
    setLocalError(null);
    try {
      await window.dive.confirm(approval.requestId, allow);
      setLiveApproval(null);
      setLiveToolStatus(
        allow
          ? tRef.current('bar.tool.approved', { name: approval.name })
          : tRef.current('bar.tool.denied', { name: approval.name }),
      );
    } catch (error) {
      setLocalError(localizeErrorMessage(error, localeRef.current));
    } finally {
      setConfirmingLiveApproval(false);
    }
  }

  function handleLiveEvent(event: LiveEvent): void {
    const translate = tRef.current;
    if (event.type === 'input_transcript') {
      const chunk = event.text || event.delta || '';
      if (event.final) {
        setLiveTranscript(chunk || liveInputRef.current);
        liveInputRef.current = '';
      } else if (chunk) {
        liveInputRef.current = event.delta && !event.text ? liveInputRef.current + chunk : chunk;
        setLiveTranscript(liveInputRef.current);
      }
      return;
    }
    if (event.type === 'output_text') {
      if (event.delta) {
        setLiveReply((previous) => previous + event.delta);
      }
      if (event.final && event.text) {
        setLiveReply(event.text);
      }
      return;
    }
    if (event.type === 'approval_request' && event.requestId) {
      const name = event.name || translate('bar.approval.actionFallback');
      setLiveApproval({
        requestId: event.requestId,
        callId: event.callId,
        name,
        input: event.input,
        reason: event.reason
          ? localizeSidecarMessage(event.reason, localeRef.current)
          : undefined,
      });
      setLiveToolStatus(translate('bar.tool.approvalNeeded', { name }));
      if (panelPhaseRef.current === 'closed') {
        approvalAutoOpenRef.current = true;
      }
      setPanelPhase('open');
      return;
    }
    if (event.type === 'tool_call') {
      setLiveToolStatus(
        translate('bar.tool.running', {
          name: event.name || translate('bar.tool.fallback'),
        }),
      );
      return;
    }
    if (event.type === 'tool_result') {
      setLiveApproval((current) =>
        !current || !event.callId || current.callId === event.callId ? null : current,
      );
      setLiveToolStatus(
        translate(event.ok ? 'bar.tool.done' : 'bar.tool.failed', {
          name: event.name || translate('bar.tool.fallbackTitle'),
        }),
      );
      if (approvalAutoOpenRef.current) {
        approvalAutoOpenRef.current = false;
        setPanelPhase('closing');
      }
      return;
    }
    if (event.type === 'turn_end') {
      setLiveToolStatus(null);
      return;
    }
    if (event.type === 'closed') {
      setLiveApproval(null);
      setLiveToolStatus(null);
      approvalAutoOpenRef.current = false;
      return;
    }
    if (event.type === 'error') {
      setLocalError(
        localizeLiveEventError(event.code, event.message || event.error, localeRef.current),
      );
    }
  }

  function openConsole(section: ConsoleSection) {
    window.diveBar.openConsole(section);
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (isListeningToggleKey(event)) {
      event.preventDefault();
      event.stopPropagation();
      void toggleListening();
      return;
    }
    if (event.key !== 'Escape') {
      return;
    }
    if (panelPhaseRef.current !== 'closed') {
      event.preventDefault();
      closePanel();
      return;
    }
    if (liveActive) {
      event.preventDefault();
      void stopLive();
    }
  }

  function handleOrbPointerDown(event: ReactPointerEvent<HTMLButtonElement>) {
    if (event.button !== 0) {
      return;
    }
    dragRef.current = {
      id: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      started: false,
      dragging: false,
    };
    event.currentTarget.setPointerCapture(event.pointerId);
  }

  function handleOrbPointerMove(event: ReactPointerEvent<HTMLButtonElement>) {
    const drag = dragRef.current;
    if (!drag || drag.id !== event.pointerId || drag.started) {
      return;
    }
    if (Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY) <= 4) {
      return;
    }
    drag.started = true;
    if (panelPhaseRef.current !== 'closed') {
      // Close the panel first; dragging resumes on the next gesture once the
      // window has shrunk back to the orb so the drag offset stays aligned.
      setPanelPhase('closed');
      suppressClickRef.current = true;
      return;
    }
    drag.dragging = true;
    window.diveBar.dragStart(drag.startX, drag.startY);
  }

  function finishOrbPointer(event: ReactPointerEvent<HTMLButtonElement>) {
    const drag = dragRef.current;
    if (!drag || drag.id !== event.pointerId) {
      return;
    }
    dragRef.current = null;
    try {
      event.currentTarget.releasePointerCapture(event.pointerId);
    } catch {
      // capture may already be released
    }
    if (drag.dragging) {
      window.diveBar.dragEnd();
    }
    if (drag.started || drag.dragging) {
      suppressClickRef.current = true;
      window.setTimeout(() => {
        suppressClickRef.current = false;
      }, 80);
    }
  }

  function handleOrbClick() {
    if (suppressClickRef.current) {
      suppressClickRef.current = false;
      return;
    }
    if (panelPhaseRef.current === 'open') {
      closePanel();
    } else {
      openPanel(true);
    }
  }

  const anchor: BarAnchor = barState?.anchor ?? 'bottom-right';
  const toggleShortcut = listeningToggleLabel(window.dive.platform);
  const identityBits = [barState?.identity.model, barState?.identity.policy].filter(
    (value): value is string => Boolean(value),
  );
  const identityText = identityBits.length > 0 ? identityBits.join(' · ') : t('bar.identity.fallback');
  const offline = !barState?.sidecarAlive;
  const placeholder = offline
    ? barState?.sidecarMessage
      ? localizeStatusMessage(barState.sidecarMessage, locale)
      : t('bar.placeholder.starting')
    : liveActive
      ? t('bar.placeholder.live')
      : t('bar.placeholder.idle');

  let visualState: OrbVisualState = 'idle';
  if (offline) {
    visualState = 'offline';
  } else if (liveApproval) {
    visualState = 'approval';
  } else if (liveActive) {
    if (liveState === 'listening' || liveState === 'ready') {
      visualState = 'listening';
    } else if (liveState === 'speaking') {
      visualState = 'speaking';
    } else if (liveState === 'acting') {
      visualState = 'acting';
    } else {
      visualState = 'thinking';
    }
  } else if (localError) {
    visualState = 'error';
  }

  let chipStateText: string;
  if (offline) {
    chipStateText = !barState ? t('live.state.connecting') : t('bar.orb.state.offline');
  } else if (liveApproval) {
    chipStateText = t('bar.orb.state.approval');
  } else if (liveActive) {
    chipStateText = liveStateLabel(liveState, t);
  } else if (localError) {
    chipStateText = t('bar.orb.state.error');
  } else {
    chipStateText = t('bar.orb.state.idle');
  }

  let chipSub = '';
  if (offline) {
    chipSub = barState?.sidecarMessage
      ? localizeStatusMessage(barState.sidecarMessage, locale)
      : '';
  } else if (liveApproval) {
    chipSub = liveToolStatus || t('bar.approval.title', { name: liveApproval.name });
  } else if (liveActive) {
    if (liveState === 'speaking') {
      chipSub = liveReply || t('bar.orb.hint.speaking');
    } else if (liveState === 'acting') {
      chipSub = liveToolStatus || t('bar.orb.hint.acting');
    } else if (liveState === 'listening' || liveState === 'ready') {
      chipSub = liveTranscript || t('bar.orb.hint.listening');
    } else if (liveState === 'thinking') {
      chipSub = liveTranscript || liveToolStatus || t('bar.orb.hint.thinking');
    } else {
      chipSub = liveToolStatus || '';
    }
  } else if (localError) {
    chipSub = localError;
  }

  let panelStateText: string;
  if (offline) {
    panelStateText = barState?.sidecarMessage
      ? localizeStatusMessage(barState.sidecarMessage, locale)
      : !barState
        ? t('bar.placeholder.starting')
        : t('bar.orb.state.offline');
  } else if (liveApproval) {
    panelStateText = t('bar.orb.state.approval');
  } else if (liveActive) {
    panelStateText = liveStateLabel(liveState, t);
  } else if (localError) {
    panelStateText = t('bar.orb.state.error');
  } else {
    panelStateText = t('bar.orb.panel.idle');
  }

  const panelVisible = panelPhase !== 'closed';
  const emptyInput = !input.trim();
  const primaryLabel = emptyInput
    ? liveActive
      ? t('bar.button.interrupt')
      : t('bar.button.startSession', { shortcut: toggleShortcut })
    : t('bar.button.send');
  const showLiveBlock =
    liveActive && Boolean(liveTranscript || liveReply || liveToolStatus || liveApproval);

  return (
    <div
      ref={stageRef}
      className={`orb-stage anchor-${anchor}`}
      data-state={visualState}
      onKeyDown={handleKeyDown}
    >
      {panelVisible && (
        <section
          className={`orb-panel${panelPhase === 'closing' ? ' closing' : ''}`}
          aria-label={t('bar.aria.ask')}
        >
          <div className="orb-panel-head">
            <span className="orb-panel-dot" />
            <span className="orb-panel-state">{panelStateText}</span>
            <span className="orb-panel-meta">{identityText}</span>
          </div>

          <form className="orb-input-row" onSubmit={(event) => void handleSubmit(event)}>
            <input
              ref={inputRef}
              className="orb-input"
              value={input}
              onChange={(event) => {
                setInput(event.target.value);
                setLocalError(null);
              }}
              placeholder={placeholder}
              spellCheck={false}
              autoComplete="off"
              aria-label={t('bar.aria.ask')}
              disabled={offline || submitting}
            />
            <button
              type={emptyInput ? 'button' : 'submit'}
              className="orb-send"
              title={primaryLabel}
              aria-label={primaryLabel}
              disabled={offline || submitting}
              onClick={emptyInput ? () => void startVoice() : undefined}
            >
              {!emptyInput ? (
                <ArrowUpIcon />
              ) : liveState === 'listening' || liveState === 'ready' ? (
                <span className="orb-wave-mini" aria-hidden="true">
                  <i />
                  <i />
                  <i />
                  <i />
                  <i />
                </span>
              ) : (
                <MicIcon />
              )}
            </button>
          </form>

          {showLiveBlock && (
            <div className="orb-live">
              {liveTranscript && (
                <div className="orb-live-row">
                  <span className="orb-live-role">{t('bar.role.you')}</span>
                  <span className="orb-live-text">{liveTranscript}</span>
                </div>
              )}
              {liveReply && (
                <div className="orb-live-row">
                  <span className="orb-live-role">{t('bar.role.dive')}</span>
                  <span className="orb-live-text">{liveReply}</span>
                </div>
              )}
              {liveToolStatus && !liveApproval && (
                <div className="orb-live-row">
                  <span className="orb-live-role">{t('bar.role.tool')}</span>
                  <span className="orb-live-text">{liveToolStatus}</span>
                </div>
              )}
              {liveApproval && (
                <div className="orb-approval">
                  <div className="orb-approval-head">
                    <span className="orb-panel-dot" />
                    <span className="orb-approval-title">
                      {t('bar.approval.title', { name: liveApproval.name })}
                    </span>
                  </div>
                  {liveApproval.reason && (
                    <div className="orb-approval-reason">{liveApproval.reason}</div>
                  )}
                  <div className="orb-approval-voice">{t('bar.approval.voiceHint')}</div>
                  <div className="orb-approval-actions">
                    <button
                      type="button"
                      className="orb-deny"
                      disabled={confirmingLiveApproval}
                      onClick={() => void handleLiveApproval(false)}
                    >
                      {t('bar.approval.deny')}
                    </button>
                    <button
                      type="button"
                      className="orb-allow"
                      disabled={confirmingLiveApproval}
                      onClick={() => void handleLiveApproval(true)}
                    >
                      {confirmingLiveApproval
                        ? t('bar.approval.confirming')
                        : t('bar.approval.allow')}
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}

          {localError && (
            <div className="orb-error" role="alert">
              {localError}
            </div>
          )}

          <div className="orb-panel-foot">
            <button
              type="button"
              className="orb-tool-btn"
              title={t('bar.button.history')}
              aria-label={t('bar.button.history')}
              disabled={offline || submitting}
              onClick={() => openConsole('history')}
            >
              <HistoryIcon />
            </button>
            <button
              type="button"
              className="orb-tool-btn"
              title={t('bar.button.settings')}
              aria-label={t('bar.button.settings')}
              disabled={offline || submitting}
              onClick={() => openConsole('settings')}
            >
              <SettingsIcon />
            </button>
            <span className="orb-foot-spacer" />
            {liveActive && (
              <>
                <button
                  type="button"
                  className="orb-link-btn"
                  data-bar-control="true"
                  title={t('bar.link.interruptHint')}
                  disabled={offline}
                  onClick={() => void interruptLive()}
                >
                  {t('bar.link.interrupt')}
                </button>
                <button
                  type="button"
                  className="orb-stop-pill"
                  data-bar-control="true"
                  title={t('bar.button.stopSession', { shortcut: toggleShortcut })}
                  aria-label={t('bar.button.stopSession', { shortcut: toggleShortcut })}
                  onClick={() => void stopLive()}
                >
                  <StopIcon />
                  <span>{t('bar.button.stop')}</span>
                </button>
              </>
            )}
          </div>

          <div className="orb-panel-hint">
            <kbd>{toggleShortcut}</kbd> {t('bar.orb.shortcutHint')}
          </div>
        </section>
      )}

      <div className="orb-dock">
        {!panelVisible && (
          <div className={`orb-chip${chipSub ? ' has-sub' : ''}`}>
            <span className="chip-dot" />
            <span className="chip-main">
              <span className="chip-title">
                <b>Dive</b>
                <span>{chipStateText}</span>
              </span>
              {chipSub && <span className="chip-sub">{chipSub}</span>}
            </span>
          </div>
        )}
        <button
          type="button"
          className="orb"
          title={t('bar.orb.title')}
          aria-label={t('bar.orb.aria')}
          onPointerDown={handleOrbPointerDown}
          onPointerMove={handleOrbPointerMove}
          onPointerUp={finishOrbPointer}
          onPointerCancel={finishOrbPointer}
          onLostPointerCapture={finishOrbPointer}
          onClick={handleOrbClick}
        >
          <span className="orb-body">
            <span className="orb-mark">
              <OrbGlyph state={visualState} />
            </span>
          </span>
          {visualState === 'approval' && (
            <span className="orb-badge" aria-hidden="true">
              !
            </span>
          )}
        </button>
      </div>
    </div>
  );
}
