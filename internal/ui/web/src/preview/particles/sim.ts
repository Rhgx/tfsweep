import * as THREE from 'three';

import type { EmitterConfig, ParsedConstraint, ParsedForce, ParsedInit, ParsedOp, UnusualSystemDef } from './parse';
import type { HitboxJson, ParticleSheet, ParticleSprites } from './util';
import { parseConstraints, parseEmitters, parseForces, parseInitializers, parseOperators, parseRenderers } from './parse';
import { colorFromArray, numOr } from './util';
import { ControlPoint } from './controlPoint';
import { applyParticleConstraints } from './constraints';
import { lerp } from './math';
import { noise1, shapeNoise } from './noise';
import type { SimParticle } from './simShared';
import { createSimParticle, DEG2RAD, operatorStrength, snapshotInitialFields, sourceComponent, sourceToScene, tmpV1 } from './simShared';
import type { InitializerHost } from './simInitializers';
import { applyCpMatrix, applyInitializer } from './simInitializers';
import type { FrameAccumulator, OperatorContext } from './simOperators';
import { applyOperator } from './simOperators';
import type { ParticleFrameData, SystemRenderer } from './systemRenderers';
import { createFrameData, OrientedSpriteRenderer, RopeRenderer, SpriteRenderer, TrailRenderer } from './systemRenderers';

export { ControlPoint } from './controlPoint';
export { setParticlePointScale } from './particleRenderer';

const MAX_PARTICLES_CAP = 512;
const tmpBox = new THREE.Box3();

const POSITION_INITS = new Set<ParsedInit['kind']>(['sphere', 'positionModel', 'box', 'pathRandom', 'pathSequential', 'fromParent', 'remapScalarToVector']);

export interface ParticleEnvironment {
  playerOrigin: THREE.Vector3 | null;
  groundHeight: number | null;
}

export interface SystemContext {
  // Spawns are clamped to 2.5x this around their control point, guarding against runaway initializers.
  modelRadius: number;
  getCp(index: number, forSystem: SystemInstance | null): ControlPoint;
  createDynamicCp(index: number): ControlPoint;
  sprites: ParticleSprites;
  hitboxes: readonly HitboxJson[];
  geometryToWorld(point: THREE.Vector3): THREE.Vector3;
  environment: ParticleEnvironment;
  // Frames live in a mirrored scene (forward, right, up), so transform-matrix users negate local y.
  mirroredFrames?: boolean;
}

export class SystemInstance implements InitializerHost {
  readonly name: string;
  readonly children: SystemInstance[] = [];
  parent: SystemInstance | null = null;
  readonly objects: THREE.Object3D[] = [];
  // Overrides on top of the shared CP table; children see them too, as in Source.
  readonly cpOverrides = new Map<number, ControlPoint>();

  readonly sheet: ParticleSheet | null;
  readonly stripFrames: number;

  private readonly context: SystemContext;
  private readonly inits: ParsedInit[];
  private readonly ops: ParsedOp[];
  private readonly forces: ParsedForce[];
  private readonly constraints: ParsedConstraint[];
  private readonly emitters: EmitterConfig[];
  private readonly renderers: SystemRenderer[] = [];
  private readonly hasKillOp: boolean;
  private readonly hasPositionInit: boolean;
  private readonly needsMeanVelocity: boolean;
  private readonly particles: SimParticle[];
  private readonly frameData: ParticleFrameData;
  // Sorted by spawnIndex and reused to avoid per-frame allocations.
  private oldestAliveScratch: SimParticle[] = [];
  private liveScratch: SimParticle[] = [];
  private liveScratchTick = -1;
  private readonly slotCount: number;

  private readonly defaultRadius: number;
  private readonly defaultColor: THREE.Color;
  private readonly defaultAlpha: number;
  private readonly safeRadius: number;
  private readonly initialParticles: number;

  private systemAge = 0;
  private tick = 0;
  private spawnCounter = 0;
  private sequentialCounter = 0;
  private emitAccumulators: number[];
  private instantsFired: boolean[];
  private emissionStopped = false;
  private disposed = false;

  private readonly frame: FrameAccumulator = { alphaScale: 1, radiusMult: 1, color: new THREE.Color() };
  // Killed only after the tick's operators have seen them.
  private readonly expired: SimParticle[] = [];
  private readonly operatorContext: OperatorContext;

