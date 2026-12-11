import { ChevronLeft, Search } from 'lucide-react';
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import * as api from '../api';
import type { Folder, FolderSection, Kind, Options, Override, SearchRow } from '../api';
import { Segmented } from '../components/Segmented';
import { UpdateThumb } from '../components/UpdatePicker';
import { formatDate, plural } from '../format';
import { stagingFor } from '../preview/staging';

// Loaded lazily: three.js and the particle engine are only needed once an effect is listed.
const EffectThumb = lazy(() => import('../components/EffectPreview').then((m) => ({ default: m.EffectThumb })));
const EffectPreview = lazy(() => import('../components/EffectPreview').then((m) => ({ default: m.EffectPreview })));

const SEARCH_DELAY_MS = 150;

const KINDS: readonly (readonly [Kind, string])[] = [
  ['items', 'Items'],
  ['effects', 'Effects'],
  ['warpaints', 'War paints'],
  ['sheens', 'Sheens'],
  ['spells', 'Spells'],
];

const PLACEHOLDERS: Readonly<Record<Kind, string>> = {
  items: 'Search items or updates',
  effects: 'Search effects or updates',
  warpaints: 'Search weapons or classes',
  sheens: 'Search weapons or classes',
  spells: 'Search spells',
};

const COLUMNS: Readonly<Record<Kind, readonly string[]>> = {
  items: ['', 'Item', 'Added', 'Status', ''],
  effects: ['', 'Effect', 'Type', 'Added', 'Status', ''],
  warpaints: ['', 'Weapon', 'Status', ''],
  sheens: ['', 'Weapon', 'Status', ''],
  spells: ['Spell', 'Status', ''],
};

type Browsable = 'items' | 'effects';
const browsable = (kind: Kind): kind is Browsable => kind === 'items' || kind === 'effects';
const hasIcon = (kind: Kind) => kind === 'items' || kind === 'warpaints' || kind === 'sheens';

const queryWords = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);
const hasWords = (text: string, words: string[]) => words.every((w) => text.toLowerCase().includes(w));

interface ExceptionsPageProps {
  opts: Options;
  folders: Folder[];
  kind: Kind;
  onKind: (kind: Kind) => void;
  folder: string; // the update open in this kind's tab, "" for none
  onFolder: (date: string) => void;
  onOverride: (kind: Kind, id: number, override: Override) => void;
  onError: (message: string) => void;
}

export function ExceptionsPage({ opts, folders, kind, onKind, folder, onFolder, onOverride, onError }: ExceptionsPageProps) {
  const [text, setText] = useState('');
  const [query, setQuery] = useState(''); // the text, once typing has paused
  const [previewing, setPreviewing] = useState<SearchRow | null>(null);
  const previewStaging = stagingFor(previewing?.type);
  const open = browsable(kind) ? folders.find((f) => f.date === folder && added(f, kind) > 0) : undefined;

  useEffect(() => {
    const timer = setTimeout(() => setQuery(text.trim()), SEARCH_DELAY_MS);
    return () => clearTimeout(timer);
  }, [text]);

  function showFolder(date: string) {
    setText('');
    setQuery('');
    onFolder(date);
    window.scrollTo(0, 0);
    document.querySelector('.scroller')?.scrollTo(0, 0);
  }

  const placeholder = open ? `Search ${folderName(open)}` : PLACEHOLDERS[kind];
  return (
    <>
      <div className="bar">
        <Segmented name="kind" value={kind} choices={KINDS} label="Kind" neutral onChange={onKind} />
        <div className="search">
          <Search className="icon" aria-hidden="true" />
          <input
            type="search"
            aria-label={placeholder}
            placeholder={placeholder}
            spellCheck={false}
            autoComplete="off"
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </div>
      </div>
      {open && browsable(kind) ? (
        <FolderView
          key={`${kind} ${open.date}`}
          kind={kind}
          folder={open}
          opts={opts}
          words={queryWords(query)}
          onBack={() => showFolder('')}
          onOverride={onOverride}
          onPreview={setPreviewing}
          onError={onError}
        />
      ) : (
        <KindResults
          kind={kind}
          opts={opts}
          query={query}
          folders={folders}
          onOpenFolder={showFolder}
          onOverride={onOverride}
          onPreview={setPreviewing}
          onError={onError}
        />
      )}
      {previewing && previewStaging && (
        <Suspense>
          <EffectPreview
            id={previewing.id}
            name={previewing.name}
            type={previewing.type ?? ''}
            staging={previewStaging}
            onClose={() => setPreviewing(null)}
          />
        </Suspense>
      )}
    </>
  );
}

