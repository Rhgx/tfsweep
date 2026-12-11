import * as THREE from 'three';

import type { ControlPoint } from './controlPoint';
import type { OscillateScalarConfig, ParsedForce, ParsedOp } from './parse';
import type { SimParticle } from './simShared';
import { FIELD } from './parse';
import { biasCurve, lerp, smooth } from './math';
import { noise3 } from './noise';
import {
  DEG2RAD, initialScalarField, operatorStrength, particleRandom, readScalarField, sourceToScene,
  tmpV1, tmpV2, tmpV3, tmpV4, writeScalarField,
} from './simShared';
import { warnOnce } from './util';

export interface OperatorContext {
  cp(index: number): ControlPoint;
  dt: number;
  systemAge: number;
  forces: readonly ParsedForce[];
  meanDirection: THREE.Vector3;
  meanSpeed: number;
  insideModel(point: THREE.Vector3, boundingBox: boolean): boolean | null;
}

// Fades and radius scales apply on top of the persistent attributes, never overwriting them.
export interface FrameAccumulator {
  alphaScale: number;
  radiusMult: number;
  color: THREE.Color;
}

const accel = new THREE.Vector3();

export function accumulateForces(out: THREE.Vector3, p: SimParticle, context: OperatorContext): THREE.Vector3 {
  for (const force of context.forces) {
    const strength = operatorStrength(force.opFade, context.systemAge);
    if (strength <= 0) continue;
    switch (force.kind) {
      case 'randomForce': {
        sourceToScene(
          tmpV1,
          lerp(force.min[0], force.max[0], Math.random()),
          lerp(force.min[1], force.max[1], Math.random()),
          lerp(force.min[2], force.max[2], Math.random()),
        );
        out.addScaledVector(tmpV1, strength);
        break;
      }
      case 'pull': {
        // Distance is floored at one unit so a particle on the point does not explode.
        tmpV1.subVectors(context.cp(force.cp).worldPos, p.pos);
        const distance = tmpV1.length();
        if (distance < 1e-6) break;
        const magnitude = force.amount / Math.pow(Math.max(1, distance), force.falloff);
        out.addScaledVector(tmpV1, (magnitude * strength) / distance);
        break;
      }
      case 'twist': {
        // The mirrored scene flips cross products, so offset x axis gives Source's sense.
        const cp = context.cp(force.cp);
        if (force.local) tmpV1.set(force.axis[0], force.axis[1], force.axis[2]).applyQuaternion(cp.worldQuat);
        else sourceToScene(tmpV1, force.axis[0], force.axis[1], force.axis[2]);
        if (tmpV1.lengthSq() < 1e-12) break;
        tmpV1.normalize();
        tmpV2.subVectors(p.pos, cp.worldPos);
        tmpV3.crossVectors(tmpV2, tmpV1);
        const length = tmpV3.length();
        if (length < 1e-6) break;
        out.addScaledVector(tmpV3, (force.amount * strength) / length);
        break;
      }
    }
  }
  return out;
}

function remap(value: number, inMin: number, inMax: number): number {
  const span = inMax - inMin;
  if (span === 0) return value >= inMax ? 1 : 0;
  return THREE.MathUtils.clamp((value - inMin) / span, 0, 1);
}

