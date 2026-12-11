import * as THREE from 'three';

import {
  ORIENTED_FRAGMENT, ORIENTED_VERTEX, PARTICLE_FRAGMENT, PARTICLE_VERTEX, RIBBON_FRAGMENT, RIBBON_VERTEX, applyAdditiveBlending,
  materialUniforms, particlePointScale,
} from './particleRenderer';
import { dotTexture } from './util';

// Disposing would drop the program to zero users and force a blocking recompile on the next effect.
const particleMaterialPool: THREE.ShaderMaterial[] = [];
const ribbonMaterialPool: THREE.ShaderMaterial[] = [];
const orientedMaterialPool: THREE.ShaderMaterial[] = [];

function resetMaterial(material: THREE.ShaderMaterial, extra: Record<string, THREE.IUniform>) {
  const fresh = { ...materialUniforms(), ...extra };
  for (const [name, uniform] of Object.entries(fresh)) {
    // The shared uniforms must stay the shared objects.
    if (name === 'uPointScale' || name === 'uTime') continue;
    material.uniforms[name].value = uniform.value;
  }
  const dot = dotTexture();
  material.uniforms.uMap.value = dot;
  material.uniforms.uDetail.value = dot;
  material.uniforms.uTexture2.value = dot;
  material.depthTest = true;
  applyAdditiveBlending(material);
  material.needsUpdate = true;
}

function pointUniforms(): Record<string, THREE.IUniform> {
  return { uPointScale: particlePointScale, uVelocityRotate: { value: 0 }, uForwardAngle: { value: 0 } };
}

export function takeParticleMaterial(): THREE.ShaderMaterial {
  const material = particleMaterialPool.pop() ?? new THREE.ShaderMaterial({
    uniforms: { ...materialUniforms(), ...pointUniforms() },
    vertexShader: PARTICLE_VERTEX,
    fragmentShader: PARTICLE_FRAGMENT,
    transparent: true,
    depthWrite: false,
    depthTest: true,
  });
  resetMaterial(material, pointUniforms());
  return material;
}

export function releaseParticleMaterial(material: THREE.ShaderMaterial) {
  particleMaterialPool.push(material);
}

export function takeRibbonMaterial(): THREE.ShaderMaterial {
  const material = ribbonMaterialPool.pop() ?? new THREE.ShaderMaterial({
    uniforms: materialUniforms(),
    vertexShader: RIBBON_VERTEX,
    fragmentShader: RIBBON_FRAGMENT,
    transparent: true,
    depthWrite: false,
    depthTest: true,
    side: THREE.DoubleSide,
  });
  resetMaterial(material, {});
  return material;
}

export function releaseRibbonMaterial(material: THREE.ShaderMaterial) {
  ribbonMaterialPool.push(material);
}

function orientedUniforms(): Record<string, THREE.IUniform> {
  return {
    uFaceCamera: { value: 0 },
    uAxisX: { value: new THREE.Vector3(1, 0, 0) },
    uAxisY: { value: new THREE.Vector3(0, 0, 1) },
  };
}

export function takeOrientedMaterial(): THREE.ShaderMaterial {
  const material = orientedMaterialPool.pop() ?? new THREE.ShaderMaterial({
    uniforms: { ...materialUniforms(), ...orientedUniforms() },
    vertexShader: ORIENTED_VERTEX,
    fragmentShader: ORIENTED_FRAGMENT,
    transparent: true,
    depthWrite: false,
    depthTest: true,
    // A flat sprite seen from below is still visible.
    side: THREE.DoubleSide,
  });
  resetMaterial(material, orientedUniforms());
  return material;
}

export function releaseOrientedMaterial(material: THREE.ShaderMaterial) {
  orientedMaterialPool.push(material);
}
