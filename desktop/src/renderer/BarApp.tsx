import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { FormEvent, KeyboardEvent as ReactKeyboardEvent } from 'react';
import type { BarState, ConsoleSection } from '../shared/bar';
import type { LiveEvent, LiveState } from '../shared/rpc';
import { LiveController } from './live/liveController';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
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

function liveStateLabel(state: LiveState): string {
  switch (state) {
    case 'connecting':
      return 'Connecting…';
    case 'ready':
      return 'Realtime ready';
    case 'thinking':
      return 'Thinking…';
    case 'acting':
      return 'Using tools…';
    case 'speaking':
      return 'Speaking…';
    case 'closing':
      return 'Closing…';
    default:
      return 'Listening…';
  }
}

export default function BarApp() {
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

  const liveRef = useRef<LiveController | null>(null);
  const liveStateRef = useRef<LiveState>('idle');
  const liveInputRef = useRef('');
  const inputRef = useRef<HTMLInputElement | null>(null);
  const shellRef = useRef<HTMLDivElement | null>(null);

  const liveActive = liveState !== 'idle' && liveState !== 'closed';
  liveStateRef.current = liveState;

  function focusInput(): void {
    requestAnimationFrame(() => {
      inputRef.current?.focus();
    });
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
    });
    liveRef.current = controller;

    const offState = window.diveBar.onState((next) => setBarState(next));
    const offFocus = window.diveBar.onFocusInput(() => focusInput());
    const offLive = window.dive.onLiveEvent((event) => controller.handleEvent(event));
    void window.diveBar
      .getState()
      .then((initial) => setBarState(initial))
      .catch(() => undefined);

    return () => {
      offState();
      offFocus();
      offLive();
      controller.dispose();
      if (liveRef.current === controller) {
        liveRef.current = null;
      }
    };
  }, []);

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

  async function ensureSession(captureAudio = true): Promise<boolean> {
    if (!barState?.sidecarAlive) {
      setLocalError('Runtime is offline');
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
        setLocalError('Open Settings → Model to connect a realtime provider first');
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
        { captureAudio },
      );
      return true;
    } catch (error) {
      setLocalError(errorMessage(error));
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
      setLocalError(event.message || event.error || 'Realtime session failed');
    }
  }

  function openConsole(section: ConsoleSection) {
    window.diveBar.openConsole(section);
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.key !== 'Escape') {
      return;
    }
    if (liveActive) {
      event.preventDefault();
      void stopLive();
    }
  }

  const phase = !barState?.sidecarAlive
    ? 'offline'
    : liveApproval
      ? 'reviewing'
      : liveActive
        ? liveState === 'listening' || liveState === 'ready'
          ? 'listening'
          : 'working'
        : 'idle';
  const identityBits = [barState?.identity.model, barState?.identity.policy].filter(
    (value): value is string => Boolean(value),
  );
  const identityText = identityBits.length > 0 ? identityBits.join(' · ') : 'Realtime harness';

  return (
    <div className="bar-stage" ref={shellRef}>
      <div className={`bar-card phase-${phase}`} onKeyDown={handleKeyDown}>
        <form className="bar-composer" onSubmit={(event) => void handleSubmit(event)}>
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
            placeholder={
              !barState?.sidecarAlive
                ? barState?.sidecarMessage || 'Starting runtime…'
                : liveActive
                  ? 'Type to iCode Dive…'
                  : 'Ask iCode Dive — type or press the mic'
            }
            autoFocus
            spellCheck={false}
            autoComplete="off"
            aria-label="Ask iCode Dive"
            disabled={!barState?.sidecarAlive || submitting}
          />
          <button
            type="button"
            className="bar-icon-button"
            title="History"
            aria-label="History"
            disabled={!barState?.sidecarAlive || submitting}
            onClick={() => openConsole('history')}
          >
            <HistoryIcon />
          </button>
          <button
            type="button"
            className="bar-icon-button"
            title="Settings"
            aria-label="Settings"
            disabled={!barState?.sidecarAlive || submitting}
            onClick={() => openConsole('settings')}
          >
            <SettingsIcon />
          </button>
          <button
            type={input.trim() ? 'submit' : 'button'}
            className={`bar-go ${liveState === 'listening' ? 'is-listening' : ''}`}
            title={
              input.trim()
                ? 'Send to iCode Dive'
                : liveActive
                  ? 'Interrupt response'
                  : 'Start realtime session'
            }
            aria-label={
              input.trim()
                ? 'Send to iCode Dive'
                : liveActive
                  ? 'Interrupt response'
                  : 'Start realtime session'
            }
            disabled={!barState?.sidecarAlive || submitting || (liveState === 'connecting' && !input.trim())}
            onClick={input.trim() ? undefined : () => void startVoice()}
          >
            {input.trim() ? (
              <ArrowUpIcon />
            ) : liveState === 'listening' ? (
              <span className="bar-wave" aria-hidden="true">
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

        <div className="bar-identity">
          <span className="bar-identity-left">
            <span className={`bar-dot dot-${phase}`} />
            <span className="bar-identity-text">{identityText}</span>
          </span>
          <span className="bar-identity-right">
            {liveActive ? (
              <span className="bar-live-state">{liveStateLabel(liveState)}</span>
            ) : (
              <span className="bar-live-state">Realtime</span>
            )}
          </span>
        </div>

        {liveActive && (
          <div className="bar-live-panel">
            <div className="bar-status-row">
              <span
                className={`bar-dot dot-${
                  liveState === 'listening' || liveState === 'ready' ? 'listening' : 'working'
                }`}
              />
              <span className="bar-status-text">{liveStateLabel(liveState)}</span>
              <button
                type="button"
                className="bar-link"
                data-bar-control="true"
                disabled={!barState?.sidecarAlive}
                onClick={() => void interruptLive()}
              >
                Interrupt
              </button>
              <button
                type="button"
                className="bar-stop bar-stop-pill"
                data-bar-control="true"
                title="Stop session"
                aria-label="Stop session"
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
                    Approve action · {liveApproval.name}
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

        {localError && (
          <div className="bar-error" role="alert">
            {localError}
          </div>
        )}
      </div>
    </div>
  );
}
