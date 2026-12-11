// Scene space mirrors Source's world, so the projection is mirrored too; blending is in linear light.
import * as THREE from 'three';
import { LOADOUT_VIEW } from './figure';
import { setParticlePointScale, setParticleTime } from './particles/particleRenderer';

export class Stage {
  readonly renderer: THREE.WebGLRenderer;
  readonly #target: THREE.WebGLRenderTarget;
  readonly #blitScene = new THREE.Scene();
  readonly #blitCamera = new THREE.OrthographicCamera(-1, 1, 1, -1, 0, 1);
  readonly #blit: THREE.Mesh<THREE.PlaneGeometry, THREE.MeshBasicMaterial>;

  constructor(canvas?: HTMLCanvasElement) {
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: false });
    this.renderer.outputColorSpace = THREE.SRGBColorSpace;
    this.renderer.toneMapping = THREE.LinearToneMapping;
    this.renderer.toneMappingExposure = 1;
    this.#target = new THREE.WebGLRenderTarget(1, 1, { type: THREE.HalfFloatType, samples: 4 });
    this.#blit = new THREE.Mesh(new THREE.PlaneGeometry(2, 2), new THREE.MeshBasicMaterial({ map: this.#target.texture }));
    this.#blitScene.add(this.#blit);
  }

  // Resizing clears the canvas, so the same size is left alone.
  setSize(width: number, height: number): void {
    const size = this.renderer.getSize(new THREE.Vector2());
    if (size.x === width && size.y === height && this.renderer.getPixelRatio() === window.devicePixelRatio) return;
    this.renderer.setPixelRatio(window.devicePixelRatio);
    this.renderer.setSize(width, height, false);
    const buffer = this.renderer.getDrawingBufferSize(new THREE.Vector2());
    this.#target.setSize(buffer.x, buffer.y);
  }

  render(scene: THREE.Scene, camera: THREE.Camera): void {
    setParticlePointScale(this.#target.height);
    setParticleTime(performance.now() / 1000);
    this.renderer.setRenderTarget(this.#target);
    this.renderer.render(scene, camera);
    this.renderer.setRenderTarget(null);
    this.renderer.render(this.#blitScene, this.#blitCamera);
  }

  dispose(): void {
    this.#target.dispose();
    this.#blit.geometry.dispose();
    this.#blit.material.dispose();
    this.renderer.dispose();
  }
}

export function frameCamera(camera: THREE.PerspectiveCamera, target: THREE.Vector3, radius: number): void {
  // The loadout panel's field of view is horizontal; three's is vertical.
  const halfWidth = Math.tan(THREE.MathUtils.degToRad(LOADOUT_VIEW.fov / 2));
  const halfHeight = halfWidth / camera.aspect;
  camera.fov = THREE.MathUtils.radToDeg(2 * Math.atan(halfHeight));
  const distance = radius / Math.sin(Math.atan(Math.min(halfWidth, halfHeight)));
  camera.near = Math.max(1, distance - radius * 4);
  camera.far = distance + radius * 4;
  camera.position.copy(target).addScaledVector(LOADOUT_VIEW.forward, -distance);
  camera.up.set(0, 1, 0);
  camera.lookAt(target);
  camera.updateProjectionMatrix();
  camera.projectionMatrix.elements[0] *= -1;
  camera.projectionMatrixInverse.copy(camera.projectionMatrix).invert();
}
