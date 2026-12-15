import { useEffect, useMemo, useState } from 'react';
import EventBody from './EventBody';
import RunSteps from './RunSteps';
import { buildRunProgress } from '../shared/runModel';
import type { RunStep } from '../shared/runModel';
import type { RunEvent, RunGetResult, RunMeta } from '../shared/rpc';

interface HistoryModalProps {
  open: boolean;
  onClose: () => void;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function formatTime(value: string | undefined): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString();
}

function formatEventTime(event: RunEvent): string {
  if (!event.timestamp) return '—';
  const date = new Date(event.timestamp);
  if (Number.isNaN(date.getTime())) return '—';
  return date.toLocaleTimeString();
}

function framePathForStep(steps: RunStep[], stepId: string): string | null {
  const index = steps.findIndex((step) => step.id === stepId);
  if (index < 0) return null;
  if (steps[index].frame?.path) return steps[index].frame.path;
  for (let i = index - 1; i >= 0; i -= 1) {
    const candidate = steps[i];
    if (candidate?.frame?.path) return candidate.frame.path;
  }
  return null;
}

function formatDuration(meta: RunMeta): string {
  if (!meta.finishedAt) return '—';
  const start = new Date(meta.startedAt).getTime();
  const end = new Date(meta.finishedAt).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return '—';
  const ms = end - start;
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${ms}ms`;
}

function runStatus(meta: RunMeta): { label: string; cls: string } {
  switch (meta.finishReason) {
    case 'done':
      return { label: 'done', cls: 'done' };
    case 'failed':
      return { label: 'failed', cls: 'error' };
    case 'stopped':
      return { label: 'stopped', cls: 'stopped' };
    case undefined:
    case '':
      return { label: 'incomplete', cls: 'error' };
    default:
      return { label: meta.finishReason, cls: 'error' };
  }
}

export default function HistoryModal({ open, onClose }: HistoryModalProps) {
  const [runs, setRuns] = useState<RunMeta[]>([]);
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [detail, setDetail] = useState<RunGetResult | null>(null);
  const [framePath, setFramePath] = useState<string | null>(null);
  const [frameUrl, setFrameUrl] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmClear, setConfirmClear] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [selectedStepId, setSelectedStepId] = useState<string | null>(null);
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [rawEventsOpen, setRawEventsOpen] = useState(false);

  async function loadRuns(selectFirst = true) {
    setLoading(true);
    setError(null);
    try {
      const result = await window.dive.listRuns(100);
      setRuns(result.runs);
      if (selectFirst && result.runs.length > 0) {
        setSelectedRunId(result.runs[0].runId);
      } else if (result.runs.length === 0) {
        setSelectedRunId(null);
        setDetail(null);
      }
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    if (!open) {
      return;
    }
    setConfirmClear(false);
    setDetail(null);
    setSelectedRunId(null);
    setFramePath(null);
    setFrameUrl(null);
    setSelectedStepId(null);
    setExpandedSteps({});
    setRawEventsOpen(false);
    void loadRuns(true);
  }, [open]);

  useEffect(() => {
    if (!open || !selectedRunId) {
      return;
    }
    let cancelled = false;
    setLoadingDetail(true);
    setError(null);
    setDetail(null);
    setFramePath(null);
    setFrameUrl(null);
    setSelectedStepId(null);
    setExpandedSteps({});
    setRawEventsOpen(false);
    window.dive
      .getRun(selectedRunId)
      .then((result) => {
        if (cancelled) return;
        setDetail(result);
        const frames = result.events.filter((event) => event.type === 'frame' && event.path);
        const lastFrame = frames.length > 0 ? frames[frames.length - 1].path ?? null : null;
        setFramePath(lastFrame);
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoadingDetail(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, selectedRunId]);

  useEffect(() => {
    if (!open || !framePath) {
      setFrameUrl(null);
      return;
    }
    let cancelled = false;
    window.dive
      .getFrameDataUrl(framePath)
      .then((url) => {
        if (!cancelled) setFrameUrl(url);
      })
      .catch(() => {
        if (!cancelled) setFrameUrl(null);
      });
    return () => {
      cancelled = true;
    };
  }, [open, framePath]);

  const progress = useMemo(
    () =>
      detail ? buildRunProgress(detail.events.map((event) => ({ event })), detail.meta.text) : null,
    [detail],
  );

  useEffect(() => {
    if (!progress) {
      return;
    }
    if (!selectedStepId || !progress.steps.some((step) => step.id === selectedStepId)) {
      const last = progress.steps[progress.steps.length - 1];
      setSelectedStepId(last?.id ?? null);
    }
  }, [progress, selectedStepId]);

  if (!open) {
    return null;
  }

  async function handleClear() {
    setClearing(true);
    setError(null);
    try {
      await window.dive.clearRuns();
      setConfirmClear(false);
      setSelectedRunId(null);
      setDetail(null);
      setFramePath(null);
      setFrameUrl(null);
      await loadRuns(false);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setClearing(false);
    }
  }

  const frameEvents = detail
    ? detail.events.filter((event): event is RunEvent & { path: string } => event.type === 'frame' && Boolean(event.path))
    : [];

  function handleSelectStep(stepId: string) {
    setSelectedStepId(stepId);
    if (progress) {
      const path = framePathForStep(progress.steps, stepId);
      if (path) {
        setFramePath(path);
      }
    }
  }

  function handleToggleStep(stepId: string) {
    setExpandedSteps((previous) => ({
      ...previous,
      [stepId]: !previous[stepId],
    }));
  }

  function handleSelectFrame(path: string) {
    setFramePath(path);
    const step = progress?.steps.find((item) => item.frame?.path === path);
    if (step) {
      setSelectedStepId(step.id);
    }
  }

  return (
    <div className="modal-backdrop" role="presentation">
      <div className="modal history-modal" role="dialog" aria-modal="true" aria-label="History">
        <div className="modal-header">
          <div>
            <div className="modal-title">History</div>
            <div className="modal-subtitle">Stored locally in your iCode Dive data directory</div>
          </div>
          <div className="modal-actions">
            {confirmClear ? (
              <>
                <button
                  type="button"
                  className="stop-button"
                  onClick={handleClear}
                  disabled={clearing}
                >
                  {clearing ? 'Clearing…' : 'Confirm clear'}
                </button>
                <button
                  type="button"
                  className="small-button"
                  onClick={() => setConfirmClear(false)}
                  disabled={clearing}
                >
                  Cancel
                </button>
              </>
            ) : (
              <button
                type="button"
                className="small-button"
                onClick={() => setConfirmClear(true)}
                disabled={runs.length === 0 || loading}
              >
                Clear history
              </button>
            )}
            <button type="button" className="small-button" onClick={onClose}>
              Close
            </button>
          </div>
        </div>

        {error && <div className="error-banner">{error}</div>}

        <div className="history-layout">
          <div className="history-list">
            {loading && <div className="empty-state">Loading history…</div>}
            {!loading && runs.length === 0 && (
              <div className="empty-state">No task history yet.</div>
            )}
            {runs.map((run) => {
              const status = runStatus(run);
              return (
                <button
                  type="button"
                  key={run.runId}
                  className={`history-item ${selectedRunId === run.runId ? 'selected' : ''}`}
                  onClick={() => setSelectedRunId(run.runId)}
                >
                  <div className="history-item-top">
                    <span className={`history-status ${status.cls}`}>{status.label}</span>
                    <span className="history-duration">{formatDuration(run)}</span>
                  </div>
                  <div className="history-item-text">{run.text || '(empty task)'}</div>
                  <div className="history-item-meta">{formatTime(run.startedAt)}</div>
                </button>
              );
            })}
          </div>

          <div className="history-detail">
            {loadingDetail && <div className="empty-state">Loading run…</div>}
            {!loadingDetail && !detail && (
              <div className="empty-state">Select a task to inspect its timeline.</div>
            )}
            {detail && (
              <>
                <div className="history-meta">
                  <div className="history-meta-title">{detail.meta.text}</div>
                  <div className="history-meta-grid">
                    <span>run</span>
                    <span className="ev-mono">{detail.meta.runId}</span>
                    <span>task</span>
                    <span className="ev-mono">{detail.meta.taskId}</span>
                    <span>status</span>
                    <span className="ev-mono">
                      {detail.meta.finishReason ?? '—'} · {formatDuration(detail.meta)}
                    </span>
                    <span>started</span>
                    <span className="ev-mono">{formatTime(detail.meta.startedAt)}</span>
                    <span>model</span>
                    <span className="ev-mono">
                      {detail.meta.mode ?? '—'} / {detail.meta.model ?? '—'}
                    </span>
                    {detail.meta.summary && (
                      <>
                        <span>summary</span>
                        <span>{detail.meta.summary}</span>
                      </>
                    )}
                    {detail.meta.error && (
                      <>
                        <span>error</span>
                        <span className="ev-fail">{detail.meta.error}</span>
                      </>
                    )}
                  </div>
                </div>

                {progress && progress.steps.length > 0 && (
                  <div className="history-steps">
                    <div className="history-steps-header">
                      <span>Steps</span>
                      <span className="panel-count">{progress.steps.length} steps</span>
                    </div>
                    <RunSteps
                      steps={progress.steps}
                      selectedStepId={selectedStepId}
                      onSelectStep={handleSelectStep}
                      expandedSteps={expandedSteps}
                      onToggleStep={handleToggleStep}
                      emptyText="No readable steps in this run."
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
                  </div>
                )}

                {frameEvents.length > 0 && (
                  <div className="history-frames">
                    <div className="history-frames-bar">
                      {frameEvents.slice(-12).map((frameEvent) => (
                        <button
                          type="button"
                          key={`${frameEvent.frameId}-${frameEvent.path}`}
                          className={`small-button ${framePath === frameEvent.path ? 'active' : ''}`}
                          onClick={() => handleSelectFrame(frameEvent.path)}
                        >
                          {frameEvent.frameId ?? 'frame'}
                        </button>
                      ))}
                    </div>
                    <div className="history-frame-preview">
                      {frameUrl ? (
                        <img src={frameUrl} alt="historical frame" />
                      ) : (
                        <div className="empty-state">No frame image available.</div>
                      )}
                    </div>
                  </div>
                )}

                <details
                  className="raw-events history-raw-events"
                  open={rawEventsOpen}
                  onToggle={(event) => setRawEventsOpen(event.currentTarget.open)}
                >
                  <summary className="raw-events-summary">
                    <span>Raw events</span>
                    <span className="panel-count">{detail.events.length}</span>
                  </summary>
                  <div className="history-events">
                    {detail.events.map((event, index) => (
                      <div className={`event-row event-${event.type}`} key={`${detail.meta.runId}-${index}`}>
                        <div className="event-time">{formatEventTime(event)}</div>
                        <div className="event-type">{event.type}</div>
                        <div className="event-body">
                          <EventBody event={event} />
                        </div>
                      </div>
                    ))}
                  </div>
                </details>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