const OTHER_NAME = 'Other';
const folderName = (f: Folder) => (f.date === api.OTHER_FOLDER ? OTHER_NAME : f.name || formatDate(f.date));
const folderWhen = (f: Folder) => (f.date === api.OTHER_FOLDER ? 'No release date' : formatDate(f.date));
const added = (f: Folder, kind: Browsable) => (kind === 'items' ? f.items : f.effects);
const addedText = (f: Folder, kind: Browsable) =>
  kind === 'items' ? plural(f.items, 'item', 'items') : plural(f.effects, 'effect', 'effects');

function FolderText({ folder, kind, heading }: { folder: Folder; kind: Browsable; heading?: boolean }) {
  // A card is a button, which may only hold inline elements.
  const [Wrap, Name] = heading ? (['div', 'h2'] as const) : (['span', 'span'] as const);
  return (
    <Wrap className="update-text">
      <Name className="update-name">{folderName(folder)}</Name>
      <span className="update-date">{folderWhen(folder)}</span>
      <span className="update-date">{addedText(folder, kind)}</span>
    </Wrap>
  );
}

function FolderThumb({ folder }: { folder: Folder }) {
  return <UpdateThumb date={folder.date} image={folder.image} fallback={folder.date === api.OTHER_FOLDER ? OTHER_NAME : undefined} />;
}

interface FolderGridProps {
  kind: Browsable;
  folders: Folder[];
  onOpen: (date: string) => void;
}

function FolderGrid({ kind, folders, onOpen }: FolderGridProps) {
  return (
    <ul className="folders" aria-label="Updates">
      {folders.map((f) => (
        <li key={f.date}>
          <button type="button" className="folder" onClick={() => onOpen(f.date)}>
            <FolderThumb folder={f} />
            <FolderText folder={f} kind={kind} />
          </button>
        </li>
      ))}
    </ul>
  );
}

interface FolderViewProps {
  kind: Browsable;
  folder: Folder;
  opts: Options;
  words: string[];
  onBack: () => void;
  onOverride: (kind: Kind, id: number, override: Override) => void;
  onPreview: (row: SearchRow) => void;
  onError: (message: string) => void;
}

function FolderView({ kind, folder, opts, words, onBack, onOverride, onPreview, onError }: FolderViewProps) {
  const [sections, setSections] = useState<FolderSection[] | null>(null);
  const seq = useRef(0);

  // Refetched when the options change, so row state follows each exception.
  useEffect(() => {
    const mine = ++seq.current;
    api.folder(opts, kind, folder.date).then(
      (s) => {
        if (mine === seq.current) setSections(s);
      },
      (err: unknown) => {
        if (mine === seq.current) onError(api.errorText(err));
      },
    );
  }, [opts, kind, folder.date, onError]);

  const shown = (sections ?? [])
    .map((s) => ({ ...s, rows: s.rows.filter((r) => hasWords(r.name, words)) }))
    .filter((s) => s.rows.length > 0);
  return (
    <>
      <div className="folder-head">
        <button type="button" onClick={onBack}>
          <ChevronLeft className="icon" aria-hidden="true" />
          Back
        </button>
        <FolderThumb folder={folder} />
        <FolderText folder={folder} kind={kind} heading />
      </div>
      {sections !== null && shown.length === 0 && <p className="panel empty">No matches</p>}
      {shown.map((s) => (
        <Section key={s.title} title={s.title} count={s.rows.length}>
          <ResultsList kind={s.kind} label={s.title} rows={s.rows} onOverride={onOverride} onPreview={onPreview} />
        </Section>
      ))}
      <p className="sr-only" role="status">
        {sections !== null && words.length > 0 ? plural(shown.reduce((n, s) => n + s.rows.length, 0), 'match', 'matches') : ''}
      </p>
    </>
  );
}