  constructor(name: string, def: UnusualSystemDef, context: SystemContext) {
    this.name = name;
    this.context = context;
    this.inits = parseInitializers(def.initializers);
    this.ops = parseOperators(def.operators);
    this.forces = parseForces(def.forces ?? []);
    this.constraints = parseConstraints(def.constraints ?? []);
    this.emitters = parseEmitters(def.emitters);
    // Particles only die through decay operators; without one they live forever.
    this.hasKillOp = this.ops.some((o) => o.kind === 'lifespanDecay' || o.kind === 'fadeAndKill');
    this.hasPositionInit = this.inits.some((init) => POSITION_INITS.has(init.kind));
    this.needsMeanVelocity = this.ops.some((o) => o.kind === 'matchVelocities');

    this.defaultRadius = numOr(def.attributes.radius, 5);
    this.defaultColor = colorFromArray(def.attributes.color) ?? new THREE.Color(1, 1, 1);
    this.defaultAlpha = Array.isArray(def.attributes.color) ? numOr(def.attributes.color[3], 255) / 255 : 1;
    this.safeRadius = Math.max(1, context.modelRadius) * 2.5;
    this.initialParticles = Math.max(0, Math.round(numOr(def.attributes.initial_particles, 0)));

    const rendererConfigs = parseRenderers(def.renderers);
    const wantsParticles = rendererConfigs.length > 0 || this.emitters.length > 0 || this.inits.length > 0;
    this.slotCount = wantsParticles
      ? Math.min(Math.max(1, Math.round(numOr(def.attributes.max_particles, 32))), MAX_PARTICLES_CAP)
      : 0;
    this.emitAccumulators = this.emitters.map(() => 0);
    this.instantsFired = this.emitters.map(() => false);
    this.particles = Array.from({ length: this.slotCount }, () => createSimParticle(this.defaultRadius, this.defaultAlpha, this.defaultColor));
    this.frameData = createFrameData(this.slotCount);

    const materialRef = def.attributes.material;
    const sprite = context.sprites.info(materialRef);
    this.sheet = sprite.sheet;
    this.stripFrames = sprite.frames;

    this.operatorContext = {
      cp: (index) => this.cp(index),
      dt: 0,
      systemAge: 0,
      forces: this.forces,
      meanDirection: new THREE.Vector3(),
      meanSpeed: 0,
      insideModel: (point, boundingBox) => this.insideModel(point, boundingBox),
    };

    // Hidden materials still simulate, for operators that write child CPs.
    if (this.slotCount > 0 && !sprite.hidden) {
      const frames = { sheet: sprite.sheet, stripFrames: sprite.frames, frameRate: sprite.shading.frameRate };
      for (const config of rendererConfigs) {
        let renderer: SystemRenderer;
        if (config.kind === 'trail') renderer = new TrailRenderer(name, this.slotCount, config, frames);
        else if (config.kind === 'rope') renderer = new RopeRenderer(name, this.slotCount, config, sprite.height);
        else if (config.orientation.type !== 0) {
          const cp = config.orientation.cp;
          renderer = new OrientedSpriteRenderer(name, this.slotCount, config, frames, () => (cp >= 0 ? this.cp(cp).worldQuat : null));
        } else renderer = new SpriteRenderer(name, this.slotCount, config, frames);
        this.renderers.push(renderer);
        this.objects.push(renderer.object);
      }
    }
    if (this.renderers.length > 0) {
      void context.sprites.texture(materialRef).then((textures) => {
        if (this.disposed) return;
        for (const renderer of this.renderers) renderer.setTexture(textures, sprite);
      });
    }
  }

  get hitboxes(): readonly HitboxJson[] {
    return this.context.hitboxes;
  }

  private modelFrames: THREE.Matrix4[] | null = null;
  private readonly modelBounds = new THREE.Box3();

