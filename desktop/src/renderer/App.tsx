import { useEffect, useMemo, useRef, useState } from 'react';
import type {
  ConfigView,
  ModelCheckResult,
  RunEvent,
  SidecarState,
  SidecarStatus,
  VoiceState,
} from '../shared/rpc';
import type { SettingsSnapshot } from '../shared/settings';
import { buildRunProgress } from '../shared/runModel';
import type { RunStep, StepFrame } from '../shared/runModel';
import EventBody from './EventBody';
import HistoryModal from './HistoryModal';
import RunSteps from './RunSteps';
import SettingsModal from './SettingsModal';

interface TimelineEntry {
  id: number;
  event: RunEvent;
  time: string;
  receivedAt: number;
}

function previewFrameForStep(
  steps: RunStep[],
  selectedStepId: string | null,
  frames: StepFrame[],
): { frame: StepFrame | null; fromPrevious: boolean } {
  const index = steps.findIndex((step) => step.id === selectedStepId);
  if (index >= 0) {
    if (steps[index].frame?.path) {
      return { frame: steps[index].frame ?? null, fromPrevious: false };
    }
    for (let i = index - 1; i >= 0; i -= 1) {
      const candidate = steps[i];
      if (candidate?.frame?.path) {
        return { frame: candidate.frame ?? null, fromPrevious: true };
      }
    }
    return { frame: null, fromPrevious: false };
  }
  if (frames.length > 0) {
    return { frame: frames[frames.length - 1], fromPrevious: false };
  }
  return { frame: null, fromPrevious: false };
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
  const [taskPrompt, setTaskPrompt] = useState('');
  const [selectedStepId, setSelectedStepId] = useState<string | null>(null);
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [rawEventsOpen, setRawEventsOpen] = useState(false);
  const [approvals, setApprovals] = useState<Record<string, RunEvent>>({});
  const [confirming, setConfirming] = useState<Record<string, boolean>>({});
  const [latestFramePath, setLatestFramePath] = useState<string | null>(null);
  const [frameMeta, setFrameMeta] = useState<RunEvent | null>(null);
  const [frameUrls, setFrameUrls] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const [voiceState, setVoiceState] = useState<VoiceState>('idle');
  const [modelCheck, setModelCheck] = useState<ModelCheckResult | null>(null);
  const [checkingModel, setCheckingModel] = useState(false);
  const [settingsSnapshot, setSettingsSnapshot] = useState<SettingsSnapshot | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const nextEntryId = useRef(1);
  const timelineEndRef = useRef<HTMLDivElement | null>(null);
  const followActiveStepRef = useRef(true);

  const isRunning =
    RUNNING_STATES.includes(taskState) || (activeTaskId !== null && taskState === 'idle');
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
      {
        id: nextEntryId.current++,
        event,
        time: new Date().toLocaleTimeString(),
        receivedAt: Date.now(),
      },
    ]);

    switch (event.type) {
      case 'state':
        if (event.state) {
          setTaskState(event.state);
        }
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
    const offTask = window.dive.onConsoleTask((task) => {
      if (!mounted) {
        return;
      }
      followActiveStepRef.current = true;
      setTaskPrompt(task.text);
      setActiveTaskId(task.taskId);
      setTimeline((previous) => previous.filter((entry) => entry.event.taskId === task.taskId));
      setApprovals({});
      setFrameUrls({});
      setLatestFramePath(null);
      setFrameMeta(null);
      setTaskState('idle');
      setSelectedStepId(null);
      setExpandedSteps({});
      setRawEventsOpen(false);
      setError(null);
    });
    const offNavigate = window.dive.onConsoleNavigate((section) => {
      if (!mounted) {
        return;
      }
      if (section === 'settings') {
        setHistoryOpen(false);
        setSettingsOpen(true);
        window.dive
          .getSettings()
          .then((value) => {
            if (mounted) {
              setSettingsSnapshot(value);
            }
          })
          .catch(() => {
            // keep previous snapshot
          });
      } else if (section === 'history') {
        setSettingsOpen(false);
        setHistoryOpen(true);
      } else {
        setSettingsOpen(false);
        setHistoryOpen(false);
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
      offNavigate();
      offTask();
    };
  }, []);

  useEffect(() => {
    const offVoice = window.dive.onVoiceEvent((event) => {
      if (event.type === 'voice_state' && event.state) {
        setVoiceState(event.state);
      }
    });
    return offVoice;
  }, []);

  useEffect(() => {
    if (!sidecarAlive) {
      setModelCheck(null);
      setVoiceState('idle');
    }
  }, [sidecarAlive]);

  useEffect(() => {
    timelineEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [timeline.length]);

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
    setTaskPrompt('');
    setSelectedStepId(null);
    setExpandedSteps({});
    setRawEventsOpen(false);
    setApprovals({});
    setLatestFramePath(null);
    setFrameMeta(null);
    setFrameUrls({});
    setTaskState('idle');
    setActiveTaskId(null);
    setModelCheck(null);
    followActiveStepRef.current = true;
    refreshConfig();
  }

  function handleSelectStep(stepId: string) {
    followActiveStepRef.current = false;
    setSelectedStepId(stepId);
  }

  function handleToggleStep(stepId: string) {
    setExpandedSteps((previous) => ({
      ...previous,
      [stepId]: !previous[stepId],
    }));
  }

  const runRecords = useMemo(
    () => timeline.map((entry) => ({ event: entry.event, receivedAt: entry.receivedAt })),
    [timeline],
  );
  const runProgress = useMemo(
    () => buildRunProgress(runRecords, taskPrompt),
    [runRecords, taskPrompt],
  );

  useEffect(() => {
    if (!followActiveStepRef.current) {
      return;
    }
    const preferred =
      runProgress.currentStep ?? runProgress.steps[runProgress.steps.length - 1];
    if (preferred && preferred.id !== selectedStepId) {
      setSelectedStepId(preferred.id);
    }
  }, [runProgress.currentStep?.id, runProgress.steps.length, selectedStepId]);

  const selectedStep =
    runProgress.steps.find((step) => step.id === selectedStepId) ?? null;
  const preview = previewFrameForStep(
    runProgress.steps,
    selectedStepId,
    runProgress.frames,
  );
  const previewFrame = preview.frame;
  const previewFrameUrl = previewFrame ? frameUrls[previewFrame.path] : undefined;

  useEffect(() => {
    if (previewFrame?.path) {
      loadFrame(previewFrame.path);
    }
  }, [previewFrame?.path]);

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
          {error && <div className="error-banner">{error}</div>}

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

          <section className="panel steps-panel">
            <div className="panel-header">
              <span>Steps</span>
              <span className="panel-count">{runProgress.steps.length} steps</span>
            </div>
            {taskPrompt && <div className="task-prompt">{taskPrompt}</div>}
            <div className="steps-body">
              <RunSteps
                steps={runProgress.steps}
                selectedStepId={selectedStepId}
                onSelectStep={handleSelectStep}
                expandedSteps={expandedSteps}
                onToggleStep={handleToggleStep}
                emptyText="Submit a task to see readable steps."
              />
              {runProgress.notices.length > 0 && (
                <div className="step-notices">
                  {runProgress.notices.map((notice, index) => (
                    <div className={`step-notice notice-${notice.kind}`} key={`${notice.kind}-${index}`}>
                      {notice.text}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </section>

          <section className="panel raw-events-panel">
            <details
              className="raw-events"
              open={rawEventsOpen}
              onToggle={(event) => setRawEventsOpen(event.currentTarget.open)}
            >
              <summary className="raw-events-summary">
                <span>Raw events</span>
                <span className="panel-count">{timeline.length}</span>
              </summary>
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
            </details>
          </section>
        </section>

        <aside className="right-column">
          <section className="panel preview-panel">
            <div className="panel-header">
              <span>Step frame</span>
              <span className="panel-count">
                {previewFrame
                  ? `${previewFrame.frameId ?? 'frame'} · ${previewFrame.width ?? '?'}×${previewFrame.height ?? '?'}${preview.fromPrevious ? ' · previous' : ''}`
                  : 'none'}
              </span>
            </div>
            <div className="frame-preview">
              {previewFrameUrl ? (
                <img src={previewFrameUrl} alt="selected step observation frame" />
              ) : (
                <div className="empty-state">
                  {previewFrame
                    ? 'Loading frame…'
                    : selectedStep
                      ? 'This step did not capture a screen.'
                      : 'No observation frame yet.'}
                </div>
              )}
            </div>
          </section>

          <section className="panel plan-panel">
            <div className="panel-header">
              <span>Plan</span>
              <span className="panel-count">{runProgress.plan.length} steps</span>
            </div>
            {runProgress.plan.length === 0 ? (
              <div className="empty-state">The agent has not published a plan.</div>
            ) : (
              <ol className="plan-list">
                {runProgress.plan.map((item, index) => (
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
