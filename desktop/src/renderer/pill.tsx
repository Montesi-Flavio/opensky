import { createRoot } from 'react-dom/client';
import PillApp from './PillApp';
import { I18nProvider } from './i18n/I18nProvider';
import './pill.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(
  <I18nProvider
    initialLocale={window.pill.locale}
    subscribe={window.pill.onLocaleChange}
    titleKey="app.title.approval"
  >
    <PillApp />
  </I18nProvider>,
);
