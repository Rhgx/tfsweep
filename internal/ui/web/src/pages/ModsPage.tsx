import { TriangleAlert } from 'lucide-react';
import { useState } from 'react';
import type { Options, OtherMod, Output, View } from '../api';
import { Segmented } from '../components/Segmented';
import { plural } from '../format';

const OUTPUTS: readonly (readonly [Output, string])[] = [
  ['custom', 'tf/custom'],
  ['preloader', "Cueki's Preloader"],
];

interface ModsPageProps {
  opts: Options;
  view: View | null;
  busy: boolean;
  onChange: (patch: Partial<Options>) => void;
  onSetAside: (mod: OtherMod) => void;
}

export function ModsPage({ opts, view, busy, onChange, onSetAside }: ModsPageProps) {
  const [folder, setFolder] = useState(opts.preloader_path);
  const others = view?.others ?? [];

  return (
    <div className="columns">
      <section className="panel" aria-labelledby="l-output">
        <div className="row wide">
          <span className="label" id="l-output">
            Output
          </span>
          <Segmented
            name="output"
            value={opts.output}
            choices={OUTPUTS}
            labelledBy="l-output"
            neutral
            onChange={(output) => onChange({ output })}
          />
        </div>
        {opts.output === 'preloader' && (
          <div className="row wide">
            <label className="label" htmlFor="preloader-path">
              Preloader folder
            </label>
            <input
              id="preloader-path"
              type="text"
              spellCheck={false}
              autoComplete="off"
              value={folder}
              placeholder={opts.preloader_path ? '' : (view?.out_path ?? '')}
              onChange={(e) => {
                setFolder(e.target.value);
                onChange({ preloader_path: e.target.value.trim() });
              }}
            />
          </div>
        )}
        <div className="group">
          <label className="row">
            <span className="label">Replace other installs</span>
            <input
              type="checkbox"
              checked={!opts.keep_other_builds}
              onChange={(e) => onChange({ keep_other_builds: !e.target.checked })}
            />
          </label>
          {/* Builds of this tool under an older name or at the other output, removed by the next build. */}
          {view && view.other_builds.length > 0 && (
            <ul className="builds">
              {view.other_builds.map((path) => (
                <li key={path} title={path}>
                  {path}
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <section className="panel" aria-labelledby="h-others">
        <h2 className="head" id="h-others">
          Other mods with the same files
        </h2>
        {others.length === 0 ? (
          <p className="empty">None</p>
        ) : (
          <ul className="others">
            {others.map((mod) => (
              <li key={mod.name}>
                <span className="name" title={mod.example ? `${mod.name}: ${mod.example}` : mod.name}>
                  {mod.title}
                </span>
                {mod.error ? (
                  <span className="shared warn" title={mod.error}>
                    <TriangleAlert className="icon" aria-hidden="true" />
                    Could not be read
                    <span className="sr-only">: {mod.error}</span>
                  </span>
                ) : (
                  <span className="shared">{plural(mod.shared, 'shared file', 'shared files')}</span>
                )}
                {mod.managed ? (
                  // The preloader settles these itself: its own VPK, and one particle mod per file.
                  <span className="managed">{mod.name.startsWith('particles/') ? 'Pick in list' : 'In preloader'}</span>
                ) : (
                  <button type="button" aria-label={`Set aside ${mod.title}`} disabled={busy} onClick={() => onSetAside(mod)}>
                    Set aside
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
        {others.some((mod) => mod.name.startsWith('particles/')) && (
          <p className="hint">Picking tfsweep for a particle file replaces the other mod's changes to that file.</p>
        )}
      </section>
    </div>
  );
}
