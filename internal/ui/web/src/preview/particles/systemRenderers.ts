import * as THREE from 'three';

import type { RopeRendererConfig, SpriteRendererConfig, TrailRendererConfig } from './parse';
import type { ParticleSheet, SpriteBlend, SpriteTextures } from './util';
import type { SimParticle } from './simShared';
import { DEG2RAD } from './simShared';
import { applySpriteMaterial, particleTime } from './particleRenderer';
import {
  releaseOrientedMaterial, releaseParticleMaterial, releaseRibbonMaterial, takeOrientedMaterial, takeParticleMaterial, takeRibbonMaterial,
} from './particleMaterialPool';

// Rotation (roll) and yaw are in radians.
export interface ParticleFrameData {
  radius: Float32Array;
  alpha: Float32Array;
  color: Float32Array;
  rotation: Float32Array;
  yaw: Float32Array;
}

export function createFrameData(slots: number): ParticleFrameData {
  return {
    radius: new Float32Array(slots),
    alpha: new Float32Array(slots),
    color: new Float32Array(slots * 3),
    rotation: new Float32Array(slots),
    yaw: new Float32Array(slots),
  };
}

export interface SystemRenderer {
  readonly object: THREE.Object3D;
  setTexture(textures: SpriteTextures, blend: SpriteBlend): void;
  draw(particles: readonly SimParticle[], frame: ParticleFrameData, dt: number, systemAge: number): void;
  dispose(): void;
}

interface AnimationConfig {
  animationRate: number;
  fitLifetime: boolean;
  rateAsFps: boolean;
}

export interface SpriteFrames {
  sheet: ParticleSheet | null;
  stripFrames: number;
  frameRate: number;
}

function writeRect(out: Float32Array, offset: number, s0: number, t0: number, s1: number, t1: number) {
  out[offset] = s0; out[offset + 1] = t0; out[offset + 2] = s1; out[offset + 3] = t1;
}

// Writes two [s0, t0, s1, t1] rects (t down) and returns how far the first fades into the second.
export function sampleFrames(out: Float32Array, offset: number, frames: SpriteFrames, p: SimParticle, config: AnimationConfig): number {
  const sequences = frames.sheet?.sequences;
  if (!sequences || sequences.length === 0) {
    const n = Math.max(1, frames.stripFrames);
    const f = n > 1 && frames.frameRate > 0 ? Math.floor(frames.frameRate * particleTime.value) % n : 0;
    writeRect(out, offset, 0, f / n, 1, (f + 1) / n);
    writeRect(out, offset + 4, 0, f / n, 1, (f + 1) / n);
    return 0;
  }
  // Defs may ask past the sheet's sequence count, which wraps.
  const sequence = sequences[((p.sequence % sequences.length) + sequences.length) % sequences.length];
  const n = sequence.frames.length;
  if (n === 0) {
    writeRect(out, offset, 0, 0, 1, 1);
    writeRect(out, offset + 4, 0, 0, 1, 1);
    return 0;
  }
  const times = sequence.times && sequence.times.length === n ? sequence.times : null;
  const duration = (i: number) => (times ? Math.max(0, times[i]) : 1);
  let total = 0;
  for (let i = 0; i < n; i++) total += duration(i);
  let index = 0;
  let next = 0;
  let blend = 0;
  if (n > 1 && total > 0) {
    let cycles: number;
    if (config.fitLifetime) cycles = p.lifetime > 0 ? p.age / p.lifetime : 0;
    else if (config.rateAsFps) cycles = (p.age * config.animationRate) / total;
    else cycles = p.age * config.animationRate;
    const clamp = sequence.clamp || config.fitLifetime;
    let t = cycles * total;
    if (clamp) t = Math.max(0, t);
    else t = ((t % total) + total) % total;
    if (clamp && t >= total) {
      index = next = n - 1;
    } else {
      let start = 0;
      while (index < n - 1 && t >= start + duration(index)) start += duration(index++);
      const d = duration(index);
      blend = d > 0 ? Math.min(1, Math.max(0, (t - start) / d)) : 0;
      next = index + 1 < n ? index + 1 : (clamp ? index : 0);
    }
  }
  const a = sequence.frames[index];
  const b = sequence.frames[next];
  writeRect(out, offset, a[0], a[1], a[2], a[3]);
  writeRect(out, offset + 4, b[0], b[1], b[2], b[3]);
  return blend;
}