  private insideModel(point: THREE.Vector3, boundingBox: boolean): boolean | null {
    const hitboxes = this.context.hitboxes;
    if (hitboxes.length === 0) return null;
    if (!this.modelFrames) {
      this.modelBounds.makeEmpty();
      this.modelFrames = hitboxes.map((hitbox) => {
        const m = hitbox.transform;
        const at = (x: number, y: number, z: number) => this.context.geometryToWorld(new THREE.Vector3(
          m[0] * x + m[1] * y + m[2] * z + m[3],
          m[4] * x + m[5] * y + m[6] * z + m[7],
          m[8] * x + m[9] * y + m[10] * z + m[11],
        ));
        for (let corner = 0; corner < 8; corner++) {
          this.modelBounds.expandByPoint(at(
            corner & 1 ? hitbox.max[0] : hitbox.min[0],
            corner & 2 ? hitbox.max[1] : hitbox.min[1],
            corner & 4 ? hitbox.max[2] : hitbox.min[2],
          ));
        }
        const origin = at(0, 0, 0);
        return new THREE.Matrix4().makeBasis(
          at(1, 0, 0).sub(origin), at(0, 1, 0).sub(origin), at(0, 0, 1).sub(origin),
        ).setPosition(origin).invert();
      });
    }
    if (boundingBox) return this.modelBounds.containsPoint(point);
    return this.modelFrames.some((frame, i) => {
      const local = tmpV1.copy(point).applyMatrix4(frame);
      const { min, max } = hitboxes[i];
      return local.x >= min[0] && local.x <= max[0] && local.y >= min[1] && local.y <= max[1] && local.z >= min[2] && local.z <= max[2];
    });
  }

  geometryToWorld(point: THREE.Vector3): THREE.Vector3 {
    return this.context.geometryToWorld(point);
  }

  cp(index: number): ControlPoint {
    return this.context.getCp(index, this);
  }

  findCpOverride(index: number): ControlPoint | undefined {
    return this.cpOverrides.get(index) ?? this.parent?.findCpOverride(index);
  }

  // The point before this system's writes, so CP0-relative offsets do not accumulate across ticks.
  private inheritedCp(index: number): ControlPoint {
    return this.parent ? this.parent.cp(index) : this.context.getCp(index, null);
  }

  parentParticle(random: boolean, slot: number): SimParticle | null {
    const parent = this.parent;
    if (!parent) return null;
    const live = parent.liveParticles();
    if (live.length === 0) return null;
    if (!random && slot < live.length) return live[slot];
    return live[Math.floor(Math.random() * live.length)];
  }

  nextSequentialIndex(): number {
    return this.sequentialCounter++;
  }

  get matrixFlipY(): boolean {
    return this.context.mirroredFrames === true;
  }

  private liveParticles(): SimParticle[] {
    if (this.liveScratchTick !== this.tick) {
      this.liveScratch = this.particles.filter((p) => p.alive);
      this.liveScratchTick = this.tick;
    }
    return this.liveScratch;
  }

  stopEmission() {
    this.emissionStopped = true;
    for (const child of this.children) child.stopEmission();
  }

  isFinished(): boolean {
    if (this.particles.some((p) => p.alive)) return false;
    if (!this.emissionStopped) {
      for (let e = 0; e < this.emitters.length; e++) {
        const em = this.emitters[e];
        if (em.mode === 'instant') {
          if (!this.instantsFired[e] && em.count > 0) return false;
        } else if (em.duration <= 0 || this.systemAge <= em.startTime + em.duration) {
          return false;
        }
      }
    }
    return this.children.every((child) => child.isFinished());
  }

  allObjects(out: THREE.Object3D[] = []): THREE.Object3D[] {
    out.push(...this.objects);
    for (const child of this.children) child.allObjects(out);
    return out;
  }

  aliveCount(): number {
    let count = 0;
    for (const p of this.particles) if (p.alive) count++;
    for (const child of this.children) count += child.aliveCount();
    return count;
  }

  private findDeadSlot(): number {
    for (let i = 0; i < this.particles.length; i++) if (!this.particles[i].alive) return i;
    return -1;
  }

