import { useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent, PointerEvent as ReactPointerEvent } from 'react';
import type {
  ConfigView,
  ModelCheckResult,
  RunEvent,
  SidecarState,
  SidecarStatus,
  VoiceEvent,
  VoiceState,
} from '../shared/rpc';
import { VoiceController } from './voice/voiceController';
import { pttShortcutLabel } from '../shared/platform';
import type { VoiceControllerCallbacks } from './voice/voiceController';
import type { SettingsSnapshot } from '../shared/settings';
import EventBody from './EventBody';
import HistoryModal from './HistoryModal';
import SettingsModal from './SettingsModal';

interface TimelineEntry {
  id: number;
  event: RunEvent;
  time: string;
}

const RUNNING_STATES: SidecarState[] = ['planning', 'executing', 'reviewing'];

function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}

function modelCheckLabel(result: ModelCheckResult): string {
  if (!result.ok) {
    return result.detail ? `check failed · ${result.detail}` : 'check failed';
  }
  const parts = [result.available ? 'available' : 'unavailable'];
  if (result.vision === true) {
    parts.push('vision');
  } else if (result.vision === false) {
    parts.push('no vision');
  } else {
    parts.push('vision unknown');
  }
  parts.push(`${result.latencyMs}ms`);
  return parts.join(' · ');
}

