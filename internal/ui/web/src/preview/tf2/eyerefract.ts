// TF2's EyeRefract shader (ps20b, no $raytracesphere), in model space: a rotation of Source's world.
import * as THREE from 'three';
import type { ModelMaterial, TextureSet } from './materials';

export interface Eyeball {
  bone: number;
  origin: [number, number, number]; // in the bone's space
  up: [number, number, number];
  front: [number, number, number];
  z_offset: number;
  radius: number;
  iris_scale: number;
}

const VERTEX = /* glsl */ `
uniform vec3 uEyeOrigin;
uniform vec4 uIrisU, uIrisV;
uniform vec3 uCameraPos;
uniform vec3 uLightDir; // toward the light
uniform vec3 uLightColor;
uniform float uHalfLambert, uLightwarp;
uniform vec3 uAmbientCube[6];
uniform mat3 uSourceFromModel;

varying vec3 vPos;
varying vec2 vUv;
varying vec3 vNormal, vTangent, vBinormal, vTangentView, vVertexLight;
varying float vCosine;

vec3 ambientLight( vec3 n ) {
  vec3 n2 = n * n;
  return n2.x * uAmbientCube[n.x < 0.0 ? 1 : 0]
       + n2.y * uAmbientCube[n.y < 0.0 ? 3 : 2]
       + n2.z * uAmbientCube[n.z < 0.0 ? 5 : 4];
}

float cosineTerm( vec3 n ) {
  float nDotL = dot( n, uLightDir );
  if ( uHalfLambert > 0.5 ) {
    nDotL = nDotL * 0.5 + 0.5;
    return nDotL * nDotL;
  }
  return max( 0.0, nDotL );
}

void main() {
  // The mesh is stored with y and z swapped (figure.ts).
  vec3 modelPosition = position.xzy;
  vPos = modelPosition;
  vUv = uv;
  gl_Position = projectionMatrix * modelViewMatrix * vec4( position, 1.0 );

  vec3 socketUp = normalize( -uIrisV.xyz );
  vec3 socketLeft = normalize( -uIrisU.xyz );
  vec3 n = normalize( modelPosition - uEyeOrigin );
  vec3 t = normalize( cross( socketUp, n ) );
  vec3 b = normalize( cross( n, t ) );
  vNormal = n;
  vTangent = t;
  vBinormal = b;
  vec3 view = normalize( modelPosition - uCameraPos );
  vTangentView = normalize( vec3( dot( view, t ), dot( view, b ), dot( view, n ) ) );

  vec3 bent = normalize( -dot( n, socketLeft ) * 0.5 * socketLeft + n );
  vVertexLight = ambientLight( normalize( uSourceFromModel * bent ) );
  if ( uLightwarp < 0.5 ) vVertexLight += uLightColor * cosineTerm( bent );
  vCosine = cosineTerm( n );
}
`;

