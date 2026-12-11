// Adapted from github.com/Rhgx/warpaint-viewer. Source world (x, y, z) is scene (x, z, y); feet at the origin.
import * as THREE from 'three';

import type { SystemContext, SystemInstance, UnusualBundle } from './sim';
import { buildSystemTree, ControlPoint } from './sim';
import type { HitboxJson, ParticleSprites } from './util';
import { sourceToScene } from './simShared';

export type UnusualStaging = 'cosmetic' | 'taunt' | 'killstreak';

type PreviewFraming = { target: THREE.Vector3; radius: number };

export interface UnusualPlacement {
  // Rotation maps local x, y, z to the bone's forward, -column 1 and up (see HEAD_BONE_IN_PLAYER).
  cp0: THREE.Matrix4;
  playerOrigin: THREE.Vector3;
  eyes?: { left: THREE.Matrix4; right: THREE.Matrix4 };
  hitboxes: HitboxJson[];
  framing?: PreviewFraming;
}

export interface UnusualPreviewOptions {
  sprites: ParticleSprites;
  staging: UnusualStaging;
  // items_game refire_time; 0 plays once.
  refireTime?: number;
  // CP9 glow color, 0..1 per channel. Defaults to Team Shine on RED.
  eyeColor?: readonly [number, number, number];
  loop?: boolean;
  placement?: UnusualPlacement;
  showStandIn?: boolean;
  prewarm?: number;
}

export interface UnusualPreview {
  // Add with an identity transform: particles simulate in scene space.
  readonly object: THREE.Group;
  readonly framing: PreviewFraming;
  update(dt: number): void;
  aliveCount(): number;
  dispose(): void;
}

const HEAD_BONE_Z = 64;
const HEAD_CENTER_Z = 68;
const HEAD_RADIUS = 7.5;
const EYE = { forward: 6.5, side: 2.5, z: 69 };
const CUSTOM_COLOR_CP = 9;
const DEFAULT_EYE_COLOR: readonly [number, number, number] = [1, 118 / 255, 118 / 255];
const RESTART_DELAY = 0.75;
const PREWARM_RATE = 30;

// Local left maps to scene -z: a rotation cannot reproduce the swizzle's handedness flip.
const PLAYER_QUAT = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(1, 0, 0), -Math.PI / 2);

// CP0 on bip_head: local X is the player's left, Y up and Z back in every class's bind pose.
export const HEAD_BONE_IN_PLAYER = new THREE.Quaternion().setFromRotationMatrix(
  new THREE.Matrix4().makeBasis(new THREE.Vector3(0, -1, 0), new THREE.Vector3(0, 0, 1), new THREE.Vector3(-1, 0, 0)),
);
const HEAD_BONE_QUAT = PLAYER_QUAT.clone().multiply(HEAD_BONE_IN_PLAYER);

const IDENTITY_TRANSFORM: HitboxJson['transform'] = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0];

function sceneBox(min: [number, number, number], max: [number, number, number]): HitboxJson {
  const a = sourceToScene(new THREE.Vector3(), min[0], min[1], min[2]);
  const b = sourceToScene(new THREE.Vector3(), max[0], max[1], max[2]);
  return {
    min: [Math.min(a.x, b.x), Math.min(a.y, b.y), Math.min(a.z, b.z)],
    max: [Math.max(a.x, b.x), Math.max(a.y, b.y), Math.max(a.z, b.z)],
    transform: IDENTITY_TRANSFORM,
  };
}

const HEAD_BOXES = [sceneBox([-7, -7, 61], [7, 7, 76]), sceneBox([-6, -6, 76], [6, 6, 86])];
const BODY_BOXES = [...HEAD_BOXES, sceneBox([-10, -12, 32], [10, 12, 60]), sceneBox([-7, -10, 0], [7, 10, 33])];

interface StageSetup {
  roots: THREE.Matrix4[];
  playerOrigin: THREE.Vector3;
  hitboxes: HitboxJson[];
  modelRadius: number;
  framing: PreviewFraming;
}

function standInRoot(x: number, y: number, z: number, quat = PLAYER_QUAT): THREE.Matrix4 {
  return new THREE.Matrix4().compose(sourceToScene(new THREE.Vector3(), x, y, z), quat, new THREE.Vector3(1, 1, 1));
}

