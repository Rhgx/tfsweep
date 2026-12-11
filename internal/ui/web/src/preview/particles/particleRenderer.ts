import * as THREE from 'three';

import type { SpriteBlend, SpriteTextures, TextureTransform } from './util';

export const particlePointScale = { value: 600 };

export function setParticlePointScale(pixelHeight: number) {
  particlePointScale.value = Math.max(1, pixelHeight) * 0.5;
}

export const particleTime = { value: 0 };

export function setParticleTime(seconds: number) {
  particleTime.value = seconds;
}

const SPRITE_VARYINGS = /* glsl */ `
varying float vAlpha;
varying vec3 vColor;
varying vec4 vRect0;
varying vec4 vRect1;
varying float vBlend;
varying float vFade;
`;

const SIZE_LIMITS = /* glsl */ `
uniform vec4 uScreenSize;
uniform vec2 uFarFade;
float limitRadius( float rad, float l, out float fade ) {
  fade = 1.0;
  rad = max( rad, uScreenSize.x * l );
  if ( rad > uScreenSize.z * l ) {
    if ( rad > uScreenSize.w * l ) {
      fade = 0.0;
      rad = 0.0;
    } else {
      fade = 1.0 - ( rad - uScreenSize.z * l ) / ( uScreenSize.w * l - uScreenSize.z * l );
    }
  }
  float far = 1.0 - min( 1.0, max( 0.0, ( l - uFarFade.x ) * uFarFade.y ) );
  fade *= far;
  if ( far <= 0.0 ) rad = 0.0;
  return min( rad, uScreenSize.y * l );
}
`;

// A GL point cannot rotate, so it draws sqrt(2) larger and the fragment shader rolls the sprite inside it.
export const PARTICLE_VERTEX = /* glsl */ `
attribute float aSize;
attribute float aAlpha;
attribute vec3 aColor;
attribute float aRotation;
attribute float aYaw;
attribute vec4 aUvRect0;
attribute vec4 aUvRect1;
attribute float aBlend;
attribute vec3 aVelocity;
uniform float uPointScale;
uniform float uVelocityRotate;
uniform float uForwardAngle;
${SPRITE_VARYINGS}
${SIZE_LIMITS}
varying float vRotation;
varying float vYawScale;
void main() {
  vAlpha = aAlpha;
  vColor = aColor;
  vRect0 = aUvRect0;
  vRect1 = aUvRect1;
  vBlend = aBlend;
  vRotation = aRotation;
  vYawScale = cos( aYaw );
  vec4 mvPosition = modelViewMatrix * vec4( position, 1.0 );
  float fade;
  float rad = limitRadius( aSize * 0.5, length( mvPosition.xyz ), fade );
  vFade = fade;
  gl_Position = projectionMatrix * mvPosition;
  gl_PointSize = 1.41421356 * 2.0 * rad * uPointScale * projectionMatrix[1][1] / gl_Position.w;
  if ( uVelocityRotate > 0.5 ) {
    vec4 ahead = projectionMatrix * modelViewMatrix * vec4( position + aVelocity, 1.0 );
    // abs keeps a mirrored projection's on-screen direction.
    vec2 d = ( ahead.xy / ahead.w - gl_Position.xy / gl_Position.w ) * vec2( projectionMatrix[1][1] / abs( projectionMatrix[0][0] ), 1.0 );
    vRotation = ( dot( d, d ) > 1e-12 ? atan( d.y, d.x ) : 0.0 ) + uForwardAngle;
  }
}
`;