  private spawnParticle(p: SimParticle, slotIndex: number) {
    p.alive = true;
    p.age = 0;
    p.lifetime = 1;
    p.systemAgeAtSpawn = this.systemAge;
    p.spawnIndex = this.spawnCounter++;
    p.pos.set(0, 0, 0);
    p.vel.set(0, 0, 0);
    p.baseRadius = this.defaultRadius;
    p.radius = this.defaultRadius;
    p.alphaBase = this.defaultAlpha;
    p.alpha = this.defaultAlpha;
    p.alpha2 = 1;
    p.rotationDeg = 0;
    p.rotationSpeedDeg = 0;
    p.yawDeg = 0;
    p.trailLength = 0.1;
    p.sequence = 0;
    p.colorInit.copy(this.defaultColor);
    p.initialReady = false;
    p.seed = Math.floor(Math.random() * 0x100000000);
    p.rndFadeIn = Math.random();
    p.rndFadeOut = Math.random();
    p.rndLockStart = Math.random();
    p.rndLockEnd = Math.random();
    p.rndPhase = Math.random();

    let anchorCp: ControlPoint | null = null;
    for (const init of this.inits) {
      const anchor = applyInitializer(init, p, this, slotIndex);
      if (!p.alive) return;
      if (anchor) anchorCp = anchor;
    }

    if (!this.hasPositionInit && !anchorCp && p.pos.lengthSq() === 0) {
      const cp0 = this.cp(0);
      p.pos.add(cp0.worldPos);
      anchorCp = cp0;
    }

    // Clamp relative to the spawning CP, not the absolute position.
    if (anchorCp) {
      tmpV1.subVectors(p.pos, anchorCp.worldPos);
      if (tmpV1.length() > this.safeRadius) {
        tmpV1.setLength(this.safeRadius);
        p.pos.copy(anchorCp.worldPos).add(tmpV1);
      }
    }
    snapshotInitialFields(p);

    // Snap onto constraints at spawn so the particle never flashes at its init point.
    this.applyConstraints(p);
  }

  private applyConstraints(p: SimParticle, dt?: number) {
    if (this.constraints.length === 0) return;
    applyParticleConstraints(p, this.constraints, {
      getControlPoint: (index) => this.cp(index),
      systemAge: this.systemAge,
      groundHeight: this.context.environment.groundHeight,
      dt,
    });
  }

  // vel only takes the rotation, so no particle lags a tick behind a teleport.
  applyRigidTransform(deltaM: THREE.Matrix4, deltaQuat: THREE.Quaternion) {
    for (const p of this.particles) {
      if (!p.alive) continue;
      p.pos.applyMatrix4(deltaM);
      p.vel.applyQuaternion(deltaQuat);
    }
    for (const child of this.children) child.applyRigidTransform(deltaM, deltaQuat);
  }

  private emit(count: number) {
    for (let i = 0; i < count; i++) {
      const idx = this.findDeadSlot();
      if (idx < 0) return false;
      this.spawnParticle(this.particles[idx], idx);
    }
    return true;
  }

  private runEmitters(dt: number) {
    if (this.emissionStopped) return;
    for (let e = 0; e < this.emitters.length; e++) {
      const em = this.emitters[e];
      if (this.systemAge < em.startTime) continue;
      if (em.mode === 'instant') {
        if (!this.instantsFired[e]) {
          this.instantsFired[e] = true;
          this.emit(em.count);
        }
        continue;
      }
      if (em.duration > 0 && this.systemAge > em.startTime + em.duration) continue;
      let rate = em.rate;
      if (em.mode === 'noise' && em.noise) {
        const n = em.noise;
        const shaped = shapeNoise(noise1(this.systemAge * n.timeScale + n.timeOffset), n.abs, n.invertAbs);
        rate = Math.max(0, lerp(n.min, n.max, (shaped.value - shaped.min) / (1 - shaped.min)));
      }
      this.emitAccumulators[e] += rate * dt;
      while (this.emitAccumulators[e] >= 1) {
        this.emitAccumulators[e] -= 1;
        if (!this.emit(1)) {
          this.emitAccumulators[e] %= 1;
          break;
        }
      }
    }
  }

  private updateMeanVelocity() {
    const mean = this.operatorContext.meanDirection.set(0, 0, 0);
    let speedSum = 0;
    let count = 0;
    for (const p of this.particles) {
      if (!p.alive) continue;
      const speed = p.vel.length();
      if (speed > 1e-6) mean.addScaledVector(p.vel, 1 / speed);
      speedSum += speed;
      count++;
    }
    if (mean.lengthSq() > 1e-12) mean.normalize();
    this.operatorContext.meanSpeed = count > 0 ? speedSum / count : 0;
  }