export class SpriteRenderer implements SystemRenderer {
  readonly object: THREE.Points;
  private readonly geometry = new THREE.BufferGeometry();
  private readonly material: THREE.ShaderMaterial;
  private readonly positions: Float32Array;
  private readonly sizes: Float32Array;
  private readonly alphas: Float32Array;
  private readonly colors: Float32Array;
  private readonly rotations: Float32Array;
  private readonly yaws: Float32Array;
  private readonly uvRects0: Float32Array;
  private readonly uvRects1: Float32Array;
  private readonly blends: Float32Array;
  private readonly velocities: Float32Array;
  private readonly attributes: THREE.BufferAttribute[];
  private readonly rects = new Float32Array(8);
  private readonly config: SpriteRendererConfig;
  private readonly frames: SpriteFrames;

  constructor(name: string, slots: number, config: SpriteRendererConfig, frames: SpriteFrames) {
    this.config = config;
    this.frames = frames;
    this.positions = new Float32Array(slots * 3);
    this.sizes = new Float32Array(slots);
    this.alphas = new Float32Array(slots);
    this.colors = new Float32Array(slots * 3);
    this.rotations = new Float32Array(slots);
    this.yaws = new Float32Array(slots);
    this.uvRects0 = new Float32Array(slots * 4);
    this.uvRects1 = new Float32Array(slots * 4);
    this.blends = new Float32Array(slots);
    this.velocities = new Float32Array(slots * 3);
    const attribute = (array: Float32Array, size: number) => new THREE.BufferAttribute(array, size).setUsage(THREE.DynamicDrawUsage);
    this.attributes = [
      attribute(this.positions, 3), attribute(this.sizes, 1), attribute(this.alphas, 1), attribute(this.colors, 3),
      attribute(this.rotations, 1), attribute(this.yaws, 1), attribute(this.uvRects0, 4), attribute(this.uvRects1, 4),
      attribute(this.blends, 1), attribute(this.velocities, 3),
    ];
    const names = ['position', 'aSize', 'aAlpha', 'aColor', 'aRotation', 'aYaw', 'aUvRect0', 'aUvRect1', 'aBlend', 'aVelocity'];
    names.forEach((attributeName, i) => this.geometry.setAttribute(attributeName, this.attributes[i]));

    this.material = takeParticleMaterial();
    if (config.velocityRotate) {
      this.material.uniforms.uVelocityRotate.value = 1;
      this.material.uniforms.uForwardAngle.value = config.velocityRotate.forwardAngleDeg * DEG2RAD;
    }
    this.object = new THREE.Points(this.geometry, this.material);
    this.object.name = name;
    this.object.frustumCulled = false;
    this.object.renderOrder = 2;
  }

  setTexture(textures: SpriteTextures, blend: SpriteBlend) {
    applySpriteMaterial(this.material, textures, blend);
  }

