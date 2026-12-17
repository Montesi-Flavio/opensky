import { createRoot } from 'react-dom/client';
import BarApp from './BarApp';
import { I18nProvider } from './i18n/I18nProvider';
import './bar.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(
  <I18nProvider
    initialLocale={window.dive.locale}
    subscribe={window.dive.onLocaleChange}
  >
    <BarApp />
  </I18nProvider>,
);
