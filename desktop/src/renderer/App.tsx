import { useCallback, useEffect, useRef, useState } from 'react';
import type { ConfigView, RunGetResult, RunMeta, SidecarStatus } from '../shared/rpc';
import type { SettingsSnapshot } from '../shared/settings';
import { formatTime, type Locale, type Translate } from '../shared/i18n';
import { localizeErrorMessage, localizeStatusMessage } from '../shared/i18n/errors';
import ConsoleSidebar, { type TaskSelection } from './ConsoleSidebar';
import SettingsView from './SettingsView';
import TitleBar from './TitleBar';
import { UpdatesBanner } from './UpdatesCard';
import TaskDetail, { type TaskDetailEvent, type TaskDetailHeader } from './TaskDetail';
import { useI18n } from './i18n/I18nProvider';
import type { SettingsGroupId } from './settingsMeta';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function formatDurationMs(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) return '—';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const totalSeconds = Math.floor(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function formatStarted(value: string | number | undefined, locale: Locale): string {
  if (value === undefined) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return typeof value === 'string' ? value : '';
  return date.toLocaleString(locale, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function formatEventTime(event: { timestamp?: string }, locale: Locale): string {
  if (!event.timestamp) return '—';
  return formatTime(event.timestamp, locale);
}

function historyStatus(meta: RunMeta, t: Translate): { label: string; cls: string } {
  switch (meta.finishReason) {
    case 'done':
      return { label: t('status.run.done'), cls: 'done' };
    case 'failed':
      return { label: t('status.run.failed'), cls: 'error' };
    case 'stopped':
      return { label: t('status.run.stopped'), cls: 'stopped' };
    case undefined:
    case '':
      return { label: t('status.run.incomplete'), cls: 'error' };
    default:
      return { label: meta.finishReason, cls: 'error' };
  }
}

function historyDuration(meta: RunMeta): string {
  if (!meta.finishedAt) return '—';
  const start = new Date(meta.startedAt).getTime();
  const end = new Date(meta.finishedAt).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return '—';
  return formatDurationMs(end - start);
}

export default function App() {
  const { locale, t } = useI18n();
  const [sidecarAlive, setSidecarAlive] = useState(false);
  const [sidecarPid, setSidecarPid] = useState<number | undefined>(undefined);
  const [sidecarMessage, setSidecarMessage] = useState('starting sidecar…');
  const [config, setConfig] = useState<ConfigView | null>(null);
  const [view, setView] = useState<'tasks' | 'settings'>('tasks');
  const [selection, setSelection] = useState<TaskSelection | null>(null);
  const [runs, setRuns] = useState<RunMeta[]>([]);
  const [runsLoading, setRunsLoading] = useState(true);
  const [runsError, setRunsError] = useState<string | null>(null);
  const [searchQuery, setSearchQuery] = useState('');
  const [historyDetail, setHistoryDetail] = useState<RunGetResult | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState<string | null>(null);
  const [detailEpoch, setDetailEpoch] = useState(0);
  const [settingsSnapshot, setSettingsSnapshot] = useState<SettingsSnapshot | null>(null);
  const [settingsGroup, setSettingsGroup] = useState<SettingsGroupId>('model');
  const [dirtySettingsGroups, setDirtySettingsGroups] = useState<SettingsGroupId[]>([]);
  const [confirmClearHistory, setConfirmClearHistory] = useState(false);
  const [clearingHistory, setClearingHistory] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const refreshConfig = useCallback(() => {
    window.dive
      .getConfig()
      .then((value) => setConfig(value))
      .catch(() => undefined);
  }, []);

  const refreshSettings = useCallback(() => {
    window.dive
      .getSettings()
      .then((value) => setSettingsSnapshot(value))
      .catch(() => undefined);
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

  useEffect(() => {
    let mounted = true;
    const applyStatus = (status: SidecarStatus) => {
      setSidecarAlive(status.alive);
      setSidecarPid(status.pid);
      setSidecarMessage(status.alive ? '' : (status.message ?? 'sidecar disconnected'));
      if (status.alive) {
        refreshConfig();
        refreshSettings();
      }
    };
    const offStatus = window.dive.onStatus((status) => {
      if (mounted) applyStatus(status);
    });
    const offNavigate = window.dive.onConsoleNavigate((section) => {
      if (!mounted) return;
      if (section === 'settings') {
        setView('settings');
        setDirtySettingsGroups([]);
        refreshSettings();
      } else {
        setDetailEpoch((value) => value + 1);
        setView('tasks');
        setDirtySettingsGroups([]);
        void refreshRuns();
      }
    });
    window.dive
      .getStatus()
      .then((status) => {
        if (mounted) applyStatus(status);
      })
      .catch(() => undefined);
    window.dive
      .ping()
      .then(() => {
        if (mounted) {
          setSidecarAlive(true);
          setSidecarPid(undefined);
          setSidecarMessage('');
        }
      })
      .catch(() => undefined);
    refreshSettings();
    void refreshRuns();
    return () => {
      mounted = false;
      offStatus();
      offNavigate();
    };
  }, [refreshConfig, refreshRuns, refreshSettings]);

  useEffect(() => {
    if (!selection) {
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
      .getRun(selection.runId)
      .then((result) => {
        if (!cancelled) setHistoryDetail(result);
      })
      .catch((err) => {
        if (!cancelled) setHistoryError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setHistoryLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selection?.runId]);

  useEffect(() => {
    if (!selection && runs.length > 0) {
      setSelection({ kind: 'history', runId: runs[0].runId });
    }
    if (selection && !runsLoading && !runs.some((run) => run.runId === selection.runId)) {
      setSelection(runs.length > 0 ? { kind: 'history', runId: runs[0].runId } : null);
    }
  }, [runs, runsLoading, selection]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return;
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

  function handleSettingsSaved(snapshot: SettingsSnapshot) {
    setSettingsSnapshot(snapshot);
    setError(null);
    refreshConfig();
    void refreshRuns();
  }

  async function handleClearHistory() {
    setClearingHistory(true);
    setError(null);
    try {
      await window.dive.clearRuns();
      setRuns([]);
      setConfirmClearHistory(false);
      setHistoryDetail(null);
      setSelection(null);
    } catch (err) {
      setError(errorMessage(err));
      setConfirmClearHistory(false);
    } finally {
      setClearingHistory(false);
    }
  }

  const displaySidecarMessage = sidecarAlive
    ? sidecarPid
      ? t('status.connectedPid', { pid: sidecarPid })
      : t('status.connected')
    : localizeStatusMessage(sidecarMessage, locale);

  let taskView;
  if (selection) {
    if (historyError) {
      taskView = (
        <div className="task-detail">
          <div className="panel loading-panel">
            <div className="error-banner">{localizeErrorMessage(historyError, locale)}</div>
          </div>
        </div>
      );
    } else {
      const meta = historyDetail?.meta;
      const status = meta ? historyStatus(meta, t) : { label: t('status.run.loading'), cls: 'idle' };
      const header: TaskDetailHeader = {
        prompt: meta?.text ?? '',
        status: status.label,
        statusClass: status.cls,
        duration: meta ? historyDuration(meta) : '—',
        startedAt: meta ? formatStarted(meta.startedAt, locale) : undefined,
        runtime: meta ? `${meta.mode ?? '—'} / ${meta.model ?? '—'}` : undefined,
        policy: meta?.policy,
        runId: meta?.runId,
        taskId: meta?.taskId,
      };
      const events: TaskDetailEvent[] = historyDetail
        ? historyDetail.events.map((event) => ({
            event,
            timeLabel: formatEventTime(event, locale),
          }))
        : [];
      taskView = (
        <TaskDetail
          taskKey={`history:${selection.runId}:${detailEpoch}`}
          header={header}
          events={events}
          savedRunId={selection.runId}
          loading={historyLoading}
          emptyStepsText={t('task.emptySteps.history')}
          canReplay
        />
      );
    }
  } else {
    taskView = (
      <div className="tasks-empty">
        <div className="tasks-empty-mark" aria-hidden="true">
          ↗
        </div>
        <h2>{t('tasks.empty.title')}</h2>
        <p>
          {t('tasks.empty.bodyPrefix')}
          <kbd>{window.dive.platform === 'darwin' ? '⌘' : 'Ctrl'}</kbd> <kbd>Shift</kbd>{' '}
          <kbd>Space</kbd>
          {t('tasks.empty.bodyMiddle')}
          <kbd>Ctrl</kbd> <kbd>Alt</kbd> <kbd>Space</kbd>
          {t('tasks.empty.bodySuffix')}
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
          onBackToTasks={() => {
            setView('tasks');
            setDirtySettingsGroups([]);
          }}
          onOpenSettings={() => {
            setView('settings');
            setDirtySettingsGroups([]);
            refreshSettings();
          }}
          sidecarAlive={sidecarAlive}
          sidecarMessage={displaySidecarMessage}
          config={config}
          selection={selection}
          onSelectRun={(runId) => {
            setSelection({ kind: 'history', runId });
            setError(null);
            setHistoryError(null);
          }}
          runs={runs}
          savedRunsCount={runs.length}
          runsLoading={runsLoading}
          runsError={runsError ? localizeErrorMessage(runsError, locale) : null}
          onRetryRuns={() => void refreshRuns()}
          searchQuery={searchQuery}
          onSearchChange={setSearchQuery}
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
              running={false}
              config={config}
              onDirtyGroupsChange={setDirtySettingsGroups}
              onSaved={handleSettingsSaved}
            />
          ) : (
            <div className="tasks-view">
              <UpdatesBanner />
              {error && (
                <div className="error-banner">{localizeErrorMessage(error, locale)}</div>
              )}
              {taskView}
            </div>
          )}
        </main>
      </div>
    </div>
  );
}
