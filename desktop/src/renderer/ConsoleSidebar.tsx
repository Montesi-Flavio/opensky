import type { RefObject } from 'react';
import type { ConfigView, RunMeta } from '../shared/rpc';
import { formatClock, formatMonthDay, type Locale, type Translate } from '../shared/i18n';
import { localizeStatusMessage } from '../shared/i18n/errors';
import { useI18n } from './i18n/I18nProvider';
import { SETTINGS_GROUPS, type SettingsGroupId } from './settingsMeta';

export type TaskSelection = { kind: 'history'; runId: string };

interface ConsoleSidebarProps {
  view: 'tasks' | 'settings';
  activeSettingsGroup: SettingsGroupId;
  dirtyGroups: SettingsGroupId[];
  onSelectGroup: (group: SettingsGroupId) => void;
  onBackToTasks: () => void;
  onOpenSettings: () => void;
  sidecarAlive: boolean;
  sidecarMessage: string;
  config: ConfigView | null;
  selection: TaskSelection | null;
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

function runStatus(run: RunMeta, t: Translate): { label: string; cls: string } {
  switch (run.finishReason) {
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
      return { label: run.finishReason, cls: 'error' };
  }
}

function runTimeLabel(
  run: RunMeta,
  bucket: 'today' | 'yesterday' | 'earlier',
  locale: Locale,
): string {
  const date = parseDate(run.startedAt);
  if (!date) return '—';
  const time = formatClock(date, locale);
  if (bucket === 'earlier') {
    return `${formatMonthDay(date, locale)} ${time}`;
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
  config,
  selection,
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
  const { locale, t } = useI18n();
  const now = new Date();
  const todayStartDate = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const yesterdayStartDate = new Date(todayStartDate);
  yesterdayStartDate.setDate(todayStartDate.getDate() - 1);
  const todayStart = todayStartDate.getTime();
  const yesterdayStart = yesterdayStartDate.getTime();

  const query = searchQuery.trim().toLowerCase();
  const emptySessionLabel = t('sidebar.emptySession');
  const filteredRuns = query
    ? runs.filter((run) => (run.text || emptySessionLabel).toLowerCase().includes(query))
    : runs;

  const buckets: { key: 'today' | 'yesterday' | 'earlier'; label: string; items: RunMeta[] }[] = [
    { key: 'today', label: t('sidebar.bucket.today'), items: [] },
    { key: 'yesterday', label: t('sidebar.bucket.yesterday'), items: [] },
    { key: 'earlier', label: t('sidebar.bucket.earlier'), items: [] },
  ];
  for (const run of filteredRuns) {
    const date = parseDate(run.startedAt);
    const bucket = date ? dayBucket(date, todayStart, yesterdayStart) : 'earlier';
    buckets.find((item) => item.key === bucket)?.items.push(run);
  }

  const localizedSidecarMessage = sidecarMessage
    ? localizeStatusMessage(sidecarMessage, locale)
    : t('sidebar.sidecarUnavailable');

  const renderTaskRow = (run: RunMeta) => {
    const status = runStatus(run, t);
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
          <span className="task-row-title">{run.text || emptySessionLabel}</span>
          <span className="task-row-time">{runTimeLabel(run, bucket, locale)}</span>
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
              placeholder={t('sidebar.searchPlaceholder')}
              aria-label={t('sidebar.searchAria')}
              onChange={(event) => onSearchChange(event.target.value)}
            />
            {searchQuery ? (
              <button
                type="button"
                className="sidebar-search-clear"
                aria-label={t('sidebar.clearSearch')}
                onClick={() => onSearchChange('')}
              >
                ×
              </button>
            ) : (
              <kbd className="sidebar-search-key">/</kbd>
            )}
          </div>

          <div className="sidebar-list-scroll">
            {runsLoading && <div className="sidebar-empty">{t('sidebar.loading')}</div>}
            {!runsLoading && runsError && (
              <div className="sidebar-error">
                <span>{runsError}</span>
                <button type="button" className="small-button" onClick={onRetryRuns}>
                  {t('common.retry')}
                </button>
              </div>
            )}
            {!runsLoading && !runsError && (
              <>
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
                      ? t('sidebar.noMatch', { query: searchQuery.trim() })
                      : t('sidebar.noSessions')}
                  </div>
                )}
              </>
            )}
          </div>

          <div className="sidebar-clear-zone">
            {confirmClear ? (
              <div
                className="clear-confirm"
                role="alertdialog"
                aria-label={t('sidebar.clearConfirmAria')}
              >
                <div className="clear-confirm-text">
                  {t(
                    savedRunsCount === 1
                      ? 'sidebar.clearConfirmOne'
                      : 'sidebar.clearConfirmMany',
                    { count: savedRunsCount },
                  )}
                </div>
                <div className="clear-confirm-actions">
                  <button
                    type="button"
                    className="stop-button"
                    data-action="confirm-clear-history"
                    onClick={onConfirmClear}
                    disabled={clearing}
                  >
                    {clearing ? t('sidebar.clearing') : t('sidebar.clearHistory')}
                  </button>
                  <button
                    type="button"
                    className="small-button"
                    data-action="cancel-clear-history"
                    onClick={onCancelClear}
                    disabled={clearing}
                  >
                    {t('common.cancel')}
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
                  {t('sidebar.clearHistory')}
                </button>
              )
            )}
          </div>
        </>
      ) : (
        <div className="sidebar-settings-nav">
          <button type="button" className="sidebar-back-button" onClick={onBackToTasks}>
            {t('sidebar.backToSessions')}
          </button>
          <div className="sidebar-settings-title">{t('sidebar.settingsTitle')}</div>
          <nav className="settings-nav" aria-label={t('sidebar.settingsSectionsAria')}>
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
                  <span className="settings-nav-label">{t(group.labelKey)}</span>
                  {dirtyGroups.includes(group.id) && (
                    <span
                      className="sidebar-dirty-dot"
                      title={t('sidebar.unsavedSectionTitle')}
                      aria-label={t('sidebar.unsavedSectionAria')}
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
            <span className={`runtime-dot ${sidecarAlive ? 'alive' : 'dead'}`} aria-hidden="true" />
            <span className="runtime-label">
              {sidecarAlive ? t('sidebar.runtimeOnline') : t('sidebar.runtimeOffline')}
            </span>
          </div>
          <div className="sidebar-runtime-meta" title={localizedSidecarMessage}>
            {sidecarAlive
              ? `${config?.bridge || 'desktop'} · ${config?.policy || 'review'}`
              : localizedSidecarMessage}
          </div>
          {view === 'tasks' && (
            <button
              type="button"
              className="sidebar-settings-button"
              data-action="open-settings"
              onClick={onOpenSettings}
            >
              <span aria-hidden="true">⚙</span>
              <span>{t('sidebar.settingsButton')}</span>
              {dirtyGroups.length > 0 && (
                <span
                  className="sidebar-dirty-dot"
                  title={t('sidebar.unsavedSettingsTitle')}
                />
              )}
            </button>
          )}
        </div>
      </footer>
    </aside>
  );
}