const FRAGMENT = /* glsl */ `
#define IRIS_LOD_BIAS -2.0
uniform sampler2D uCornea, uIris, uAmbientOccl, uLightwarpMap;
uniform samplerCube uEnvmap;
uniform vec4 uIrisU, uIrisV;
uniform vec3 uCameraPos;
uniform vec3 uLightDir;
uniform vec3 uLightColor;
uniform float uLightwarp;
uniform float uDilation, uGlossiness, uAverageAmbient, uCorneaBump, uParallax;
uniform vec3 uAmbientOcclColor;
uniform mat3 uSourceFromModel;

varying vec3 vPos;
varying vec2 vUv;
varying vec3 vNormal, vTangent, vBinormal, vTangentView, vVertexLight;
varying float vCosine;

void main() {
  vec3 n = vNormal;
  vec3 t = vTangent;
  vec3 b = vBinormal;
  vec3 tangentView = vTangentView;
  vec3 view = normalize( vPos - uCameraPos );

  vec3 vertexLight = vVertexLight;
  if ( uLightwarp > 0.5 ) vertexLight += uLightColor * 2.0 * texture2D( uLightwarpMap, vec2( vCosine, 0.5 ) ).rgb;

  vec2 corneaUv = vec2( dot( uIrisU, vec4( vPos, 1.0 ) ), dot( uIrisV, vec4( vPos, 1.0 ) ) );
  vec2 sphereUv = corneaUv * 0.5 + 0.25;

  float irisOffset = texture2D( uCornea, corneaUv ).b;
  vec2 parallax = ( tangentView.xy * irisOffset * uParallax ) / ( 1.0 - tangentView.z );
  parallax.x = -parallax.x;
  vec2 irisUv = sphereUv - parallax;
  float corneaNoise = texture2D( uIris, sphereUv + parallax * 0.5 ).a;

  vec4 corneaSample = texture2D( uCornea, corneaUv );
  vec3 corneaNormal = vec3( ( corneaSample.rg - 0.5 ) * uCorneaBump + corneaNoise * 0.1, 1.0 );
  corneaNormal = normalize( corneaNormal );
  vec3 corneaWorldNormal = normalize( corneaNormal.x * t + corneaNormal.y * b + corneaNormal.z * n );

  irisUv -= 0.5;
  float pupilToBorder = clamp( length( irisUv ) / 0.2, 0.0, 1.0 );
  irisUv *= mix( 1.0, pupilToBorder, clamp( uDilation, 0.0, 1.0 ) * 2.5 - 1.25 );
  irisUv += 0.5;
  // A sharper mip keeps the tiny preview iris from fading into the sclera.
  vec3 irisColor = texture2D( uIris, irisUv, IRIS_LOD_BIAS ).rgb;

  float highlightMask = corneaSample.a;
  vec3 irisNormal = corneaNormal;
  irisNormal.xy *= -2.5;
  vec3 tangentLight = vec3( dot( uLightDir, t ), dot( uLightDir, b ), dot( uLightDir, n ) );
  vec3 flattened = -tangentLight;
  flattened.xy *= -0.5;
  flattened.z = max( flattened.z, 0.5 );
  flattened = normalize( flattened );
  float facing = pow( abs( dot( irisNormal, flattened ) ), 6.0 ) * 0.5;
  float coneOfDarkness = pow( 1.0 - clamp( ( -tangentLight.z - 0.25 ) / 0.75, 0.0, 1.0 ), 4.0 );
  vec3 irisLighting = facing * highlightMask * coneOfDarkness * uLightColor;
  irisLighting += clamp( dot( irisNormal, -tangentView ), 0.0, 1.0 ) * uAverageAmbient * highlightMask * 0.5;

  vec3 occlusion = texture2D( uAmbientOccl, vUv ).rgb;
  vertexLight *= mix( uAmbientOcclColor, vec3( 1.0 ), occlusion );

  // The cube map is indexed by Source world axes.
  vec3 reflected = reflect( view, corneaWorldNormal );
  vec3 reflection = uGlossiness * textureCube( uEnvmap, uSourceFromModel * reflected ).rgb;
  vec3 glint = pow( clamp( dot( reflected, uLightDir ), 0.0, 1.0 ), 128.0 ) * uLightColor;

  vec3 color = irisColor + corneaNoise * 0.1;
  color *= vertexLight + irisLighting;
  color += reflection * vertexLight;
  color += glint;
  gl_FragColor = vec4( color, 1.0 );
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
}
`;

export interface EyeMaterial {
  material: THREE.ShaderMaterial;
  update(boneToModel: THREE.Matrix4, camera: THREE.Vector3): void;
}

export interface EyeLighting {
  lightDir: THREE.Vector3; // toward the light
  lightColor: THREE.Color;
  ambientCube: THREE.Vector3[]; // Source axis order
  averageAmbient: number;
  sourceFromModel: THREE.Matrix3;
}