// `salt` separates stable random draws of same-kind operators within a system.
export function applyOperator(op: ParsedOp, p: SimParticle, context: OperatorContext, frame: FrameAccumulator, salt: number): void {
  const strength = operatorStrength(op.opFade, context.systemAge);
  if (strength <= 0) return;
  const dt = context.dt;
  const lifeFrac = THREE.MathUtils.clamp(p.age / p.lifetime, 0, 1);
  switch (op.kind) {
    case 'movement': {
      const m = op.movement;
      accel.copy(m.gravity);
      accumulateForces(accel, p, context);
      p.vel.addScaledVector(accel, dt);
      // Drag is a per-tick factor at a 30 Hz reference, not a per-second coefficient.
      p.vel.multiplyScalar(Math.pow(Math.max(0, 1 - m.drag), dt * 30));
      p.pos.addScaledVector(p.vel, dt);
      break;
    }
    case 'fadeAndKill': {
      const f = op.fadeAndKill;
      if (lifeFrac <= f.startFadeIn) {
        // Alpha stays at 1 before the fade-in.
      } else if (lifeFrac < f.endFadeIn) {
        const t = THREE.MathUtils.clamp((lifeFrac - f.startFadeIn) / Math.max(1e-6, f.endFadeIn - f.startFadeIn), 0, 1);
        frame.alphaScale *= lerp(f.startAlphaFactor, 1, smooth(t));
      } else if (lifeFrac < f.startFadeOut) {
        // Holds at the post-fade-in value, 1.
      } else if (lifeFrac < f.endFadeOut) {
        const t = THREE.MathUtils.clamp((lifeFrac - f.startFadeOut) / Math.max(1e-6, f.endFadeOut - f.startFadeOut), 0, 1);
        frame.alphaScale *= lerp(1, f.endAlphaFactor, smooth(t));
      }
      break;
    }
    case 'fadeIn': {
      const f = op.fade;
      const t = lerp(f.min, f.max, p.rndFadeIn);
      const T = f.proportional ? t * p.lifetime : t;
      if (T > 0 && p.age < T) frame.alphaScale *= THREE.MathUtils.clamp(p.age / T, 0, 1);
      break;
    }
    case 'fadeOut': {
      const f = op.fade;
      const t = lerp(f.min, f.max, p.rndFadeOut);
      const T = f.proportional ? t * p.lifetime : t;
      if (T > 0) {
        const fadeStart = p.lifetime - T;
        if (p.age > fadeStart) {
          let k = THREE.MathUtils.clamp(1 - (p.age - fadeStart) / T, 0, 1);
          if (f.ease) k = smooth(k);
          frame.alphaScale *= k;
        }
      }
      break;
    }
    case 'radiusScale': {
      const r = op.radiusScale;
      const span = Math.max(1e-4, r.endTime - r.startTime);
      let t = THREE.MathUtils.clamp((lifeFrac - r.startTime) / span, 0, 1);
      t = biasCurve(t, r.bias);
      if (r.ease) t = smooth(t);
      frame.radiusMult *= lerp(r.start, r.end, t);
      break;
    }
    case 'colorFade': {
      const c = op.colorFade;
      const span = Math.max(1e-4, c.end - c.start);
      let t = THREE.MathUtils.clamp((lifeFrac - c.start) / span, 0, 1);
      if (c.ease) t = smooth(t);
      frame.color.lerp(c.color, t);
      break;
    }
    case 'spin': {
      const s = op.spin;
      if (s.stopTime <= 0 || p.age < s.stopTime) p.rotationDeg += s.rate * dt;
      else p.rotationDeg += s.rateMin * dt;
      break;
    }
    case 'spinYaw': {
      // Screen-aligned sprites do not show yaw.
      const s = op.spin;
      if (s.stopTime <= 0 || p.age < s.stopTime) p.yawDeg += s.rate * dt;
      else p.yawDeg += s.rateMin * dt;
      break;
    }
    case 'rotationBasic':
      p.rotationDeg += p.rotationSpeedDeg * dt;
      break;
    case 'orient2d': {
      const o = op.orient;
      let dx: number;
      let dy: number;
      if (o.cp < 0) {
        dx = p.vel.x;
        dy = p.vel.z;
      } else {
        const center = context.cp(o.cp).worldPos;
        dx = p.pos.x - center.x;
        dy = p.pos.z - center.z;
      }
      const target = (Math.atan2(dy, dx) + Math.PI) / DEG2RAD + o.offsetDeg;
      const diff = ((((target - p.rotationDeg) % 360) + 540) % 360) - 180;
      p.rotationDeg += diff * THREE.MathUtils.clamp(o.spinStrength * strength, 0, 1);
      break;
    }
    case 'cullModel': {
      const inside = context.insideModel(p.pos, op.cullModel.boundingBox);
      if (inside !== null && inside !== op.cullModel.outside) p.alive = false;
      break;
    }
    case 'lock': {
      const l = op.lock;
      const start = lerp(l.startMin, l.startMax, p.rndLockStart) * p.lifetime;
      const end = lerp(l.endMin, l.endMax, p.rndLockEnd) * p.lifetime;
      let s = 1;
      if (end > start && p.age > start) {
        s = THREE.MathUtils.clamp(1 - (p.age - start) / Math.max(1e-6, end - start), 0, 1);
      }
      // A particle born this tick is already at the moved point, so it must not follow the move.
      if (p.systemAgeAtSpawn === context.systemAge) s = 0;
      followControlPoint(p, context.cp(l.cp), s, l.lockRot);
      break;
    }
    case 'lockToBone': {
      const l = op.lockBone;
      let s = 1;
      if (l.fadeEnd > l.fadeStart && lifeFrac > l.fadeStart) {
        s = THREE.MathUtils.clamp(1 - (lifeFrac - l.fadeStart) / (l.fadeEnd - l.fadeStart), 0, 1);
      }
      followControlPoint(p, context.cp(l.cp), s, true);
      break;
    }
    case 'rotAxis': {
      const r = op.rotAxis;
      const cp = context.cp(r.cp);
      const axis = r.local
        ? tmpV1.set(r.axis[0], r.axis[1], r.axis[2]).applyQuaternion(cp.worldQuat)
        : tmpV1.set(r.axis[0], r.axis[2], r.axis[1]);
      axis.normalize();
      tmpV2.subVectors(p.pos, cp.worldPos).applyAxisAngle(axis, r.rate * DEG2RAD * dt);
      p.pos.copy(cp.worldPos).add(tmpV2);
      break;
    }
    case 'oscillate': {
      // Approximation: field 4 (ROTATION) is the only scalar target in these files.
      const o = op.oscillate;
      const phase = (o.startPhase + p.rndPhase) * Math.PI * 2;
      if (o.field === FIELD.ROTATION) {
        const rate = lerp(o.rateMin[0], o.rateMax[0], p.rndPhase);
        const freq = lerp(o.freqMin[0], o.freqMax[0], p.rndPhase);
        p.rotationDeg += Math.sin(phase + p.age * freq * Math.PI * 2) * rate * o.multiplier * dt;
      } else if (o.field === FIELD.XYZ) {
        for (let axis = 0; axis < 3; axis++) {
          const rate = lerp(o.rateMin[axis], o.rateMax[axis], p.rndPhase);
          const freq = lerp(o.freqMin[axis], o.freqMax[axis], p.rndPhase);
          const v = Math.sin(phase + p.age * freq * Math.PI * 2) * rate * o.multiplier * dt;
          if (axis === 0) p.pos.x += v;
          else if (axis === 1) p.pos.z += v; // Source Y -> scene Z
          else p.pos.y += v;
        }
      } else {
        warnOnce(`osc-${o.field}`, `Oscillate Vector field ${o.field} not represented`);
      }
      break;
    }
    case 'oscillateScalar':
      applyOscillateScalar(op.oscillateScalar, p, dt, strength, salt);
      break;
    case 'maxVelocity': {
      const speed = p.vel.length();
      if (speed > op.maxVelocity && speed > 0) p.vel.multiplyScalar(op.maxVelocity / speed);
      break;
    }
    case 'remapDistanceScalar': {
      const r = op.distance;
      const distance = p.pos.distanceTo(context.cp(r.cp).worldPos);
      if (r.onlyActiveWithin && (distance < Math.min(r.distMin, r.distMax) || distance > Math.max(r.distMin, r.distMax))) break;
      let value = lerp(r.outMin, r.outMax, remap(distance, r.distMin, r.distMax));
      if (r.scalarOfInitial) value *= initialScalarField(p, r.outField);
      writeScalarField(p, r.outField, value, false);
      break;
    }
    case 'remapCpDistance': {
      // Line of sight tracing has no world here and is skipped.
      const r = op.distance;
      const distance = context.cp(r.cp).worldPos.distanceTo(context.cp(r.endCp).worldPos);
      if (r.onlyActiveWithin && (distance < Math.min(r.distMin, r.distMax) || distance > Math.max(r.distMin, r.distMax))) break;
      let value = lerp(r.outMin, r.outMax, remap(distance, r.distMin, r.distMax));
      if (r.scalarOfInitial) value *= initialScalarField(p, r.outField);
      writeScalarField(p, r.outField, value, false);
      break;
    }
    case 'remapScalarOp': {
      // Radius and alpha are read as drawn this tick, after earlier fades and scales.
      const r = op.remap;
      let input = readScalarField(p, r.inField);
      if (r.inField === FIELD.RADIUS) input *= frame.radiusMult;
      else if (r.inField === FIELD.ALPHA) input *= frame.alphaScale;
      writeScalarField(p, r.outField, lerp(r.outMin, r.outMax, remap(input, r.inMin, r.inMax)), false);
      break;
    }
    case 'noiseScalar': {
      const n = op.noise;
      const value = noise3(p.pos.x * n.scale, p.pos.y * n.scale, p.pos.z * n.scale);
      writeScalarField(p, n.outField, lerp(n.outMin, n.outMax, (value + 1) / 2), false);
      break;
    }
    case 'remapDistanceVector': {
      const r = op.distanceVector;
      const distance = p.pos.distanceTo(context.cp(r.cp).worldPos);
      if (r.onlyActiveWithin && (distance < Math.min(r.distMin, r.distMax) || distance > Math.max(r.distMin, r.distMax))) break;
      const t = remap(distance, r.distMin, r.distMax);
      if (r.outField === FIELD.TINT_RGB) {
        frame.color.setRGB(lerp(r.outMin[0], r.outMax[0], t), lerp(r.outMin[1], r.outMax[1], t), lerp(r.outMin[2], r.outMax[2], t), THREE.LinearSRGBColorSpace);
      }
      break;
    }
    case 'cullPlane': {
      const c = op.plane;
      sourceToScene(tmpV1, c.normal[0], c.normal[1], c.normal[2]);
      if (tmpV1.lengthSq() < 1e-12) break;
      tmpV1.normalize();
      tmpV2.subVectors(p.pos, context.cp(c.cp).worldPos);
      if (tmpV2.dot(tmpV1) > c.offset) p.alive = false;
      break;
    }
    case 'matchVelocities': {
      const m = op.match;
      const speed = p.vel.length();
      if (speed > 1e-6) tmpV4.copy(p.vel).divideScalar(speed);
      else tmpV4.set(0, 0, 0);
      tmpV4.lerp(context.meanDirection, THREE.MathUtils.clamp(m.dirStrength * strength, 0, 1));
      if (tmpV4.lengthSq() > 1e-12) tmpV4.normalize();
      const newSpeed = lerp(speed, context.meanSpeed, THREE.MathUtils.clamp(m.speedStrength * strength, 0, 1));
      p.vel.copy(tmpV4).multiplyScalar(newSpeed);
      break;
    }
    case 'dampenToCp': {
      const d = op.dampen;
      if (d.range <= 0) break;
      const distance = p.pos.distanceTo(context.cp(d.cp).worldPos);
      if (distance >= d.range) break;
      p.vel.multiplyScalar(Math.pow(distance / d.range, Math.max(0, d.scale)));
      break;
    }
    case 'maintainPath': {
      // Uses lifetime as traversal time, approximating the SDK's sequential assignment counter.
      const m = op.maintainPath;
      const a = context.cp(m.startCp);
      const b = context.cp(m.endCp);
      const base = (p.spawnIndex % m.count) / m.count;
      const flow = p.age / Math.max(0.5, p.lifetime);
      const tPath = (base + flow) % 1;
      tmpV1.copy(a.worldPos).lerp(b.worldPos, tPath);
      p.pos.lerp(tmpV1, THREE.MathUtils.clamp(m.cohesion, 0, 1));
      break;
    }
    default:
      // Control point writers and lifespan decay run outside the per-particle pass.
      break;
  }
}

