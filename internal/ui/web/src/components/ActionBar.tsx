import { CircleAlert, CircleCheck, Hammer, Info, LoaderCircle, Trash2, TriangleAlert } from 'lucide-react';
import type { BuildResult, View } from '../api';
import { formatSize, plural } from '../format';

export type Busy = 'build' | 'uninstall' | 'set-aside';

interface ActionBarProps {
  view: View | null;
  built: BuildResult | null;
  uninstalled: boolean; // the build was uninstalled since the last change
  note: string;
  error: string;
  busy: Busy | null;
  onBuild: () => void;
  onUninstall: () => void;
}

type Tone = 'plain' | 'ok' | 'warn';

const BUSY_TEXT: Record<Busy, string> = {
  build: 'Building',
  uninstall: 'Uninstalling',
  'set-aside': 'Moving the mod',
};

function status(view: View | null, built: BuildResult | null, uninstalled: boolean): { text: string; tone: Tone } {
  if (built) return { text: `Built ${formatSize(built.bytes)} in ${built.seconds.toFixed(1)} s`, tone: 'ok' };
  if (uninstalled) return { text: 'Uninstalled', tone: 'ok' };
  if (view?.installed && view.stale) return { text: 'Game updated since this build', tone: 'warn' };
  if (view?.installed && view.changed) return { text: 'Settings changed since this build', tone: 'plain' };
  if (view?.installed) return { text: 'Installed, up to date', tone: 'ok' };
  if (view && !view.removes) return { text: 'Nothing to remove', tone: 'plain' };
  if (view) return { text: 'Not installed', tone: 'plain' };
  return { text: '', tone: 'plain' };
}

export function ActionBar({ view, built, uninstalled, note, error, busy, onBuild, onUninstall }: ActionBarProps) {
  const { text, tone } = status(view, built, uninstalled);
  const warnings = built?.warnings ?? [];
  const installed = view?.installed ?? false;
  const warningCount = warnings.length > 0 ? plural(warnings.length, 'warning', 'warnings') : '';

  return (
    <footer className="dock">
      <div className="dock-inner">
        {/* One region that is always present says what is running and how it ended; regions that come
            and go with their text are not announced reliably. Errors are alerts of their own. */}
        <div className="sr-only" role="status">
          {busy ? BUSY_TEXT[busy] : [text, note, warningCount].filter(Boolean).map((part) => <p key={part}>{part}</p>)}
        </div>
        {error && (
          <div className="alert" role="alert">
            <CircleAlert className="icon" aria-hidden="true" />
            <span>{error}</span>
          </div>
        )}
        {note && (
          <div className="note">
            <Info className="icon" aria-hidden="true" />
            <span>{note}</span>
          </div>
        )}
        {warnings.length > 0 && (
          <details className="warnings">
            <summary>{warningCount}</summary>
            <ul>
              {warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          </details>
        )}
        <div className="actions">
          <div className={`status ${tone}`}>
            {tone === 'warn' && <TriangleAlert className="icon" aria-hidden="true" />}
            {tone === 'ok' && <CircleCheck className="icon" aria-hidden="true" />}
            {text}
          </div>
          {installed && (
            <button type="button" className={busy === 'uninstall' ? 'busy' : undefined} disabled={busy !== null} onClick={onUninstall}>
              {busy === 'uninstall' ? (
                <LoaderCircle className="icon spin" aria-hidden="true" />
              ) : (
                <Trash2 className="icon" aria-hidden="true" />
              )}
              Uninstall
            </button>
          )}
          <button
            type="button"
            className={busy === 'build' ? 'primary busy' : 'primary'}
            disabled={busy !== null || !view?.removes}
            onClick={onBuild}
          >
            {busy === 'build' ? (
              <LoaderCircle className="icon spin" aria-hidden="true" />
            ) : (
              <Hammer className="icon" aria-hidden="true" />
            )}
            {busy === 'build' ? 'Building' : installed ? 'Rebuild' : 'Build'}
          </button>
        </div>
      </div>
    </footer>
  );
}