export function eyeMaterial(source: ModelMaterial, eyeball: Eyeball, lighting: EyeLighting, textures: TextureSet): EyeMaterial {
  const uniforms = {
    uEyeOrigin: { value: new THREE.Vector3() },
    uIrisU: { value: new THREE.Vector4() },
    uIrisV: { value: new THREE.Vector4() },
    uCameraPos: { value: new THREE.Vector3() },
    uLightDir: { value: lighting.lightDir },
    uLightColor: { value: lighting.lightColor },
    uAmbientCube: { value: lighting.ambientCube },
    uAverageAmbient: { value: lighting.averageAmbient },
    uSourceFromModel: { value: lighting.sourceFromModel },
    uHalfLambert: { value: source.halfLambert ? 1 : 0 },
    uLightwarp: { value: 0 },
    uLightwarpMap: { value: null as THREE.Texture | null },
    uCornea: { value: null as THREE.Texture | null },
    uIris: { value: null as THREE.Texture | null },
    uAmbientOccl: { value: null as THREE.Texture | null },
    uEnvmap: { value: null as THREE.CubeTexture | null },
    // Defaults for parameters the material leaves out.
    uDilation: { value: source.dilation ?? 0.5 },
    uGlossiness: { value: source.glossiness ?? 1 },
    uCorneaBump: { value: source.corneaBumpStrength ?? 1 },
    uParallax: { value: source.parallaxStrength ?? 0.25 },
    uAmbientOcclColor: { value: new THREE.Vector3(...source.ambientOcclColor) },
  };
  const material = new THREE.ShaderMaterial({ uniforms, vertexShader: VERTEX, fragmentShader: FRAGMENT });

  // Iris, cube map and occlusion are sRGB; cornea and lightwarp are raw.
  const clamp = (t: THREE.Texture) => {
    t.wrapS = t.wrapT = THREE.ClampToEdgeWrapping;
    t.needsUpdate = true;
  };
  textures.load(source.corneaTexture, THREE.NoColorSpace, (t) => {
    clamp(t);
    uniforms.uCornea.value = t;
  });
  textures.load(source.iris, THREE.SRGBColorSpace, (t) => {
    clamp(t);
    uniforms.uIris.value = t;
  });
  textures.load(source.ambientOcclTexture, THREE.SRGBColorSpace, (t) => {
    uniforms.uAmbientOccl.value = t;
  });
  textures.load(source.lightwarpTexture, THREE.NoColorSpace, (t) => {
    clamp(t);
    uniforms.uLightwarpMap.value = t;
    uniforms.uLightwarp.value = 1;
  });
  textures.cube(source.envmap, (t) => {
    uniforms.uEnvmap.value = t;
  });

  const origin = new THREE.Vector3();
  const up = new THREE.Vector3();
  const forward = new THREE.Vector3();
  const right = new THREE.Vector3();
  const rotation = new THREE.Matrix3();
  return {
    material,
    update(boneToModel, camera) {
      rotation.setFromMatrix4(boneToModel);
      origin.fromArray(eyeball.origin).applyMatrix4(boneToModel);
      up.fromArray(eyeball.up).applyMatrix3(rotation);
      forward.subVectors(camera, origin).normalize();
      right.crossVectors(forward, up).normalize();
      // The engine applies the eyeball's z offset twice.
      forward.addScaledVector(right, 2 * eyeball.z_offset).normalize();
      right.crossVectors(forward, up).normalize();
      up.crossVectors(right, forward).normalize();
      const scale = eyeball.iris_scale;
      const u = right.multiplyScalar(-scale);
      const v = up.multiplyScalar(-scale);
      uniforms.uIrisU.value.set(u.x, u.y, u.z, -origin.dot(u) + 0.5);
      uniforms.uIrisV.value.set(v.x, v.y, v.z, -origin.dot(v) + 0.5);
      uniforms.uEyeOrigin.value.copy(origin);
      uniforms.uCameraPos.value.copy(camera);
    },
  };
}
