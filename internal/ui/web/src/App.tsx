import { CircleAlert } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import * as api from './api';
import type { BuildResult, Folder, Kind, Options, OtherMod, Override, Update, View } from './api';
import { ActionBar } from './components/ActionBar';
import type { Busy } from './components/ActionBar';
import { Nav, pageFromHash, pageLabel } from './components/Nav';
import type { Page } from './components/Nav';
import { plural } from './format';
import { startHeartbeat } from './heartbeat';
import { ExceptionsPage } from './pages/ExceptionsPage';
import { ModsPage } from './pages/ModsPage';
import { RemovePage } from './pages/RemovePage';

const SAVE_DELAY_MS = 250; // options are saved this long after the last change

export function App() {
  const [page, setPage] = useState<Page>(() => pageFromHash(location.hash));
  const [opts, setOpts] = useState<Options | null>(null);
  const [updates, setUpdates] = useState<Update[]>([]);
  const [folders, setFolders] = useState<Folder[]>([]);
  const [view, setView] = useState<View | null>(null); // what the server says about the current options
  const [built, setBuilt] = useState<BuildResult | null>(null); // the build made since the last change
  const [note, setNote] = useState(''); // what the last build or set-aside means for the user, until the next change
  const [uninstalled, setUninstalled] = useState(false); // the build was uninstalled since the last change
  const [busy, setBusy] = useState<Busy | null>(null); // what is running
  const [error, setError] = useState('');
  const [offline, setOffline] = useState(false);
  const [exceptionKind, setExceptionKind] = useState<Kind>('items');
  const [exceptionFolders, setExceptionFolders] = useState<Partial<Record<Kind, string>>>({});

  // The newest options, for the delayed save: state would be a render behind.
  const latest = useRef<Options | null>(null);
  const saveTimer = useRef(0);
  const saveSeq = useRef(0);

  useEffect(() => {
    const onHash = () => setPage(pageFromHash(location.hash));
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  useEffect(() => {
    document.title = `TF Sweep: ${pageLabel(page)}`;
  }, [page]);

  useEffect(() => startHeartbeat((alive) => setOffline(!alive)), []);

  useEffect(() => {
    let current = true;
    api.getState().then(
      (state) => {
        if (!current) return;
        latest.current = state.options;
        setOpts(state.options);
        setUpdates(state.updates);
        setFolders(state.folders);
        setView(state.view);
        setError(
          state.config_error
            ? `Saved settings could not be read, defaults are shown: ${state.config_error}`
            : (state.view_error ?? ''),
        );
      },
      (err: unknown) => {
        if (current) setError(api.errorText(err));
      },
    );
    return () => {
      current = false;
    };
  }, []);

  const save = useCallback(async () => {
    clearTimeout(saveTimer.current);
    const options = latest.current;
    if (!options) return;
    const seq = ++saveSeq.current;
    try {
      const next = await api.saveOptions(options);
      if (seq === saveSeq.current) setView(next); // otherwise a newer change is on its way
    } catch (err) {
      if (seq === saveSeq.current) setError(api.errorText(err));
    }
  }, []);

  const change = useCallback(
    (patch: Partial<Options>) => {
      if (!latest.current) return;
      const next = { ...latest.current, ...patch };
      latest.current = next;
      setOpts(next);
      setBuilt(null);
      setUninstalled(false);
      setNote('');
      setError('');
      clearTimeout(saveTimer.current);
      saveTimer.current = window.setTimeout(save, SAVE_DELAY_MS);
    },
    [save],
  );

  const setOverride = useCallback(
    (kind: Kind, id: number, override: Override) => {
      const o = latest.current;
      if (!o) return;
      const [keepKey, removeKey] = api.LISTS[kind];
      const keep = o[keepKey].filter((x) => x !== id);
      const remove = o[removeKey].filter((x) => x !== id);
      if (override === 'keep') keep.push(id);
      if (override === 'remove') remove.push(id);
      change({ [keepKey]: keep, [removeKey]: remove });
    },
    [change],
  );

  async function build() {
    const options = latest.current;
    if (!options) return;
    clearTimeout(saveTimer.current);
    const seq = ++saveSeq.current; // the build saves the options itself
    setBusy('build');
    setError('');
    try {
      const res = await api.build(options);
      if (seq === saveSeq.current) {
        setView(res.view);
        setBuilt(res);
        setUninstalled(false);
        const notes = [
          res.replaced.length > 0 && `Removed ${plural(res.replaced.length, 'other install', 'other installs')}: ${res.replaced.join(', ')}.`,
          options.output === 'preloader' &&
            `Next, in Cueki's Preloader: tick tfsweep in the addons list, pick it for every particle file it offers, turn off "Attempt to automatically fix broken models" if it is on, then install.`,
        ];
        setNote(notes.filter(Boolean).join(' '));
      }
    } catch (err) {
      setError(api.errorText(err));
    }
    setBusy(null);
  }

  async function uninstall() {
    const options = latest.current;
    if (!options) return;
    setBusy('uninstall');
    setError('');
    setNote('');
    try {
      setView(await api.uninstall(options));
      setBuilt(null);
      setUninstalled(true);
    } catch (err) {
      setError(api.errorText(err));
    }
    setBusy(null);
  }

  async function setAside(mod: OtherMod) {
    const options = latest.current;
    if (!options) return;
    const ok = confirm(
      `Move "${mod.title}" out of the way? Its files are kept in TF Sweep's settings folder and can be moved back.`,
    );
    if (!ok) return;
    setBusy('set-aside');
    setError('');
    try {
      const res = await api.setAside(options, mod.name);
      setView(res.view);
      setNote(`Moved "${mod.title}" to ${res.moved_to}`);
    } catch (err) {
      setError(api.errorText(err));
    }
    setBusy(null);
  }

  const shownError = offline
    ? 'TF Sweep is no longer running. Start it again.'
    : error || view?.status_error || view?.others_error || '';

  if (!opts) {
    return shownError ? (
      <main className="page">
        <div className="alert" role="alert">
          <CircleAlert className="icon" aria-hidden="true" />
          <span>{shownError}</span>
        </div>
      </main>
    ) : null;
  }

  const exceptions = Object.values(api.LISTS).reduce((n, [keep, remove]) => n + new Set([...opts[keep], ...opts[remove]]).size, 0);
  const others = view?.others ?? [];

  return (
    <>
      <Nav page={page} exceptions={exceptions} others={others.length} />
      {/* In the app window this is what scrolls, under a fixed title bar (app.css). */}
      <div className="scroller">
        <main className="page" key={page}>
          {page === 'remove' && (
            <RemovePage opts={opts} view={view} updates={updates} onChange={change} />
          )}
          {page === 'exceptions' && (
            <ExceptionsPage
              opts={opts}
              folders={folders}
              kind={exceptionKind}
              onKind={setExceptionKind}
              folder={exceptionFolders[exceptionKind] ?? ''}
              onFolder={(date) => setExceptionFolders((f) => ({ ...f, [exceptionKind]: date }))}
              onOverride={setOverride}
              onError={setError}
            />
          )}
          {page === 'mods' && (
            <ModsPage opts={opts} view={view} busy={busy !== null} onChange={change} onSetAside={setAside} />
          )}
        </main>
      </div>
      <ActionBar
        view={view}
        built={built}
        uninstalled={uninstalled}
        note={note}
        error={shownError}
        busy={busy}
        onBuild={build}
        onUninstall={uninstall}
      />
    </>
  );
}
