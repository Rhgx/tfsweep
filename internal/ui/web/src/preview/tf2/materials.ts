// VertexLitGeneric setup adapted from github.com/Rhgx/warpaint-viewer.
import * as THREE from 'three';
import { installTf2VertexLit, TF2_VERTEXLIT_CACHE_KEY } from './vertexlit';

type Vec3 = [number, number, number];

export interface ModelMaterial {
  shader: string;
  baseTexture?: string;
  normalMap?: string;
  phong: boolean;
  phongExponent: number | null;
  phongBoost: number;
  phongExponentTexture?: string;
  phongExponentFactor: number | null;
  lightwarpTexture?: string;
  halfLambert: boolean;
  baseMapAlphaPhongMask: boolean;
  normalMapAlphaEnvmapMask: boolean;
  phongAlbedoTint: boolean;
  phongTint: Vec3 | null;
  phongFresnelRanges: Vec3;
  rimLight: boolean;
  rimLightExponent: number;
  rimLightBoost: number;
  rimMask: boolean;
  selfIllum: boolean;
  selfIllumTint: Vec3;
  envmapTint: Vec3;
  alphaTest: boolean;
  alphaTestReference: number;
  translucent: boolean;
  additive: boolean;
  noCull: boolean;
  iris?: string;
  corneaTexture?: string;
  ambientOcclTexture?: string;
  envmap?: string[]; // the six faces of a cube map, Source order (+x, -x, +y, -y, +z, -z)
  eyeballRadius?: number;
  dilation?: number;
  glossiness?: number;
  parallaxStrength?: number;
  corneaBumpStrength?: number;
  ambientOcclColor: Vec3;
}

export function createTf2Uniforms() {
  return {
    uTf2PhongEnabled: { value: 0 }, uTf2BaseAlphaPhongMask: { value: 0 },
    uTf2NormalAlphaEnvMask: { value: 0 }, uTf2PhongBoost: { value: 1 },
    uTf2PhongExponent: { value: 5 }, uTf2PhongExponentFactor: { value: 0 },
    uTf2UseExponentMap: { value: 0 }, uTf2ExponentMap: { value: null as THREE.Texture | null },
    uTf2UseLightwarp: { value: 0 }, uTf2HalfLambert: { value: 0 },
    uTf2LightwarpMap: { value: null as THREE.Texture | null }, uTf2AlbedoTint: { value: 0 },
    uTf2UsePhongTint: { value: 0 }, uTf2PhongTint: { value: new THREE.Color(1, 1, 1) },
    uTf2Fresnel: { value: new THREE.Vector3(0, .5, 1) }, uTf2RimLight: { value: 0 },
    uTf2RimExponent: { value: 4 }, uTf2RimBoost: { value: 1 }, uTf2RimMask: { value: 0 },
    uTf2SelfIllum: { value: 0 }, uTf2SelfIllumTint: { value: new THREE.Color(1, 1, 1) },
    uTf2EnvTint: { value: new THREE.Color(0, 0, 0) }, uTf2AlphaTestRef: { value: 0 },
    uTf2AmbientCube: { value: Array.from({ length: 6 }, () => new THREE.Vector3(.4, .4, .4)) },
    uTf2AmbientBasis: { value: new THREE.Matrix3() },
  };
}

export type Tf2Uniforms = ReturnType<typeof createTf2Uniforms>;

export interface Lighting {
  uTf2AmbientCube: Tf2Uniforms['uTf2AmbientCube'];
  uTf2AmbientBasis: Tf2Uniforms['uTf2AmbientBasis'];
}

export class TextureSet {
  readonly #loader = new THREE.TextureLoader();
  readonly #owned: THREE.Texture[] = [];

  // A failed load leaves the material without the texture.
  load(url: string | undefined, colorSpace: THREE.ColorSpace, onLoad: (t: THREE.Texture) => void): void {
    if (!url) return;
    const t = this.#loader.load(url, () => onLoad(t), undefined, () => {});
    t.flipY = false;
    t.colorSpace = colorSpace;
    t.wrapS = t.wrapT = THREE.RepeatWrapping;
    this.#owned.push(t);
  }