  draw(particles: readonly SimParticle[], frame: ParticleFrameData) {
    for (let i = 0; i < particles.length; i++) {
      const p = particles[i];
      this.positions[i * 3] = p.pos.x;
      this.positions[i * 3 + 1] = p.pos.y;
      this.positions[i * 3 + 2] = p.pos.z;
      if (!p.alive) {
        this.sizes[i] = 0;
        this.alphas[i] = 0;
        continue;
      }
      this.sizes[i] = frame.radius[i] * 2;
      this.alphas[i] = frame.alpha[i];
      this.colors[i * 3] = frame.color[i * 3];
      this.colors[i * 3 + 1] = frame.color[i * 3 + 1];
      this.colors[i * 3 + 2] = frame.color[i * 3 + 2];
      this.rotations[i] = frame.rotation[i];
      this.yaws[i] = frame.yaw[i];
      this.blends[i] = sampleFrames(this.rects, 0, this.frames, p, this.config);
      this.uvRects0.set(this.rects.subarray(0, 4), i * 4);
      this.uvRects1.set(this.rects.subarray(4, 8), i * 4);
      this.velocities[i * 3] = p.vel.x;
      this.velocities[i * 3 + 1] = p.vel.y;
      this.velocities[i * 3 + 2] = p.vel.z;
    }
    for (const attribute of this.attributes) attribute.needsUpdate = true;
  }

  dispose() {
    this.geometry.dispose();
    releaseParticleMaterial(this.material);
  }
}

const QUAD_CORNERS = [-1, -1, 1, -1, -1, 1, 1, 1];

// Source X and Y span the plane of type 2, Y and Z that of type 3.
export class OrientedSpriteRenderer implements SystemRenderer {
  readonly object: THREE.Mesh;
  private readonly geometry = new THREE.BufferGeometry();
  private readonly material = takeOrientedMaterial();
  private readonly arrays: Record<'position' | 'aSize' | 'aAlpha' | 'aColor' | 'aRotation' | 'aYaw' | 'aUvRect0' | 'aUvRect1' | 'aBlend', Float32Array>;
  private readonly attributes: THREE.BufferAttribute[];
  private readonly rects = new Float32Array(8);
  private readonly config: SpriteRendererConfig;
  private readonly frames: SpriteFrames;
  private readonly orientationQuat: () => THREE.Quaternion | null;
  private readonly axisX = new THREE.Vector3(1, 0, 0);
  private readonly axisY = new THREE.Vector3(0, 0, 1);

  constructor(
    name: string, slots: number, config: SpriteRendererConfig, frames: SpriteFrames,
    orientationQuat: () => THREE.Quaternion | null,
  ) {
    this.config = config;
    this.frames = frames;
    this.orientationQuat = orientationQuat;
    const vertices = slots * 4;
    this.arrays = {
      position: new Float32Array(vertices * 3),
      aSize: new Float32Array(vertices),
      aAlpha: new Float32Array(vertices),
      aColor: new Float32Array(vertices * 3),
      aRotation: new Float32Array(vertices),
      aYaw: new Float32Array(vertices),
      aUvRect0: new Float32Array(vertices * 4),
      aUvRect1: new Float32Array(vertices * 4),
      aBlend: new Float32Array(vertices),
    };
    const sizes = { position: 3, aSize: 1, aAlpha: 1, aColor: 3, aRotation: 1, aYaw: 1, aUvRect0: 4, aUvRect1: 4, aBlend: 1 };
    this.attributes = [];
    for (const key of Object.keys(this.arrays) as Array<keyof typeof sizes>) {
      const attribute = new THREE.BufferAttribute(this.arrays[key], sizes[key]).setUsage(THREE.DynamicDrawUsage);
      this.geometry.setAttribute(key, attribute);
      this.attributes.push(attribute);
    }
    const corners = new Float32Array(vertices * 2);
    for (let v = 0; v < vertices; v++) corners.set(QUAD_CORNERS.slice((v % 4) * 2, (v % 4) * 2 + 2), v * 2);
    this.geometry.setAttribute('aCorner', new THREE.BufferAttribute(corners, 2));
    const indices = new Uint32Array(slots * 6);
    for (let s = 0; s < slots; s++) indices.set([s * 4, s * 4 + 1, s * 4 + 2, s * 4 + 2, s * 4 + 1, s * 4 + 3], s * 6);
    this.geometry.setIndex(new THREE.BufferAttribute(indices, 1));
    this.material.uniforms.uFaceCamera.value = config.orientation.type === 1 ? 1 : 0;
    this.material.uniforms.uAxisX.value = this.axisX;
    this.material.uniforms.uAxisY.value = this.axisY;
    this.object = new THREE.Mesh(this.geometry, this.material);
    this.object.name = name;
    this.object.frustumCulled = false;
    this.object.renderOrder = 2;
  }

