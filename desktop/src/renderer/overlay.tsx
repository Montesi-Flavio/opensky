import { createRoot } from 'react-dom/client';
import OverlayApp from './OverlayApp';
import './overlay.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(<OverlayApp />);
