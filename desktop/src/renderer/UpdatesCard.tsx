import type { UpdateState } from '../shared/updates';
import type { Translate } from '../shared/i18n';
import { useI18n } from './i18n/I18nProvider';
import { useUpdates } from './useUpdates';

export function updateStatusText(state: UpdateState, t: Translate): string {
  switch (state.status) {
    case 'disabled':
      return t('settings.updates.disabled');
    case 'idle':
      return t('settings.updates.idle');
    case 'checking':
      return t('settings.updates.checking');
    case 'not-available':
      return t('settings.updates.notAvailable');
    case 'available':
      return t('settings.updates.available', { version: state.version ?? '' });
    case 'downloading':
      return t('settings.updates.downloading', { percent: state.percent ?? 0 });
    case 'downloaded':
      return t('settings.updates.downloaded', { version: state.version ?? '' });
    case 'error':
      return t('settings.updates.error', { message: state.message ?? '' });
    default:
      return '';
  }
}

export function UpdatesBanner() {
  const { t } = useI18n();
  const updates = useUpdates();
  const state = updates.state;
  if (
    state === null ||
    (state.status !== 'available' &&
      state.status !== 'downloading' &&
      state.status !== 'downloaded')
  ) {
    return null;
  }
  return (
    <div className="update-banner" role="status">
      <span className="update-banner-text">{updateStatusText(state, t)}</span>
      {state.status === 'available' && (
        <button type="button" className="small-button" onClick={updates.download}>
          {t('settings.updates.download')}
        </button>
      )}
      {state.status === 'downloaded' && (
        <button type="button" className="small-button active" onClick={updates.install}>
          {t('settings.updates.install')}
        </button>
      )}
    </div>
  );
}

export default function UpdatesCard() {
  const { t } = useI18n();
  const updates = useUpdates();
  const state = updates.state;
  const supported = state?.supported === true;
  const status = state?.status ?? 'disabled';
  const checking = status === 'checking';
  const downloading = status === 'downloading';
  const downloaded = status === 'downloaded';

  return (
    <section className="settings-card" data-card="updates">
      <div className="settings-card-title">{t('settings.updates.title')}</div>
      <div className="settings-update-row">
        <span className="update-status-text">{state ? updateStatusText(state, t) : t('settings.updates.checking')}</span>
        <div className="settings-update-actions">
          <button
            type="button"
            className="small-button"
            data-action="check-updates"
            disabled={!supported || checking || downloading || downloaded}
            onClick={updates.check}
          >
            {checking ? t('settings.updates.checking') : t('settings.updates.check')}
          </button>
          {state?.status === 'available' && (
            <button type="button" className="small-button active" data-action="download-update" onClick={updates.download}>
              {t('settings.updates.download')}
            </button>
          )}
          {state?.status === 'downloaded' && (
            <button type="button" className="small-button active" data-action="install-update" onClick={updates.install}>
              {t('settings.updates.install')}
            </button>
          )}
        </div>
      </div>
      {downloading && (
        <div className="update-progress" aria-label={t('settings.updates.progressAria')}>
          <div
            className="update-progress-bar"
            style={{ width: `${Math.max(0, Math.min(100, state?.percent ?? 0))}%` }}
          />
        </div>
      )}
      <label className="settings-toggle updates-toggle">
        <input
          type="checkbox"
          data-setting="updates-auto-check"
          checked={state?.autoCheck ?? true}
          disabled={!supported}
          onChange={(event) => updates.setAutoCheck(event.target.checked)}
        />
        <span className="settings-toggle-track" aria-hidden="true">
          <span className="settings-toggle-thumb" />
        </span>
        <span className="settings-toggle-copy">
          <span className="settings-field-label">{t('settings.updates.autoCheck')}</span>
          <span className="settings-field-hint">{t('settings.updates.autoCheckHint')}</span>
        </span>
      </label>
    </section>
  );
}