function followControlPoint(p: SimParticle, cp: ControlPoint, s: number, withRotation: boolean) {
  if (s <= 0) return;
  if (withRotation) {
    tmpV1.subVectors(p.pos, cp.prevPos).applyQuaternion(cp.deltaQuat).add(cp.worldPos);
    p.pos.lerp(tmpV1, s);
    if (s >= 1) p.vel.applyQuaternion(cp.deltaQuat);
  } else {
    p.pos.addScaledVector(cp.deltaPos, s);
  }
}

// Field changes by rate * cos((t * frequency * multiplier + phase) * PI) * dt inside the active window.
export function applyOscillateScalar(
  o: OscillateScalarConfig,
  p: SimParticle,
  dt: number,
  strength: number,
  salt: number,
): void {
  const lifeFrac = p.lifetime > 0 ? p.age / p.lifetime : 0;
  const windowTime = o.windowProportional ? lifeFrac : p.age;
  const start = lerp(o.startMin, o.startMax, particleRandom(p.seed, salt));
  const end = lerp(o.endMin, o.endMax, particleRandom(p.seed, salt + 1));
  if (windowTime < start || windowTime >= end) return;
  const rate = lerp(o.rateMin, o.rateMax, particleRandom(p.seed, salt + 2));
  const frequency = lerp(o.freqMin, o.freqMax, particleRandom(p.seed, salt + 3));
  const t = o.proportional ? lifeFrac : p.age;
  const delta = rate * Math.cos((t * frequency * o.multiplier + o.startPhase) * Math.PI) * dt * strength;
  writeScalarField(p, o.field, readScalarField(p, o.field) + delta, false);
}