  setTexture(textures: SpriteTextures, blend: SpriteBlend) {
    applySpriteMaterial(this.material, textures, blend);
  }

  draw(particles: readonly SimParticle[], frame: ParticleFrameData) {
    this.updateAxes();
    const a = this.arrays;
    for (let i = 0; i < particles.length; i++) {
      const p = particles[i];
      const alive = p.alive;
      const blend = alive ? sampleFrames(this.rects, 0, this.frames, p, this.config) : 0;
      for (let k = 0; k < 4; k++) {
        const v = i * 4 + k;
        a.position[v * 3] = p.pos.x;
        a.position[v * 3 + 1] = p.pos.y;
        a.position[v * 3 + 2] = p.pos.z;
        a.aSize[v] = alive ? frame.radius[i] * 2 : 0;
        a.aAlpha[v] = alive ? frame.alpha[i] : 0;
        a.aColor[v * 3] = frame.color[i * 3];
        a.aColor[v * 3 + 1] = frame.color[i * 3 + 1];
        a.aColor[v * 3 + 2] = frame.color[i * 3 + 2];
        a.aRotation[v] = frame.rotation[i];
        a.aYaw[v] = frame.yaw[i];
        a.aUvRect0.set(this.rects.subarray(0, 4), v * 4);
        a.aUvRect1.set(this.rects.subarray(4, 8), v * 4);
        a.aBlend[v] = blend;
      }
    }
    for (const attribute of this.attributes) attribute.needsUpdate = true;
    this.geometry.setDrawRange(0, particles.length * 6);
  }

  // World axes go through the swizzle: Source +y is scene +z.
  private updateAxes() {
    const type = this.config.orientation.type;
    if (type === 1) return;
    const quat = this.orientationQuat();
    const yAxis = quat ? [0, 1, 0] : [0, 0, 1];
    const zAxis = quat ? [0, 0, 1] : [0, 1, 0];
    if (type === 2) {
      this.axisX.set(1, 0, 0);
      this.axisY.set(yAxis[0], yAxis[1], yAxis[2]);
    } else {
      this.axisX.set(yAxis[0], yAxis[1], yAxis[2]);
      this.axisY.set(zAxis[0], zAxis[1], zAxis[2]);
    }
    if (quat) {
      this.axisX.applyQuaternion(quat);
      this.axisY.applyQuaternion(quat);
    }
  }
  dispose() {
    this.geometry.dispose();
    releaseOrientedMaterial(this.material);
  }
}

class RibbonGeometry {
  readonly geometry = new THREE.BufferGeometry();
  readonly position: Float32Array;
  readonly axis: Float32Array;
  readonly side: Float32Array;
  readonly width: Float32Array;
  readonly uv: Float32Array;
  readonly color: Float32Array;
  readonly alpha: Float32Array;
  readonly rect0: Float32Array;
  readonly rect1: Float32Array;
  readonly blend: Float32Array;
  private readonly attributes: THREE.BufferAttribute[];

