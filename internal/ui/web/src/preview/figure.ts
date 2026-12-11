// Transforms are in the particle engine's scene space: Source (x, y, z) is scene (x, z, y).
import * as THREE from 'three';
import type { HitboxJson } from './particles/util';
import { eyeMaterial, type EyeMaterial, type Eyeball } from './tf2/eyerefract';
import { TextureSet, vertexLitMaterial, type Lighting, type ModelMaterial } from './tf2/materials';

interface BoneJSON {
  name: string;
  parent: number;
  pose_to_bone: number[]; // row-major 3x4, model space to bone
}

interface AttachmentJSON {
  name: string;
  bone: number;
  local: number[]; // row-major 3x4, attachment to bone
}

interface HitboxJSON {
  bone: number;
  min: [number, number, number];
  max: [number, number, number];
}

interface PartJSON {
  material: ModelMaterial | null;
  eyeball?: Eyeball;
  positions: string; // base64 float32
  normals: string;
  uvs: string;
  indices: string; // base64 uint32
}

interface ModelJSON {
  path: string;
  bones: BoneJSON[];
  attachments: AttachmentJSON[];
  hitboxes: HitboxJSON[];
  parts: PartJSON[];
}

interface FigureJSON {
  player: ModelJSON;
  hat: ModelJSON | null;
  weapon: ModelJSON | null;
}


// Drawn through a mirrored projection (stage.ts), so faces wind as in the model.
export interface Figure {
  object: THREE.Group;
  // Local x, y and z are the bone's forward, right and up (Source's MatrixVectors).
  hatEffect: THREE.Matrix4; // the bone the hat is bone-merged to (PATTACH_ROOTBONE_FOLLOW)
  eyes: { left: THREE.Matrix4; right: THREE.Matrix4 } | null; // eyeglow_L and eyeglow_R
  hitboxes: HitboxJson[];
  hatHitboxes: HitboxJson[];
  bounds: THREE.Sphere; // around every mesh, in scene space

  // Call before drawing.
  update(camera: THREE.Camera): void;
  dispose(): void;
}

// Source model space is +y left, +z up; scene is +y up, +z left: a y/z swap, a mirror.
const MODEL_TO_SCENE = new THREE.Matrix4().set(1, 0, 0, 0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 1);

function swapYZ(v: Float32Array): Float32Array {
  for (let i = 0; i + 2 < v.length; i += 3) {
    const y = v[i + 1] ?? 0;
    v[i + 1] = v[i + 2] ?? 0;
    v[i + 2] = y;
  }
  return v;
}

// TF2's loadout panel: camera at the origin looking down +x, 30 degree FOV, model at (190, 0, -48) turned 170 degrees.
const LOADOUT_YAW = THREE.MathUtils.degToRad(170);
const LOADOUT_FOV = 30;
const AMBIENT = 0.4;

const SCENE_TO_SOURCE = new THREE.Matrix4()
  .makeRotationZ(LOADOUT_YAW)
  .multiply(new THREE.Matrix4().set(1, 0, 0, 0, 0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 1));

export const LOADOUT_VIEW = {
  forward: new THREE.Vector3(1, 0, 0).transformDirection(SCENE_TO_SOURCE.clone().invert()),
  fov: LOADOUT_FOV,
};

export const CLASSES = ['scout', 'soldier', 'pyro', 'demoman', 'heavy', 'engineer', 'medic', 'sniper', 'spy'] as const;
export type PlayerClass = (typeof CLASSES)[number];

const figureData = new Map<PlayerClass, Promise<FigureJSON>>();

function fetchFigure(cls: PlayerClass): Promise<FigureJSON> {
  let p = figureData.get(cls);
  if (!p) {
    p = fetch(`/api/figure?class=${cls}`, { credentials: 'same-origin' }).then((res) => {
      if (!res.ok) throw new Error(`figure ${cls}: HTTP ${res.status}`);
      return res.json() as Promise<FigureJSON>;
    });
    p.catch(() => figureData.delete(cls)); // a failed load is tried again next time
    figureData.set(cls, p);
  }
  return p;
}

function bytes(b64: string): ArrayBuffer {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
}

function matrix3x4(m: readonly number[]): THREE.Matrix4 {
  const [a = 0, b = 0, c = 0, d = 0, e = 0, f = 0, g = 0, h = 0, i = 0, j = 0, k = 0, l = 0] = m;
  return new THREE.Matrix4().set(a, b, c, d, e, f, g, h, i, j, k, l, 0, 0, 0, 1);
}

function boneToModel(model: ModelJSON, bone: number): THREE.Matrix4 {
  const b = model.bones[bone];
  return b ? matrix3x4(b.pose_to_bone).invert() : new THREE.Matrix4();
}

function toScene(modelMatrix: THREE.Matrix4): THREE.Matrix4 {
  return new THREE.Matrix4().multiplyMatrices(MODEL_TO_SCENE, modelMatrix);
}

// Negating y undoes the mirror, so the result is a rotation.
function controlPoint(modelMatrix: THREE.Matrix4): THREE.Matrix4 {
  const x = new THREE.Vector3();
  const y = new THREE.Vector3();
  const z = new THREE.Vector3();
  const scene = toScene(modelMatrix);
  scene.extractBasis(x, y, z);
  return new THREE.Matrix4().makeBasis(x, y.negate(), z).copyPosition(scene);
}

