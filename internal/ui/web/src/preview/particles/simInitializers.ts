import * as THREE from 'three';

import type { ControlPoint } from './controlPoint';
import type { ParsedInit, PathConfig } from './parse';
import type { HitboxJson, ParticleSheet } from './util';
import type { SimParticle } from './simShared';
import { FIELD } from './parse';
import { lerp, lerpExp, randInUnitBall } from './math';
import { noise3, shapeNoise } from './noise';
import { initialScalarField, readScalarField, sourceComponent, sourceToScene, tmpV1, tmpV2, tmpV3, writeScalarField } from './simShared';

export interface InitializerHost {
  cp(index: number): ControlPoint;
  readonly hitboxes: readonly HitboxJson[];
  geometryToWorld(point: THREE.Vector3): THREE.Vector3;
  readonly sheet: ParticleSheet | null;
  readonly stripFrames: number;
  // Null when the parent has no live particle, which kills the new one as in Source.
  parentParticle(random: boolean, slot: number): SimParticle | null;
  nextSequentialIndex(): number;
  // See SystemContext.mirroredFrames.
  readonly matrixFlipY: boolean;
}

// Source's CP matrix is forward, left, up; local speeds instead use forward, right, up.
export function applyCpMatrix(v: THREE.Vector3, cp: ControlPoint, flipY: boolean): THREE.Vector3 {
  if (flipY) v.y = -v.y;
  return v.applyQuaternion(cp.worldQuat);
}

const tmpPathMid = new THREE.Vector3();
const tmpPathA = new THREE.Vector3();
const tmpPathB = new THREE.Vector3();

function pathPoint(out: THREE.Vector3, start: THREE.Vector3, end: THREE.Vector3, path: PathConfig, t: number, bulge: THREE.Vector3 | null): THREE.Vector3 {
  tmpPathMid.copy(start).lerp(end, path.midPoint);
  if (bulge) tmpPathMid.add(bulge);
  tmpPathA.copy(start).lerp(tmpPathMid, t);
  tmpPathB.copy(tmpPathMid).lerp(end, t);
  return out.copy(tmpPathA).lerp(tmpPathB, t);
}

function bulgeOffset(out: THREE.Vector3, path: PathConfig, start: ControlPoint, end: ControlPoint): THREE.Vector3 | null {
  if (path.bulge === 0) return null;
  const length = start.worldPos.distanceTo(end.worldPos);
  if (path.bulgeControl === 1) out.set(1, 0, 0).applyQuaternion(start.worldQuat);
  else if (path.bulgeControl === 2) out.set(1, 0, 0).applyQuaternion(end.worldQuat);
  else randInUnitBall(out).normalize();
  return out.multiplyScalar(path.bulge * length);
}

function randomInRange(out: THREE.Vector3, min: readonly number[], max: readonly number[]): THREE.Vector3 {
  return out.set(lerp(min[0], max[0], Math.random()), lerp(min[1], max[1], Math.random()), lerp(min[2], max[2], Math.random()));
}

function remapClamped(value: number, inMin: number, inMax: number, outMin: number, outMax: number): number {
  const span = inMax - inMin;
  const t = span === 0 ? (value >= inMax ? 1 : 0) : THREE.MathUtils.clamp((value - inMin) / span, 0, 1);
  return lerp(outMin, outMax, t);
}

