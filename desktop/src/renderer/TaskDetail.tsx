import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { RunEvent } from '../shared/rpc';
import { buildEventsJsonl, buildTaskLog } from '../shared/taskLog';
import { buildRunProgress, describePlannedTool } from '../shared/runModel';
import type { RunStep, StepFrame } from '../shared/runModel';
import { formatTime, type Locale } from '../shared/i18n';
import { localizeErrorMessage, localizeSidecarMessage } from '../shared/i18n/errors';
import EventBody from './EventBody';
import RunSteps from './RunSteps';
import { useI18n } from './i18n/I18nProvider';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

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
  canReplay?: boolean;
}

interface ReplayTarget {
  x: number;
  y: number;
  toX?: number;
  toY?: number;
  label: string;
}

interface FrameContainRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

function parseInputRecord(input: unknown): Record<string, unknown> | null {
  if (input === undefined || input === null) {
    return null;
  }
  if (typeof input === 'string') {
    try {
      const parsed: unknown = JSON.parse(input);
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : null;
    } catch {
      return null;
    }
  }
  return typeof input === 'object' && !Array.isArray(input)
    ? (input as Record<string, unknown>)
    : null;
}

function replayTargetForStep(step: RunStep | null, locale: Locale): ReplayTarget | null {
  if (!step) {
    return null;
  }
  const name = step.toolName.trim().toLowerCase();
  if (name !== 'click' && name !== 'scroll' && name !== 'drag') {
    return null;
  }
  const input = parseInputRecord(step.input);
  if (!input) {
    return null;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const label = describePlannedTool(name, step.input, locale);
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return null;
    }
    return { x, y, label };
  }
  const fromX = num(input.from_x);
  const fromY = num(input.from_y);
  const toX = num(input.to_x);
  const toY = num(input.to_y);
  if (fromX === null || fromY === null || toX === null || toY === null) {
    return null;
  }
  return { x: fromX, y: fromY, toX, toY, label };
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