function attachment(model: ModelJSON, name: string): THREE.Matrix4 | null {
  const a = model.attachments.find((x) => x.name === name);
  if (!a || !model.bones[a.bone]) return null;
  return controlPoint(boneToModel(model, a.bone).multiply(matrix3x4(a.local)));
}

interface Eye {
  material: EyeMaterial;
  boneToModel: THREE.Matrix4;
}

export async function loadFigure(cls: PlayerClass): Promise<Figure> {
  const data = await fetchFigure(cls);
  const owned: { dispose(): void }[] = [];
  const textures = new TextureSet();
  owned.push(textures);

  const object = new THREE.Group();

  const light = new THREE.DirectionalLight(0xffffff, 1);
  light.position.set(0, 1000, 0);
  object.add(light, light.target);

  const lighting: Lighting = {
    uTf2AmbientCube: { value: Array.from({ length: 6 }, () => new THREE.Vector3(AMBIENT, AMBIENT, AMBIENT)) },
    uTf2AmbientBasis: { value: new THREE.Matrix3() },
  };
  const eyeLighting = {
    lightDir: new THREE.Vector3(0, 0, 1), // model space shares Source's up
    lightColor: new THREE.Color(1, 1, 1),
    ambientCube: lighting.uTf2AmbientCube.value,
    averageAmbient: AMBIENT,
    sourceFromModel: new THREE.Matrix3().setFromMatrix4(SCENE_TO_SOURCE.clone().multiply(MODEL_TO_SCENE)),
  };
  const bounds = new THREE.Box3();
  const eyes: Eye[] = [];

  const addModel = (model: ModelJSON) => {
    for (const part of model.parts) {
      // Keeps the model's winding: the mirrored projection turns it back.
      const geometry = new THREE.BufferGeometry();
      geometry.setAttribute('position', new THREE.BufferAttribute(swapYZ(new Float32Array(bytes(part.positions))), 3));
      geometry.setAttribute('normal', new THREE.BufferAttribute(swapYZ(new Float32Array(bytes(part.normals))), 3));
      geometry.setAttribute('uv', new THREE.BufferAttribute(new Float32Array(bytes(part.uvs)), 2));
      geometry.setIndex(new THREE.BufferAttribute(new Uint32Array(bytes(part.indices)), 1));
      geometry.computeBoundingBox();
      if (geometry.boundingBox) bounds.union(geometry.boundingBox);
      let material: THREE.Material;
      if (part.material?.shader === 'eyerefract' && part.eyeball) {
        const eye = eyeMaterial(part.material, part.eyeball, eyeLighting, textures);
        eyes.push({ material: eye, boneToModel: boneToModel(model, part.eyeball.bone) });
        material = eye.material;
      } else if (part.material) {
        material = vertexLitMaterial(part.material, lighting, textures);
      } else {
        material = new THREE.MeshLambertMaterial({ color: 0xd8d8d8 });
      }
      owned.push(geometry, material);
      object.add(new THREE.Mesh(geometry, material));
    }
  };
  addModel(data.player);
  if (data.hat) addModel(data.hat);
  if (data.weapon) addModel(data.weapon);

  const rootName = data.hat?.bones[0]?.name ?? 'bip_head';
  let headBone = data.player.bones.findIndex((b) => b.name === rootName);
  if (headBone < 0) headBone = data.player.bones.findIndex((b) => b.name === 'bip_head');
  const hatEffect = controlPoint(headBone >= 0 ? boneToModel(data.player, headBone) : new THREE.Matrix4());

  const left = attachment(data.player, 'eyeglow_L');
  const right = attachment(data.player, 'eyeglow_R');

  const hitbox = (h: HitboxJSON, playerBone: number): HitboxJson => {
    const [a = 0, b = 0, c = 0, d = 0, e = 0, f = 0, g = 0, hh = 0, i = 0, j = 0, k = 0, l = 0] = toScene(
      boneToModel(data.player, playerBone),
    ).transpose().elements; // transposed column-major is row-major
    return { min: h.min, max: h.max, transform: [a, b, c, d, e, f, g, hh, i, j, k, l] };
  };
  const hitboxes = data.player.hitboxes.filter((h) => data.player.bones[h.bone]).map((h) => hitbox(h, h.bone));
  const hatHitboxes = (data.hat?.hitboxes ?? []).flatMap((h) => {
    const name = data.hat?.bones[h.bone]?.name;
    const bone = data.player.bones.findIndex((b) => b.name === name);
    return bone >= 0 ? [hitbox(h, bone)] : [];
  });

  const sceneFromWorld = new THREE.Matrix4();
  const cameraModel = new THREE.Vector3();
  return {
    object,
    hatEffect,
    eyes: left && right ? { left, right } : null,
    hitboxes,
    hatHitboxes,
    bounds: bounds.getBoundingSphere(new THREE.Sphere()),
    update(camera) {
      object.updateWorldMatrix(true, false);
      sceneFromWorld.copy(object.matrixWorld).invert();
      lighting.uTf2AmbientBasis.value.setFromMatrix4(SCENE_TO_SOURCE.clone().multiply(sceneFromWorld));
      // The swap is its own inverse.
      camera.getWorldPosition(cameraModel).applyMatrix4(sceneFromWorld).applyMatrix4(MODEL_TO_SCENE);
      for (const eye of eyes) eye.material.update(eye.boneToModel, cameraModel);
    },
    dispose() {
      for (const o of owned) o.dispose();
    },
  };
}
