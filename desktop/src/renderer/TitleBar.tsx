import { useEffect, useState } from 'react';
import { useI18n } from './i18n/I18nProvider';

function MinimizeIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 10 10" aria-hidden="true">
      <path d="M2 5h6" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
    </svg>
  );
}

function MaximizeIcon({ restored }: { restored: boolean }) {
  return (
    <svg
      width="13"
      height="13"
      viewBox="0 0 10 10"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.1"
      aria-hidden="true"
    >
      {restored ? (
        <>
          <rect x="2.2" y="3.2" width="4.8" height="4.8" rx="0.7" />
          <path d="M3.8 3.2V2.1c0-.4.3-.7.7-.7h3.4c.4 0 .7.3.7.7v3.4c0 .4-.3.7-.7.7H6.9" />
        </>
      ) : (
        <rect x="2.2" y="2.2" width="5.6" height="5.6" rx="0.8" />
      )}
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 10 10" aria-hidden="true">
      <path
        d="M2.2 2.2l5.6 5.6M7.8 2.2L2.2 7.8"
        stroke="currentColor"
        strokeWidth="1.2"
        strokeLinecap="round"
      />
    </svg>
  );
}

export default function TitleBar() {
  const { t } = useI18n();
  const controls = window.dive.windowControls;
  const isMac = window.dive.platform === 'darwin';
  const [maximized, setMaximized] = useState(false);

  useEffect(() => {
    let alive = true;
    controls
      .isMaximized()
      .then((value) => {
        if (alive) setMaximized(value);
      })
      .catch(() => undefined);
    const off = controls.onMaximizedChange(setMaximized);
    return () => {
      alive = false;
      off();
    };
  }, [controls]);

  useEffect(() => {
    document.documentElement.dataset.windowMaximized = maximized ? 'true' : 'false';
  }, [maximized]);

  return (
    <header
      className={`title-bar ${isMac ? 'is-mac' : ''}`}
      onDoubleClick={isMac ? undefined : () => controls.toggleMaximize()}
    >
      <div className="title-bar-brand">
        <span className="title-bar-mark" aria-hidden="true">
          ↗
        </span>
        <span className="title-bar-name">iCode Dive</span>
        <span className="title-bar-subtitle">{t('titlebar.subtitle')}</span>
      </div>
      <div className="title-bar-spacer" />
      {!isMac && (
        <div className="title-bar-controls" onDoubleClick={(event) => event.stopPropagation()}>
          <button
            type="button"
            className="title-bar-button"
            data-window-action="minimize"
            aria-label={t('common.minimize')}
            title={t('common.minimize')}
            onClick={() => controls.minimize()}
          >
            <MinimizeIcon />
          </button>
          <button
            type="button"
            className="title-bar-button"
            data-window-action="maximize"
            aria-label={maximized ? t('common.restore') : t('common.maximize')}
            title={maximized ? t('common.restore') : t('common.maximize')}
            onClick={() => controls.toggleMaximize()}
          >
            <MaximizeIcon restored={maximized} />
          </button>
          <button
            type="button"
            className="title-bar-button close"
            data-window-action="close"
            aria-label={t('common.close')}
            title={t('common.close')}
            onClick={() => controls.close()}
          >
            <CloseIcon />
          </button>
        </div>
      )}
    </header>
  );
}
