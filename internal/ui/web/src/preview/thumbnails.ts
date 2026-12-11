// One WebGL stage draws stills one at a time and copies each into its row's own 2D canvas.
import { errorText } from '../api';
import { effectScene, loadEffect, stageColor } from './effect';
import type { UnusualStaging } from './particles/preview';
import type { ParticleSprites } from './particles/util';
import { Stage } from './stage';

export const THUMBNAIL_SIZE = 44; // CSS pixels, square

interface Thumbnail {
  canvas: HTMLCanvasElement;
  context: CanvasRenderingContext2D;
  id: number;
  staging: UnusualStaging;
  visible: boolean;
  shown: string; // the key of the still in the canvas, "" for none
  failed: boolean;
  onError(message: string): void;
}

const thumbnails = new Set<Thumbnail>();
const stills = new Map<string, HTMLCanvasElement>();
let stage: Stage | null = null;
let drawing = false;

const observer = new IntersectionObserver((entries) => {
  for (const entry of entries) {
    for (const t of thumbnails) {
      if (t.canvas === entry.target) t.visible = entry.isIntersecting;
    }
  }
  void drawStills();
});

matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => void drawStills());

const pixels = () => Math.round(THUMBNAIL_SIZE * window.devicePixelRatio);
const keyOf = (t: Thumbnail) => `${t.id}:${t.staging}:${stageColor()}:${pixels()}`;
const nextFrame = () => new Promise((resolve) => requestAnimationFrame(resolve));

// One still per frame, so the page stays responsive while a new list fills in.
async function drawStills(): Promise<void> {
  if (drawing) return;
  drawing = true;
  try {
    for (;;) {
      const t = [...thumbnails].find((t) => t.visible && !t.failed && t.shown !== keyOf(t));
      if (!t) break;
      const key = keyOf(t);
      const still = stills.get(key) ?? (await drawStill(t, key));
      if (still) show(t, still, key);
      await nextFrame();
    }
  } finally {
    drawing = false;
  }
  if (thumbnails.size === 0) {
    stage?.dispose();
    stage = null;
  }
}

function show(t: Thumbnail, still: HTMLCanvasElement, key: string): void {
  if (t.canvas.width !== still.width) t.canvas.width = t.canvas.height = still.width;
  t.context.drawImage(still, 0, 0);
  t.shown = key;
}

async function drawStill(t: Thumbnail, key: string): Promise<HTMLCanvasElement | null> {
  let effect;
  try {
    effect = await loadEffect(t.id);
  } catch (err) {
    t.failed = true;
    t.onError(errorText(err));
    return null;
  }
  // Waits for every sprite, so a still never shows the stand-in dots.
  const loading = new Set<Promise<unknown>>();
  const sprites: ParticleSprites = {
    info: (material) => effect.sprites.info(material),
    texture: (material) => {
      const p = effect.sprites.texture(material);
      loading.add(p);
      return p;
    },
  };
  const scene = effectScene({ ...effect, sprites }, t.staging, null, 1);
  try {
    for (let waited = -1; waited !== loading.size; ) {
      waited = loading.size;
      await Promise.allSettled(loading);
    }
    await nextFrame(); // the materials take their textures in callbacks of their own
    stage ??= new Stage();
    stage.setSize(THUMBNAIL_SIZE, THUMBNAIL_SIZE);
    scene.update(0);
    stage.render(scene.scene, scene.camera);
    const still = document.createElement('canvas');
    still.width = still.height = pixels();
    still.getContext('2d')?.drawImage(stage.renderer.domElement, 0, 0, still.width, still.height);
    stills.set(key, still);
    return still;
  } finally {
    scene.dispose();
  }
}

export function addThumbnail(canvas: HTMLCanvasElement, id: number, staging: UnusualStaging, onError: (message: string) => void): () => void {
  const context = canvas.getContext('2d');
  if (!context) {
    onError('This browser cannot draw previews');
    return () => {};
  }
  const t: Thumbnail = { canvas, context, id, staging, visible: false, shown: '', failed: false, onError };
  thumbnails.add(t);
  observer.observe(canvas);
  return () => {
    observer.unobserve(canvas);
    thumbnails.delete(t);
    if (thumbnails.size === 0 && !drawing) {
      stage?.dispose();
      stage = null;
    }
  };
}
