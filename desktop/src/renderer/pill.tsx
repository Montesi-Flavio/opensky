import { createRoot } from 'react-dom/client';
import PillApp from './PillApp';
import './pill.css';

const container = document.getElementById('root');
if (!container) {
  throw new Error('root element not found');
}

createRoot(container).render(<PillApp />);
