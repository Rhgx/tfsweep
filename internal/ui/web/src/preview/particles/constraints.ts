import * as THREE from 'three';
import type { ParsedConstraint } from './parse';
import type { ControlPoint } from './controlPoint';
import { lerp } from './math';
import { operatorStrength, sourceToScene } from './simShared';

export interface ConstrainedParticle {
  alive: boolean;
  age: number;
  pos: THREE.Vector3;
  vel: THREE.Vector3;
}

export interface ConstraintContext {
  getControlPoint(index: number): ControlPoint;
  systemAge: number;
  groundHeight: number | null;
  // With dt set, the push also changes velocity, as Source's Verlet integration does.
  dt?: number;
}

const tmpMid = new THREE.Vector3();
const tmpPath = new THREE.Vector3();
const tmpDirection = new THREE.Vector3();
const tmpCenter = new THREE.Vector3();
const tmpBefore = new THREE.Vector3();

export function applyParticleConstraints(
  particle: ConstrainedParticle,
  constraints: readonly ParsedConstraint[],
  context: ConstraintContext,
) {
  for (const constraint of constraints) {
    if (operatorStrength(constraint.opFade, context.systemAge) <= 0) continue;
    switch (constraint.kind) {
      case 'pathBetweenCps':
        applyPathConstraint(particle, constraint.path, context.getControlPoint);
        break;
      case 'distanceToCp':
        tmpBefore.copy(particle.pos);
        applyDistanceConstraint(particle, constraint.distance, context.getControlPoint);
        carryPush(particle, context.dt);
        break;
      case 'collision':
        applyGroundCollision(particle, constraint.collision, context.groundHeight);
        break;
      case 'plane':
        tmpBefore.copy(particle.pos);
        applyPlaneConstraint(particle, constraint.plane, context.getControlPoint);
        carryPush(particle, context.dt);
        break;
    }
  }
}

// Without this, an outward-pushed particle slides along its shell instead of orbiting in place.
function carryPush(particle: ConstrainedParticle, dt: number | undefined) {
  if (dt && dt > 0) particle.vel.addScaledVector(tmpBefore.subVectors(particle.pos, tmpBefore), 1 / dt);
}

function applyPathConstraint(
  particle: ConstrainedParticle,
  constraint: Extract<ParsedConstraint, { kind: 'pathBetweenCps' }>['path'],
  getControlPoint: (index: number) => ControlPoint,
) {
  const start = getControlPoint(constraint.startCp);
  const end = getControlPoint(constraint.endCp);
  const progress = THREE.MathUtils.clamp(
    particle.age / constraint.travelTime,
    0,
    1,
  );

  tmpMid
    .copy(start.worldPos)
    .lerp(end.worldPos, constraint.midPointPosition);
  tmpPath.copy(start.worldPos).lerp(tmpMid, progress);
  tmpDirection.copy(tmpMid).lerp(end.worldPos, progress);
  tmpPath.lerp(tmpDirection, progress);

  let maxDistance = constraint.maxDistance;
  if (
    constraint.maxDistanceMiddle >= 0 ||
    constraint.maxDistanceEnd >= 0
  ) {
    const middle =
      constraint.maxDistanceMiddle >= 0
        ? constraint.maxDistanceMiddle
        : constraint.maxDistance;
    const endDistance =
      constraint.maxDistanceEnd >= 0
        ? constraint.maxDistanceEnd
        : constraint.maxDistance;
    maxDistance =
      progress <= 0.5
        ? lerp(constraint.maxDistance, middle, progress / 0.5)
        : lerp(middle, endDistance, (progress - 0.5) / 0.5);
  }

  tmpDirection.subVectors(particle.pos, tmpPath);
  const distance = tmpDirection.length();
  if (distance > maxDistance) {
    if (distance < 1e-8) particle.pos.copy(tmpPath);
    else
      particle.pos
        .copy(tmpPath)
        .addScaledVector(tmpDirection, maxDistance / distance);
  } else if (distance < constraint.minDistance) {
    if (distance < 1e-8) {
      tmpDirection.subVectors(end.worldPos, start.worldPos);
      if (tmpDirection.lengthSq() < 1e-12) tmpDirection.set(1, 0, 0);
      tmpDirection.normalize();
    } else {
      tmpDirection.multiplyScalar(1 / distance);
    }
    particle.pos
      .copy(tmpPath)
      .addScaledVector(tmpDirection, constraint.minDistance);
  }
}

export function applyDistanceConstraint(
  particle: ConstrainedParticle,
  constraint: Extract<ParsedConstraint, { kind: 'distanceToCp' }>['distance'],
  getControlPoint: (index: number) => ControlPoint,
) {
  const cp = getControlPoint(constraint.cp);
  sourceToScene(tmpCenter, constraint.offset[0], constraint.offset[1], constraint.offset[2]).add(cp.worldPos);
  tmpDirection.subVectors(particle.pos, tmpCenter);
  const distance = tmpDirection.length();
  if (distance < 1e-8) {
    if (constraint.min > 0) particle.pos.copy(tmpCenter).add(tmpDirection.set(constraint.min, 0, 0));
    return;
  }
  const clamped = THREE.MathUtils.clamp(distance, constraint.min, Math.max(constraint.min, constraint.max));
  if (clamped !== distance) particle.pos.copy(tmpCenter).addScaledVector(tmpDirection, clamped / distance);
}

export function applyPlaneConstraint(
  particle: ConstrainedParticle,
  plane: Extract<ParsedConstraint, { kind: 'plane' }>['plane'],
  getControlPoint: (index: number) => ControlPoint,
) {
  const cp = getControlPoint(plane.cp);
  sourceToScene(tmpCenter, plane.point[0], plane.point[1], plane.point[2]);
  if (!plane.globalOrigin) tmpCenter.add(cp.worldPos);
  if (plane.globalNormal) sourceToScene(tmpDirection, plane.normal[0], plane.normal[1], plane.normal[2]);
  else tmpDirection.set(plane.normal[0], plane.normal[1], plane.normal[2]).applyQuaternion(cp.worldQuat);
  if (tmpDirection.lengthSq() < 1e-12) return;
  tmpDirection.normalize();
  const depth = tmpPath.subVectors(particle.pos, tmpCenter).dot(tmpDirection);
  if (depth < 0) particle.pos.addScaledVector(tmpDirection, -depth);
}

// A horizontal ground plane stands in for the world Collision Via Traces would trace against.
export function applyGroundCollision(
  particle: ConstrainedParticle,
  collision: Extract<ParsedConstraint, { kind: 'collision' }>['collision'],
  groundHeight: number | null,
) {
  if (groundHeight === null || particle.pos.y >= groundHeight) return;
  if (collision.kill) {
    particle.alive = false;
    return;
  }
  particle.pos.y = groundHeight;
  if (particle.vel.y < 0) particle.vel.y = -particle.vel.y * collision.bounce;
  const slide = THREE.MathUtils.clamp(collision.slide, 0, 1);
  particle.vel.x *= slide;
  particle.vel.z *= slide;
}