// pc is the position on the quad, 0..1 with y down.
const MATERIAL = /* glsl */ `
uniform sampler2D uMap;
uniform sampler2D uDetail;
uniform sampler2D uTexture2;
uniform float uTime;
uniform float uOverbright;
uniform float uAddSelf;
uniform float uBlendFrames;
uniform float uAlphaRef;
uniform float uGamma;
uniform float uVertexColor;
uniform float uVertexAlpha;
uniform vec3 uBaseXf0;
uniform vec3 uBaseXf1;
uniform vec2 uBaseScroll;
uniform float uDetailMode;
uniform float uDetailScale;
uniform float uDetailFactor;
uniform vec3 uDetailXf0;
uniform vec3 uDetailXf1;
uniform vec2 uDetailScroll;
uniform float uHasTexture2;
uniform vec3 uTexture2Xf0;
uniform vec3 uTexture2Xf1;
uniform vec2 uTexture2Scroll;

// Textures upload flipped, so GL's v is 1 - t.
vec4 sampleSt( sampler2D map, vec2 st ) {
  return texture2D( map, vec2( st.x, 1.0 - st.y ) );
}

vec2 transformSt( vec3 row0, vec3 row1, vec2 scroll, vec2 st ) {
  return vec2( dot( row0, vec3( st, 1.0 ) ), dot( row1, vec3( st, 1.0 ) ) ) + fract( scroll * uTime );
}

vec3 srgbEncode( vec3 c ) {
  c = clamp( c, 0.0, 1.0 );
  return mix( c * 12.92, 1.055 * pow( c, vec3( 1.0 / 2.4 ) ) - 0.055, step( vec3( 0.0031308 ), c ) );
}

vec3 srgbDecode( vec3 c ) {
  c = clamp( c, 0.0, 1.0 );
  return mix( c / 12.92, pow( ( c + 0.055 ) / 1.055, vec3( 2.4 ) ), step( vec3( 0.04045 ), c ) );
}

vec4 textureCombine( vec4 base, vec4 detail, float mode, float factor ) {
  if ( mode < 0.5 ) base.rgb *= mix( vec3( 1.0 ), 2.0 * detail.rgb, factor );
  else if ( mode < 1.5 ) base.rgb += factor * detail.rgb;
  else if ( mode < 2.5 ) base.rgb = mix( base.rgb, detail.rgb, factor * detail.a );
  else if ( mode < 3.5 ) base = mix( base, detail, factor );
  else if ( mode < 4.5 ) {
    base.rgb = mix( base.rgb, detail.rgb, factor * ( 1.0 - base.a ) );
    base.a = detail.a;
  } else if ( mode > 7.5 && mode < 8.5 ) base = mix( base, base * detail, factor );
  else if ( mode > 8.5 && mode < 9.5 ) base.a = mix( base.a, base.a * detail.a, factor );
  return base;
}

vec4 shadeMaterial( vec2 pc ) {
  vec2 st0 = mix( vRect0.xy, vRect0.zw, pc );
  vec4 tex = sampleSt( uMap, transformSt( uBaseXf0, uBaseXf1, uBaseScroll, st0 ) );
  if ( uBlendFrames > 0.5 ) {
    vec2 st1 = mix( vRect1.xy, vRect1.zw, pc );
    tex = mix( tex, sampleSt( uMap, transformSt( uBaseXf0, uBaseXf1, uBaseScroll, st1 ) ), vBlend );
  }
  if ( uGamma > 0.5 ) tex.rgb = srgbEncode( tex.rgb );
  if ( uDetailMode >= 0.0 ) {
    vec4 detail = sampleSt( uDetail, uDetailScale * transformSt( uDetailXf0, uDetailXf1, uDetailScroll, st0 ) );
    tex = textureCombine( tex, detail, uDetailMode, uDetailFactor );
  }
  if ( uHasTexture2 > 0.5 ) tex *= sampleSt( uTexture2, transformSt( uTexture2Xf0, uTexture2Xf1, uTexture2Scroll, st0 ) );

  vec3 color = uVertexColor > 0.5 ? ( uGamma > 0.5 ? vColor : pow( max( vColor, vec3( 0.0 ) ), vec3( 2.2 ) ) ) : vec3( 1.0 );
  float alpha = uVertexAlpha > 0.5 ? vAlpha : 1.0;
  color *= vFade;
  alpha *= vFade;

  vec3 rgb = tex.rgb * uOverbright;
  float a = tex.a * alpha;
  if ( uAddSelf != 0.0 ) {
    rgb *= a;
    rgb += uOverbright * uAddSelf * alpha * rgb;
  }
  rgb *= color;
  if ( a <= uAlphaRef ) discard;
  if ( uGamma > 0.5 ) rgb = srgbDecode( rgb );
  return vec4( rgb, a );
}
`;

export const PARTICLE_FRAGMENT = /* glsl */ `
${SPRITE_VARYINGS}
${MATERIAL}
varying float vRotation;
varying float vYawScale;
void main() {
  if ( abs( vYawScale ) < 1e-3 ) discard;
  vec2 pc = ( gl_PointCoord - 0.5 ) * 1.41421356;
  pc.x /= vYawScale;
  float cr = cos( vRotation );
  float sr = sin( vRotation );
  pc = vec2( cr * pc.x - sr * pc.y, sr * pc.x + cr * pc.y ) + 0.5;
  if ( pc.x < 0.0 || pc.x > 1.0 || pc.y < 0.0 || pc.y > 1.0 ) discard;
  gl_FragColor = shadeMaterial( pc );
  #include <colorspace_fragment>
}
`;

