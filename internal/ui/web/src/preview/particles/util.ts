import * as THREE from 'three';

// A frame is [x0, y0, x1, y1] in Source's texture space (t down).
export interface ParticleSheet {
  sequences: Array<{ clamp: boolean; frames: Array<[number, number, number, number]>; times?: number[] }>;
}

export interface TextureTransform {
  matrix: [number, number, number, number, number, number];
  scroll?: [number, number];
}

interface SecondTextureEntry {
  file: string;
  repeatS?: boolean;
  repeatT?: boolean;
  transform?: TextureTransform;
}

interface ParticleIndexEntry {
  file?: string;
  frames?: number;
  width?: number;
  height?: number;
  additive?: boolean;
  shader?: string | null;
  overbright?: number;
  addSelf?: number;
  sheet?: ParticleSheet;
  // Confirmed absent from the install: simulated but not drawn, as in the game.
  missing?: boolean;
  repeatS?: boolean;
  repeatT?: boolean;
  noFrameBlend?: boolean;
  screenSize?: [number, number, number, number];
  farFade?: [number, number];
  ignoreZ?: boolean;
  gamma?: boolean;
  noVertexColor?: boolean;
  noVertexAlpha?: boolean;
  transform?: TextureTransform;
  detail?: SecondTextureEntry & { mode: number; scale: number; factor: number };
  texture2?: SecondTextureEntry;
  frameRate?: number;
}

export type ParticleIndex = Record<string, ParticleIndexEntry>;

export interface HitboxJson {
  min: [number, number, number];
  max: [number, number, number];
  transform: [number, number, number, number, number, number, number, number, number, number, number, number];
  fallback?: 'hull';
}

// Shared by every effect and never disposed.
const particleTextureCache = new Map<string, Promise<THREE.Texture>>();
function loadParticleTexture(url: string, repeatS = false, repeatT = false): Promise<THREE.Texture> {
  const key = `${url}#${repeatS ? 1 : 0}${repeatT ? 1 : 0}`;
  let promise = particleTextureCache.get(key);
  if (!promise) {
    promise = new THREE.TextureLoader().loadAsync(url).then((t) => {
      t.colorSpace = THREE.SRGBColorSpace;
      t.wrapS = repeatS ? THREE.RepeatWrapping : THREE.ClampToEdgeWrapping;
      t.wrapT = repeatT ? THREE.RepeatWrapping : THREE.ClampToEdgeWrapping;
      t.needsUpdate = true;
      return t;
    });
    particleTextureCache.set(key, promise);
  }
  return promise;
}

let sharedDotTexture: THREE.Texture | null = null;
export function dotTexture(): THREE.Texture {
  if (sharedDotTexture) return sharedDotTexture;
  const size = 64;
  const c = document.createElement('canvas');
  c.width = size;
  c.height = size;
  const ctx = c.getContext('2d')!;
  const grad = ctx.createRadialGradient(size / 2, size / 2, 0, size / 2, size / 2, size / 2);
  grad.addColorStop(0, 'rgba(255,255,255,1)');
  grad.addColorStop(0.4, 'rgba(255,255,255,0.7)');
  grad.addColorStop(1, 'rgba(255,255,255,0)');
  ctx.fillStyle = grad;
  ctx.fillRect(0, 0, size, size);
  sharedDotTexture = new THREE.CanvasTexture(c);
  sharedDotTexture.colorSpace = THREE.SRGBColorSpace;
  return sharedDotTexture;
}

export interface SpriteBlend {
  additive: boolean;
  overbright: number;
  addSelf: number;
  shading: SpriteShading;
}

export interface SpriteShading {
  blendFrames: boolean;
  // -1 for no alpha test.
  alphaRef: number;
  screenSize: [number, number, number, number];
  farFade: [number, number];
  ignoreZ: boolean;
  // The Sprite shader has no sRGB read or write, so it shades in gamma space.
  gamma: boolean;
  vertexColor: boolean;
  vertexAlpha: boolean;
  transform: TextureTransform | null;
  detail: { transform: TextureTransform | null; mode: number; scale: number; factor: number } | null;
  texture2: { transform: TextureTransform | null } | null;
  // 0 keeps a VTF's first frame.
  frameRate: number;
}

export interface SpriteTextures {
  map: THREE.Texture;
  detail: THREE.Texture | null;
  texture2: THREE.Texture | null;
}

const DEFAULT_SCREEN_SIZE: [number, number, number, number] = [0, 20, 10, 20];
const DEFAULT_FAR_FADE: [number, number] = [100000, 400];

