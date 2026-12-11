import { Copy, Minus, Square, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import type { MouseEvent } from 'react';
import { windowAction } from '../titlebar';
import type { WindowAction } from '../titlebar';

// The native frame keeps the other edges, so only the top edge has resize grips.
export function WindowControls() {
  const [maximized, setMaximized] = useState(false);

  useEffect(() => {
    const update = () => {
      windowAction('state').then(setMaximized, () => {});
    };
    update();
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  }, []);

  const act = (action: WindowAction) => () => {
    windowAction(action).then(setMaximized, () => {});
  };
  const grip = (action: WindowAction) => (e: MouseEvent) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation(); // not a drag of the bar
    windowAction(action).catch(() => {});
  };

  return (
    <>
      {!maximized && (
        <>
          <div className="grip n" aria-hidden="true" onMouseDown={grip('resize-top')} />
          <div className="grip nw" aria-hidden="true" onMouseDown={grip('resize-top-left')} />
          <div className="grip ne" aria-hidden="true" onMouseDown={grip('resize-top-right')} />
        </>
      )}
      <div className="window-buttons">
        <button type="button" aria-label="Minimize" title="Minimize" onClick={act('minimize')}>
          <Minus className="icon" aria-hidden="true" />
        </button>
        <button
          type="button"
          aria-label={maximized ? 'Restore' : 'Maximize'}
          title={maximized ? 'Restore' : 'Maximize'}
          onClick={act('maximize')}
        >
          {maximized ? <Copy className="icon" aria-hidden="true" /> : <Square className="icon" aria-hidden="true" />}
        </button>
        <button type="button" className="close" aria-label="Close" title="Close" onClick={act('close')}>
          <X className="icon" aria-hidden="true" />
        </button>
      </div>
    </>
  );
}
