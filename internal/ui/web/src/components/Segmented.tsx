import { useLayoutEffect, useRef, useState } from 'react';

interface SegmentedProps<T extends string> {
  name: string;
  value: T;
  choices: readonly (readonly [T, string])[];
  onChange: (value: T) => void;
  labelledBy?: string;
  label?: string;
  neutral?: boolean; // every choice is drawn like "Keep": picking one removes nothing
}

export function Segmented<T extends string>({ name, value, choices, onChange, labelledBy, label, neutral }: SegmentedProps<T>) {
  const track = useRef<HTMLDivElement>(null);
  const [thumb, setThumb] = useState<{ left: number; width: number; animate: boolean } | null>(null);
  const mounted = useRef(false);

  useLayoutEffect(() => {
    const el = track.current;
    if (!el) return;
    const measure = (animate: boolean) => {
      const checked = el.querySelector<HTMLInputElement>('input:checked');
      const host = checked?.parentElement;
      if (!host) return;
      setThumb((prev) =>
        prev && prev.left === host.offsetLeft && prev.width === host.offsetWidth
          ? prev
          : { left: host.offsetLeft, width: host.offsetWidth, animate },
      );
    };
    measure(mounted.current);
    mounted.current = true;
    const ro = new ResizeObserver(() => measure(false));
    ro.observe(el);
    return () => ro.disconnect();
  }, [value, choices]);

  const cls = [
    'seg',
    neutral ? 'neutral' : '',
    thumb ? 'has-thumb' : '',
  ]
    .filter(Boolean)
    .join(' ');
  const muted = neutral || value === 'off';

  return (
    <div className={cls} ref={track} role="radiogroup" aria-labelledby={labelledBy} aria-label={label}>
      {thumb && (
        <span
          className={`seg-thumb${muted ? ' muted' : ''}${thumb.animate ? ' animate' : ''}`}
          aria-hidden="true"
          style={{ width: thumb.width, transform: `translateX(${thumb.left}px)` }}
        />
      )}
      {choices.map(([choice, text]) => (
        <label key={choice}>
          <input type="radio" name={name} value={choice} checked={choice === value} onChange={() => onChange(choice)} />
          <span>{text}</span>
        </label>
      ))}
    </div>
  );
}