  cube(urls: string[] | undefined, onLoad: (t: THREE.CubeTexture) => void): void {
    if (!urls || urls.length !== 6) return;
    const t = new THREE.CubeTextureLoader().load(urls, () => onLoad(t), undefined, () => {});
    t.colorSpace = THREE.SRGBColorSpace;
    this.#owned.push(t);
  }

  dispose(): void {
    for (const t of this.#owned) t.dispose();
  }
}

export function vertexLitMaterial(source: ModelMaterial, lighting: Lighting, textures: TextureSet): THREE.MeshPhongMaterial {
  const material = new THREE.MeshPhongMaterial({ color: 0xffffff });
  const uniforms: Tf2Uniforms = { ...createTf2Uniforms(), ...lighting };
  uniforms.uTf2PhongEnabled.value = source.phong ? 1 : 0;
  uniforms.uTf2BaseAlphaPhongMask.value = source.baseMapAlphaPhongMask ? 1 : 0;
  uniforms.uTf2NormalAlphaEnvMask.value = source.normalMapAlphaEnvmapMask ? 1 : 0;
  uniforms.uTf2PhongBoost.value = source.phongBoost;
  uniforms.uTf2PhongExponent.value = source.phongExponent ?? 5;
  uniforms.uTf2PhongExponentFactor.value = source.phongExponentFactor ?? 0;
  uniforms.uTf2AlbedoTint.value = source.phongAlbedoTint ? 1 : 0;
  uniforms.uTf2UsePhongTint.value = source.phongTint ? 1 : 0;
  if (source.phongTint) uniforms.uTf2PhongTint.value.setRGB(...source.phongTint);
  uniforms.uTf2Fresnel.value.fromArray(source.phongFresnelRanges);
  uniforms.uTf2RimLight.value = source.rimLight ? 1 : 0;
  uniforms.uTf2RimExponent.value = source.rimLightExponent;
  uniforms.uTf2RimBoost.value = source.rimLightBoost;
  uniforms.uTf2RimMask.value = source.rimMask ? 1 : 0;
  uniforms.uTf2SelfIllum.value = source.selfIllum ? 1 : 0;
  uniforms.uTf2SelfIllumTint.value.setRGB(...source.selfIllumTint);
  uniforms.uTf2HalfLambert.value = source.halfLambert ? 1 : 0;
  // The page has no env_cubemap to reflect, so $envmap adds nothing.
  uniforms.uTf2EnvTint.value.setRGB(0, 0, 0);
  uniforms.uTf2AlphaTestRef.value = source.alphaTest ? source.alphaTestReference : 0;
  material.transparent = source.additive || source.translucent;
  material.blending = source.additive ? THREE.AdditiveBlending : THREE.NormalBlending;
  material.depthWrite = !material.transparent;
  material.side = source.noCull ? THREE.DoubleSide : THREE.FrontSide;
  material.specular.setRGB(1, 1, 1);
  material.shininess = THREE.MathUtils.clamp(source.phongExponent ?? 5, 1, 300);
  material.onBeforeCompile = (shader) => {
    Object.assign(shader.uniforms, uniforms);
    installTf2VertexLit(shader);
  };
  material.customProgramCacheKey = () => TF2_VERTEXLIT_CACHE_KEY;

  // vertexlit.ts decodes the base texture's sRGB itself, so every texture is read raw.
  const raw = THREE.NoColorSpace;
  textures.load(source.baseTexture, raw, (t) => {
    material.map = t;
    material.needsUpdate = true;
  });
  textures.load(source.normalMap, raw, (t) => {
    material.normalMap = t;
    material.normalScale.set(1, -1); // Source normal maps have green pointing down the image
    material.needsUpdate = true;
  });
  textures.load(source.phongExponentTexture, raw, (t) => {
    uniforms.uTf2ExponentMap.value = t;
    uniforms.uTf2UseExponentMap.value = 1;
  });
  textures.load(source.lightwarpTexture, raw, (t) => {
    t.wrapS = t.wrapT = THREE.ClampToEdgeWrapping;
    t.needsUpdate = true;
    uniforms.uTf2LightwarpMap.value = t;
    uniforms.uTf2UseLightwarp.value = 1;
  });
  return material;
}