export const ORIENTED_VERTEX = /* glsl */ `
attribute vec2 aCorner;
attribute float aSize;
attribute float aAlpha;
attribute vec3 aColor;
attribute float aRotation;
attribute float aYaw;
attribute vec4 aUvRect0;
attribute vec4 aUvRect1;
attribute float aBlend;
uniform float uFaceCamera;
uniform vec3 uAxisX;
uniform vec3 uAxisY;
${SPRITE_VARYINGS}
${SIZE_LIMITS}
varying vec2 vCoord;
void main() {
  vAlpha = aAlpha;
  vColor = aColor;
  vRect0 = aUvRect0;
  vRect1 = aUvRect1;
  vBlend = aBlend;
  vCoord = vec2( aCorner.x * 0.5 + 0.5, 0.5 - aCorner.y * 0.5 );
  vec4 world = modelMatrix * vec4( position, 1.0 );
  float l = length( cameraPosition - world.xyz );
  float fade;
  float rad = limitRadius( aSize * 0.5, l, fade );
  vec3 right = uAxisX;
  vec3 up = uAxisY;
  if ( uFaceCamera > 0.5 ) {
    vec3 toCamera = cameraPosition - world.xyz;
    toCamera.y = 0.0;
    float len = length( toCamera );
    toCamera = len > 1e-5 ? toCamera / len : vec3( 0.0, 0.0, 1.0 );
    up = vec3( 0.0, 1.0, 0.0 );
    right = cross( up, toCamera );
    // Source (x, y) is scene (x, z).
    float cy = cos( aYaw );
    float sy = sin( aYaw );
    right = vec3( right.x * cy + right.z * sy, 0.0, right.z * cy - right.x * sy );
    if ( l <= rad / 2.0 ) rad = 0.0;
    else if ( l < rad * 2.0 ) fade *= smoothstep( rad / 2.0, rad, l );
  } else {
    rad = aSize * 0.5;
  }
  vFade = fade;
  float c = cos( aRotation );
  float s = sin( aRotation );
  vec2 k = vec2( c * aCorner.x - s * aCorner.y, s * aCorner.x + c * aCorner.y ) * rad;
  world.xyz += right * k.x + up * k.y;
  gl_Position = projectionMatrix * viewMatrix * world;
}
`;

export const ORIENTED_FRAGMENT = /* glsl */ `
${SPRITE_VARYINGS}
${MATERIAL}
varying vec2 vCoord;
void main() {
  gl_FragColor = shadeMaterial( vCoord );
  #include <colorspace_fragment>
}
`;

// Pushed sideways across the spine and the view direction, so the CPU sim never needs the camera.
export const RIBBON_VERTEX = /* glsl */ `
attribute vec3 aAxis;
attribute float aSide;
attribute float aWidth;
attribute vec2 aUv;
attribute vec3 aColor;
attribute float aAlpha;
attribute vec4 aUvRect0;
attribute vec4 aUvRect1;
attribute float aBlend;
${SPRITE_VARYINGS}
varying vec2 vUv;
void main() {
  vUv = aUv;
  vColor = aColor;
  vAlpha = aAlpha;
  vRect0 = aUvRect0;
  vRect1 = aUvRect1;
  vBlend = aBlend;
  vFade = 1.0;
  vec4 mvPosition = modelViewMatrix * vec4( position, 1.0 );
  vec3 axisView = ( modelViewMatrix * vec4( aAxis, 0.0 ) ).xyz;
  vec3 side = cross( axisView, mvPosition.xyz );
  float sideLength = length( side );
  side = sideLength > 1e-6 ? side / sideLength : vec3( 1.0, 0.0, 0.0 );
  mvPosition.xyz += side * aWidth * aSide;
  gl_Position = projectionMatrix * mvPosition;
}
`;

export const RIBBON_FRAGMENT = /* glsl */ `
${SPRITE_VARYINGS}
${MATERIAL}
varying vec2 vUv;
void main() {
  gl_FragColor = shadeMaterial( vUv );
  #include <colorspace_fragment>
}
`;

