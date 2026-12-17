import React from 'react';
import { createRoot } from 'react-dom/client';
import App from './App';
import { I18nProvider } from './i18n/I18nProvider';
import './styles.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(
  <React.StrictMode>
    <I18nProvider
      initialLocale={window.dive.locale}
      subscribe={window.dive.onLocaleChange}
    >
      <App />
    </I18nProvider>
  </React.StrictMode>,
);
