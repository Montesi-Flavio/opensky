import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type {
  ConfigView,
  RunEvent,
  RunGetResult,
  RunMeta,
  SidecarState,
  SidecarStatus,
  VoiceState,
} from '../shared/rpc';
import type { SettingsSnapshot } from '../shared/settings';
import { buildRunProgress, describeApprovalAction } from '../shared/runModel';
import ConsoleSidebar, {
  type SidebarLiveTask,
  type TaskSelection,
} from './ConsoleSidebar';
import SettingsView from './SettingsView';
import TitleBar from './TitleBar';
import TaskDetail, {
  type TaskDetailEvent,
  type TaskDetailHeader,
} from './TaskDetail';
import type { SettingsGroupId } from './settingsMeta';

interface TimelineEntry {
  id: number;
  event: RunEvent;
  time: string;
  receivedAt: number;
}

const RUNNING_STATES = new Set<SidecarState>(['planning', 'executing', 'reviewing']);

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function formatDurationMs(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) {
    return '—';
  }
  if (ms < 1000) {
    return `${Math.round(ms)}ms`;
  }
  if (ms < 60_000) {
    return `${(ms / 1000).toFixed(1)}s`;
  }
  const totalSeconds = Math.floor(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function formatStarted(value: string | number | undefined): string {
  if (value === undefined) {
    return '';
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return typeof value === 'string' ? value : '';
  }
  return date.toLocaleString([], {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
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

function liveStatusInfo(state: SidecarState | 'idle'): {
  headerLabel: string;
  sidebarLabel: string;
  cls: string;
} {
  switch (state) {
    case 'planning':
      return { headerLabel: 'planning', sidebarLabel: 'working', cls: 'working' };
    case 'executing':
      return { headerLabel: 'executing', sidebarLabel: 'working', cls: 'working' };
    case 'reviewing':
      return { headerLabel: 'reviewing', sidebarLabel: 'reviewing', cls: 'reviewing' };
    case 'done':
      return { headerLabel: 'done', sidebarLabel: 'done', cls: 'done' };
    case 'stopped':
      return { headerLabel: 'stopped', sidebarLabel: 'stopped', cls: 'stopped' };
    case 'error':
      return { headerLabel: 'error', sidebarLabel: 'error', cls: 'error' };
    default:
      return { headerLabel: 'idle', sidebarLabel: 'idle', cls: 'idle' };
  }
}

function historyStatus(meta: RunMeta): { label: string; cls: string } {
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

function historyDuration(meta: RunMeta): string {
  if (!meta.finishedAt) {
    return '—';
  }
  const start = new Date(meta.startedAt).getTime();
  const end = new Date(meta.finishedAt).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) {
    return '—';
  }
  return formatDurationMs(end - start);
}

function endStateFor(reason: string | undefined): SidecarState | null {
  if (reason === 'done') return 'done';
  if (reason === 'stopped') return 'stopped';
  if (
    reason === 'error' ||
    reason === 'failed' ||
    reason === 'guard' ||
    reason === 'timeout' ||
    reason === 'max_steps'
  ) {
    return 'error';
  }
  return null;
}

export default function App() {
  const [sidecarAlive, setSidecarAlive] = useState(false);
  const [sidecarMessage, setSidecarMessage] = useState('starting sidecar…');
  const [config, setConfig] = useState<ConfigView | null>(null);
  const [taskState, setTaskState] = useState<SidecarState>('idle');
  const [activeTaskId, setActiveTaskId] = useState<string | null>(null);
  const [timeline, setTimeline] = useState<TimelineEntry[]>([]);
  const [taskPrompt, setTaskPrompt] = useState('');
  const [approvals, setApprovals] = useState<Record<string, RunEvent>>({});
  const [confirming, setConfirming] = useState<Record<string, boolean>>({});
  const [error, setError] = useState<string | null>(null);
  const [voiceState, setVoiceState] = useState<VoiceState>('idle');

  const [view, setView] = useState<'tasks' | 'settings'>('tasks');
  const [selection, setSelection] = useState<TaskSelection | null>(null);
  const [runs, setRuns] = useState<RunMeta[]>([]);
  const [runsLoading, setRunsLoading] = useState(true);
  const [runsError, setRunsError] = useState<string | null>(null);
  const [searchQuery, setSearchQuery] = useState('');
  const [searchFocusNonce, setSearchFocusNonce] = useState(0);
  const [historyDetail, setHistoryDetail] = useState<RunGetResult | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState<string | null>(null);
  const [detailEpoch, setDetailEpoch] = useState(0);
  const [settingsSnapshot, setSettingsSnapshot] = useState<SettingsSnapshot | null>(null);
  const [settingsGroup, setSettingsGroup] = useState<SettingsGroupId>('general');
  const [dirtySettingsGroups, setDirtySettingsGroups] = useState<SettingsGroupId[]>([]);
  const [confirmClearHistory, setConfirmClearHistory] = useState(false);
  const [clearingHistory, setClearingHistory] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  const nextEntryId = useRef(1);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const hasLiveRef = useRef(false);
  const liveSavedRunIdRef = useRef<string | null>(null);
  const sidecarPidRef = useRef<number | null>(null);

  const isRunning =
    RUNNING_STATES.has(taskState) || (activeTaskId !== null && taskState === 'idle');
  const hasLive = activeTaskId !== null || timeline.length > 0 || RUNNING_STATES.has(taskState);
  const pendingApprovals = useMemo(() => Object.values(approvals), [approvals]);

  hasLiveRef.current = hasLive;

  const liveRecords = useMemo(
    () => timeline.map((entry) => ({ event: entry.event, receivedAt: entry.receivedAt })),
    [timeline],
  );
  const liveProgress = useMemo(
    () => buildRunProgress(liveRecords, taskPrompt),
    [liveRecords, taskPrompt],
  );

  const liveStartMs = useMemo(() => {
    if (!activeTaskId) return null;
    const firstTimestamp = timeline[0]?.event.timestamp;
    if (firstTimestamp) {
      const parsed = Date.parse(firstTimestamp);
      if (Number.isFinite(parsed)) return parsed;
    }
    return timeline[0]?.receivedAt ?? null;
  }, [activeTaskId, timeline]);

  const liveStartedMs = liveProgress.startedAt ?? liveStartMs ?? undefined;
  const liveEndedMs =
    liveProgress.endedAt ??
    (isRunning ? now : timeline[timeline.length - 1]?.receivedAt ?? undefined);
  const liveDurationText =
    liveStartedMs !== undefined && liveEndedMs !== undefined
      ? formatDurationMs(Math.max(0, liveEndedMs - liveStartedMs))
      : '—';

  const liveRunMatch = useMemo(() => {
    if (!hasLive || !activeTaskId) {
      return null;
    }
    const prompt = taskPrompt.trim();
    return (
      runs.find((run) => {
        if (run.taskId !== activeTaskId) return false;
        if (prompt && (run.text ?? '').trim() !== prompt) return false;
        if (liveStartMs && run.startedAt) {
          const started = Date.parse(run.startedAt);
          if (Number.isFinite(started) && Math.abs(started - liveStartMs) >= 15_000) {
            return false;
          }
        }
        return true;
      }) ?? null
    );
  }, [runs, hasLive, activeTaskId, taskPrompt, liveStartMs]);

  const liveSavedRunId = liveRunMatch?.runId ?? null;
  liveSavedRunIdRef.current = liveSavedRunId;

  const visibleRuns = useMemo(
    () => (liveRunMatch ? runs.filter((run) => run.runId !== liveRunMatch.runId) : runs),
    [runs, liveRunMatch],
  );

  const refreshConfig = useCallback(() => {
    window.dive
      .getConfig()
      .then((value) => setConfig(value))
      .catch(() => {
        // Sidecar may still be starting.
      });
  }, []);

  const refreshSettings = useCallback(() => {
    window.dive
      .getSettings()
      .then((value) => setSettingsSnapshot(value))
      .catch(() => {
        // Settings are optional until the main process is ready.
      });
  }, []);

  const refreshRuns = useCallback(async (): Promise<RunMeta[] | null> => {
    setRunsLoading(true);
    setRunsError(null);
    try {
      const result = await window.dive.listRuns(100);
      setRuns(result.runs);
      return result.runs;
    } catch (err) {
      setRunsError(errorMessage(err));
      return null;
    } finally {
      setRunsLoading(false);
    }
  }, []);

  async function openHistoryFromBar(): Promise<void> {
    setView('tasks');
    setDirtySettingsGroups([]);
    setSearchQuery('');
    setSearchFocusNonce((value) => value + 1);
    setError(null);
    const list = await refreshRuns();
    if (!list) {
      return;
    }
    const liveSaved = liveSavedRunIdRef.current;
    const candidate = list.find((run) => run.runId !== liveSaved);
    if (candidate) {
      setSelection({ kind: 'history', runId: candidate.runId });
    } else if (hasLiveRef.current) {
      setSelection({ kind: 'live' });
    } else if (list.length > 0) {
      setSelection({ kind: 'history', runId: list[0].runId });
    } else {
      setSelection(null);
    }
  }

  useEffect(() => {
    let mounted = true;
    const handleEvent = (event: RunEvent) => {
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
        case 'approval_request':
          if (event.requestId) {
            setApprovals((previous) => ({
              ...previous,
              [event.requestId as string]: event,
            }));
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
        case 'run_end': {
          setApprovals({});
          const nextState = endStateFor(event.finishReason);
          if (nextState) {
            setTaskState(nextState);
          }
          window.setTimeout(() => {
            if (mounted) {
              void refreshRuns();
            }
          }, 200);
          break;
        }
        default:
          break;
      }
    };

    const applyStatus = (status: SidecarStatus) => {
      // Task ids start again at task_1 in a new engine process, so the previous
      // process's live events would be shown under the next task.
      if (status.alive && status.pid) {
        if (sidecarPidRef.current !== null && sidecarPidRef.current !== status.pid) {
          setTimeline([]);
          setTaskPrompt('');
          setActiveTaskId(null);
          setApprovals({});
          setTaskState('idle');
        }
        sidecarPidRef.current = status.pid;
      }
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
        // The engine restarts after every settings save, including saves made by
        // the setup guide, so reload what Settings shows too.
        refreshSettings();
      }
    };

    const offEvent = window.dive.onEvent((event) => {
      if (mounted) {
        handleEvent(event);
      }
    });
    const offStatus = window.dive.onStatus((status) => {
      if (mounted) {
        applyStatus(status);
      }
    });
    const offTask = window.dive.onConsoleTask((task) => {
      if (!mounted) {
        return;
      }
      setTaskPrompt(task.text);
      setActiveTaskId(task.taskId);
      setTimeline((previous) =>
        previous.filter((entry) => entry.event.taskId === task.taskId),
      );
      setApprovals({});
      setTaskState('idle');
      setSelection({ kind: 'live' });
      setSearchQuery('');
      setError(null);
      setHistoryDetail(null);
      setHistoryError(null);
      void refreshRuns();
    });
    const offNavigate = window.dive.onConsoleNavigate((section) => {
      if (!mounted) {
        return;
      }
      if (section === 'settings') {
        setView('settings');
        setDirtySettingsGroups([]);
        refreshSettings();
      } else if (section === 'history') {
        setDetailEpoch((value) => value + 1);
        void openHistoryFromBar();
      } else {
        setDetailEpoch((value) => value + 1);
        setView('tasks');
        setDirtySettingsGroups([]);
        if (hasLiveRef.current) {
          setSelection({ kind: 'live' });
        }
        void refreshRuns();
      }
    });
    const offVoice = window.dive.onVoiceEvent((event) => {
      if (event.type === 'voice_state' && event.state) {
        setVoiceState(event.state);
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
    refreshSettings();
    void refreshRuns();

    return () => {
      mounted = false;
      offEvent();
      offStatus();
      offTask();
      offNavigate();
      offVoice();
    };
  }, [refreshConfig, refreshRuns, refreshSettings]);

  useEffect(() => {
    if (!sidecarAlive) {
      setVoiceState('idle');
    }
  }, [sidecarAlive]);

  useEffect(() => {
    if (!isRunning) {
      return;
    }
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [isRunning]);

  const selectedHistoryRunId =
    selection?.kind === 'history' ? selection.runId : null;

  useEffect(() => {
    if (!selectedHistoryRunId) {
      setHistoryDetail(null);
      setHistoryLoading(false);
      setHistoryError(null);
      return;
    }
    let cancelled = false;
    setHistoryLoading(true);
    setHistoryError(null);
    setHistoryDetail(null);
    window.dive
      .getRun(selectedHistoryRunId)
      .then((result) => {
        if (!cancelled) {
          setHistoryDetail(result);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setHistoryError(errorMessage(err));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setHistoryLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedHistoryRunId]);

  useEffect(() => {
    if (selection?.kind === 'live' && !hasLive) {
      setSelection(
        visibleRuns.length > 0 ? { kind: 'history', runId: visibleRuns[0].runId } : null,
      );
      return;
    }
    if (!selection && !hasLive && !runsLoading && visibleRuns.length > 0) {
      setSelection({ kind: 'history', runId: visibleRuns[0].runId });
    }
  }, [selection, hasLive, runsLoading, visibleRuns]);

  useEffect(() => {
    if (searchFocusNonce === 0 || view !== 'tasks') {
      return;
    }
    const frame = window.requestAnimationFrame(() => {
      searchInputRef.current?.focus();
      searchInputRef.current?.select();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [searchFocusNonce, view]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) {
        return;
      }
      if (event.key === 'Escape' && view === 'settings') {
        event.preventDefault();
        setView('tasks');
        setDirtySettingsGroups([]);
        return;
      }
      const target = event.target;
      const typing =
        target instanceof HTMLElement &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable);
      if (
        event.key === '/' &&
        view === 'tasks' &&
        !typing &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.altKey
      ) {
        event.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [view]);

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

  function openSettingsView() {
    setView('settings');
    setDirtySettingsGroups([]);
    refreshSettings();
  }

  function leaveSettingsView() {
    setView('tasks');
    setDirtySettingsGroups([]);
  }

  function handleSettingsSaved(snapshot: SettingsSnapshot) {
    setSettingsSnapshot(snapshot);
    setError(null);
    setTimeline([]);
    setTaskPrompt('');
    setActiveTaskId(null);
    setApprovals({});
    setTaskState('idle');
    if (selection?.kind === 'live') {
      setSelection(null);
    }
    refreshConfig();
    void refreshRuns();
  }

  function handleSelectLive() {
    setSelection({ kind: 'live' });
    setError(null);
  }

  function handleSelectRun(runId: string) {
    setSelection({ kind: 'history', runId });
    setError(null);
    setHistoryError(null);
  }

  function handleSearchChange(value: string) {
    setSearchQuery(value);
  }

  async function handleClearHistory() {
    setClearingHistory(true);
    setError(null);
    try {
      await window.dive.clearRuns();
      setRuns([]);
      setConfirmClearHistory(false);
      setHistoryDetail(null);
      if (selection?.kind === 'history') {
        setSelection(hasLive ? { kind: 'live' } : null);
      }
    } catch (err) {
      setError(errorMessage(err));
      setConfirmClearHistory(false);
    } finally {
      setClearingHistory(false);
    }
  }

  const sidebarLiveTask: SidebarLiveTask | null = hasLive
    ? (() => {
        const info = liveStatusInfo(taskState);
        const pending = isRunning && taskState === 'idle';
        return {
          prompt: taskPrompt,
          statusLabel: pending ? 'working' : info.sidebarLabel,
          statusClass: pending ? 'working' : info.cls,
          duration: liveDurationText,
          running: isRunning,
        };
      })()
    : null;

  const liveStatus = liveStatusInfo(taskState);
  const liveHeader: TaskDetailHeader = {
    prompt: taskPrompt,
    status: liveStatus.headerLabel,
    statusClass: liveStatus.cls,
    duration: liveDurationText,
    startedAt: liveStartedMs !== undefined ? formatStarted(liveStartedMs) : undefined,
    runtime: config ? `${config.mode ?? 'runtime'} / ${config.model ?? 'model'}` : undefined,
    policy: config?.policy,
    taskId: activeTaskId ?? undefined,
  };

  const liveTaskEvents = useMemo<TaskDetailEvent[]>(
    () =>
      timeline.map((entry) => ({
        event: entry.event,
        receivedAt: entry.receivedAt,
        timeLabel: entry.time,
      })),
    [timeline],
  );

  const approvalStack =
    pendingApprovals.length > 0 ? (
      <section className="approval-stack">
        {pendingApprovals.map((approval) => (
          <div className="approval-card" key={approval.requestId}>
            <div className="approval-header">
              <span className="approval-badge">Review required</span>
              <span className="ev-tool-name">
                {describeApprovalAction(approval.name ?? '', approval.input)}
              </span>
            </div>
            {approval.reason && <div className="approval-reason">{approval.reason}</div>}
            <pre className="approval-input">
              {JSON.stringify(approval.input ?? {}, null, 2)}
            </pre>
            <div className="approval-actions">
              <button
                type="button"
                className="primary-button"
                disabled={Boolean(confirming[approval.requestId ?? ''])}
                onClick={() =>
                  approval.requestId && void handleConfirm(approval.requestId, true)
                }
              >
                Allow
              </button>
              <button
                type="button"
                className="stop-button"
                disabled={Boolean(confirming[approval.requestId ?? ''])}
                onClick={() =>
                  approval.requestId && void handleConfirm(approval.requestId, false)
                }
              >
                Deny
              </button>
            </div>
          </div>
        ))}
      </section>
    ) : null;

  let taskView: ReactNode;
  if (selection?.kind === 'history') {
    if (historyError) {
      taskView = (
        <div className="task-detail">
          <div className="panel loading-panel">
            <div className="error-banner">{historyError}</div>
          </div>
        </div>
      );
    } else {
      const meta = historyDetail?.meta;
      const status = meta ? historyStatus(meta) : { label: 'loading', cls: 'idle' };
      const header: TaskDetailHeader = {
        prompt: meta?.text ?? '',
        status: status.label,
        statusClass: status.cls,
        duration: meta ? historyDuration(meta) : '—',
        startedAt: meta ? formatStarted(meta.startedAt) : undefined,
        runtime: meta ? `${meta.mode ?? '—'} / ${meta.model ?? '—'}` : undefined,
        policy: meta?.policy,
        runId: meta?.runId,
        taskId: meta?.taskId,
      };
      const events: TaskDetailEvent[] = historyDetail
        ? historyDetail.events.map((event) => ({
            event,
            timeLabel: formatEventTime(event),
          }))
        : [];
      taskView = (
        <TaskDetail
          taskKey={`history:${selection.runId}:${detailEpoch}`}
          header={header}
          events={events}
          savedRunId={selection.runId}
          loading={historyLoading}
          emptyStepsText="No readable steps in this run."
          canReplay
        />
      );
    }
  } else if (selection?.kind === 'live' && hasLive) {
    taskView = (
      <TaskDetail
        taskKey={`live:${activeTaskId ?? 'pending'}:${detailEpoch}`}
        header={liveHeader}
        events={liveTaskEvents}
        savedRunId={liveSavedRunId}
        approvals={approvalStack}
        autoScrollRaw
        emptyStepsText="Submit a task to see readable steps."
      />
    );
  } else {
    taskView = (
      <div className="tasks-empty">
        <div className="tasks-empty-mark" aria-hidden="true">
          ↗
        </div>
        <h2>No task selected</h2>
        <p>
          Start a task from the Dive Bar with text or voice. Press <kbd>Ctrl</kbd>{' '}
          <kbd>Alt</kbd> <kbd>Space</kbd> to show the Dive Bar.
        </p>
      </div>
    );
  }

  return (
    <div className="app-frame">
      <TitleBar />
      <div className="console-shell">
        <ConsoleSidebar
        view={view}
        activeSettingsGroup={settingsGroup}
        dirtyGroups={dirtySettingsGroups}
        onSelectGroup={setSettingsGroup}
        onBackToTasks={leaveSettingsView}
        onOpenSettings={openSettingsView}
        sidecarAlive={sidecarAlive}
        sidecarMessage={sidecarMessage}
        voiceState={voiceState}
        config={config}
        liveTask={sidebarLiveTask}
        selection={selection}
        onSelectLive={handleSelectLive}
        onSelectRun={handleSelectRun}
        runs={visibleRuns}
        savedRunsCount={runs.length}
        runsLoading={runsLoading}
        runsError={runsError}
        onRetryRuns={() => void refreshRuns()}
        searchQuery={searchQuery}
        onSearchChange={handleSearchChange}
        searchInputRef={searchInputRef}
        confirmClear={confirmClearHistory}
        clearing={clearingHistory}
        onRequestClear={() => setConfirmClearHistory(true)}
        onCancelClear={() => setConfirmClearHistory(false)}
        onConfirmClear={() => void handleClearHistory()}
      />

      <main className="console-content">
        {view === 'settings' ? (
          <SettingsView
            snapshot={settingsSnapshot}
            activeGroup={settingsGroup}
            platform={window.dive.platform}
            sidecarAlive={sidecarAlive}
            running={isRunning}
            voiceBusy={voiceState !== 'idle'}
            config={config}
            onDirtyGroupsChange={setDirtySettingsGroups}
            onSaved={handleSettingsSaved}
          />
        ) : (
          <div className="tasks-view">
            {error && <div className="error-banner">{error}</div>}
            {taskView}
          </div>
        )}
        </main>
      </div>
    </div>
  );
}
