import { CircleHelp } from 'lucide-react';
import { useEffect, useId, useState } from 'react';
import type { ReactNode } from 'react';

interface HelpTipProps {
  label: string; // names the button for screen readers
  // Plain text, or markup for a longer explanation: <strong>, <em> and <code> inside, and one <span> per
  // paragraph. The tip sits inside a row's <label>, so it takes inline elements only.
  text: ReactNode;
}

export function HelpTip({ label, text }: HelpTipProps) {
  const id = useId();
  const [hover, setHover] = useState(false);
  const [focus, setFocus] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const open = (hover || focus) && !dismissed;

  // On the document: under the pointer alone, the button does not get the key.
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDismissed(true);
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [open]);

  return (
    <span
      className="tip"
      onMouseEnter={() => {
        setHover(true);
        setDismissed(false);
      }}
      onMouseLeave={() => setHover(false)}
    >
      <button
        type="button"
        className="tip-button"
        aria-label={label}
        aria-describedby={id}
        onFocus={() => {
          setFocus(true);
          setDismissed(false);
        }}
        onBlur={() => setFocus(false)}
        onClick={() => setDismissed(false)}
      >
        <CircleHelp className="icon" aria-hidden="true" />
      </button>
      <span className="tip-text" role="tooltip" id={id} aria-hidden={!open} data-open={open || undefined}>
        {text}
      </span>
    </span>
  );
}