function Section({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  return (
    <section className="list-section" aria-label={title}>
      <h2 className="head">
        {title} {count !== undefined && <span className="tally">{count.toLocaleString('en-US')}</span>}
      </h2>
      {children}
    </section>
  );
}

interface KindResultsProps {
  kind: Kind;
  opts: Options;
  query: string;
  folders: Folder[];
  onOpenFolder: (date: string) => void;
  onOverride: (kind: Kind, id: number, override: Override) => void;
  onPreview: (row: SearchRow) => void;
  onError: (message: string) => void;
}

function KindResults({ kind, opts, query, folders, onOpenFolder, onOverride, onPreview, onError }: KindResultsProps) {
  const [result, setResult] = useState<{ kind: Kind; query: string; rows: SearchRow[] } | null>(null);

  // Rows stay listed after their exception is undone, until the query or kind changes.
  const listed = useRef<number[]>([]);
  const seq = useRef(0);

  useEffect(() => {
    listed.current = [];
  }, [kind, query]);

  useEffect(() => {
    const mine = ++seq.current;
    api.search({ options: opts, kind, q: query, include: query ? [] : listed.current }).then(
      (rows) => {
        if (mine !== seq.current) return;
        listed.current = rows.map((r) => r.id);
        setResult({ kind, query, rows });
      },
      (err: unknown) => {
        if (mine === seq.current) onError(api.errorText(err));
      },
    );
  }, [opts, kind, query, onError]);

  // Rows of another kind are hidden while the new ones load.
  const current = result?.kind === kind ? result : null;
  const rows = current?.rows ?? [];
  const status = <p className="sr-only" role="status">{current?.query ? plural(rows.length, 'match', 'matches') : ''}</p>;

  if (!browsable(kind)) {
    const label = current?.query ? 'Matches' : (KINDS.find(([k]) => k === kind)?.[1] ?? '');
    return (
      <>
        {kind === 'warpaints' && <p className="hint">War paints can only be kept or removed per weapon, not per paint.</p>}
        {current && rows.length === 0 ? (
          <p className="panel empty">No matches</p>
        ) : (
          rows.length > 0 && <ResultsList kind={kind} label={label} rows={rows} onOverride={onOverride} onPreview={onPreview} />
        )}
        {status}
      </>
    );
  }

  const words = queryWords(query);
  const updates = folders.filter((f) => added(f, kind) > 0 && (!query || hasWords(`${f.name} ${f.date} ${folderWhen(f)}`, words)));
  const noun = kind === 'items' ? 'Items' : 'Effects';
  return (
    <>
      {rows.length > 0 && (
        <Section title={current?.query ? noun : 'Exceptions'} count={rows.length}>
          <ResultsList kind={kind} label={current?.query ? 'Matches' : 'Exceptions'} rows={rows} onOverride={onOverride} onPreview={onPreview} />
        </Section>
      )}
      {updates.length > 0 && (
        <Section title="Updates" count={query ? updates.length : undefined}>
          <FolderGrid kind={kind} folders={updates} onOpen={onOpenFolder} />
        </Section>
      )}
      {current?.query && current.query === query && rows.length === 0 && updates.length === 0 && <p className="panel empty">No matches</p>}
      {status}
    </>
  );
}

interface ResultsListProps {
  kind: Kind;
  label: string;
  rows: SearchRow[];
  onOverride: (kind: Kind, id: number, override: Override) => void;
  onPreview: (row: SearchRow) => void;
}

// The headings are for the eye alone: each button's label names its row.
function ResultsList({ kind, label, rows, onOverride, onPreview }: ResultsListProps) {
  return (
    <div className={`results ${kind}`}>
      <div className="results-head" aria-hidden="true">
        {COLUMNS[kind].map((c, i) => (
          <span key={i} className={c === 'Added' ? 'year' : undefined}>
            {c}
          </span>
        ))}
      </div>
      <ul aria-label={label}>
        {rows.map((row) => (
          <Row key={row.id} kind={kind} row={row} onOverride={onOverride} onPreview={onPreview} />
        ))}
      </ul>
    </div>
  );
}

interface RowProps {
  kind: Kind;
  row: SearchRow;
  onOverride: (kind: Kind, id: number, override: Override) => void;
  onPreview: (row: SearchRow) => void;
}

function Row({ kind, row, onOverride, onPreview }: RowProps) {
  const [broken, setBroken] = useState(false);
  const next: Override = row.override ? '' : row.removed ? 'keep' : 'remove';
  const action = row.override ? 'Undo' : row.removed ? 'Keep' : 'Remove';
  const staging = kind === 'effects' ? stagingFor(row.type) : null;
  return (
    <li className={row.override ? 'exception' : undefined}>
      {kind === 'effects' &&
        (staging ? (
          <Suspense fallback={<span />}>
            <EffectThumb id={row.id} name={row.name} staging={staging} onOpen={() => onPreview(row)} />
          </Suspense>
        ) : (
          <span />
        ))}
      {hasIcon(kind) &&
        (row.icon && !broken ? (
          <img src={api.iconUrl(row.icon)} alt="" loading="lazy" onError={() => setBroken(true)} />
        ) : (
          <span />
        ))}
      <span className="name" title={row.also ? `${row.name}, with ${row.also}` : row.name}>
        {row.name}
        {row.also && <span className="also"> with {row.also}</span>}
      </span>
      {kind === 'effects' && <span className="type">{row.type}</span>}
      {(kind === 'items' || kind === 'effects') && <span className="year">{row.released.slice(0, 4)}</span>}
      <span className="state">{row.removed ? 'Removed' : 'Kept'}</span>
      {/* Every row has the same few actions: the name says which row a button belongs to. */}
      <button
        type="button"
        aria-label={`${action} ${row.name}${row.type ? `, ${row.type}` : ''}`}
        onClick={() => onOverride(kind, row.id, next)}
      >
        {action}
      </button>
    </li>
  );
}
