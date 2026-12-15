import type { RefObject } from 'react';
import type { ConfigView, RunMeta, VoiceState } from '../shared/rpc';
import { SETTINGS_GROUPS, type SettingsGroupId } from './settingsMeta';

export type TaskSelection = { kind: 'live' } | { kind: 'history'; runId: string };

export interface SidebarLiveTask {
  prompt: string;
  statusLabel: string;
  statusClass: string;
  duration: string;
  running: boolean;
}

interface ConsoleSidebarProps {
  view: 'tasks' | 'settings';
  activeSettingsGroup: SettingsGroupId;
  dirtyGroups: SettingsGroupId[];
  onSelectGroup: (group: SettingsGroupId) => void;
  onBackToTasks: () => void;
  onOpenSettings: () => void;
  sidecarAlive: boolean;
  sidecarMessage: string;
  voiceState: VoiceState;
  config: ConfigView | null;
  liveTask: SidebarLiveTask | null;
  selection: TaskSelection | null;
  onSelectLive: () => void;
  onSelectRun: (runId: string) => void;
  runs: RunMeta[];
  savedRunsCount: number;
  runsLoading: boolean;
  runsError: string | null;
  onRetryRuns: () => void;
  searchQuery: string;
  onSearchChange: (value: string) => void;
  searchInputRef: RefObject<HTMLInputElement | null>;
  confirmClear: boolean;
  clearing: boolean;
  onRequestClear: () => void;
  onCancelClear: () => void;
  onConfirmClear: () => void;
}