  constructor(vertexCount: number, indices: Uint32Array) {
    this.position = new Float32Array(vertexCount * 3);
    this.axis = new Float32Array(vertexCount * 3);
    this.side = new Float32Array(vertexCount);
    this.width = new Float32Array(vertexCount);
    this.uv = new Float32Array(vertexCount * 2);
    this.color = new Float32Array(vertexCount * 3);
    this.alpha = new Float32Array(vertexCount);
    this.rect0 = new Float32Array(vertexCount * 4);
    this.rect1 = new Float32Array(vertexCount * 4);
    this.blend = new Float32Array(vertexCount);
    const attribute = (array: Float32Array, size: number) => new THREE.BufferAttribute(array, size).setUsage(THREE.DynamicDrawUsage);
    this.attributes = [
      attribute(this.position, 3), attribute(this.axis, 3), attribute(this.side, 1), attribute(this.width, 1),
      attribute(this.uv, 2), attribute(this.color, 3), attribute(this.alpha, 1),
      attribute(this.rect0, 4), attribute(this.rect1, 4), attribute(this.blend, 1),
    ];
    const names = ['position', 'aAxis', 'aSide', 'aWidth', 'aUv', 'aColor', 'aAlpha', 'aUvRect0', 'aUvRect1', 'aBlend'];
    names.forEach((attributeName, i) => this.geometry.setAttribute(attributeName, this.attributes[i]));
    this.geometry.setIndex(new THREE.BufferAttribute(indices, 1));
  }

  // v runs 0 at the head to 1 at the tail; a rope's runs on.
  writePair(
    pair: number, x: number, y: number, z: number, ax: number, ay: number, az: number,
    halfWidth: number, v: number, r: number, g: number, b: number, a: number, rects: Float32Array, blend: number,
  ) {
    for (let k = 0; k < 2; k++) {
      const vtx = pair * 2 + k;
      this.position[vtx * 3] = x; this.position[vtx * 3 + 1] = y; this.position[vtx * 3 + 2] = z;
      this.axis[vtx * 3] = ax; this.axis[vtx * 3 + 1] = ay; this.axis[vtx * 3 + 2] = az;
      this.side[vtx] = k === 0 ? -1 : 1;
      this.width[vtx] = halfWidth;
      this.uv[vtx * 2] = k;
      this.uv[vtx * 2 + 1] = v;
      this.color[vtx * 3] = r; this.color[vtx * 3 + 1] = g; this.color[vtx * 3 + 2] = b;
      this.alpha[vtx] = a;
      this.rect0.set(rects.subarray(0, 4), vtx * 4);
      this.rect1.set(rects.subarray(4, 8), vtx * 4);
      this.blend[vtx] = blend;
    }
  }

  commit(indexCount: number) {
    for (const attribute of this.attributes) attribute.needsUpdate = true;
    this.geometry.setDrawRange(0, indexCount);
  }
}

function stripIndices(segments: number, separateQuads: boolean): Uint32Array {
  const indices = new Uint32Array(segments * 6);
  for (let s = 0; s < segments; s++) {
    const a = separateQuads ? s * 4 : s * 2;
    indices.set([a, a + 1, a + 2, a + 2, a + 1, a + 3], s * 6);
  }
  return indices;
}

function createRibbonMesh(name: string, geometry: THREE.BufferGeometry, material: THREE.ShaderMaterial): THREE.Mesh {
  const mesh = new THREE.Mesh(geometry, material);
  mesh.name = name;
  mesh.frustumCulled = false;
  mesh.renderOrder = 2;
  return mesh;
}

// Source's velocity only advances under Movement Basic, so mover-less trails stay frozen; vel matches.
export class TrailRenderer implements SystemRenderer {
  readonly object: THREE.Mesh;
  private readonly ribbon: RibbonGeometry;
  private readonly material = takeRibbonMaterial();
  private readonly rects = new Float32Array(8);
  private readonly config: TrailRendererConfig;
  private readonly frames: SpriteFrames;
  private readonly animation: AnimationConfig;

  constructor(name: string, slots: number, config: TrailRendererConfig, frames: SpriteFrames) {
    this.config = config;
    this.frames = frames;
    this.animation = { animationRate: config.animationRate, fitLifetime: false, rateAsFps: false };
    this.ribbon = new RibbonGeometry(slots * 4, stripIndices(slots, true));
    this.object = createRibbonMesh(name, this.ribbon.geometry, this.material);
  }

