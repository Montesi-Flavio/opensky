import { createRoot } from 'react-dom/client';
import BarApp from './BarApp';
import './bar.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(<BarApp />);