export default function App() {
  const [sidecarAlive, setSidecarAlive] = useState(false);
  const [sidecarMessage, setSidecarMessage] = useState('starting sidecar…');
  const [config, setConfig] = useState<ConfigView | null>(null);
  const [taskState, setTaskState] = useState<SidecarState>('idle');
  const [activeTaskId, setActiveTaskId] = useState<string | null>(null);
  const [timeline, setTimeline] = useState<TimelineEntry[]>([]);
  const [plan, setPlan] = useState<string[]>([]);
  const [approvals, setApprovals] = useState<Record<string, RunEvent>>({});
  const [confirming, setConfirming] = useState<Record<string, boolean>>({});
  const [latestFramePath, setLatestFramePath] = useState<string | null>(null);
  const [frameMeta, setFrameMeta] = useState<RunEvent | null>(null);
  const [frameUrls, setFrameUrls] = useState<Record<string, string>>({});
  const [input, setInput] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [voiceState, setVoiceState] = useState<VoiceState>('idle');
  const [modelCheck, setModelCheck] = useState<ModelCheckResult | null>(null);
  const [checkingModel, setCheckingModel] = useState(false);
  const [settingsSnapshot, setSettingsSnapshot] = useState<SettingsSnapshot | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const nextEntryId = useRef(1);
  const timelineEndRef = useRef<HTMLDivElement | null>(null);
  const voiceRef = useRef<VoiceController | null>(null);
  const voiceStartRef = useRef<() => void>(() => undefined);
  const voiceCallbacksRef = useRef<VoiceControllerCallbacks>({
    onState: () => undefined,
    onTranscript: () => undefined,
    onError: () => undefined,
  });
  const isRunningRef = useRef(false);
  const submittingRef = useRef(false);
  const taskBusyRef = useRef(false);
  const sidecarAliveRef = useRef(false);
  const micHeldRef = useRef(false);
  const commandInputRef = useRef<HTMLInputElement | null>(null);
  const autoSubmitVoiceRef = useRef(true);

  const isRunning =
    RUNNING_STATES.includes(taskState) || (activeTaskId !== null && taskState === 'idle');
  isRunningRef.current = isRunning;
  sidecarAliveRef.current = sidecarAlive;
  autoSubmitVoiceRef.current = settingsSnapshot?.effective.autoSubmitVoice ?? true;
  const pendingApprovals = useMemo(() => Object.values(approvals), [approvals]);

  function loadFrame(framePath: string) {
    if (frameUrls[framePath]) {
      return;
    }
    window.dive
      .getFrameDataUrl(framePath)
      .then((url) => {
        if (url) {
          setFrameUrls((previous) => ({ ...previous, [framePath]: url }));
        }
      })
      .catch(() => {
        // Leave preview empty if the frame cannot be read.
      });
  }

  function refreshConfig() {
    window.dive
      .getConfig()
      .then((value) => setConfig(value))
      .catch(() => {
        // Sidecar may be restarting.
      });
  }

  function refreshSettings() {
    window.dive
      .getSettings()
      .then((value) => setSettingsSnapshot(value))
      .catch(() => {
        // Settings are optional until the main process is ready.
      });
  }

  function handleEvent(event: RunEvent) {
    setTimeline((previous) => [
      ...previous.slice(-199),
      { id: nextEntryId.current++, event, time: new Date().toLocaleTimeString() },
    ]);

    switch (event.type) {
      case 'state':
        if (event.state) {
          setTaskState(event.state);
        }
        break;
      case 'plan_updated':
        setPlan(event.items ?? []);
        break;
      case 'frame':
        if (event.path) {
          setLatestFramePath(event.path);
          setFrameMeta(event);
          loadFrame(event.path);
        }
        break;
      case 'approval_request':
        if (event.requestId) {
          setApprovals((previous) => ({ ...previous, [event.requestId as string]: event }));
        }
        break;
      case 'approval_resolved':
        if (event.requestId) {
          setApprovals((previous) => {
            const next = { ...previous };
            delete next[event.requestId as string];
            return next;
          });
        }
        break;
      case 'run_end':
        taskBusyRef.current = false;
        setApprovals({});
        setTaskState((previous) => {
          if (event.finishReason === 'done') {
            return 'done';
          }
          if (event.finishReason === 'stopped') {
            return 'stopped';
          }
          if (event.finishReason === 'error' || event.finishReason === 'failed' || event.finishReason === 'guard' || event.finishReason === 'timeout' || event.finishReason === 'max_steps') {
            return 'error';
          }
          return previous;
        });
        break;
      default:
        break;
    }
  }

  useEffect(() => {
    let mounted = true;
    const offEvent = window.dive.onEvent((event) => {
      if (mounted) {
        handleEvent(event);
      }
    });
    const applyStatus = (status: SidecarStatus) => {
      setSidecarAlive(status.alive);
      setSidecarMessage(
        status.alive
          ? status.pid
            ? `connected · pid ${status.pid}`
            : 'connected'
          : (status.message ?? 'sidecar disconnected'),
      );
      if (status.alive) {
        refreshConfig();
      }
    };
    const offStatus = window.dive.onStatus((status: SidecarStatus) => {
      if (mounted) {
        applyStatus(status);
      }
    });
    window.dive
      .getStatus()
      .then((status) => {
        if (mounted) {
          applyStatus(status);
        }
      })
      .catch(() => {
        // Live status events still update the indicator.
      });

    window.dive
      .ping()
      .then(() => {
        if (mounted) {
          setSidecarAlive(true);
          setSidecarMessage('connected');
        }
      })
      .catch(() => {
        // Status comes from the sidecar manager.
      });
    window.dive
      .getConfig()
      .then((value) => {
        if (mounted) {
          setConfig(value);
        }
      })
      .catch(() => {
        // Sidecar may still be starting.
      });
    window.dive
      .getSettings()
      .then((value) => {
        if (mounted) {
          setSettingsSnapshot(value);
        }
      })
      .catch(() => {
        // Settings are optional until the main process is ready.
      });

    return () => {
      mounted = false;
      offEvent();
      offStatus();
    };
  }, []);

  useEffect(() => {
    const controller = new VoiceController({
      onState: (state) => voiceCallbacksRef.current.onState(state),
      onTranscript: (text, event) => voiceCallbacksRef.current.onTranscript(text, event),
      onError: (message, code) => voiceCallbacksRef.current.onError(message, code),
    });
    voiceRef.current = controller;
    const offVoice = window.dive.onVoiceEvent((event) => controller.handleEvent(event));
    const offPtt = window.dive.onPttEvent((event) => {
      if (event.action === 'pressed') {
        voiceStartRef.current();
      } else if (event.action === 'released') {
        void controller.stop();
      } else if (event.action === 'stop') {
        void controller.cancel();
      }
    });
    return () => {
      offVoice();
      offPtt();
      controller.dispose();
      if (voiceRef.current === controller) {
        voiceRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (!sidecarAlive) {
      taskBusyRef.current = false;
      setModelCheck(null);
      void voiceRef.current?.cancel();
    }
  }, [sidecarAlive]);

  useEffect(() => {
    timelineEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [timeline.length]);

  async function submitTaskText(rawText: string): Promise<boolean> {
    const text = rawText.trim();
    if (!text) {
      return false;
    }
    if (isRunningRef.current || submittingRef.current || taskBusyRef.current) {
      setError('A task is already running');
      return false;
    }
    submittingRef.current = true;
    taskBusyRef.current = true;
    setSubmitting(true);
    setError(null);
    setTimeline([]);
    setPlan([]);
    setApprovals({});
    setFrameUrls({});
    setLatestFramePath(null);
    setFrameMeta(null);
    setTaskState('idle');
    setActiveTaskId(null);
    try {
      const result = await window.dive.submitTask(text);
      if (!result.accepted) {
        taskBusyRef.current = false;
        setError('task was not accepted');
        return false;
      }
      setActiveTaskId(result.taskId);
      setInput('');
      return true;
    } catch (err) {
      taskBusyRef.current = false;
      setError(errorMessage(err));
      setActiveTaskId(null);
      setTaskState('idle');
      return false;
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
    }
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!input.trim() || isRunning || submitting) {
      return;
    }
    await submitTaskText(input);
  }

  async function handleVoiceStart() {
    if (!sidecarAliveRef.current) {
      setError('Sidecar is not available');
      return;
    }
    if (taskBusyRef.current || isRunningRef.current || submittingRef.current) {
      setError('A task is already running');
      return;
    }
    setError(null);
    await voiceRef.current?.start();
  }
  voiceStartRef.current = () => {
    void handleVoiceStart();
  };
  voiceCallbacksRef.current = {
    onState: (state) => setVoiceState(state),
    onTranscript: (text) => {
      const trimmed = text.trim();
      if (!trimmed) {
        return;
      }
      setInput(trimmed);
      setError(null);
      if (!autoSubmitVoiceRef.current) {
        commandInputRef.current?.focus();
        return;
      }
      if (taskBusyRef.current || isRunningRef.current || submittingRef.current) {
        setError('A task is already running; the transcript is in the command bar.');
        return;
      }
      void submitTaskText(trimmed);
    },
    onError: (message) => setError(message),
  };

  function handleMicPointerDown(e: ReactPointerEvent<HTMLButtonElement>) {
    if (e.button !== 0 || voiceState !== 'idle') {
      return;
    }
    e.preventDefault();
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // synthetic pointer events may not have an active pointer id
    }
    micHeldRef.current = true;
    voiceStartRef.current();
  }

  function handleMicPointerUp(e: ReactPointerEvent<HTMLButtonElement>) {
    try {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) {
        e.currentTarget.releasePointerCapture(e.pointerId);
      }
    } catch {
      // ignore
    }
    if (!micHeldRef.current) {
      return;
    }
    micHeldRef.current = false;
    void voiceRef.current?.stop();
  }

  function handleMicPointerCancel() {
    if (!micHeldRef.current) {
      return;
    }
    micHeldRef.current = false;
    void voiceRef.current?.cancel();
  }

  async function handleStop() {
    setError(null);
    try {
      await window.dive.stopTask();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function handleCheckModel() {
    if (!sidecarAlive || checkingModel) {
      return;
    }
    setCheckingModel(true);
    setError(null);
    try {
      setModelCheck(await window.dive.checkModel());
    } catch (err) {
      setModelCheck(null);
      setError(errorMessage(err));
    } finally {
      setCheckingModel(false);
    }
  }

  async function handleConfirm(requestId: string, allow: boolean) {
    setConfirming((previous) => ({ ...previous, [requestId]: true }));
    setError(null);
    try {
      await window.dive.confirm(requestId, allow);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setConfirming((previous) => {
        const next = { ...previous };
        delete next[requestId];
        return next;
      });
    }
  }

  async function openSettings() {
    setSettingsOpen(true);
    try {
      setSettingsSnapshot(await window.dive.getSettings());
    } catch {
      // keep previous snapshot
    }
  }

  function handleSettingsSaved(snapshot: SettingsSnapshot) {
    setSettingsSnapshot(snapshot);
    setSettingsOpen(false);
    setError(null);
    setTimeline([]);
    setPlan([]);
    setApprovals({});
    setLatestFramePath(null);
    setFrameMeta(null);
    setFrameUrls({});
    setTaskState('idle');
    setActiveTaskId(null);
    setModelCheck(null);
    taskBusyRef.current = false;
    refreshConfig();
  }

  const latestFrameUrl = latestFramePath ? frameUrls[latestFramePath] : undefined;
  const pttShortcut = pttShortcutLabel(window.dive.platform);

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <div className="brand-mark">↗</div>
          <div>
            <div className="brand-title">iCode Dive</div>
            <div className="brand-subtitle">computer-use runtime</div>
          </div>
        </div>
        <div className="topbar-right">
          <button type="button" className="small-button" onClick={() => setHistoryOpen(true)}>
            History
          </button>
          <button type="button" className="small-button" onClick={() => void openSettings()}>
            Settings
          </button>
          {voiceState !== 'idle' && (
            <span className={`voice-pill voice-${voiceState}`}>
              {voiceState === 'processing' ? 'transcribing' : 'listening'}
            </span>
          )}
          <span className={`status-pill state-${taskState}`}>{taskState}</span>
          <span className={`sidecar-pill ${sidecarAlive ? 'alive' : 'dead'}`}>
            <span className="dot" />
            {sidecarMessage}
          </span>
        </div>
      </header>

      <main className="main-grid">
        <section className="left-column">
          <form className="command-card" onSubmit={handleSubmit}>
            <div className="command-row">
              <input
                ref={commandInputRef}
                className="command-input"
                value={input}
                onChange={(e) => setInput(e.target.value)}
                placeholder="Tell iCode Dive what to do on your desktop…"
                disabled={!sidecarAlive || isRunning}
                autoFocus
              />
              <button
                className={`mic-button ${voiceState !== 'idle' ? `voice-${voiceState}` : ''}`}
                type="button"
                title={pttShortcut ? `Hold to talk (${pttShortcut})` : 'Hold to talk'}
                disabled={!sidecarAlive || isRunning || submitting || voiceState === 'processing'}
                onPointerDown={handleMicPointerDown}
                onPointerUp={handleMicPointerUp}
                onPointerCancel={handleMicPointerCancel}
              >
                {voiceState === 'processing'
                  ? 'Transcribing…'
                  : voiceState === 'listening'
                    ? '● Listening…'
                    : 'Hold to talk'}
              </button>
              <button
                className="primary-button"
                type="submit"
                disabled={!sidecarAlive || isRunning || submitting || !input.trim()}
              >
                {submitting ? 'Sending…' : 'Run'}
              </button>
              <button
                className="stop-button"
                type="button"
                onClick={handleStop}
                disabled={!sidecarAlive || !isRunning}
              >
                Stop
              </button>
            </div>
            <div className="command-meta">
              {config ? (
                <>
                  <span>model: {config.model}</span>
                  <span>mode: {config.mode}</span>
                  <span>policy: {config.policy ?? 'review'}</span>
                  <span>bridge: {config.bridge ?? 'auto'}</span>
                  <span>
                    stt: {config.sttProvider ?? 'mock'}
                    {config.sttModel ? ` / ${config.sttModel}` : ''}
                  </span>
                </>
              ) : (
                <span>waiting for sidecar config…</span>
              )}
            </div>
            {error && <div className="error-banner">{error}</div>}
            {!sidecarAlive && (
              <div className="error-banner">
                {sidecarMessage}. Ensure the sidecar binary exists at sidecar/bin/icode-dive-sidecar.exe.
              </div>
            )}
          </form>

          {pendingApprovals.length > 0 && (
            <section className="approval-stack">
              {pendingApprovals.map((approval) => (
                <div className="approval-card" key={approval.requestId}>
                  <div className="approval-header">
                    <span className="approval-badge">Review required</span>
                    <span className="ev-tool-name">{approval.name}</span>
                  </div>
                  {approval.reason && <div className="approval-reason">{approval.reason}</div>}
                  <pre className="approval-input">{JSON.stringify(approval.input ?? {}, null, 2)}</pre>
                  <div className="approval-actions">
                    <button
                      className="primary-button"
                      disabled={Boolean(confirming[approval.requestId ?? ''])}
                      onClick={() => approval.requestId && handleConfirm(approval.requestId, true)}
                    >
                      Allow
                    </button>
                    <button
                      className="stop-button"
                      disabled={Boolean(confirming[approval.requestId ?? ''])}
                      onClick={() => approval.requestId && handleConfirm(approval.requestId, false)}
                    >
                      Deny
                    </button>
                  </div>
                </div>
              ))}
            </section>
          )}

          <section className="panel timeline-panel">
            <div className="panel-header">
              <span>Timeline</span>
              <span className="panel-count">{timeline.length} events</span>
            </div>
            <div className="timeline">
              {timeline.length === 0 && (
                <div className="empty-state">
                  Submit a task to watch the harness plan, observe, act, and review.
                </div>
              )}
              {timeline.map((entry) => (
                <div className={`event-row event-${entry.event.type}`} key={entry.id}>
                  <div className="event-time">{entry.time}</div>
                  <div className="event-type">{entry.event.type}</div>
                  <div className="event-body">
                    <EventBody event={entry.event} />
                  </div>
                </div>
              ))}
              <div ref={timelineEndRef} />
            </div>
          </section>
        </section>

        <aside className="right-column">
          <section className="panel preview-panel">
            <div className="panel-header">
              <span>Latest frame</span>
              <span className="panel-count">
                {frameMeta?.frameId ? `${frameMeta.frameId} · ${frameMeta.width ?? '?'}×${frameMeta.height ?? '?'}` : 'none'}
              </span>
            </div>
            <div className="frame-preview">
              {latestFrameUrl ? (
                <img src={latestFrameUrl} alt="latest observation frame" />
              ) : (
                <div className="empty-state">
                  {latestFramePath ? 'Loading frame…' : 'No observation frame yet.'}
                </div>
              )}
            </div>
          </section>

          <section className="panel plan-panel">
            <div className="panel-header">
              <span>Plan</span>
              <span className="panel-count">{plan.length} steps</span>
            </div>
            {plan.length === 0 ? (
              <div className="empty-state">The agent has not published a plan.</div>
            ) : (
              <ol className="plan-list">
                {plan.map((item, index) => (
                  <li key={`${index}-${item}`}>{item}</li>
                ))}
              </ol>
            )}
          </section>

          <section className="panel info-panel">
            <div className="panel-header">
              <span>Runtime</span>
            </div>
            <div className="info-grid">
              <span>task</span>
              <span className="ev-mono">{activeTaskId ?? '—'}</span>
              <span>state</span>
              <span className="ev-mono">{taskState}</span>
              <span>voice</span>
              <span className="ev-mono">{voiceState}</span>
              <span>sidecar</span>
              <span className="ev-mono">{sidecarAlive ? 'online' : 'offline'}</span>
              <span>version</span>
              <span className="ev-mono">{config?.version ?? '—'}</span>
              <span>model</span>
              <span className="model-check-row">
                <button
                  type="button"
                  className="small-button"
                  onClick={handleCheckModel}
                  disabled={!sidecarAlive || checkingModel}
                >
                  {checkingModel ? 'Checking…' : 'Check model'}
                </button>
                {modelCheck && (
                  <span
                    className={`model-check-result ${modelCheck.ok && modelCheck.available ? 'ok' : 'fail'}`}
                    title={modelCheck.detail ?? ''}
                  >
                    {modelCheckLabel(modelCheck)}
                  </span>
                )}
              </span>
            </div>
          </section>
        </aside>
      </main>
      <SettingsModal
        open={settingsOpen}
        snapshot={settingsSnapshot}
        platform={window.dive.platform}
        sidecarAlive={sidecarAlive}
        running={isRunning}
        voiceBusy={voiceState !== 'idle'}
        onClose={() => setSettingsOpen(false)}
        onSaved={handleSettingsSaved}
      />
      <HistoryModal open={historyOpen} onClose={() => setHistoryOpen(false)} />
    </div>
  );
}