function stageSetup(staging: UnusualStaging): StageSetup {
  const playerOrigin = new THREE.Vector3();
  switch (staging) {
    case 'cosmetic':
      return {
        roots: [standInRoot(0, 0, HEAD_BONE_Z, HEAD_BONE_QUAT)],
        playerOrigin,
        hitboxes: HEAD_BOXES,
        modelRadius: 64,
        framing: { target: new THREE.Vector3(0, 82, 0), radius: 42 },
      };
    case 'taunt':
      return {
        roots: [standInRoot(0, 0, 0)],
        playerOrigin,
        hitboxes: BODY_BOXES,
        modelRadius: 160,
        framing: { target: new THREE.Vector3(0, 56, 0), radius: 110 },
      };
    case 'killstreak':
      return {
        roots: [standInRoot(EYE.forward, -EYE.side, EYE.z), standInRoot(EYE.forward, EYE.side, EYE.z)],
        playerOrigin,
        hitboxes: BODY_BOXES,
        modelRadius: 32,
        framing: { target: sourceToScene(new THREE.Vector3(), 0, 0, EYE.z + 2), radius: 20 },
      };
  }
}

function placedSetup(staging: UnusualStaging, placement: UnusualPlacement): StageSetup {
  const standIn = stageSetup(staging);
  const roots = staging === 'killstreak' && placement.eyes
    ? [placement.eyes.right.clone(), placement.eyes.left.clone()]
    : [placement.cp0.clone()];
  let framing = placement.framing;
  if (!framing) {
    const anchor = (matrices: THREE.Matrix4[]) => {
      const point = new THREE.Vector3().setFromMatrixPosition(matrices[0]);
      return matrices.length > 1 ? point.lerp(new THREE.Vector3().setFromMatrixPosition(matrices[1]), 0.5) : point;
    };
    const standInAnchor = staging === 'killstreak' && !placement.eyes ? new THREE.Vector3().setFromMatrixPosition(standIn.roots[0]) : anchor(standIn.roots);
    framing = { target: standIn.framing.target.clone().sub(standInAnchor).add(anchor(roots)), radius: standIn.framing.radius };
  }
  return {
    roots,
    playerOrigin: placement.playerOrigin.clone(),
    hitboxes: placement.hitboxes,
    modelRadius: standIn.modelRadius,
    framing,
  };
}
interface EffectTree {
  root: SystemInstance;
  dynamicCps: ControlPoint[];
}