  setTexture(textures: SpriteTextures, blend: SpriteBlend) {
    applySpriteMaterial(this.material, textures, blend);
  }

  draw(particles: readonly SimParticle[], frame: ParticleFrameData) {
    const ribbon = this.ribbon;
    for (let i = 0; i < particles.length; i++) {
      const p = particles[i];
      const dx = p.vel.x;
      const dy = p.vel.y;
      const dz = p.vel.z;
      const speed = Math.hypot(dx, dy, dz);
      const lengthScale = this.config.lengthFadeIn > 0 ? Math.min(1, p.age / this.config.lengthFadeIn) : 1;
      let length = speed * p.trailLength * lengthScale;
      if (!p.alive || speed < 1e-4 || length <= 0) {
        // Zero width collapses both quads of a hidden slot.
        ribbon.writePair(i * 2, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, this.rects, 0);
        ribbon.writePair(i * 2 + 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, this.rects, 0);
        continue;
      }
      length = Math.min(this.config.maxLength, Math.max(this.config.minLength, length));
      const ax = dx / speed, ay = dy / speed, az = dz / speed;
      const blend = sampleFrames(this.rects, 0, this.frames, p, this.animation);
      const r = frame.color[i * 3], g = frame.color[i * 3 + 1], b = frame.color[i * 3 + 2];
      const radius = frame.radius[i];
      const alpha = frame.alpha[i];
      ribbon.writePair(i * 2, p.pos.x, p.pos.y, p.pos.z, ax, ay, az, radius, 0, r, g, b, alpha, this.rects, blend);
      ribbon.writePair(
        i * 2 + 1, p.pos.x - ax * length, p.pos.y - ay * length, p.pos.z - az * length, ax, ay, az,
        radius, 1, r, g, b, alpha, this.rects, blend,
      );
    }
    ribbon.commit(particles.length * 6);
  }

  dispose() {
    this.ribbon.geometry.dispose();
    releaseRibbonMaterial(this.material);
  }
}

export class RopeRenderer implements SystemRenderer {
  readonly object: THREE.Mesh;
  private readonly ribbon: RibbonGeometry;
  private readonly material = takeRibbonMaterial();
  private readonly ordered: Array<{ p: SimParticle; slot: number }> = [];
  private readonly maxPoints: number;
  private readonly tangent = new THREE.Vector3();
  private readonly point = new THREE.Vector3();
  private readonly lastPoint = new THREE.Vector3();
  private readonly rects = new Float32Array([0, 0, 1, 1, 0, 0, 1, 1]);
  // Own texture copy: a rope repeats along V whatever the shared texture's clamp flags say.
  private texture: THREE.Texture | null = null;
  private readonly config: RopeRendererConfig;
  private readonly textureHeight: number;

  constructor(name: string, slots: number, config: RopeRendererConfig, textureHeight: number) {
    this.config = config;
    this.textureHeight = textureHeight;
    this.maxPoints = Math.max(2, (slots - 1) * config.subdivisions + 1);
    this.ribbon = new RibbonGeometry(this.maxPoints * 2, stripIndices(this.maxPoints - 1, false));
    this.object = createRibbonMesh(name, this.ribbon.geometry, this.material);
  }

  setTexture(textures: SpriteTextures, blend: SpriteBlend) {
    this.texture?.dispose();
    this.texture = textures.map.clone();
    this.texture.wrapT = THREE.RepeatWrapping;
    this.texture.needsUpdate = true;
    applySpriteMaterial(this.material, { ...textures, map: this.texture }, blend);
  }

