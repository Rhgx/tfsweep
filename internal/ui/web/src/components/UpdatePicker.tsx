import { Search } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { updateImageUrl } from '../api';
import type { Update } from '../api';
import { formatDate, plural } from '../format';

// Dates match written either way ("2014-12-22" or "Dec 22, 2014").
function matches({ name, date }: Update, words: string[]): boolean {
  const text = `${name} ${date} ${formatDate(date)}`.toLowerCase();
  return words.every((w) => text.includes(w));
}

interface UpdatePickerProps {
  updates: Update[]; // newest first
  value: string; // the era, "" for today
  disabled: boolean; // no category removes by update
  onChange: (era: string) => void;
}

export function UpdatePicker({ updates, value, disabled, onChange }: UpdatePickerProps) {
  const list = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState('');
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = words.length > 0 ? updates.filter((u) => matches(u, words)) : updates;

  // Start with the saved choice in view; it may be far down the list.
  useEffect(() => {
    const el = list.current;
    const row = el?.querySelector<HTMLElement>('label:has(input:checked)');
    if (el && row) el.scrollTop = row.offsetTop - (el.clientHeight - row.offsetHeight) / 2;
  }, []);

  return (
    <section className={disabled ? 'panel picker disabled' : 'panel picker'}>
      <div className="picker-head">
        <h2 className="head" id="h-era">
          Newer than
        </h2>
        <div className="search">
          <Search className="icon" aria-hidden="true" />
          <input
            type="search"
            aria-label="Search updates"
            placeholder="Search updates"
            spellCheck={false}
            autoComplete="off"
            disabled={disabled}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              if (list.current) list.current.scrollTop = 0;
            }}
          />
        </div>
      </div>
      <div className="updates" role="radiogroup" aria-labelledby="h-era" ref={list}>
        {words.length === 0 && (
          <label className="update today">
            <input
              type="radio"
              name="era"
              value=""
              checked={value === ''}
              disabled={disabled}
              onChange={() => onChange('')}
            />
            <span className="update-name">Today</span>
          </label>
        )}
        {shown.map((u) => (
          <Choice key={u.date} {...u} value={value} disabled={disabled} onChange={onChange} />
        ))}
        {words.length > 0 && shown.length === 0 && <p className="empty">No matches</p>}
      </div>
    </section>
  );
}

interface ChoiceProps extends Update {
  value: string;
  disabled: boolean;
  onChange: (era: string) => void;
}

function addedText({ cosmetics, action_items, effects }: Update): string {
  return [
    cosmetics > 0 && plural(cosmetics, 'cosmetic', 'cosmetics'),
    action_items > 0 && plural(action_items, 'action item', 'action items'),
    effects > 0 && plural(effects, 'effect', 'effects'),
  ]
    .filter(Boolean)
    .join(', ');
}

export function UpdateThumb({ date, image, fallback }: { date: string; image: boolean; fallback?: string }) {
  const [broken, setBroken] = useState(false);
  return image && !broken ? (
    <img
      className="thumb"
      src={updateImageUrl(date)}
      alt=""
      width={72}
      height={48}
      loading="lazy"
      onError={() => setBroken(true)}
    />
  ) : (
    <span className="thumb" aria-hidden="true">
      {fallback ?? date.slice(0, 4)}
    </span>
  );
}

function Choice({ value, disabled, onChange, ...u }: ChoiceProps) {
  const { date, name, image } = u;
  const details = [name && formatDate(date), addedText(u)].filter(Boolean).join(' · ');
  return (
    <label className="update">
      <input
        type="radio"
        name="era"
        value={date}
        checked={date === value}
        disabled={disabled}
        onChange={() => onChange(date)}
      />
      <UpdateThumb date={date} image={image} />
      <span className="update-text">
        <span className="update-name">{name || formatDate(date)}</span>
        {details && <span className="update-date">{details}</span>}
      </span>
    </label>
  );
}