  update(dt: number) {
    if (this.disposed) return;
    this.systemAge += dt;
    this.tick++;
    this.modelFrames = null;

    if (this.tick === 1 && this.initialParticles > 0 && !this.emissionStopped) this.emit(this.initialParticles);
    this.runEmitters(dt);
    if (this.needsMeanVelocity) this.updateMeanVelocity();

    const context = this.operatorContext;
    context.dt = dt;
    context.systemAge = this.systemAge;
    const frame = this.frame;
    const data = this.frameData;

    const expired = this.expired;
    expired.length = 0;
    for (let i = 0; i < this.particles.length; i++) {
      const p = this.particles[i];
      if (!p.alive) continue;
      p.age += dt;

      // The kill is queued: the tick's other operators still see the particle.
      if (this.hasKillOp && p.age >= p.lifetime) expired.push(p);

      frame.alphaScale = 1;
      frame.radiusMult = 1;
      frame.color.copy(p.colorInit);
      for (let k = 0; k < this.ops.length; k++) {
        applyOperator(this.ops[k], p, context, frame, k * 8);
        if (!p.alive) break;
      }
      if (!p.alive) continue;

      // Constraints run after every position operator, as in the SDK.
      this.applyConstraints(p, context.dt);
      if (!p.alive) continue;

      data.radius[i] = Math.max(0, p.radius * frame.radiusMult);
      data.alpha[i] = THREE.MathUtils.clamp(p.alpha * frame.alphaScale, 0, 1);
      data.color[i * 3] = frame.color.r;
      data.color[i * 3 + 1] = frame.color.g;
      data.color[i * 3 + 2] = frame.color.b;
      data.rotation[i] = p.rotationDeg * DEG2RAD;
      data.yaw[i] = p.yawDeg * DEG2RAD;
    }

    // CP writers run on post-tick state so this tick's children see the move.
    for (const op of this.ops) {
      if (operatorStrength(op.opFade, this.systemAge) <= 0) continue;
      if (op.kind === 'setChildCps') this.setChildCps(op.setChildCps, dt);
      else if (op.kind === 'setCpPositions') {
        const s = op.setCpPositions;
        const ref = this.inheritedCp(s.offsetFromCp);
        for (const e of s.entries) {
          const cp = this.ownCp(e.cp);
          tmpV1.set(e.location[0], e.location[1], e.location[2]);
          if (!s.worldSpace) applyCpMatrix(tmpV1, ref, this.matrixFlipY);
          cp.worldPos.copy(ref.worldPos).add(tmpV1);
          cp.worldQuat.copy(ref.worldQuat);
          cp.beginFrame(dt);
        }
      } else if (op.kind === 'setCpToPlayer') {
        const player = op.player;
        const origin = this.context.environment.playerOrigin ?? this.cp(0).worldPos;
        const cp = this.ownCp(player.cp);
        sourceToScene(cp.worldPos, player.offset[0], player.offset[1], player.offset[2]).add(origin);
        cp.beginFrame(dt);
      } else if (op.kind === 'cpToCenter') {
        let count = 0;
        tmpBox.makeEmpty();
        for (const p of this.particles) {
          if (!p.alive) continue;
          tmpBox.expandByPoint(p.pos);
          count++;
        }
        if (count === 0) continue;
        const cp = this.ownCp(op.center.cp);
        tmpBox.getCenter(cp.worldPos).add(sourceToScene(tmpV1, op.center.offset[0], op.center.offset[1], op.center.offset[2]));
        cp.beginFrame(dt);
      } else if (op.kind === 'cpSpeedToCp') {
        const s = op.cpSpeed;
        const speed = this.cp(s.inCp).vel.length();
        const span = s.inMax - s.inMin;
        const t = span === 0 ? 0 : THREE.MathUtils.clamp((speed - s.inMin) / span, 0, 1);
        const value = lerp(s.outMin, s.outMax, t);
        const cp = this.ownCp(s.outCp);
        const sx = sourceComponent(cp.worldPos, 0);
        const sy = sourceComponent(cp.worldPos, 1);
        const sz = sourceComponent(cp.worldPos, 2);
        sourceToScene(cp.worldPos, s.component === 0 ? value : sx, s.component === 1 ? value : sy, s.component === 2 ? value : sz);
        cp.beginFrame(dt);
      }
    }
    for (const p of expired) p.alive = false;

    for (const renderer of this.renderers) renderer.draw(this.particles, data, dt, this.systemAge);

    for (const child of this.children) child.update(dt);
  }