  draw(particles: readonly SimParticle[], frame: ParticleFrameData, _dt: number, systemAge: number) {
    const ordered = this.ordered;
    ordered.length = 0;
    particles.forEach((p, slot) => { if (p.alive) ordered.push({ p, slot }); });
    ordered.sort((a, b) => a.p.spawnIndex - b.p.spawnIndex);
    if (ordered.length < 2) {
      this.ribbon.commit(0);
      return;
    }
    const steps = this.config.subdivisions;
    const repeat = this.config.texelSize * this.textureHeight;
    let distance = this.config.scrollRate * systemAge * this.config.texelSize;
    let pointIndex = 0;
    for (let s = 0; s < ordered.length - 1 && pointIndex < this.maxPoints; s++) {
      const p0 = ordered[Math.max(0, s - 1)].p.pos;
      const p1 = ordered[s].p.pos;
      const p2 = ordered[s + 1].p.pos;
      const p3 = ordered[Math.min(ordered.length - 1, s + 2)].p.pos;
      const a = ordered[s].slot;
      const b = ordered[s + 1].slot;
      const last = s === ordered.length - 2;
      for (let k = 0; k <= steps; k++) {
        if (k === steps && !last) break; // the next segment starts at this point
        if (pointIndex >= this.maxPoints) break;
        const t = k / steps;
        catmullRom(this.point, p0, p1, p2, p3, t);
        catmullRomTangent(this.tangent, p0, p1, p2, p3, t);
        if (pointIndex > 0) distance += this.point.distanceTo(this.lastPoint);
        this.lastPoint.copy(this.point);
        const mix = (array: Float32Array, stride: number, offset: number) => (
          array[a * stride + offset] + (array[b * stride + offset] - array[a * stride + offset]) * t
        );
        this.ribbon.writePair(
          pointIndex, this.point.x, this.point.y, this.point.z, this.tangent.x, this.tangent.y, this.tangent.z,
          mix(frame.radius, 1, 0), distance / Math.max(1e-6, repeat),
          mix(frame.color, 3, 0), mix(frame.color, 3, 1), mix(frame.color, 3, 2), mix(frame.alpha, 1, 0), this.rects, 0,
        );
        pointIndex++;
      }
    }
    this.ribbon.commit(Math.max(0, pointIndex - 1) * 6);
  }

  dispose() {
    this.ribbon.geometry.dispose();
    this.texture?.dispose();
    releaseRibbonMaterial(this.material);
  }
}

function catmullRom(out: THREE.Vector3, p0: THREE.Vector3, p1: THREE.Vector3, p2: THREE.Vector3, p3: THREE.Vector3, t: number) {
  const t2 = t * t;
  const t3 = t2 * t;
  const f0 = -0.5 * t3 + t2 - 0.5 * t;
  const f1 = 1.5 * t3 - 2.5 * t2 + 1;
  const f2 = -1.5 * t3 + 2 * t2 + 0.5 * t;
  const f3 = 0.5 * t3 - 0.5 * t2;
  return out.set(
    p0.x * f0 + p1.x * f1 + p2.x * f2 + p3.x * f3,
    p0.y * f0 + p1.y * f1 + p2.y * f2 + p3.y * f3,
    p0.z * f0 + p1.z * f1 + p2.z * f2 + p3.z * f3,
  );
}

function catmullRomTangent(out: THREE.Vector3, p0: THREE.Vector3, p1: THREE.Vector3, p2: THREE.Vector3, p3: THREE.Vector3, t: number) {
  const t2 = t * t;
  const f0 = -1.5 * t2 + 2 * t - 0.5;
  const f1 = 4.5 * t2 - 5 * t;
  const f2 = -4.5 * t2 + 4 * t + 0.5;
  const f3 = 1.5 * t2 - t;
  out.set(
    p0.x * f0 + p1.x * f1 + p2.x * f2 + p3.x * f3,
    p0.y * f0 + p1.y * f1 + p2.y * f2 + p3.y * f3,
    p0.z * f0 + p1.z * f1 + p2.z * f2 + p3.z * f3,
  );
  if (out.lengthSq() < 1e-12) out.subVectors(p2, p1);
  return out.normalize();
}
