import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import './app.css';
import { inAppWindow } from './titlebar';

// The app window lays the page out as a window: a fixed title bar over a scrolling page (app.css).
if (inAppWindow) document.documentElement.classList.add('app-window');

const root = document.getElementById('root');
if (!root) throw new Error('index.html has no #root element');
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
