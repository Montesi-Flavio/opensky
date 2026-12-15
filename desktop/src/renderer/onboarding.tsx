import { createRoot } from 'react-dom/client';
import OnboardingApp from './OnboardingApp';
import './onboarding.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(<OnboardingApp />);