  private ownCp(index: number): ControlPoint {
    let cp = this.cpOverrides.get(index);
    if (!cp) {
      cp = this.context.createDynamicCp(index);
      const current = this.cp(index);
      cp.worldPos.copy(current.worldPos);
      cp.worldQuat.copy(current.worldQuat);
      cp.prime();
      this.cpOverrides.set(index, cp);
    }
    return cp;
  }

  private setChildCps(s: Extract<ParsedOp, { kind: 'setChildCps' }>['setChildCps'], dt: number) {
    const needed = s.firstParticle + s.count;
    const alive = this.oldestAliveScratch;
    alive.length = 0;
    for (const particle of this.particles) {
      if (!particle.alive) continue;
      let insertAt = alive.length;
      while (insertAt > 0 && alive[insertAt - 1].spawnIndex > particle.spawnIndex) insertAt--;
      if (insertAt >= needed) continue;
      alive.splice(insertAt, 0, particle);
      if (alive.length > needed) alive.pop();
    }
    for (let k = 0; k < s.count; k++) {
      const src = alive[s.firstParticle + k];
      if (!src) break;
      for (const child of this.children) {
        let cp = child.cpOverrides.get(s.firstCp + k);
        if (!cp) {
          // Orientation keeps its previous value unless 'Set cp orientation' is on.
          cp = this.context.createDynamicCp(s.firstCp + k);
          const current = child.cp(s.firstCp + k);
          cp.worldPos.copy(current.worldPos);
          cp.worldQuat.copy(current.worldQuat);
          cp.prime();
          child.cpOverrides.set(s.firstCp + k, cp);
        }
        cp.worldPos.copy(src.pos);
        if (s.orientation) velocityFrame(cp.worldQuat, src.vel);
        cp.beginFrame(dt);
      }
    }
  }

  dispose() {
    this.disposed = true;
    for (const renderer of this.renderers) renderer.dispose();
    for (const child of this.children) child.dispose();
    // Sprite textures are shared module-wide and deliberately not disposed.
  }
}

const frameForward = new THREE.Vector3();
const frameRight = new THREE.Vector3();
const frameUp = new THREE.Vector3();
const frameMatrix = new THREE.Matrix4();

// Faces a CP along a scene velocity (forward, right, up), as Set Child Control Points does.
function velocityFrame(out: THREE.Quaternion, velocity: THREE.Vector3) {
  // Source (x, y, z) is scene (x, z, y).
  const fx = velocity.x, fy = velocity.z, fz = velocity.y;
  const length = Math.hypot(fx, fy, fz);
  if (length === 0) return;
  const f = [fx / length, fy / length, fz / length];
  let r: number[];
  let u: number[];
  if (f[0] === 0 && f[1] === 0) {
    r = [0, -1, 0];
    u = [-f[2], 0, 0];
  } else {
    const rl = Math.hypot(f[1], f[0]);
    r = [f[1] / rl, -f[0] / rl, 0];
    u = [r[1] * f[2] - r[2] * f[1], r[2] * f[0] - r[0] * f[2], r[0] * f[1] - r[1] * f[0]];
    const ul = Math.hypot(u[0], u[1], u[2]);
    u = u.map((c) => c / ul);
  }
  frameForward.set(f[0], f[2], f[1]);
  frameRight.set(r[0], r[2], r[1]);
  frameUp.set(u[0], u[2], u[1]);
  out.setFromRotationMatrix(frameMatrix.makeBasis(frameForward, frameRight, frameUp));
}

export interface UnusualBundle {
  root: string;
  systems: Record<string, UnusualSystemDef>;
}

// A child shared by two parents gets a copy under each; only cycles are skipped.
export function buildSystemTree(bundle: UnusualBundle, context: SystemContext): SystemInstance | null {
  const ancestors = new Set<string>();
  const build = (name: string, parent: SystemInstance | null): SystemInstance | null => {
    if (ancestors.has(name)) return null;
    const def = bundle.systems[name];
    if (!def) return null;
    const instance = new SystemInstance(name, def, context);
    instance.parent = parent;
    ancestors.add(name);
    for (const childName of def.children) {
      const child = build(childName, instance);
      if (child) instance.children.push(child);
    }
    ancestors.delete(name);
    return instance;
  };
  return build(bundle.root, null);
}
