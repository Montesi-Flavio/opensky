import { createRoot } from 'react-dom/client';
import OnboardingApp from './OnboardingApp';
import { I18nProvider } from './i18n/I18nProvider';
import './onboarding.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(
  <I18nProvider
    initialLocale={window.dive.locale}
    subscribe={window.dive.onLocaleChange}
    titleKey="app.title.setup"
  >
    <OnboardingApp />
  </I18nProvider>,
);
