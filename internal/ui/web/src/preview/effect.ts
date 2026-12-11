import * as THREE from 'three';
import type { Figure } from './figure';
import { createUnusualPreview, type UnusualPreview, type UnusualStaging } from './particles/preview';
import type { UnusualBundle } from './particles/sim';
import { createParticleSprites, type ParticleIndex, type ParticleSprites } from './particles/util';
import { frameCamera } from './stage';

interface EffectJSON extends UnusualBundle {
  materials: ParticleIndex; // sprite files are /api/particle-sprite URLs
  refire_time?: number;
}

interface Effect {
  bundle: UnusualBundle;
  sprites: ParticleSprites;
  refireTime: number;
}

const effects = new Map<number, Promise<Effect>>();

export function loadEffect(id: number): Promise<Effect> {
  let p = effects.get(id);
  if (!p) {
    p = fetch(`/api/effect?id=${id}`, { credentials: 'same-origin' })
      .then((res) => {
        if (!res.ok) throw new Error(`effect ${id}: HTTP ${res.status}`);
        return res.json() as Promise<EffectJSON>;
      })
      .then((data) => ({
        bundle: { root: data.root, systems: data.systems },
        // Refraction (heat haze) cannot be drawn as a sprite.
        sprites: createParticleSprites({ index: data.materials, textureUrl: (url) => url, drawRefract: false }),
        refireTime: data.refire_time ?? 0,
      }));
    p.catch(() => effects.delete(id)); // a failed load is tried again next time
    effects.set(id, p);
  }
  return p;
}

// A neutral dark in both themes: most effects add light and would vanish on a light background.
export function stageColor(): string {
  return getComputedStyle(document.documentElement).getPropertyValue('--stage').trim() || '#212121';
}

// Taunt effects follow the player's feet, upright.
const PLAYER_ORIGIN = new THREE.Matrix4().makeRotationX(-Math.PI / 2);
const PREWARM = 2; // seconds, so a preview opens on the effect's steady state

export interface EffectScene {
  scene: THREE.Scene;
  camera: THREE.PerspectiveCamera;
  update(dt: number): void;
  dispose(): void;
}

export function effectScene(effect: Effect, staging: UnusualStaging, figure: Figure | null, aspect: number): EffectScene {
  const scene = new THREE.Scene();
  scene.background = new THREE.Color(stageColor());
  const preview: UnusualPreview = createUnusualPreview(effect.bundle, {
    sprites: effect.sprites,
    staging,
    refireTime: effect.refireTime,
    prewarm: PREWARM,
    showStandIn: false,
    placement: figure
      ? {
          cp0: staging === 'taunt' ? PLAYER_ORIGIN : figure.hatEffect,
          playerOrigin: new THREE.Vector3(),
          eyes: figure.eyes ?? undefined,
          hitboxes: staging === 'cosmetic' && figure.hatHitboxes.length > 0 ? figure.hatHitboxes : figure.hitboxes,
        }
      : undefined,
  });
  scene.add(preview.object);
  if (figure) scene.add(figure.object);
  const camera = new THREE.PerspectiveCamera(30, aspect, 1, 4000);
  const framing = new THREE.Sphere(preview.framing.target.clone(), preview.framing.radius);
  if (figure) framing.union(figure.bounds);
  frameCamera(camera, framing.center, framing.radius);
  return {
    scene,
    camera,
    update(dt) {
      preview.update(dt);
      figure?.update(camera);
    },
    dispose() {
      if (figure) scene.remove(figure.object);
      preview.dispose();
    },
  };
}
