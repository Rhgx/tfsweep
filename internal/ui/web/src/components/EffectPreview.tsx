import { X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { errorText } from '../api';
import { effectScene, loadEffect } from '../preview/effect';
import { loadFigure } from '../preview/figure';
import type { UnusualStaging } from '../preview/particles/preview';
import { Stage } from '../preview/stage';
import { addThumbnail, THUMBNAIL_SIZE } from '../preview/thumbnails';
import { Segmented } from './Segmented';

type Mode = 'effect' | 'player';

const MODES: readonly (readonly [Mode, string])[] = [
  ['effect', 'Effect only'],
  ['player', 'On a player'],
];

let lastMode: Mode = 'player';

interface EffectThumbProps {
  id: number;
  name: string;
  staging: UnusualStaging;
  onOpen: () => void;
}

export function EffectThumb({ id, name, staging, onOpen }: EffectThumbProps) {
  const ref = useRef<HTMLCanvasElement>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    const canvas = ref.current;
    if (!canvas) return;
    setError('');
    return addThumbnail(canvas, id, staging, setError);
  }, [id, staging]);
  return (
    <button type="button" className="thumb" aria-label={`Preview ${name}`} title={error || undefined} onClick={onOpen}>
      <canvas ref={ref} width={THUMBNAIL_SIZE} height={THUMBNAIL_SIZE} />
    </button>
  );
}

interface EffectPreviewProps {
  id: number;
  name: string;
  type: string;
  staging: UnusualStaging;
  onClose: () => void;
}

const PREVIEW_SIZE = 480; // CSS pixels, at most; square

export function EffectPreview({ id, name, type, staging, onClose }: EffectPreviewProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [mode, setMode] = useState<Mode>(lastMode);
  const [error, setError] = useState('');

  const stage = useRef<Stage | null>(null);

  useEffect(() => {
    dialog.current?.showModal();
  }, []);

  useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const s = new Stage(el);
    const size = Math.min(PREVIEW_SIZE, el.clientWidth || PREVIEW_SIZE);
    s.setSize(size, size);
    stage.current = s;
    return () => {
      stage.current = null;
      s.dispose();
    };
  }, []);

  useEffect(() => {
    const s = stage.current;
    if (!s) return;
    let cancelled = false;
    let frame = 0;
    let release = () => {};
    setError('');
    const figure = mode === 'player' ? loadFigure('soldier') : Promise.resolve(null);
    Promise.all([loadEffect(id), figure]).then(
      ([effect, fig]) => {
        if (cancelled) {
          fig?.dispose();
          return;
        }
        const scene = effectScene(effect, staging, fig, 1);
        release = () => {
          scene.dispose();
          fig?.dispose();
        };
        let last = performance.now();
        const tick = (now: number) => {
          frame = requestAnimationFrame(tick);
          scene.update(Math.min(0.1, (now - last) / 1000));
          last = now;
          s.render(scene.scene, scene.camera);
        };
        frame = requestAnimationFrame(tick);
      },
      (err: unknown) => {
        if (!cancelled) setError(errorText(err));
      },
    );
    return () => {
      cancelled = true;
      cancelAnimationFrame(frame);
      release();
    };
  }, [id, staging, mode]);

  return (
    <dialog ref={dialog} className="preview" aria-label={`${name} preview`} onClose={onClose}>
      <div className="preview-head">
        <h2>{name}</h2>
        <span className="type">{type}</span>
        <button type="button" className="icon-button" aria-label="Close" onClick={() => dialog.current?.close()}>
          <X className="icon" aria-hidden="true" />
        </button>
      </div>
      <div className="preview-controls">
        <Segmented
          name="preview-mode"
          value={mode}
          choices={MODES}
          label="Show"
          neutral
          onChange={(m) => {
            lastMode = m;
            setMode(m);
          }}
        />
      </div>
      <canvas ref={canvas} className="preview-canvas" />
      {error && <p className="preview-error">{error}</p>}
    </dialog>
  );
}
