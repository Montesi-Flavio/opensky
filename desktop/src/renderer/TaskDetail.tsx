import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { RunEvent } from '../shared/rpc';
import { buildEventsJsonl, buildTaskLog } from '../shared/taskLog';
import { buildRunProgress } from '../shared/runModel';
import type { RunStep, StepFrame } from '../shared/runModel';
import EventBody from './EventBody';
import RunSteps from './RunSteps';

export interface TaskDetailEvent {
  event: RunEvent;
  receivedAt?: number;
  timeLabel?: string;
}

export interface TaskDetailHeader {
  prompt: string;
  status: string;
  statusClass: string;
  duration?: string;
  startedAt?: string;
  runtime?: string;
  policy?: string;
  runId?: string;
  taskId?: string;
}

interface TaskDetailProps {
  taskKey: string;
  header: TaskDetailHeader;
  events: TaskDetailEvent[];
  savedRunId?: string | null;
  approvals?: ReactNode;
  liveNotice?: ReactNode;
  loading?: boolean;
  error?: string | null;
  emptyStepsText?: string;
  autoScrollRaw?: boolean;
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

function formatEventTime(event: RunEvent): string {
  if (!event.timestamp) {
    return '—';
  }
  const date = new Date(event.timestamp);
  if (Number.isNaN(date.getTime())) {
    return '—';
  }
  return date.toLocaleTimeString();
}

export default function TaskDetail({
  taskKey,
  header,
  events,
  savedRunId,
  approvals,
  liveNotice,
  loading = false,
  error,
  emptyStepsText = 'Submit a task to see readable steps.',
  autoScrollRaw = false,
}: TaskDetailProps) {
  const [selectedStepId, setSelectedStepId] = useState<string | null>(null);
  const [pinnedFramePath, setPinnedFramePath] = useState<string | null>(null);
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [rawEventsOpen, setRawEventsOpen] = useState(false);
  const [frameUrls, setFrameUrls] = useState<Record<string, string>>({});
  const [frameFailures, setFrameFailures] = useState<Record<string, boolean>>({});
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'error'>('idle');
  const [jsonlState, setJsonlState] = useState<'idle' | 'copied' | 'error'>('idle');
  const [actionError, setActionError] = useState<string | null>(null);

  const followStepRef = useRef(true);
  const copyTimerRef = useRef<number | null>(null);
  const jsonlTimerRef = useRef<number | null>(null);
  const rawListRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    followStepRef.current = true;
    setSelectedStepId(null);
    setPinnedFramePath(null);
    setExpandedSteps({});
    setRawEventsOpen(false);
    setFrameUrls({});
    setFrameFailures({});
    setCopyState('idle');
    setJsonlState('idle');
    setActionError(null);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
      copyTimerRef.current = null;
    }
    if (jsonlTimerRef.current !== null) {
      window.clearTimeout(jsonlTimerRef.current);
      jsonlTimerRef.current = null;
    }
  }, [taskKey]);

  useEffect(
    () => () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      if (jsonlTimerRef.current !== null) {
        window.clearTimeout(jsonlTimerRef.current);
      }
    },
    [],
  );

  const records = useMemo(
    () => events.map((item) => ({ event: item.event, receivedAt: item.receivedAt })),
    [events],
  );
  const progress = useMemo(
    () => buildRunProgress(records, header.prompt),
    [records, header.prompt],
  );

  useEffect(() => {
    if (!followStepRef.current) {
      return;
    }
    const preferred = progress.currentStep ?? progress.steps[progress.steps.length - 1];
    if (preferred && preferred.id !== selectedStepId) {
      setSelectedStepId(preferred.id);
    }
  }, [taskKey, progress.currentStep?.id, progress.steps.length, selectedStepId]);

  const selectedStep =
    progress.steps.find((step) => step.id === selectedStepId) ?? null;
  const fallbackPreview = previewFrameForStep(
    progress.steps,
    selectedStepId,
    progress.frames,
  );
  const pinnedFrame = pinnedFramePath
    ? progress.frames.find((frame) => frame.path === pinnedFramePath) ?? null
    : null;
  const previewFrame = pinnedFrame ?? fallbackPreview.frame;
  const previewFromPrevious = pinnedFrame ? false : fallbackPreview.fromPrevious;
  const previewFrameUrl = previewFrame ? frameUrls[previewFrame.path] : undefined;
  const previewFailed = previewFrame ? Boolean(frameFailures[previewFrame.path]) : false;

  useEffect(() => {
    const path = previewFrame?.path;
    if (!path || frameUrls[path] !== undefined || frameFailures[path]) {
      return;
    }
    let cancelled = false;
    window.dive
      .getFrameDataUrl(path)
      .then((url) => {
        if (cancelled) {
          return;
        }
        if (url) {
          setFrameUrls((previous) => ({ ...previous, [path]: url }));
        } else {
          setFrameFailures((previous) => ({ ...previous, [path]: true }));
        }
      })
      .catch(() => {
        if (!cancelled) {
          setFrameFailures((previous) => ({ ...previous, [path]: true }));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [previewFrame?.path, frameUrls, frameFailures]);

  useEffect(() => {
    if (!autoScrollRaw || !rawEventsOpen || !rawListRef.current) {
      return;
    }
    rawListRef.current.scrollTop = rawListRef.current.scrollHeight;
  }, [autoScrollRaw, rawEventsOpen, events.length]);

  function clearFollow() {
    followStepRef.current = false;
  }

  function handleSelectStep(stepId: string) {
    clearFollow();
    setPinnedFramePath(null);
    setSelectedStepId(stepId);
  }

  function handleToggleStep(stepId: string) {
    setExpandedSteps((previous) => ({
      ...previous,
      [stepId]: !previous[stepId],
    }));
  }

  function handleSelectFrame(path: string) {
    clearFollow();
    setPinnedFramePath(path);
    const step = progress.steps.find((candidate) => candidate.frame?.path === path);
    if (step) {
      setSelectedStepId(step.id);
    }
  }

  async function handleCopyLog() {
    try {
      const log = buildTaskLog({
        prompt: header.prompt,
        status: header.status,
        duration: header.duration,
        startedAt: header.startedAt,
        runtime: header.runtime,
        policy: header.policy,
        runId: header.runId,
        taskId: header.taskId,
        progress,
      });
      await window.dive.copyText(log);
      setActionError(null);
      setCopyState('copied');
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
      copyTimerRef.current = window.setTimeout(() => {
        copyTimerRef.current = null;
        setCopyState('idle');
      }, 1600);
    } catch (err) {
      setCopyState('error');
      setActionError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleCopyJsonl() {
    try {
      await window.dive.copyText(buildEventsJsonl(events.map((item) => item.event)));
      setActionError(null);
      setJsonlState('copied');
      if (jsonlTimerRef.current !== null) window.clearTimeout(jsonlTimerRef.current);
      jsonlTimerRef.current = window.setTimeout(() => {
        jsonlTimerRef.current = null;
        setJsonlState('idle');
      }, 1600);
    } catch (err) {
      setJsonlState('error');
      setActionError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleOpenFolder() {
    if (!savedRunId) {
      return;
    }
    try {
      await window.dive.revealRun(savedRunId);
      setActionError(null);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  }

  if (loading) {
    return (
      <div className="task-detail">
        <div className="panel loading-panel">
          <div className="empty-state">Loading run…</div>
        </div>
      </div>
    );
  }

  const previewCount = previewFrame
    ? `${previewFrame.frameId ?? 'frame'} · ${previewFrame.width ?? '?'}×${previewFrame.height ?? '?'}${previewFromPrevious ? ' · previous' : ''}`
    : 'none';

  return (
    <section className="task-detail" data-task-key={taskKey}>
      <header className="task-header">
        <div className="task-header-copy">
          <div className="task-title-row">
            <h1 className="task-title">{header.prompt || '(empty task)'}</h1>
            <span className={`task-status-badge status-${header.statusClass}`}>
              {header.status}
            </span>
          </div>
          <div className="task-meta-row">
            {header.duration && (
              <span className="task-meta-chip">
                <span className="task-meta-label">Duration</span>
                {header.duration}
              </span>
            )}
            {header.startedAt && (
              <span className="task-meta-chip">
                <span className="task-meta-label">Started</span>
                {header.startedAt}
              </span>
            )}
            {header.runtime && (
              <span className="task-meta-chip">
                <span className="task-meta-label">Model</span>
                {header.runtime}
              </span>
            )}
            {header.policy && (
              <span className="task-meta-chip">
                <span className="task-meta-label">Policy</span>
                {header.policy}
              </span>
            )}
            {(header.runId || header.taskId) && (
              <span className="task-meta-chip task-meta-id ev-mono">
                {header.runId ?? header.taskId}
              </span>
            )}
          </div>
        </div>
        <div className="task-actions">
          <button
            type="button"
            className="small-button"
            data-action="copy-log"
            onClick={() => void handleCopyLog()}
          >
            {copyState === 'copied' ? 'Copied' : copyState === 'error' ? 'Copy failed' : 'Copy log'}
          </button>
          <button
            type="button"
            className="small-button"
            data-action="open-folder"
            disabled={!savedRunId}
            title={
              savedRunId
                ? 'Show the run folder in Finder/Explorer'
                : 'Available after the task finishes'
            }
            onClick={() => void handleOpenFolder()}
          >
            Open folder
          </button>
        </div>
      </header>

      {(error || actionError) && (
        <div className="error-banner">{error ?? actionError}</div>
      )}
      {liveNotice}
      {approvals}

      <div className="task-grid">
        <div className="task-main-column">
          <section className="panel steps-panel">
            <div className="panel-header">
              <span>Steps</span>
              <span className="panel-count">{progress.steps.length} steps</span>
            </div>
            <div className="steps-body">
              <RunSteps
                steps={progress.steps}
                selectedStepId={selectedStepId}
                onSelectStep={handleSelectStep}
                expandedSteps={expandedSteps}
                onToggleStep={handleToggleStep}
                emptyText={emptyStepsText}
              />
              {progress.notices.length > 0 && (
                <div className="step-notices">
                  {progress.notices.map((notice, index) => (
                    <div
                      className={`step-notice notice-${notice.kind}`}
                      key={`${notice.kind}-${index}`}
                    >
                      {notice.text}
                    </div>
                  ))}
                </div>
              )}
              {progress.summary && (
                <div className="task-summary">
                  <span className="task-meta-label">Summary</span>
                  <span>{progress.summary}</span>
                </div>
              )}
              {progress.error && (
                <div className="task-run-error">
                  <span className="task-meta-label">Error</span>
                  <span>{progress.error}</span>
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
                <span className="panel-count">{events.length}</span>
              </summary>
              <div className="raw-events-toolbar">
                <button
                  type="button"
                  className="small-button"
                  data-action="copy-jsonl"
                  onClick={() => void handleCopyJsonl()}
                >
                  {jsonlState === 'copied'
                    ? 'Copied JSONL'
                    : jsonlState === 'error'
                      ? 'Copy failed'
                      : 'Copy JSONL'}
                </button>
              </div>
              <div className="timeline" ref={rawListRef}>
                {events.length === 0 && (
                  <div className="empty-state">
                    Submit a task to watch the harness plan, observe, act, and review.
                  </div>
                )}
                {events.map((item, index) => (
                  <div
                    className={`event-row event-${item.event.type}`}
                    key={`${taskKey}-${index}`}
                  >
                    <div className="event-time">
                      {item.timeLabel ?? formatEventTime(item.event)}
                    </div>
                    <div className="event-type">{item.event.type}</div>
                    <div className="event-body">
                      <EventBody event={item.event} />
                    </div>
                  </div>
                ))}
              </div>
            </details>
          </section>
        </div>

        <aside className="task-side-column">
          <section className="panel preview-panel">
            <div className="panel-header">
              <span>Step frame</span>
              <span className="panel-count">{previewCount}</span>
            </div>
            <div className="frame-preview">
              {previewFrameUrl ? (
                <img src={previewFrameUrl} alt="selected step observation frame" />
              ) : (
                <div className="empty-state">
                  {previewFrame
                    ? previewFailed
                      ? 'No frame image available.'
                      : 'Loading frame…'
                    : selectedStep
                      ? 'This step did not capture a screen.'
                      : 'No observation frame yet.'}
                </div>
              )}
            </div>
            {progress.frames.length > 0 && (
              <div className="frame-strip">
                {progress.frames.slice(-12).map((frame) => {
                  const active = previewFrame?.path === frame.path;
                  return (
                    <button
                      type="button"
                      key={`${frame.frameId ?? 'frame'}-${frame.path}`}
                      className={`frame-chip ${active ? 'active' : ''}`}
                      aria-pressed={active}
                      onClick={() => handleSelectFrame(frame.path)}
                    >
                      {frame.frameId ?? 'frame'}
                    </button>
                  );
                })}
              </div>
            )}
          </section>

          <section className="panel plan-panel">
            <div className="panel-header">
              <span>Plan</span>
              <span className="panel-count">{progress.plan.length} steps</span>
            </div>
            {progress.plan.length === 0 ? (
              <div className="empty-state">The agent has not published a plan.</div>
            ) : (
              <ol className="plan-list">
                {progress.plan.map((item, index) => (
                  <li key={`${index}-${item}`}>{item}</li>
                ))}
              </ol>
            )}
          </section>
        </aside>
      </div>
    </section>
  );
}