function formatEventTime(event: RunEvent, locale: Locale): string {
  if (!event.timestamp) {
    return '—';
  }
  return formatTime(event.timestamp, locale);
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
  emptyStepsText,
  autoScrollRaw = false,
  canReplay = false,
}: TaskDetailProps) {
  const { locale, t } = useI18n();
  const [selectedStepId, setSelectedStepId] = useState<string | null>(null);
  const [pinnedFramePath, setPinnedFramePath] = useState<string | null>(null);
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [rawEventsOpen, setRawEventsOpen] = useState(false);
  const [frameUrls, setFrameUrls] = useState<Record<string, string>>({});
  const [frameFailures, setFrameFailures] = useState<Record<string, boolean>>({});
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'error'>('idle');
  const [jsonlState, setJsonlState] = useState<'idle' | 'copied' | 'error'>('idle');
  const [actionError, setActionError] = useState<string | null>(null);
  const [replayActive, setReplayActive] = useState(false);
  const [replayPaused, setReplayPaused] = useState(false);
  const [replayDone, setReplayDone] = useState(false);
  const [replayIndex, setReplayIndex] = useState(0);
  const [replayFrameRect, setReplayFrameRect] = useState<FrameContainRect | null>(null);
  const [frameImageTick, setFrameImageTick] = useState(0);

  const followStepRef = useRef(true);
  const previewBoxRef = useRef<HTMLDivElement | null>(null);
  const previewImgRef = useRef<HTMLImageElement | null>(null);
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
    setReplayActive(false);
    setReplayPaused(false);
    setReplayDone(false);
    setReplayIndex(0);
    setReplayFrameRect(null);
    setFrameImageTick(0);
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
    () => buildRunProgress(records, header.prompt, locale),
    [records, header.prompt, locale],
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

  const replayTarget = replayActive ? replayTargetForStep(selectedStep, locale) : null;

  useEffect(() => {
    if (!replayActive || !previewFrameUrl) {
      setReplayFrameRect(null);
      return;
    }
    const box = previewBoxRef.current;
    const image = previewImgRef.current;
    if (!box || !image || !image.naturalWidth || !image.naturalHeight) {
      setReplayFrameRect(null);
      return;
    }
    const update = () => {
      const boxWidth = box.clientWidth;
      const boxHeight = box.clientHeight;
      if (boxWidth <= 0 || boxHeight <= 0) {
        setReplayFrameRect(null);
        return;
      }
      const scale = Math.min(
        boxWidth / image.naturalWidth,
        boxHeight / image.naturalHeight,
      );
      const width = image.naturalWidth * scale;
      const height = image.naturalHeight * scale;
      const next = {
        left: (boxWidth - width) / 2,
        top: (boxHeight - height) / 2,
        width,
        height,
      };
      setReplayFrameRect((previous) => {
        if (
          previous &&
          Math.abs(previous.left - next.left) < 0.5 &&
          Math.abs(previous.top - next.top) < 0.5 &&
          Math.abs(previous.width - next.width) < 0.5 &&
          Math.abs(previous.height - next.height) < 0.5
        ) {
          return previous;
        }
        return next;
      });
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(box);
    return () => observer.disconnect();
  }, [replayActive, previewFrameUrl, previewFrame?.path, frameImageTick]);

  // The effect below depends on the step id and count, not on progress.steps: that
  // array is rebuilt whenever the parent renders, which restarted the timer.
  const replayStepCount = progress.steps.length;
  const replayStepId = progress.steps[Math.min(replayIndex, replayStepCount - 1)]?.id;

  useEffect(() => {
    if (!replayActive || replayPaused || replayDone) {
      return;
    }
    if (!replayStepId) {
      setReplayDone(true);
      return;
    }
    if (selectedStepId !== replayStepId) {
      clearFollow();
      setPinnedFramePath(null);
      setSelectedStepId(replayStepId);
      return;
    }
    const timer = window.setTimeout(() => {
      if (replayIndex + 1 >= replayStepCount) {
        setReplayDone(true);
      } else {
        setReplayIndex((value) => value + 1);
      }
    }, 900);
    return () => window.clearTimeout(timer);
  }, [
    replayActive,
    replayPaused,
    replayDone,
    replayIndex,
    replayStepId,
    replayStepCount,
    selectedStepId,
  ]);

  function clearFollow() {
    followStepRef.current = false;
  }

  function handleStartReplay() {
    const steps = progress.steps;
    if (steps.length === 0 || !canReplay) {
      return;
    }
    clearFollow();
    setReplayActive(true);
    setReplayPaused(false);
    setReplayDone(false);
    setReplayIndex(0);
    setPinnedFramePath(null);
    if (steps[0]) {
      setSelectedStepId(steps[0].id);
    }
  }

  function handleStopReplay() {
    setReplayActive(false);
    setReplayPaused(false);
    setReplayDone(false);
    setReplayIndex(0);
  }

  // A replay moves to the step the user picks; otherwise it would put its own
  // selection straight back.
  function seekReplay(stepId: string) {
    const index = progress.steps.findIndex((step) => step.id === stepId);
    if (replayActive && index >= 0) {
      setReplayIndex(index);
    }
  }

  function handleSelectStep(stepId: string) {
    clearFollow();
    setPinnedFramePath(null);
    setSelectedStepId(stepId);
    seekReplay(stepId);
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
      seekReplay(step.id);
    }
  }

  async function handleCopyLog() {
    try {
      const log = buildTaskLog(
        {
          prompt: header.prompt,
          status: header.status,
          duration: header.duration,
          startedAt: header.startedAt,
          runtime: header.runtime,
          policy: header.policy,
          runId: header.runId,
          taskId: header.taskId,
          progress,
        },
        locale,
      );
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
      setActionError(errorMessage(err));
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
      setActionError(errorMessage(err));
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
      setActionError(errorMessage(err));
    }
  }

  if (loading) {
    return (
      <div className="task-detail">
        <div className="panel loading-panel">
          <div className="empty-state">{t('taskDetail.loading')}</div>
        </div>
      </div>
    );
  }

  const previewBase = previewFrame
    ? t('taskDetail.preview.base', {
        frameId: previewFrame.frameId ?? t('taskDetail.preview.frameFallback'),
        width: previewFrame.width ?? '?',
        height: previewFrame.height ?? '?',
      })
    : t('taskDetail.preview.none');
  const previewCount = previewFromPrevious
    ? `${previewBase}${t('taskDetail.preview.previousSuffix')}`
    : previewBase;

  return (
    <section className="task-detail" data-task-key={taskKey}>
      <header className="task-header">
        <div className="task-header-copy">
          <div className="task-title-row">
            <h1 className="task-title">{header.prompt || t('taskDetail.emptyTask')}</h1>
            <span className={`task-status-badge status-${header.statusClass}`}>
              {header.status}
            </span>
          </div>
          <div className="task-meta-row">
            {header.duration && (
              <span className="task-meta-chip">
                <span className="task-meta-label">{t('taskDetail.meta.duration')}</span>
                {header.duration}
              </span>
            )}
            {header.startedAt && (
              <span className="task-meta-chip">
                <span className="task-meta-label">{t('taskDetail.meta.started')}</span>
                {header.startedAt}
              </span>
            )}
            {header.runtime && (
              <span className="task-meta-chip">
                <span className="task-meta-label">{t('taskDetail.meta.model')}</span>
                {header.runtime}
              </span>
            )}
            {header.policy && (
              <span className="task-meta-chip">
                <span className="task-meta-label">{t('taskDetail.meta.policy')}</span>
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
          {canReplay && progress.steps.length > 0 && !replayActive && (
            <button
              type="button"
              className="small-button"
              data-action="replay-dry-run"
              onClick={handleStartReplay}
            >
              {t('taskDetail.action.replayDryRun')}
            </button>
          )}
          <button
            type="button"
            className="small-button"
            data-action="copy-log"
            onClick={() => void handleCopyLog()}
          >
            {copyState === 'copied'
              ? t('taskDetail.action.copied')
              : copyState === 'error'
                ? t('taskDetail.action.copyFailed')
                : t('taskDetail.action.copyLog')}
          </button>
          <button
            type="button"
            className="small-button"
            data-action="open-folder"
            disabled={!savedRunId}
            title={
              savedRunId
                ? t('taskDetail.action.openFolderTitle')
                : t('taskDetail.action.openFolderDisabledTitle')
            }
            onClick={() => void handleOpenFolder()}
          >
            {t('taskDetail.action.openFolder')}
          </button>
        </div>
      </header>

      {(error || actionError) && (
        <div className="error-banner">
          {localizeErrorMessage(error ?? actionError, locale)}
        </div>
      )}
      {liveNotice}
      {approvals}

      {replayActive && (
        <section className={`replay-banner ${replayDone ? 'done' : ''}`} data-replay-banner>
          <span className="replay-badge">{t('taskDetail.replay.badge')}</span>
          <span className="replay-copy">
            {replayDone
              ? t(
                  progress.steps.length === 1
                    ? 'taskDetail.replay.doneOne'
                    : 'taskDetail.replay.doneMany',
                  { count: progress.steps.length },
                )
              : t('taskDetail.replay.progress', {
                  current: Math.min(replayIndex + 1, progress.steps.length),
                  total: progress.steps.length,
                })}
          </span>
          <div className="replay-actions">
            {!replayDone && (
              <button
                type="button"
                className="small-button"
                data-action="replay-pause"
                onClick={() => setReplayPaused((value) => !value)}
              >
                {replayPaused ? t('taskDetail.replay.resume') : t('taskDetail.replay.pause')}
              </button>
            )}
            <button
              type="button"
              className="small-button"
              data-action="replay-stop"
              onClick={handleStopReplay}
            >
              {replayDone ? t('taskDetail.replay.close') : t('taskDetail.replay.stop')}
            </button>
          </div>
        </section>
      )}

      <div className="task-grid">
        <div className="task-main-column">
          <section className="panel steps-panel">
            <div className="panel-header">
              <span>{t('taskDetail.steps.title')}</span>
              <span className="panel-count">
                {t(
                  progress.steps.length === 1
                    ? 'taskDetail.steps.countOne'
                    : 'taskDetail.steps.countMany',
                  { count: progress.steps.length },
                )}
              </span>
            </div>
            <div className="steps-body">
              <RunSteps
                steps={progress.steps}
                selectedStepId={selectedStepId}
                onSelectStep={handleSelectStep}
                expandedSteps={expandedSteps}
                onToggleStep={handleToggleStep}
                emptyText={emptyStepsText ?? t('task.emptySteps.default')}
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
                  <span className="task-meta-label">{t('taskDetail.summary')}</span>
                  <span>{progress.summary}</span>
                </div>
              )}
              {progress.error && (
                <div className="task-run-error">
                  <span className="task-meta-label">{t('taskDetail.error')}</span>
                  <span>{localizeSidecarMessage(progress.error, locale)}</span>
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
                <span>{t('taskDetail.rawEvents')}</span>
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
                    ? t('taskDetail.copiedJsonl')
                    : jsonlState === 'error'
                      ? t('taskDetail.action.copyFailed')
                      : t('taskDetail.copyJsonl')}
                </button>
              </div>
              <div className="timeline" ref={rawListRef}>
                {events.length === 0 && (
                  <div className="empty-state">{t('taskDetail.rawEmpty')}</div>
                )}
                {events.map((item, index) => (
                  <div
                    className={`event-row event-${item.event.type}`}
                    key={`${taskKey}-${index}`}
                  >
                    <div className="event-time">
                      {item.timeLabel ?? formatEventTime(item.event, locale)}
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
              <span>{t('taskDetail.preview.title')}</span>
              <span className="panel-count">{previewCount}</span>
            </div>
            <div className="frame-preview" ref={previewBoxRef}>
              {previewFrameUrl ? (
                <img
                  ref={previewImgRef}
                  src={previewFrameUrl}
                  alt={t('taskDetail.preview.alt')}
                  onLoad={() => setFrameImageTick((value) => value + 1)}
                />
              ) : (
                <div className="empty-state">
                  {previewFrame
                    ? previewFailed
                      ? t('taskDetail.preview.noImage')
                      : t('taskDetail.preview.loadingFrame')
                    : selectedStep
                      ? t('taskDetail.preview.noScreenCaptured')
                      : t('taskDetail.preview.noFrameYet')}
                </div>
              )}
              {replayTarget && replayFrameRect && (() => {
                const targetX =
                  replayFrameRect.left + (replayTarget.x / 1000) * replayFrameRect.width;
                const targetY =
                  replayFrameRect.top + (replayTarget.y / 1000) * replayFrameRect.height;
                const endX =
                  replayTarget.toX !== undefined
                    ? replayFrameRect.left + (replayTarget.toX / 1000) * replayFrameRect.width
                    : null;
                const endY =
                  replayTarget.toY !== undefined
                    ? replayFrameRect.top + (replayTarget.toY / 1000) * replayFrameRect.height
                    : null;
                return (
                  <div className="replay-target-layer" aria-hidden="true">
                    <span
                      className="replay-target-ring"
                      style={{ left: `${targetX}px`, top: `${targetY}px` }}
                    />
                    {endX !== null && endY !== null && (
                      <span
                        className="replay-target-ring replay-target-end"
                        style={{ left: `${endX}px`, top: `${endY}px` }}
                      />
                    )}
                    <span
                      className="replay-target-label"
                      style={{
                        left: `${Math.max(8, Math.min(targetX + 12, (replayFrameRect.left + replayFrameRect.width) - 120))}px`,
                        top: `${Math.max(8, targetY + 12)}px`,
                      }}
                    >
                      {replayTarget.label}
                    </span>
                  </div>
                );
              })()}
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
                      {frame.frameId ?? t('taskDetail.preview.frameFallback')}
                    </button>
                  );
                })}
              </div>
            )}
          </section>

          <section className="panel plan-panel">
            <div className="panel-header">
              <span>{t('taskDetail.plan.title')}</span>
              <span className="panel-count">
                {t(
                  progress.plan.length === 1
                    ? 'taskDetail.plan.stepsOne'
                    : 'taskDetail.plan.stepsMany',
                  { count: progress.plan.length },
                )}
              </span>
            </div>
            {progress.plan.length === 0 ? (
              <div className="empty-state">{t('taskDetail.plan.empty')}</div>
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