function parseDate(value: string | undefined): Date | null {
  if (!value) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

function dayBucket(date: Date, todayStart: number, yesterdayStart: number): 'today' | 'yesterday' | 'earlier' {
  const time = date.getTime();
  if (time >= todayStart) return 'today';
  if (time >= yesterdayStart) return 'yesterday';
  return 'earlier';
}

function formatDurationMs(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const totalSeconds = Math.floor(ms / 1000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function runDuration(run: RunMeta): string {
  if (!run.finishedAt) return '—';
  const start = parseDate(run.startedAt);
  const end = parseDate(run.finishedAt);
  if (!start || !end) return '—';
  return formatDurationMs(end.getTime() - start.getTime());
}

function runStatus(run: RunMeta): { label: string; cls: string } {
  switch (run.finishReason) {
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
      return { label: run.finishReason, cls: 'error' };
  }
}

function runTimeLabel(run: RunMeta, bucket: 'today' | 'yesterday' | 'earlier'): string {
  const date = parseDate(run.startedAt);
  if (!date) return '—';
  const time = date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  if (bucket === 'earlier') {
    return `${date.getMonth() + 1}/${date.getDate()} ${time}`;
  }
  return time;
}

export default function ConsoleSidebar({
  view,
  activeSettingsGroup,
  dirtyGroups,
  onSelectGroup,
  onBackToTasks,
  onOpenSettings,
  sidecarAlive,
  sidecarMessage,
  voiceState,
  config,
  liveTask,
  selection,
  onSelectLive,
  onSelectRun,
  runs,
  savedRunsCount,
  runsLoading,
  runsError,
  onRetryRuns,
  searchQuery,
  onSearchChange,
  searchInputRef,
  confirmClear,
  clearing,
  onRequestClear,
  onCancelClear,
  onConfirmClear,
}: ConsoleSidebarProps) {
  const now = new Date();
  const todayStartDate = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const yesterdayStartDate = new Date(todayStartDate);
  yesterdayStartDate.setDate(todayStartDate.getDate() - 1);
  const todayStart = todayStartDate.getTime();
  const yesterdayStart = yesterdayStartDate.getTime();

  const query = searchQuery.trim().toLowerCase();
  const filteredRuns = query
    ? runs.filter((run) => (run.text || '(empty task)').toLowerCase().includes(query))
    : runs;

  const buckets: { key: 'today' | 'yesterday' | 'earlier'; label: string; items: RunMeta[] }[] = [
    { key: 'today', label: 'Today', items: [] },
    { key: 'yesterday', label: 'Yesterday', items: [] },
    { key: 'earlier', label: 'Earlier', items: [] },
  ];
  for (const run of filteredRuns) {
    const date = parseDate(run.startedAt);
    const bucket = date ? dayBucket(date, todayStart, yesterdayStart) : 'earlier';
    buckets.find((item) => item.key === bucket)?.items.push(run);
  }

  const renderTaskRow = (run: RunMeta) => {
    const status = runStatus(run);
    const date = parseDate(run.startedAt);
    const bucket = date ? dayBucket(date, todayStart, yesterdayStart) : 'earlier';
    const selected = selection?.kind === 'history' && selection.runId === run.runId;
    return (
      <button
        type="button"
        key={run.runId}
        className={`task-row ${selected ? 'selected' : ''}`}
        data-run-id={run.runId}
        aria-current={selected ? 'true' : undefined}
        onClick={() => onSelectRun(run.runId)}
      >
        <div className="task-row-top">
          <span className={`task-row-status-dot status-${status.cls}`} aria-hidden="true" />
          <span className="task-row-title">{run.text || '(empty task)'}</span>
          <span className="task-row-time">{runTimeLabel(run, bucket)}</span>
        </div>
        <div className="task-row-meta">
          <span className={`task-row-state status-${status.cls}`}>{status.label}</span>
          <span className="task-row-duration">{runDuration(run)}</span>
          {run.model && <span className="task-row-model">{run.model}</span>}
        </div>
      </button>
    );
  };

  return (
    <aside className="console-sidebar">
      <div className="sidebar-brand">
        <div className="brand-mark">↗</div>
        <div>
          <div className="brand-title">iCode Dive</div>
          <div className="brand-subtitle">computer-use runtime</div>
        </div>
      </div>

      {view === 'tasks' ? (
        <>
          <div className="sidebar-search">
            <span className="sidebar-search-icon" aria-hidden="true">
              ⌕
            </span>
            <input
              ref={searchInputRef}
              type="search"
              value={searchQuery}
              placeholder="Search tasks…"
              aria-label="Search tasks"
              onChange={(event) => onSearchChange(event.target.value)}
            />
            {searchQuery ? (
              <button
                type="button"
                className="sidebar-search-clear"
                aria-label="Clear search"
                onClick={() => onSearchChange('')}
              >
                ×
              </button>
            ) : (
              <kbd className="sidebar-search-key">/</kbd>
            )}
          </div>

          <div className="sidebar-list-scroll">
            {runsLoading && <div className="sidebar-empty">Loading tasks…</div>}
            {!runsLoading && runsError && (
              <div className="sidebar-error">
                <span>{runsError}</span>
                <button type="button" className="small-button" onClick={onRetryRuns}>
                  Retry
                </button>
              </div>
            )}
            {!runsLoading && !runsError && (
              <>
                {liveTask && (
                  <div className="task-group">
                    <div className="task-group-header">
                      <span>Current</span>
                    </div>
                    <button
                      type="button"
                      className={`task-row task-row-live ${
                        selection?.kind === 'live' ? 'selected' : ''
                      } ${liveTask.running ? 'is-running' : ''}`}
                      data-run-id="live"
                      aria-current={selection?.kind === 'live' ? 'true' : undefined}
                      onClick={onSelectLive}
                    >
                      <div className="task-row-top">
                        <span
                          className={`task-row-status-dot status-${liveTask.statusClass}`}
                          aria-hidden="true"
                        />
                        <span className="task-row-title">
                          {liveTask.prompt || '(empty task)'}
                        </span>
                        <span className="task-row-live-badge">
                          {liveTask.running ? 'LIVE' : 'CURRENT'}
                        </span>
                      </div>
                      <div className="task-row-meta">
                        <span className={`task-row-state status-${liveTask.statusClass}`}>
                          {liveTask.statusLabel}
                        </span>
                        <span className="task-row-duration">{liveTask.duration}</span>
                      </div>
                    </button>
                  </div>
                )}

                {buckets.map((bucket) =>
                  bucket.items.length > 0 ? (
                    <div className="task-group" key={bucket.key}>
                      <div className="task-group-header">
                        <span>{bucket.label}</span>
                        <span className="task-group-count">{bucket.items.length}</span>
                      </div>
                      {bucket.items.map(renderTaskRow)}
                    </div>
                  ) : null,
                )}

                {filteredRuns.length === 0 && (
                  <div className="sidebar-empty">
                    {query
                      ? `No tasks match “${searchQuery.trim()}”.`
                      : 'No saved tasks yet. Start one from the Dive Bar.'}
                  </div>
                )}
              </>
            )}
          </div>

          <div className="sidebar-clear-zone">
            {confirmClear ? (
              <div className="clear-confirm" role="alertdialog" aria-label="Clear history confirmation">
                <div className="clear-confirm-text">
                  Clear {savedRunsCount} saved run{savedRunsCount === 1 ? '' : 's'}? This cannot be
                  undone.
                </div>
                <div className="clear-confirm-actions">
                  <button
                    type="button"
                    className="stop-button"
                    data-action="confirm-clear-history"
                    onClick={onConfirmClear}
                    disabled={clearing}
                  >
                    {clearing ? 'Clearing…' : 'Clear history'}
                  </button>
                  <button
                    type="button"
                    className="small-button"
                    data-action="cancel-clear-history"
                    onClick={onCancelClear}
                    disabled={clearing}
                  >
                    Cancel
                  </button>
                </div>
              </div>
            ) : (
              savedRunsCount > 0 && (
                <button
                  type="button"
                  className="sidebar-clear-button"
                  data-action="request-clear-history"
                  onClick={onRequestClear}
                >
                  Clear history
                </button>
              )
            )}
          </div>
        </>
      ) : (
        <div className="sidebar-settings-nav">
          <button
            type="button"
            className="sidebar-back-button"
            onClick={onBackToTasks}
          >
            ← Back to tasks
          </button>
          <div className="sidebar-settings-title">Settings</div>
          <nav className="settings-nav" aria-label="Settings sections">
            {SETTINGS_GROUPS.map((group) => {
              const active = group.id === activeSettingsGroup;
              return (
                <button
                  type="button"
                  key={group.id}
                  className={`settings-nav-item ${active ? 'active' : ''}`}
                  data-settings-nav={group.id}
                  aria-current={active ? 'page' : undefined}
                  onClick={() => onSelectGroup(group.id)}
                >
                  <span className="settings-nav-icon" aria-hidden="true">
                    {group.icon}
                  </span>
                  <span className="settings-nav-label">{group.label}</span>
                  {dirtyGroups.includes(group.id) && (
                    <span
                      className="sidebar-dirty-dot"
                      title="Unsaved changes in this section"
                      aria-label="Unsaved changes"
                    />
                  )}
                </button>
              );
            })}
          </nav>
        </div>
      )}

      <footer className="sidebar-footer">
        <div className="sidebar-runtime">
          <div className="sidebar-runtime-row">
            <span
              className={`runtime-dot ${sidecarAlive ? 'alive' : 'dead'}`}
              aria-hidden="true"
            />
            <span className="runtime-label">
              {sidecarAlive ? 'Runtime online' : 'Runtime offline'}
            </span>
            {voiceState !== 'idle' && (
              <span className={`voice-pill voice-${voiceState}`}>
                {voiceState === 'processing' ? 'transcribing' : 'listening'}
              </span>
            )}
          </div>
          <div className="sidebar-runtime-meta" title={sidecarMessage}>
            {sidecarAlive
              ? `${config?.model || 'model'} · ${config?.policy || 'policy'}`
              : sidecarMessage || 'sidecar unavailable'}
          </div>
          {view === 'tasks' && (
            <button
              type="button"
              className="sidebar-settings-button"
              data-action="open-settings"
              onClick={onOpenSettings}
            >
              <span aria-hidden="true">⚙</span>
              <span>Settings</span>
              {dirtyGroups.length > 0 && (
                <span className="sidebar-dirty-dot" title="Unsaved settings" />
              )}
            </button>
          )}
        </div>
      </footer>
    </aside>
  );
}