function shadingOf(entry: ParticleIndexEntry | undefined, addSelf: number): SpriteShading {
  const spriteCard = typeof entry?.shader === 'string' && entry.shader.toLowerCase() === 'spritecard';
  const [maxDistance, interval] = entry?.farFade ?? DEFAULT_FAR_FADE;
  const fadeStart = Math.max(1, maxDistance - interval);
  return {
    blendFrames: spriteCard && entry?.noFrameBlend !== true,
    alphaRef: spriteCard && addSelf === 0 ? 0.01 : -1,
    screenSize: entry?.screenSize ?? DEFAULT_SCREEN_SIZE,
    farFade: [fadeStart, maxDistance > fadeStart ? 1 / (maxDistance - fadeStart) : 0],
    ignoreZ: entry?.ignoreZ === true,
    gamma: entry?.gamma === true,
    vertexColor: entry?.noVertexColor !== true,
    vertexAlpha: entry?.noVertexAlpha !== true,
    transform: entry?.transform ?? null,
    detail: entry?.detail
      ? { transform: entry.detail.transform ?? null, mode: entry.detail.mode, scale: entry.detail.scale, factor: entry.detail.factor }
      : null,
    texture2: entry?.texture2 ? { transform: entry.texture2.transform ?? null } : null,
    frameRate: numOr(entry?.frameRate, 0),
  };
}

// Known synchronously so the sim can read sheet frame counts before the texture loads.
interface ParticleSpriteInfo extends SpriteBlend {
  frames: number;
  sheet: ParticleSheet | null;
  height: number;
  hidden: boolean;
}

export interface ParticleSpriteSource {
  index: ParticleIndex;
  textureUrl(file: string): string;
  // Refract (heat haze) cannot be emulated: hidden unless true, then drawn from its normal map.
  drawRefract?: boolean;
}

export interface ParticleSprites {
  info(materialRef: unknown): ParticleSpriteInfo;
  texture(materialRef: unknown): Promise<SpriteTextures>;
}

export function createParticleSprites(source: ParticleSpriteSource): ParticleSprites {
  const entryOf = (materialRef: unknown): ParticleIndexEntry | undefined => (
    typeof materialRef === 'string' ? source.index[materialRef] : undefined
  );
  return {
    info(materialRef) {
      const entry = entryOf(materialRef);
      if (!entry) {
        return { frames: 1, additive: true, overbright: 1, addSelf: 0, shading: shadingOf(undefined, 0), sheet: null, height: 64, hidden: false };
      }
      const refract = typeof entry.shader === 'string' && entry.shader.toLowerCase() === 'refract';
      const addSelf = numOr(entry.addSelf, 0);
      return {
        frames: Math.max(1, entry.frames ?? 1),
        additive: typeof entry.additive === 'boolean' ? entry.additive : true,
        overbright: numOr(entry.overbright, 1),
        addSelf,
        shading: shadingOf(entry, addSelf),
        sheet: entry.sheet ?? null,
        height: Math.max(1, entry.height ?? 64),
        hidden: entry.missing === true || (refract && source.drawRefract !== true),
      };
    },
    async texture(materialRef) {
      const entry = entryOf(materialRef);
      if (!entry || entry.missing || !entry.file) return { map: dotTexture(), detail: null, texture2: null };
      const second = async (t: SecondTextureEntry | undefined): Promise<THREE.Texture | null> => {
        if (!t) return null;
        try {
          return await loadParticleTexture(source.textureUrl(t.file), t.repeatS, t.repeatT);
        } catch {
          return null;
        }
      };
      let map: THREE.Texture;
      try {
        map = await loadParticleTexture(source.textureUrl(entry.file), entry.repeatS, entry.repeatT);
      } catch {
        map = dotTexture();
      }
      const [detail, texture2] = await Promise.all([second(entry.detail), second(entry.texture2)]);
      return { map, detail, texture2 };
    },
  };
}

export function numOr(v: unknown, def: number): number {
  return typeof v === 'number' && Number.isFinite(v) ? v : def;
}

// Stored gamma-space as Source keeps it; the shaders do the linear conversion, not three.
export function colorFromArray(v: unknown): THREE.Color | null {
  if (!Array.isArray(v) || v.length < 3) return null;
  return new THREE.Color().setRGB(v[0] / 255, v[1] / 255, v[2] / 255, THREE.LinearSRGBColorSpace);
}

const warnedOnce = new Set<string>();
export function warnOnce(key: string, msg: string) {
  if (warnedOnce.has(key)) return;
  warnedOnce.add(key);
  console.warn(`[tfsweep] ${msg}`);
}

export interface AttachmentAnchor {
  pos: THREE.Vector3;
  quat: THREE.Quaternion;
  bone?: string;
}
