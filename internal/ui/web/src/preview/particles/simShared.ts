import * as THREE from 'three';

import type { OperatorFade } from './parse';
import { FIELD } from './parse';

export const DEG2RAD = Math.PI / 180;
// Attribute ids 0..16; the vector ones read 0 and are never used as scalars.
const SCALAR_FIELD_COUNT = 17;

export interface SimParticle {
  alive: boolean;
  age: number;
  lifetime: number;
  systemAgeAtSpawn: number;
  spawnIndex: number;
  pos: THREE.Vector3;
  // Stands in for Source's implicit XYZ - PREV_XYZ.
  vel: THREE.Vector3;
  baseRadius: number;
  alphaBase: number;
  colorInit: THREE.Color;
  // Valid once initialReady is set at the end of the spawn.
  initial: Float32Array;
  initialReady: boolean;
  // Fade and radius-scale operators multiply on top of these per tick.
  radius: number;
  alpha: number;
  alpha2: number;
  rotationDeg: number;
  rotationSpeedDeg: number;
  yawDeg: number;
  trailLength: number;
  sequence: number;
  seed: number;
  rndFadeIn: number;
  rndFadeOut: number;
  rndLockStart: number;
  rndLockEnd: number;
  rndPhase: number;
}

export function createSimParticle(radius: number, alpha: number, color: THREE.Color): SimParticle {
  return {
    alive: false,
    age: 0,
    lifetime: 0,
    systemAgeAtSpawn: 0,
    spawnIndex: 0,
    pos: new THREE.Vector3(),
    vel: new THREE.Vector3(),
    baseRadius: radius,
    alphaBase: alpha,
    colorInit: color.clone(),
    initial: new Float32Array(SCALAR_FIELD_COUNT),
    initialReady: false,
    radius,
    alpha,
    alpha2: 1,
    rotationDeg: 0,
    rotationSpeedDeg: 0,
    yawDeg: 0,
    trailLength: 0.1,
    sequence: 0,
    seed: 0,
    rndFadeIn: 0,
    rndFadeOut: 0,
    rndLockStart: 0,
    rndLockEnd: 0,
    rndPhase: 0,
  };
}

export function particleRandom(seed: number, salt: number): number {
  let h = (seed ^ Math.imul(salt + 0x6d2b79f5, 0x9e3779b1)) >>> 0;
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b);
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35);
  h ^= h >>> 16;
  return (h >>> 0) / 4294967296;
}

export function readScalarField(p: SimParticle, field: number): number {
  switch (field) {
    case FIELD.LIFE_DURATION: return p.lifetime;
    case FIELD.RADIUS: return p.radius;
    case FIELD.ROTATION: return p.rotationDeg;
    case FIELD.ROTATION_SPEED: return p.rotationSpeedDeg;
    case FIELD.ALPHA: return p.alpha;
    case FIELD.CREATION_TIME: return p.systemAgeAtSpawn;
    case FIELD.SEQUENCE_NUMBER: return p.sequence;
    case FIELD.TRAIL_LENGTH: return p.trailLength;
    case FIELD.YAW: return p.yawDeg;
    case FIELD.ALPHA2: return p.alpha2;
    default: return 0;
  }
}

// Operators must read the initial copy, or multiplying would compound every tick.
export function initialScalarField(p: SimParticle, field: number): number {
  if (field === FIELD.RADIUS) return p.baseRadius;
  if (field === FIELD.ALPHA) return p.alphaBase;
  if (p.initialReady && field >= 0 && field < SCALAR_FIELD_COUNT) return p.initial[field];
  return readScalarField(p, field);
}

export function snapshotInitialFields(p: SimParticle): void {
  for (let field = 0; field < SCALAR_FIELD_COUNT; field++) p.initial[field] = readScalarField(p, field);
  p.initialReady = true;
}

export function writeScalarField(p: SimParticle, field: number, value: number, atSpawn: boolean): void {
  switch (field) {
    case FIELD.LIFE_DURATION: p.lifetime = Math.max(0, value); break;
    case FIELD.RADIUS:
      p.radius = value;
      if (atSpawn) p.baseRadius = value;
      break;
    case FIELD.ROTATION: p.rotationDeg = value; break;
    case FIELD.ROTATION_SPEED: p.rotationSpeedDeg = value; break;
    case FIELD.ALPHA: {
      const alpha = THREE.MathUtils.clamp(value, 0, 1);
      p.alpha = alpha;
      if (atSpawn) p.alphaBase = alpha;
      break;
    }
    case FIELD.SEQUENCE_NUMBER: p.sequence = Math.round(value); break;
    case FIELD.TRAIL_LENGTH: p.trailLength = value; break;
    case FIELD.YAW: p.yawDeg = value; break;
    case FIELD.ALPHA2: p.alpha2 = THREE.MathUtils.clamp(value, 0, 1); break;
    default: break;
  }
}

export function operatorStrength(fade: OperatorFade | null, systemAge: number): number {
  if (!fade) return 1;
  const t = fade.oscillate > 0 ? (systemAge / fade.oscillate) % 1 : systemAge;
  if (t < fade.startIn) return 0;
  if (fade.endOut > 0 && t > fade.endOut) return 0;
  let strength = 1;
  if (fade.endIn > t && fade.endIn > fade.startIn) {
    strength = Math.min(strength, (t - fade.startIn) / (fade.endIn - fade.startIn));
  }
  if (t > fade.startOut && fade.endOut > fade.startOut) {
    strength = Math.min(strength, (fade.endOut - t) / (fade.endOut - fade.startOut));
  }
  return THREE.MathUtils.clamp(strength, 0, 1);
}

// Source (x, y, z) is scene (x, z, y).
export function sourceToScene(out: THREE.Vector3, x: number, y: number, z: number): THREE.Vector3 {
  return out.set(x, z, y);
}

export function sourceComponent(v: THREE.Vector3, component: number): number {
  if (component === 0) return v.x;
  if (component === 1) return v.z;
  return v.y;
}

export const tmpV1 = new THREE.Vector3();
export const tmpV2 = new THREE.Vector3();
export const tmpV3 = new THREE.Vector3();
export const tmpV4 = new THREE.Vector3();