export function createUnusualPreview(bundle: UnusualBundle, options: UnusualPreviewOptions): UnusualPreview {
  const group = new THREE.Group();
  group.name = `unusual-preview:${bundle.root}`;
  const setup = options.placement ? placedSetup(options.staging, options.placement) : stageSetup(options.staging);
  const refireTime = Math.max(0, options.refireTime ?? 0);
  const loop = options.loop ?? true;
  const eyeColor = options.eyeColor ?? DEFAULT_EYE_COLOR;
  const playerOrigin = setup.playerOrigin;
  const standIn = (options.showStandIn ?? !options.placement) ? createStandIn() : null;
  if (standIn) group.add(standIn);

  const fixedCp = (pos: THREE.Vector3, quat: THREE.Quaternion = PLAYER_QUAT): ControlPoint => {
    const cp = new ControlPoint(null);
    cp.worldPos.copy(pos);
    cp.worldQuat.copy(quat);
    cp.prime();
    return cp;
  };
  const originCp = fixedCp(playerOrigin);
  // CP9 is a color, not a place: it holds the vector as is.
  const colorCp = fixedCp(sourceToScene(new THREE.Vector3(), eyeColor[0], eyeColor[1], eyeColor[2]));
  const rootPos = new THREE.Vector3();
  const rootQuat = new THREE.Quaternion();
  const rootScale = new THREE.Vector3();

  let trees: EffectTree[] = [];
  let disposed = false;
  let sinceRefire = 0;
  let finishedFor = 0;

  const startTree = (cp0Matrix: THREE.Matrix4): EffectTree | null => {
    cp0Matrix.decompose(rootPos, rootQuat, rootScale);
    const cp0 = fixedCp(rootPos, rootQuat);
    const stageCp = (index: number): ControlPoint => {
      if (index === 0) return cp0;
      if (options.staging === 'killstreak' && index === CUSTOM_COLOR_CP) return colorCp;
      return originCp;
    };
    const dynamicCps: ControlPoint[] = [];
    const context: SystemContext = {
      modelRadius: setup.modelRadius,
      getCp: (index, forSystem) => forSystem?.findCpOverride(index) ?? stageCp(index),
      createDynamicCp: (index) => {
        const source = stageCp(index);
        const cp = fixedCp(source.worldPos, source.worldQuat);
        dynamicCps.push(cp);
        return cp;
      },
      sprites: options.sprites,
      hitboxes: setup.hitboxes,
      geometryToWorld: (point) => point,
      environment: { playerOrigin, groundHeight: playerOrigin.y },
      // Offsets use the matrix's left, speeds the right (see SystemContext.mirroredFrames).
      mirroredFrames: true,
    };
    const root = buildSystemTree(bundle, context);
    if (!root) return null;
    for (const object of root.allObjects()) group.add(object);
    return { root, dynamicCps };
  };

  const startAll = () => {
    for (const cp0Matrix of setup.roots) {
      const tree = startTree(cp0Matrix);
      if (tree) trees.push(tree);
    }
  };

  const disposeTree = (tree: EffectTree) => {
    for (const object of tree.root.allObjects()) group.remove(object);
    tree.root.dispose();
  };

  startAll();

  const preview: UnusualPreview = {
    object: group,
    framing: setup.framing,
    update(dt: number) {
      if (disposed) return;
      sinceRefire += dt;
      if (refireTime > 0 && sinceRefire >= refireTime) {
        sinceRefire = 0;
        for (const tree of trees) tree.root.stopEmission();
        startAll();
      }

      for (const tree of trees) {
        for (const cp of tree.dynamicCps) cp.beginFrame(dt);
        tree.root.update(dt);
        for (const cp of tree.dynamicCps) cp.endFrame();
      }

      const live = trees.filter((tree, i) => i >= trees.length - setup.roots.length || !tree.root.isFinished());
      for (const tree of trees) if (!live.includes(tree)) disposeTree(tree);
      trees = live;

      if (loop && refireTime === 0 && trees.every((tree) => tree.root.isFinished())) {
        finishedFor += dt;
        if (finishedFor >= RESTART_DELAY) {
          finishedFor = 0;
          for (const tree of trees) disposeTree(tree);
          trees = [];
          startAll();
        }
      } else {
        finishedFor = 0;
      }
    },
    aliveCount() {
      return trees.reduce((sum, tree) => sum + tree.root.aliveCount(), 0);
    },
    dispose() {
      disposed = true;
      for (const tree of trees) disposeTree(tree);
      trees = [];
      if (standIn) {
        standIn.traverse((object) => {
          if (object instanceof THREE.Mesh) object.geometry.dispose();
        });
        standInMaterials(standIn).forEach((material) => material.dispose());
      }
    },
  };
  const prewarmSteps = Math.round(Math.max(0, options.prewarm ?? 0) * PREWARM_RATE);
  for (let i = 0; i < prewarmSteps; i++) preview.update(1 / PREWARM_RATE);
  return preview;
}

function standInMaterials(root: THREE.Object3D): THREE.Material[] {
  const materials = new Set<THREE.Material>();
  root.traverse((object) => {
    if (object instanceof THREE.Mesh && object.material instanceof THREE.Material) materials.add(object.material);
  });
  return [...materials];
}

// Writes no depth: effects authored around a real head start inside this rough one.
function createStandIn(): THREE.Group {
  const stand = new THREE.Group();
  stand.name = 'unusual-preview-stand-in';
  const body = new THREE.MeshBasicMaterial({ color: 0x2b2f36, depthWrite: false });
  const head = new THREE.MeshBasicMaterial({ color: 0x3a3f48, depthWrite: false });
  const hat = new THREE.MeshBasicMaterial({ color: 0x23262c, depthWrite: false });
  const add = (geometry: THREE.BufferGeometry, material: THREE.Material, x: number, y: number, z: number) => {
    const mesh = new THREE.Mesh(geometry, material);
    sourceToScene(mesh.position, x, y, z);
    mesh.renderOrder = -1;
    stand.add(mesh);
    return mesh;
  };
  add(new THREE.CylinderGeometry(4.5, 4, 32, 12), body, 0, -5, 16);
  add(new THREE.CylinderGeometry(4.5, 4, 32, 12), body, 0, 5, 16);
  add(new THREE.CapsuleGeometry(10.5, 16, 4, 16), body, 0, 0, 45);
  add(new THREE.SphereGeometry(HEAD_RADIUS, 20, 14), head, 0, 0, HEAD_CENTER_Z);
  add(new THREE.CylinderGeometry(10, 10, 1, 24), hat, 0, 0, HEAD_CENTER_Z + 5.5);
  add(new THREE.CylinderGeometry(5.5, 6, 9, 20), hat, 0, 0, HEAD_CENTER_Z + 10.5);
  return stand;
}
