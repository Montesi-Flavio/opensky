import { createRoot } from 'react-dom/client';
import OverlayApp from './OverlayApp';
import { I18nProvider } from './i18n/I18nProvider';
import './overlay.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(
  <I18nProvider
    initialLocale={window.overlay.locale}
    subscribe={window.overlay.onLocaleChange}
    titleKey="app.title.overlay"
  >
    <OverlayApp />
  </I18nProvider>,
);
