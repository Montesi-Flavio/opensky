import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type {
  FormEvent,
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
} from 'react';
import type { BarPhase, BarState, ConsoleSection } from '../shared/bar';
import type { LiveEvent, LiveState, VoiceState } from '../shared/rpc';
import { VoiceController } from './voice/voiceController';
import { LiveController } from './live/liveController';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function phaseOf(state: BarState | null, voiceState: VoiceState): BarPhase {
  if (!state || !state.sidecarAlive) {
    return 'offline';
  }
  if (voiceState === 'listening') {
    return 'listening';
  }
  if (voiceState === 'processing') {
    return 'transcribing';
  }
  return state.phase;
}

function formatDuration(ms?: number): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) {
    return '';
  }
  if (ms < 60_000) {
    return `${(ms / 1000).toFixed(1)}s`;
  }
  const totalSeconds = Math.floor(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function formatElapsed(ms: number): string {
  const totalSeconds = Math.max(0, Math.floor(ms / 1000));
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function sidecarLabel(message?: string): string {
  const normalized = (message ?? '').toLowerCase();
  if (normalized.includes('restarting')) {
    return 'Restarting runtime…';
  }
  if (normalized.includes('starting')) {
    return 'Starting runtime…';
  }
  return `Runtime offline · ${message || 'sidecar unavailable'}`;
}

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

export default function BarApp() {
  const [state, setState] = useState<BarState | null>(null);
  const [voiceState, setVoiceState] = useState<VoiceState>('idle');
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
  const [confirmingApproval, setConfirmingApproval] = useState(false);
  const [localError, setLocalError] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());

  const stateRef = useRef<BarState | null>(null);
  const phaseRef = useRef<BarPhase>('offline');
  const voiceRef = useRef<VoiceController | null>(null);
  const liveRef = useRef<LiveController | null>(null);
  const liveStateRef = useRef<LiveState>('idle');
  const liveInputRef = useRef('');
  const inputRef = useRef<HTMLInputElement | null>(null);
  const shellRef = useRef<HTMLDivElement | null>(null);
  const micHeldRef = useRef(false);
  const submitLockRef = useRef(false);
  const focusInputOnIdleRef = useRef(false);

  const phase = phaseOf(state, voiceState);
  const liveActive = liveState !== 'idle' && liveState !== 'closed';
  stateRef.current = state;
  phaseRef.current = phase;
  liveStateRef.current = liveState;

  function focusInput(): void {
    requestAnimationFrame(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    });
  }

  async function submitTask(raw: string): Promise<boolean> {
    const text = raw.trim();
    if (!text) {
      return false;
    }
    const current = stateRef.current;
    if (!current || !current.sidecarAlive) {
      setLocalError('Runtime is offline');
      return false;
    }
    if (phaseRef.current === 'working' || phaseRef.current === 'reviewing') {
      setLocalError('A task is already running');
      return false;
    }
    if (submitLockRef.current) {
      return false;
    }
    submitLockRef.current = true;
    setSubmitting(true);
    setLocalError(null);
    try {
      const result = await window.dive.submitTask(text);
      if (!result.accepted) {
        setLocalError('Task was not accepted');
        return false;
      }
      setInput('');
      return true;
    } catch (error) {
      setLocalError(errorMessage(error));
      return false;
    } finally {
      submitLockRef.current = false;
      setSubmitting(false);
    }
  }

  async function startVoice(): Promise<void> {
    if (submitLockRef.current) {
      return;
    }
    if (liveStateRef.current !== 'idle' && liveStateRef.current !== 'closed') {
      return;
    }
    const current = stateRef.current;
    if (!current || !current.sidecarAlive) {
      setLocalError('Runtime is offline');
      return;
    }
    if (phaseRef.current === 'working' || phaseRef.current === 'reviewing') {
      setLocalError('A task is already running');
      return;
    }
    if (voiceRef.current?.currentState !== 'idle') {
      return;
    }
    setLocalError(null);
    await voiceRef.current?.start();
  }

  async function startLive(): Promise<void> {
    const current = stateRef.current;
    if (!current || !current.sidecarAlive) {
      setLocalError('Runtime is offline');
      return;
    }
    if (phaseRef.current === 'working' || phaseRef.current === 'reviewing') {
      setLocalError('A task is already running');
      return;
    }
    if (voiceRef.current && voiceRef.current.currentState !== 'idle') {
      return;
    }
    if (liveStateRef.current !== 'idle' && liveStateRef.current !== 'closed') {
      return;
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
        setLocalError('Configure Live mode in Settings first');
        return;
      }
      await liveRef.current?.start({
        provider,
        model: snapshot.settings.liveModel || undefined,
        region: snapshot.settings.liveRegion || undefined,
        workspaceId: snapshot.settings.liveWorkspaceId || undefined,
        outputAudio: false,
        video: {
          enabled: snapshot.settings.liveVideoEnabled,
          fps: snapshot.settings.liveFps,
        },
      });
    } catch (error) {
      setLocalError(errorMessage(error));
    }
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
      setLiveToolStatus(allow ? `Approved ${approval.name}` : `Denied ${approval.name}`);
    } catch (error) {
      setLocalError(errorMessage(error));
    } finally {
      setConfirmingLiveApproval(false);
    }
  }

  function handleLiveEvent(event: LiveEvent): void {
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
      const name = event.name || 'action';
      setLiveApproval({
        requestId: event.requestId,
        callId: event.callId,
        name,
        input: event.input,
        reason: event.reason,
      });
      setLiveToolStatus(`Approval needed · ${name}`);
      return;
    }
    if (event.type === 'tool_call') {
      setLiveToolStatus(`Running ${event.name || 'tool'}…`);
      return;
    }
    if (event.type === 'tool_result') {
      setLiveApproval((current) =>
        !current || !event.callId || current.callId === event.callId ? null : current,
      );
      setLiveToolStatus(`${event.name || 'Tool'} ${event.ok ? 'done' : 'failed'}`);
      return;
    }
    if (event.type === 'turn_end') {
      setLiveToolStatus(null);
      return;
    }
    if (event.type === 'closed') {
      setLiveApproval(null);
      setLiveToolStatus(null);
      return;
    }
    if (event.type === 'error') {
      setLocalError(event.message || event.error || 'Live session failed');
    }
  }

  function stopVoice(): void {
    if (voiceRef.current?.currentState === 'listening') {
      void voiceRef.current.stop();
    }
  }

  function cancelVoice(): void {
    void voiceRef.current?.cancel();
  }

  function handleTranscript(raw: string): void {
    const text = raw.trim();
    if (!text) {
      return;
    }
    setLocalError(null);
    setInput(text);
    const autoSubmit = stateRef.current?.autoSubmitVoice ?? true;
    if (!autoSubmit) {
      focusInputOnIdleRef.current = true;
      window.diveBar.focus();
      if (phaseRef.current === 'idle') {
        focusInputOnIdleRef.current = false;
        focusInput();
      }
      return;
    }
    if (phaseRef.current === 'working' || phaseRef.current === 'reviewing') {
      setLocalError('A task is already running; the transcript is in the command bar.');
      focusInputOnIdleRef.current = true;
      return;
    }
    void submitTask(text);
  }

  useEffect(() => {
    const controller = new VoiceController({
      onState: (next) => {
        setVoiceState(next);
        if (next === 'listening') {
          setLocalError(null);
        }
      },
      onTranscript: (text) => handleTranscript(text),
      onError: (message) => setLocalError(message),
    });
    voiceRef.current = controller;

    const liveController = new LiveController({
      onState: (next) => {
        setLiveState(next);
        if (next === 'listening') {
          setLocalError(null);
        }
        if (next === 'idle' || next === 'closed') {
          liveInputRef.current = '';
        }
      },
      onEvent: (event) => handleLiveEvent(event),
      onError: (message) => setLocalError(message),
    });
    liveRef.current = liveController;

    const offState = window.diveBar.onState((next) => setState(next));
    void window.diveBar
      .getState()
      .then((initial) => setState(initial))
      .catch(() => undefined);
    const offVoice = window.dive.onVoiceEvent((event) => controller.handleEvent(event));
    const offLive = window.dive.onLiveEvent((event) => liveController.handleEvent(event));
    const offPtt = window.dive.onPttEvent((event) => {
      if (event.action === 'pressed') {
        void startVoice();
      } else if (event.action === 'released') {
        stopVoice();
      } else if (event.action === 'stop') {
        cancelVoice();
      }
    });
    const offFocus = window.diveBar.onFocusInput(() => {
      focusInput();
    });

    void window.dive.ping().catch(() => undefined);

    return () => {
      offState();
      offVoice();
      offLive();
      offPtt();
      offFocus();
      controller.dispose();
      liveController.dispose();
      if (voiceRef.current === controller) {
        voiceRef.current = null;
      }
      if (liveRef.current === liveController) {
        liveRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (phase !== 'working') {
      window.diveBar.setClickThrough(false);
      return;
    }
    let interactive = false;
    const updateInteractive = (next: boolean) => {
      if (next === interactive) {
        return;
      }
      interactive = next;
      window.diveBar.setClickThrough(!next);
    };
    const onMouseMove = (event: MouseEvent) => {
      const target = document.elementFromPoint(event.clientX, event.clientY);
      const control = target instanceof Element && Boolean(target.closest('[data-bar-control]'));
      updateInteractive(control);
    };
    const onMouseLeave = () => updateInteractive(false);
    window.diveBar.setClickThrough(true);
    window.addEventListener('mousemove', onMouseMove, true);
    document.addEventListener('mouseleave', onMouseLeave);
    return () => {
      window.removeEventListener('mousemove', onMouseMove, true);
      document.removeEventListener('mouseleave', onMouseLeave);
      window.diveBar.setClickThrough(false);
    };
  }, [phase]);

  const approvalRequestId = state?.task.approval?.requestId ?? null;
  useEffect(() => {
    setConfirmingApproval(false);
    if (approvalRequestId) {
      setLocalError(null);
    }
  }, [approvalRequestId]);

  useEffect(() => {
    if (!state) {
      return;
    }
    if (state.voice.state === 'idle') {
      setVoiceState('idle');
    } else {
      setVoiceState(state.voice.state);
    }
  }, [state?.voice.state]);

  useEffect(() => {
    if (phase === 'idle' && focusInputOnIdleRef.current) {
      focusInputOnIdleRef.current = false;
      focusInput();
    }
  }, [phase]);

  useEffect(() => {
    if (phase !== 'working' && phase !== 'reviewing') {
      return;
    }
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 500);
    return () => window.clearInterval(timer);
  }, [phase]);

  useEffect(() => {
    if (state && !state.sidecarAlive) {
      focusInputOnIdleRef.current = false;
      if (voiceRef.current && voiceRef.current.currentState !== 'idle') {
        void voiceRef.current.cancel();
      }
      const liveState = liveStateRef.current;
      if (liveState !== 'idle' && liveState !== 'closed') {
        void liveRef.current?.stop();
      }
    }
  }, [state?.sidecarAlive]);

  useLayoutEffect(() => {
    const element = shellRef.current;
    if (!element) {
      return;
    }
    const report = () => {
      const height = Math.ceil(element.getBoundingClientRect().height);
      if (height > 0) {
        window.diveBar.resize(height);
      }
    };
    report();
    const observer = new ResizeObserver(report);
    observer.observe(element);
    window.addEventListener('resize', report);
    return () => {
      observer.disconnect();
      window.removeEventListener('resize', report);
    };
  }, []);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (!input.trim() || submitting) {
      return;
    }
    await submitTask(input);
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.key !== 'Escape') {
      return;
    }
    if (liveActive) {
      event.preventDefault();
      void stopLive();
      return;
    }
    if (phase === 'listening' || phase === 'transcribing') {
      event.preventDefault();
      cancelVoice();
      return;
    }
    if (phase === 'working' || phase === 'reviewing') {
      return;
    }
    if (input) {
      event.preventDefault();
      setInput('');
      setLocalError(null);
      return;
    }
    event.preventDefault();
    window.diveBar.hide();
  }

  function handlePrimaryPointerDown(event: ReactPointerEvent<HTMLButtonElement>) {
    if (event.button !== 0 || phase !== 'idle' || input.trim() || submitting) {
      return;
    }
    event.preventDefault();
    try {
      event.currentTarget.setPointerCapture(event.pointerId);
    } catch {
      // synthetic pointer events may not have an active pointer id
    }
    micHeldRef.current = true;
    void startVoice();
  }

  function handlePrimaryPointerUp(event: ReactPointerEvent<HTMLButtonElement>) {
    try {
      if (event.currentTarget.hasPointerCapture(event.pointerId)) {
        event.currentTarget.releasePointerCapture(event.pointerId);
      }
    } catch {
      // ignore
    }
    if (!micHeldRef.current) {
      return;
    }
    micHeldRef.current = false;
    stopVoice();
  }

  function handlePrimaryPointerCancel() {
    if (!micHeldRef.current) {
      return;
    }
    micHeldRef.current = false;
    cancelVoice();
  }

  async function handleStopTask() {
    setLocalError(null);
    try {
      await window.dive.stopTask();
    } catch (error) {
      setLocalError(errorMessage(error));
    }
  }

  async function handleApproval(allow: boolean) {
    const approval = stateRef.current?.task.approval;
    if (!approval || confirmingApproval) {
      return;
    }
    setConfirmingApproval(true);
    setLocalError(null);
    try {
      await window.dive.confirm(approval.requestId, allow);
    } catch (error) {
      setConfirmingApproval(false);
      setLocalError(errorMessage(error));
    }
  }

  function openConsole(section: ConsoleSection) {
    window.diveBar.openConsole(section);
  }

  const composerVisible =
    !liveActive && (phase === 'idle' || phase === 'listening' || phase === 'transcribing');
  const workingVisible = !liveActive && phase === 'working';
  const reviewingVisible = !liveActive && phase === 'reviewing';
  const resultVisible = !liveActive && (phase === 'done' || phase === 'stopped' || phase === 'error');
  const approval = state?.task.approval ?? null;
  const approvalAction =
    approval?.action || state?.task.approvalName || 'this action';
  const approvalReason =
    approval?.reason || 'Confirm this side-effect action before it runs.';
  const identityBits = [state?.identity.model, state?.identity.policy].filter(
    (value): value is string => Boolean(value),
  );
  const identityText = identityBits.length > 0 ? identityBits.join(' · ') : 'Runtime';
  const shortcutText = state?.identity.shortcut
    ? `Hold ${state.identity.shortcut}`
    : 'Push to talk';
  const inputPlaceholder =
    phase === 'listening'
      ? 'Listening… release to finish'
      : phase === 'transcribing'
        ? 'Transcribing…'
        : 'Ask iCode Dive to do something…';
  const elapsedMs =
    state?.task.startedAt !== undefined ? Math.max(0, now - state.task.startedAt) : 0;
  const resultLabel = phase === 'done' ? 'Done' : phase === 'stopped' ? 'Stopped' : 'Error';
  const resultDuration = formatDuration(state?.result?.durationMs);

  return (
    <div className="bar-stage" ref={shellRef}>
      <div className={`bar-card phase-${phase}`} onKeyDown={handleKeyDown}>
        {composerVisible && (
          <form className="bar-composer" onSubmit={handleSubmit}>
            <div className="bar-mark" aria-hidden="true">
              ↗
            </div>
            <input
              ref={inputRef}
              className="bar-input"
              value={input}
              onChange={(event) => {
                setInput(event.target.value);
                setLocalError(null);
              }}
              placeholder={inputPlaceholder}
              autoFocus
              spellCheck={false}
              autoComplete="off"
              aria-label="Ask iCode Dive"
              disabled={phase !== 'idle' || !state?.sidecarAlive}
            />
            <button
              type="button"
              className="bar-icon-button"
              title="History"
              aria-label="History"
              disabled={phase !== 'idle'}
              onClick={() => openConsole('history')}
            >
              <HistoryIcon />
            </button>
            <button
              type="button"
              className="bar-icon-button"
              title="Settings"
              aria-label="Settings"
              disabled={phase !== 'idle'}
              onClick={() => openConsole('settings')}
            >
              <SettingsIcon />
            </button>
            <button
              type={phase === 'idle' && input.trim() ? 'submit' : 'button'}
              className={`bar-go ${phase === 'listening' ? 'is-listening' : ''}`}
              title={
                phase === 'listening'
                  ? 'Listening'
                  : phase === 'transcribing'
                    ? 'Transcribing'
                    : input.trim()
                      ? 'Run command'
                      : state?.identity.shortcut
                        ? `Hold to talk (${state.identity.shortcut})`
                        : 'Hold to talk'
              }
              aria-label={
                phase === 'listening'
                  ? 'Listening'
                  : phase === 'transcribing'
                    ? 'Transcribing'
                    : input.trim()
                      ? 'Run command'
                      : 'Hold to talk'
              }
              disabled={phase === 'transcribing' || !state?.sidecarAlive || submitting}
              onPointerDown={handlePrimaryPointerDown}
              onPointerUp={handlePrimaryPointerUp}
              onPointerCancel={handlePrimaryPointerCancel}
            >
              {phase === 'listening' ? (
                <span className="bar-wave" aria-hidden="true">
                  <i />
                  <i />
                  <i />
                  <i />
                  <i />
                </span>
              ) : phase === 'transcribing' ? (
                <span className="bar-spinner" aria-hidden="true" />
              ) : input.trim() ? (
                <ArrowUpIcon />
              ) : (
                <MicIcon />
              )}
            </button>
            {(phase === 'listening' || phase === 'transcribing') && (
              <button
                type="button"
                className="bar-stop"
                title="Cancel voice"
                aria-label="Cancel voice"
                onClick={cancelVoice}
              >
                <StopIcon />
              </button>
            )}
          </form>
        )}

        {composerVisible && (
          <div className="bar-identity">
            <span className="bar-identity-left">
              <span className={`bar-dot dot-${phase}`} />
              <span className="bar-identity-text">{identityText}</span>
            </span>
            <span className="bar-identity-right">
              {phase === 'listening' ? (
                'Listening…'
              ) : phase === 'transcribing' ? (
                'Transcribing…'
              ) : (
                <>
                  <button
                    type="button"
                    className="bar-link"
                    data-bar-control="true"
                    title="Start Live mode"
                    disabled={!state?.sidecarAlive}
                    onClick={() => void startLive()}
                  >
                    Live
                  </button>
                  <span> · {shortcutText}</span>
                </>
              )}
            </span>
          </div>
        )}

        {liveActive && (
          <div className="bar-live-panel">
            <div className="bar-status-row">
              <span
                className={`bar-dot dot-${
                  liveState === 'listening' || liveState === 'ready' ? 'listening' : 'working'
                }`}
              />
              <span className="bar-status-text">
                {liveState === 'connecting'
                  ? 'Connecting Live…'
                  : liveState === 'ready'
                    ? 'Live ready…'
                    : liveState === 'thinking'
                      ? 'Thinking…'
                      : liveState === 'acting'
                        ? 'Acting…'
                        : liveState === 'speaking'
                          ? 'Speaking…'
                          : liveState === 'closing'
                            ? 'Closing…'
                            : 'Live · listening…'}
              </span>
              <button
                type="button"
                className="bar-link"
                data-bar-control="true"
                disabled={!state?.sidecarAlive}
                onClick={() => void interruptLive()}
              >
                Interrupt
              </button>
              <button
                type="button"
                className="bar-stop bar-stop-pill"
                data-bar-control="true"
                title="Stop Live"
                aria-label="Stop Live"
                onClick={() => void stopLive()}
              >
                <StopIcon />
                <span>Stop</span>
              </button>
            </div>
            {liveTranscript && (
              <div className="bar-live-line">
                <span className="bar-live-role">You</span>
                <span>{liveTranscript}</span>
              </div>
            )}
            {liveReply && (
              <div className="bar-live-line">
                <span className="bar-live-role">Dive</span>
                <span>{liveReply}</span>
              </div>
            )}
            {liveToolStatus && (
              <div className="bar-live-line">
                <span className="bar-live-role">Tool</span>
                <span>{liveToolStatus}</span>
              </div>
            )}
            {liveApproval && (
              <div className="bar-review bar-live-approval">
                <div className="bar-review-head">
                  <span className="bar-dot dot-reviewing" />
                  <span className="bar-review-title">
                    Approve live action · {liveApproval.name}
                  </span>
                </div>
                {liveApproval.reason && (
                  <div className="bar-review-reason">{liveApproval.reason}</div>
                )}
                <div className="bar-review-actions">
                  <button
                    type="button"
                    className="bar-review-deny"
                    data-bar-control="true"
                    disabled={confirmingLiveApproval}
                    onClick={() => void handleLiveApproval(false)}
                  >
                    Deny
                  </button>
                  <button
                    type="button"
                    className="bar-review-allow"
                    data-bar-control="true"
                    disabled={confirmingLiveApproval}
                    onClick={() => void handleLiveApproval(true)}
                  >
                    {confirmingLiveApproval ? 'Confirming…' : 'Allow'}
                  </button>
                </div>
              </div>
            )}
          </div>
        )}

        {workingVisible && (
          <div className="bar-status-row">
            <span className={`bar-dot dot-${phase}`} />
            <span className="bar-status-text">
              {`Working${state?.task.currentStep ? ` · ${state.task.currentStep}` : '…'}`}
            </span>
            <span className="bar-elapsed">{formatElapsed(elapsedMs)}</span>
            <button
              type="button"
              className="bar-link"
              data-bar-control="true"
              onClick={() => openConsole('task')}
            >
              Details
            </button>
            <button
              type="button"
              className="bar-stop bar-stop-pill"
              data-bar-control="true"
              title="Stop task"
              aria-label="Stop task"
              onClick={() => void handleStopTask()}
            >
              <StopIcon />
              <span>Stop</span>
            </button>
          </div>
        )}

        {reviewingVisible && (
          <div className="bar-review">
            <div className="bar-review-head">
              <span className="bar-dot dot-reviewing" />
              <span className="bar-review-title">Review required · {approvalAction}</span>
              <button
                type="button"
                className="bar-link"
                onClick={() => openConsole('task')}
              >
                Details
              </button>
            </div>
            <div className="bar-review-reason">{approvalReason}</div>
            <div className="bar-review-actions">
              <button
                type="button"
                className="bar-review-deny"
                disabled={confirmingApproval}
                onClick={() => void handleApproval(false)}
              >
                Deny
              </button>
              <button
                type="button"
                className="bar-review-allow"
                disabled={confirmingApproval}
                onClick={() => void handleApproval(true)}
              >
                {confirmingApproval ? 'Confirming…' : 'Allow'}
              </button>
            </div>
          </div>
        )}

        {phase === 'offline' && (
          <div className="bar-status-row">
            <span className="bar-dot dot-offline" />
            <span className="bar-status-text">{sidecarLabel(state?.sidecarMessage)}</span>
            <button
              type="button"
              className="bar-icon-button"
              title="Settings"
              aria-label="Settings"
              onClick={() => openConsole('settings')}
            >
              <SettingsIcon />
            </button>
          </div>
        )}

        {resultVisible && (
          <div className="bar-result-row">
            <span className={`bar-dot dot-${phase}`} />
            <span className="bar-result-label">{resultLabel}</span>
            {resultDuration && <span className="bar-result-duration">{resultDuration}</span>}
            {phase === 'error' && state?.result?.message && (
              <span className="bar-result-message" title={state.result.message}>
                {state.result.message}
              </span>
            )}
            <span className="bar-spacer" />
            <button type="button" className="bar-link" onClick={() => openConsole('task')}>
              View details
            </button>
            <button
              type="button"
              className="bar-icon-button"
              title="Dismiss"
              aria-label="Dismiss"
              onClick={() => window.diveBar.dismissResult()}
            >
              ×
            </button>
          </div>
        )}

        {localError && (
          <div className="bar-error" role="alert">
            {localError}
          </div>
        )}
      </div>
    </div>
  );
}