export function applyInitializer(init: ParsedInit, p: SimParticle, host: InitializerHost, slot: number): ControlPoint | null {
  switch (init.kind) {
    case 'positionModel': {
      const config = init.positionModel;
      const anchorCp = host.cp(config.cp);
      if (!host.hitboxes.length) {
        p.pos.copy(anchorCp.worldPos);
        return anchorCp;
      }
      const nonZeroBias = config.bias.some((value) => Math.abs(value) > 0.0001);
      const attempts = Math.max(config.tries, nonZeroBias ? 5 : 0) + 1;
      let bestGoodness = -Infinity;
      for (let attempt = 0; attempt < attempts; attempt++) {
        const hitbox = host.hitboxes[Math.floor(Math.random() * host.hitboxes.length)];
        const min = 1 - config.bboxScale;
        const max = config.bboxScale;
        const u = min + Math.random() * (max - min);
        const v = min + Math.random() * (max - min);
        const w = min + Math.random() * (max - min);
        tmpV1.set(
          lerp(hitbox.min[0], hitbox.max[0], u),
          lerp(hitbox.min[1], hitbox.max[1], v),
          lerp(hitbox.min[2], hitbox.max[2], w),
        );
        const m = hitbox.transform;
        tmpV2.set(
          m[0] * tmpV1.x + m[1] * tmpV1.y + m[2] * tmpV1.z + m[3],
          m[4] * tmpV1.x + m[5] * tmpV1.y + m[6] * tmpV1.z + m[7],
          m[8] * tmpV1.x + m[9] * tmpV1.y + m[10] * tmpV1.z + m[11],
        );
        host.geometryToWorld(tmpV2);
        const goodness = Math.random() * 72
          + (tmpV2.x - anchorCp.worldPos.x) * config.bias[0]
          + (tmpV2.y - anchorCp.worldPos.y) * config.bias[1]
          + (tmpV2.z - anchorCp.worldPos.z) * config.bias[2];
        if (goodness > bestGoodness) {
          bestGoodness = goodness;
          p.pos.copy(tmpV2);
        }
      }
      return anchorCp;
    }
    case 'sphere': {
      const s = init.sphere;
      const cp = host.cp(s.cp);
      const d = randInUnitBall(tmpV1);
      if (s.biasAbs[0] !== 0) d.x = Math.abs(d.x);
      if (s.biasAbs[1] !== 0) d.y = Math.abs(d.y);
      if (s.biasAbs[2] !== 0) d.z = Math.abs(d.z);
      d.set(d.x * s.bias[0], d.y * s.bias[1], d.z * s.bias[2]);
      if (d.lengthSq() < 1e-12) d.set(1, 0, 0);
      d.normalize();
      const dWorld = s.localBias
        ? applyCpMatrix(tmpV2.copy(d), cp, host.matrixFlipY)
        : tmpV2.set(d.x, d.z, d.y); // Source world Z-up -> scene Y-up
      const dist = lerpExp(s.distMin, s.distMax, 1);
      p.pos.copy(cp.worldPos).addScaledVector(dWorld, dist);
      p.vel.addScaledVector(dWorld, lerpExp(s.speedMin, s.speedMax, s.speedExp));
      if (s.localSpeedMin && s.localSpeedMax) {
        randomInRange(tmpV3, s.localSpeedMin, s.localSpeedMax).applyQuaternion(cp.worldQuat);
        p.vel.add(tmpV3);
      }
      return cp;
    }
    case 'box': {
      const cp = host.cp(init.box.cp);
      randomInRange(tmpV1, init.box.min, init.box.max);
      p.pos.copy(cp.worldPos).add(sourceToScene(tmpV2, tmpV1.x, tmpV1.y, tmpV1.z));
      return cp;
    }
    case 'pathRandom':
    case 'pathSequential': {
      const path = init.path;
      let t: number;
      if (init.kind === 'pathSequential') {
        const { count, loop } = init.sequential;
        const index = host.nextSequentialIndex();
        if (count <= 1) t = 0;
        else if (loop) t = (index % count) / (count - 1);
        else {
          const period = 2 * (count - 1);
          const k = index % period;
          t = (k < count ? k : period - k) / (count - 1);
        }
      } else {
        t = Math.random();
      }
      let startIndex = path.startCp;
      let endIndex = path.endCp;
      if (init.kind === 'pathSequential' && init.sequential.cpPairs && path.endCp > path.startCp) {
        const segments = path.endCp - path.startCp;
        const scaled = Math.min(t * segments, segments - 1e-6);
        startIndex = path.startCp + Math.floor(scaled);
        endIndex = startIndex + 1;
        t = scaled - Math.floor(scaled);
      }
      const start = host.cp(startIndex);
      const end = host.cp(endIndex);
      pathPoint(p.pos, start.worldPos, end.worldPos, path, t, bulgeOffset(tmpV2, path, start, end));
      if (path.maxDistance > 0) p.pos.addScaledVector(randInUnitBall(tmpV1), path.maxDistance);
      return start;
    }
    case 'fromParent': {
      // vel stands in for Source's implicit XYZ - PREV_XYZ.
      const parent = host.parentParticle(init.fromParent.random, slot);
      if (!parent) {
        p.alive = false;
        return null;
      }
      p.pos.copy(parent.pos);
      if (init.fromParent.velocityScale !== 0) p.vel.addScaledVector(parent.vel, init.fromParent.velocityScale);
      return null;
    }
    case 'velocityRandom': {
      const s = init.sphere;
      const cp = host.cp(s.cp);
      const d = randInUnitBall(tmpV1).normalize();
      p.vel.addScaledVector(tmpV2.set(d.x, d.z, d.y), lerpExp(s.speedMin, s.speedMax, s.speedExp));
      if (s.localSpeedMin && s.localSpeedMax) {
        randomInRange(tmpV3, s.localSpeedMin, s.localSpeedMax).applyQuaternion(cp.worldQuat);
        p.vel.add(tmpV3);
      }
      break;
    }
    case 'offset': {
      const o = init.offset;
      const cp = host.cp(o.cp);
      randomInRange(tmpV1, o.min, o.max);
      if (o.local) applyCpMatrix(tmpV1, cp, host.matrixFlipY);
      else tmpV1.set(tmpV1.x, tmpV1.z, tmpV1.y);
      p.pos.add(tmpV1);
      break;
    }
    case 'warp': {
      const w = init.warp;
      if (w.transitionTime > 0) {
        let t = THREE.MathUtils.clamp((p.systemAgeAtSpawn - w.startTime) / w.transitionTime, 0, 1);
        if (w.reverse) t = 1 - t;
        tmpV1.set(lerp(w.min[0], w.max[0], t), lerp(w.min[1], w.max[1], t), lerp(w.min[2], w.max[2], t));
      } else {
        randomInRange(tmpV1, w.min, w.max);
      }
      const center = host.cp(w.cp).worldPos;
      tmpV2.subVectors(p.pos, center);
      p.pos.set(center.x + tmpV2.x * tmpV1.x, center.y + tmpV2.y * tmpV1.z, center.z + tmpV2.z * tmpV1.y);
      break;
    }
    case 'lifetime':
      p.lifetime = Math.max(0.001, lerpExp(init.range.min, init.range.max, init.range.exp));
      break;
    case 'lifetimeFromSequence': {
      const sequences = host.sheet?.sequences;
      const frames = sequences && sequences.length
        ? sequences[((p.sequence % sequences.length) + sequences.length) % sequences.length].frames.length
        : host.stripFrames;
      // A plain sprite keeps its lifetime, or a single-frame sheet would last one frame.
      if (init.fps > 0 && (sequences?.length || frames > 1)) p.lifetime = Math.max(0.001, frames / init.fps);
      break;
    }
    case 'alpha':
      writeScalarField(p, FIELD.ALPHA, lerpExp(init.range.min, init.range.max, init.range.exp) / 255, true);
      break;
    case 'radius':
      writeScalarField(p, FIELD.RADIUS, lerpExp(init.range.min, init.range.max, init.range.exp), true);
      break;
    case 'trailLength':
      p.trailLength = lerpExp(init.range.min, init.range.max, init.range.exp);
      break;
    case 'colorRandom':
      p.colorInit.copy(init.colors.c1).lerp(init.colors.c2, Math.random());
      break;
    case 'rotationRandom':
      p.rotationDeg = init.rotation.initial + lerpExp(init.rotation.offMin, init.rotation.offMax, init.rotation.exp);
      break;
    case 'rotationSpeed': {
      const r = init.rotationSpeed;
      let speed = r.constant + lerpExp(r.min, r.max, r.exp);
      if (r.flip && Math.random() < 0.5) speed = -speed;
      p.rotationSpeedDeg = speed;
      break;
    }
    case 'yawFlip':
      // Flips YAW, not roll: a camera-facing sprite mirrors left to right.
      if (Math.random() < init.flipPercent) p.yawDeg += 180;
      break;
    case 'sequence': {
      // The renderer wraps the index modulo the sheet's sequence count.
      const r = init.sequenceRange;
      const lo = Math.round(Math.min(r.min, r.max));
      const hi = Math.round(Math.max(r.min, r.max));
      p.sequence = lo + Math.floor(Math.random() * (hi - lo + 1));
      break;
    }
    case 'remapScalar': {
      const r = init.remap;
      const input = readScalarField(p, r.inField);
      if (r.activeRange && (input < r.inMin || input > r.inMax)) break;
      const span = r.inMax - r.inMin;
      const t = span === 0 ? (input >= r.inMax ? 1 : 0) : THREE.MathUtils.clamp((input - r.inMin) / span, 0, 1);
      const v = lerp(r.outMin, r.outMax, t);
      writeScalarField(p, r.outField, r.scalar ? readScalarField(p, r.outField) * v : v, true);
      break;
    }
    case 'remapScalarToVector': {
      const r = init.remapVector;
      const span = r.inMax - r.inMin;
      const t = span === 0 ? 0 : THREE.MathUtils.clamp((readScalarField(p, r.inField) - r.inMin) / span, 0, 1);
      tmpV1.set(lerp(r.outMin[0], r.outMax[0], t), lerp(r.outMin[1], r.outMax[1], t), lerp(r.outMin[2], r.outMax[2], t));
      if (r.outField === FIELD.XYZ) {
        const cp = host.cp(r.cp);
        if (r.local) p.pos.copy(applyCpMatrix(tmpV1, cp, host.matrixFlipY)).add(cp.worldPos);
        else sourceToScene(p.pos, tmpV1.x, tmpV1.y, tmpV1.z);
        return cp;
      }
      if (r.outField === FIELD.TINT_RGB) p.colorInit.setRGB(tmpV1.x, tmpV1.y, tmpV1.z, THREE.LinearSRGBColorSpace);
      break;
    }
    case 'remapCpToScalar': {
      const r = init.remapCp;
      const input = sourceComponent(host.cp(r.cp).worldPos, r.component);
      let value = remapClamped(input, r.inMin, r.inMax, r.outMin, r.outMax);
      if (r.scalarOfInitial) value *= initialScalarField(p, r.outField);
      writeScalarField(p, r.outField, value, true);
      break;
    }
    case 'remapCpToVector': {
      const r = init.remapCpVector;
      const pos = host.cp(r.cp).worldPos;
      const out = [0, 1, 2].map((c) => remapClamped(sourceComponent(pos, c), r.inMin[c], r.inMax[c], r.outMin[c], r.outMax[c]));
      if (r.outField === FIELD.TINT_RGB) {
        if (r.scalarOfInitial) p.colorInit.multiply(tmpColor.setRGB(out[0], out[1], out[2], THREE.LinearSRGBColorSpace));
        else p.colorInit.setRGB(out[0], out[1], out[2], THREE.LinearSRGBColorSpace);
      }
      break;
    }
    case 'remapNoiseToScalar': {
      const n = init.noiseRemap;
      const time = p.systemAgeAtSpawn * n.timeScale + n.timeOffset;
      const raw = noise3(
        (p.pos.x + n.spatialOffset[0]) * n.spatialScale + time,
        (p.pos.z + n.spatialOffset[1]) * n.spatialScale,
        (p.pos.y + n.spatialOffset[2]) * n.spatialScale - time,
      );
      const shaped = shapeNoise(raw, n.abs, n.invertAbs);
      writeScalarField(p, n.outField, remapClamped(shaped.value, shaped.min, 1, n.outMin, n.outMax), true);
      break;
    }
    case 'remapInitialDistance': {
      const r = init.distance;
      const distance = p.pos.distanceTo(host.cp(r.cp).worldPos);
      const lo = Math.min(r.distMin, r.distMax);
      const hi = Math.max(r.distMin, r.distMax);
      if (r.onlyActiveWithin && (distance < lo || distance > hi)) break;
      let value = remapClamped(distance, r.distMin, r.distMax, r.outMin, r.outMax);
      if (r.scalarOfInitial) value *= initialScalarField(p, r.outField);
      writeScalarField(p, r.outField, value, true);
      break;
    }
    case 'velocityNoise': {
      // Same coordinate turned per axis so the axes differ; Source (x, y, z) is scene (x, z, y).
      const n = init.noise;
      const cp = host.cp(n.cp);
      const time = p.systemAgeAtSpawn * n.timeScale + n.timeOffset;
      const sx = (p.pos.x + n.spatialOffset[0]) * n.spatialScale + time;
      const sy = (p.pos.z + n.spatialOffset[1]) * n.spatialScale + time;
      const sz = (p.pos.y + n.spatialOffset[2]) * n.spatialScale + time;
      const samples = [noise3(sx, sy, sz), noise3(sz + 17.3, sx, sy), noise3(sy, sz + 41.9, sx)];
      const axis = (i: 0 | 1 | 2) => {
        const shaped = shapeNoise(samples[i], n.abs[i], n.invertAbs[i]);
        return remapClamped(shaped.value, shaped.min, 1, n.min[i], n.max[i]);
      };
      tmpV1.set(axis(0), axis(1), axis(2));
      if (n.local) applyCpMatrix(tmpV1, cp, host.matrixFlipY);
      else tmpV1.set(tmpV1.x, tmpV1.z, tmpV1.y);
      p.vel.add(tmpV1);
      break;
    }
    case 'velocityInherit': {
      const inh = init.inherit;
      p.vel.addScaledVector(host.cp(inh.cp).vel, inh.scale);
      break;
    }
  }
  return null;
}

const tmpColor = new THREE.Color();