export function materialUniforms(): Record<string, THREE.IUniform> {
  return {
    uMap: { value: null },
    uDetail: { value: null },
    uTexture2: { value: null },
    uTime: particleTime,
    uOverbright: { value: 1 },
    uAddSelf: { value: 0 },
    uBlendFrames: { value: 0 },
    uAlphaRef: { value: -1 },
    uGamma: { value: 0 },
    uVertexColor: { value: 1 },
    uVertexAlpha: { value: 1 },
    uBaseXf0: { value: new THREE.Vector3(1, 0, 0) },
    uBaseXf1: { value: new THREE.Vector3(0, 1, 0) },
    uBaseScroll: { value: new THREE.Vector2() },
    uDetailMode: { value: -1 },
    uDetailScale: { value: 1 },
    uDetailFactor: { value: 1 },
    uDetailXf0: { value: new THREE.Vector3(1, 0, 0) },
    uDetailXf1: { value: new THREE.Vector3(0, 1, 0) },
    uDetailScroll: { value: new THREE.Vector2() },
    uHasTexture2: { value: 0 },
    uTexture2Xf0: { value: new THREE.Vector3(1, 0, 0) },
    uTexture2Xf1: { value: new THREE.Vector3(0, 1, 0) },
    uTexture2Scroll: { value: new THREE.Vector2() },
    uScreenSize: { value: new THREE.Vector4(0, 20, 10, 20) },
    uFarFade: { value: new THREE.Vector2(99600, 1 / 400) },
  };
}

export function applyAdditiveBlending(material: THREE.ShaderMaterial) {
  material.blending = THREE.CustomBlending;
  material.blendEquation = THREE.AddEquation;
  material.blendSrc = THREE.SrcAlphaFactor;
  material.blendDst = THREE.OneFactor;
  material.blendEquationAlpha = THREE.AddEquation;
  material.blendSrcAlpha = THREE.ZeroFactor;
  material.blendDstAlpha = THREE.OneFactor;
}

function setTransform(row0: THREE.IUniform, row1: THREE.IUniform, scroll: THREE.IUniform, transform: TextureTransform | null) {
  const m = transform?.matrix ?? [1, 0, 0, 0, 1, 0];
  (row0.value as THREE.Vector3).set(m[0], m[1], m[2]);
  (row1.value as THREE.Vector3).set(m[3], m[4], m[5]);
  (scroll.value as THREE.Vector2).set(transform?.scroll?.[0] ?? 0, transform?.scroll?.[1] ?? 0);
}

export function applySpriteMaterial(material: THREE.ShaderMaterial, textures: SpriteTextures, blend: SpriteBlend) {
  const u = material.uniforms;
  const shading = blend.shading;
  u.uMap.value = textures.map;
  u.uOverbright.value = blend.overbright;
  u.uAddSelf.value = blend.addSelf;
  u.uBlendFrames.value = shading.blendFrames ? 1 : 0;
  u.uAlphaRef.value = shading.alphaRef;
  u.uGamma.value = shading.gamma ? 1 : 0;
  u.uVertexColor.value = shading.vertexColor ? 1 : 0;
  u.uVertexAlpha.value = shading.vertexAlpha ? 1 : 0;
  setTransform(u.uBaseXf0, u.uBaseXf1, u.uBaseScroll, shading.transform);
  const detail = shading.detail && textures.detail ? shading.detail : null;
  u.uDetail.value = detail ? textures.detail : textures.map;
  u.uDetailMode.value = detail ? detail.mode : -1;
  u.uDetailScale.value = detail?.scale ?? 1;
  u.uDetailFactor.value = detail?.factor ?? 1;
  setTransform(u.uDetailXf0, u.uDetailXf1, u.uDetailScroll, detail?.transform ?? null);
  const texture2 = shading.texture2 && textures.texture2 ? shading.texture2 : null;
  u.uTexture2.value = texture2 ? textures.texture2 : textures.map;
  u.uHasTexture2.value = texture2 ? 1 : 0;
  setTransform(u.uTexture2Xf0, u.uTexture2Xf1, u.uTexture2Scroll, texture2?.transform ?? null);
  (u.uScreenSize.value as THREE.Vector4).fromArray(shading.screenSize);
  (u.uFarFade.value as THREE.Vector2).fromArray(shading.farFade);
  material.depthTest = !shading.ignoreZ;
  if (blend.addSelf !== 0) {
    applyAdditiveBlending(material);
    material.blendSrc = THREE.OneFactor;
    material.blendDst = THREE.OneMinusSrcAlphaFactor;
  } else if (blend.additive) {
    applyAdditiveBlending(material);
  } else {
    material.blending = THREE.NormalBlending;
  }
  material.needsUpdate = true;
}
