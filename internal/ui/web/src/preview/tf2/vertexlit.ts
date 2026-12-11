// Adapted from github.com/Rhgx/warpaint-viewer, trimmed to what figure materials use.
import * as THREE from 'three';

// Patches three's phong program at its `#include <...>` markers. Every uniform here must also be in createTf2Uniforms (materials.ts).

/** Change this whenever the shader source below changes, or three reuses the stale program. */
export const TF2_VERTEXLIT_CACHE_KEY = 'tfsweep-vertexlit-v1';

const PARAMETERS = /* glsl */ `#include <common>
uniform float uTf2PhongEnabled, uTf2BaseAlphaPhongMask, uTf2NormalAlphaEnvMask;
uniform float uTf2PhongBoost, uTf2PhongExponent, uTf2PhongExponentFactor;
uniform float uTf2UseExponentMap, uTf2UseLightwarp, uTf2HalfLambert, uTf2AlbedoTint, uTf2UsePhongTint;
uniform float uTf2RimLight, uTf2RimExponent, uTf2RimBoost, uTf2RimMask;
uniform float uTf2SelfIllum;
uniform float uTf2AlphaTestRef;
uniform sampler2D uTf2ExponentMap, uTf2LightwarpMap;
uniform vec3 uTf2PhongTint, uTf2Fresnel, uTf2SelfIllumTint, uTf2EnvTint;
uniform vec3 uTf2AmbientCube[6];
uniform mat3 uTf2AmbientBasis;
vec3 tf2AmbientLight( vec3 worldNormal ) {
  vec3 sourceNormal = normalize( uTf2AmbientBasis * worldNormal );
  vec3 n2 = sourceNormal * sourceNormal;
  return n2.x * uTf2AmbientCube[sourceNormal.x < 0.0 ? 1 : 0]
       + n2.y * uTf2AmbientCube[sourceNormal.y < 0.0 ? 3 : 2]
       + n2.z * uTf2AmbientCube[sourceNormal.z < 0.0 ? 5 : 4];
}`;

const SPECULAR_MASK = /* glsl */ `float tf2NormalAlpha = 1.0;
#ifdef USE_NORMALMAP
  tf2NormalAlpha = texture2D( normalMap, vNormalMapUv ).a;
#endif
float tf2SpecMask = mix( tf2NormalAlpha, diffuseColor.a, uTf2BaseAlphaPhongMask );
float tf2EnvMask = mix( diffuseColor.a, tf2SpecMask, uTf2NormalAlphaEnvMask );
float specularStrength = uTf2PhongEnabled * uTf2PhongBoost * tf2SpecMask;`;

// Textures load raw, so decode only RGB; alpha stays the phong/envmap mask.
const BASE_MAP = /* glsl */ `#ifdef USE_MAP
  diffuseColor *= sRGBTransferEOTF( texture2D( map, vMapUv ) );
#endif`;

// A plain compare: three's smoothstep(fwidth) would snap flat texture regions opaque.
const ALPHA_TEST = /* glsl */ `if ( uTf2AlphaTestRef > 0.0 && diffuseColor.a < uTf2AlphaTestRef ) discard;`;

const PHONG_MATERIAL = /* glsl */ `BlinnPhongMaterial material;
material.diffuseColor = diffuseColor.rgb;
vec4 tf2Exp = vec4( 1.0 );
#ifdef USE_MAP
  tf2Exp = texture2D( uTf2ExponentMap, vMapUv );
#endif
vec3 tf2MappedTint = mix( vec3( 1.0 ), diffuseColor.rgb, tf2Exp.g * uTf2AlbedoTint );
material.specularColor = mix( tf2MappedTint, uTf2PhongTint, uTf2UsePhongTint );
material.specularShininess = max( 1.0, mix( uTf2PhongExponent, 1.0 + uTf2PhongExponentFactor * tf2Exp.r, uTf2UseExponentMap ) );
material.specularStrength = specularStrength;
material.tf2RimMask = mix( 1.0, tf2Exp.a, uTf2RimMask );`;

// three assembles the final colour on one line, so this replaces that statement.
const OUTGOING_LIGHT_MARKER = 'vec3 outgoingLight = reflectedLight.directDiffuse + reflectedLight.indirectDiffuse + reflectedLight.directSpecular + reflectedLight.indirectSpecular + totalEmissiveRadiance;';

const OUTGOING_LIGHT = /* glsl */ `vec3 tf2AmbientWorldNormal = normalize( transformNormalByInverseViewMatrix( normal, viewMatrix ) );
vec3 tf2AmbientDiffuse = diffuseColor.rgb * tf2AmbientLight( tf2AmbientWorldNormal );
vec3 tf2WorldEyeDir = normalize( transformNormalByInverseViewMatrix( geometryViewDir, viewMatrix ) );
float tf2AmbientFacing = 1.0 - saturate( dot( tf2AmbientWorldNormal, tf2WorldEyeDir ) );
float tf2AmbientRimFresnel = tf2AmbientFacing * tf2AmbientFacing;
tf2AmbientRimFresnel *= tf2AmbientRimFresnel;
float tf2AmbientRimMask = material.tf2RimMask * tf2AmbientRimFresnel * uTf2RimLight;
vec3 tf2AmbientRim = tf2AmbientLight( tf2WorldEyeDir ) * uTf2RimBoost
  * saturate( tf2AmbientRimMask * tf2AmbientWorldNormal.y ) * material.specularColor;
float tf2SelfIllumMask = uTf2SelfIllum * diffuseColor.a;
vec3 tf2LitDiffuse = mix(
  reflectedLight.directDiffuse + tf2AmbientDiffuse,
  diffuseColor.rgb * uTf2SelfIllumTint,
  tf2SelfIllumMask
);
vec3 outgoingLight = tf2LitDiffuse + reflectedLight.directSpecular
  + reflectedLight.indirectSpecular + tf2AmbientRim + totalEmissiveRadiance;`;

const ENVIRONMENT_MAP = /* glsl */ `#ifdef USE_ENVMAP
  #ifdef ENV_WORLDPOS
    vec3 tf2CameraToFrag = isOrthographic
      ? normalize( vec3( -viewMatrix[0][2], -viewMatrix[1][2], -viewMatrix[2][2] ) )
      : normalize( vWorldPosition - cameraPosition );
    vec3 tf2WorldNormal = transformNormalByInverseViewMatrix( normal, viewMatrix );
    vec3 tf2ReflectVec = reflect( tf2CameraToFrag, tf2WorldNormal );
  #else
    vec3 tf2ReflectVec = vReflect;
  #endif
  vec3 tf2Env = textureCube( envMap, envMapRotation * tf2ReflectVec ).rgb;
  outgoingLight += tf2Env * uTf2EnvTint * tf2EnvMask;
#endif`;

const CHUNKS: readonly [marker: string, source: string][] = [
  ['#include <common>', PARAMETERS],
  ['#include <specularmap_fragment>', SPECULAR_MASK],
  ['#include <map_fragment>', BASE_MAP],
  ['#include <alphatest_fragment>', ALPHA_TEST],
  ['#include <lights_phong_fragment>', PHONG_MATERIAL],
  [OUTGOING_LIGHT_MARKER, OUTGOING_LIGHT],
  ['#include <envmap_fragment>', ENVIRONMENT_MAP],
];

function normalFragmentMaps(): string {
  return THREE.ShaderChunk.normal_fragment_maps
    .replace('mapN.xy *= normalScale;', 'mapN.xy *= normalScale;\n\tmapN = mix( mapN, vec3( 0.0, 0.0, 1.0 ), uTf2BaseAlphaPhongMask );')
    .replace('normal = texture2D( normalMap, vNormalMapUv ).xyz * 2.0 - 1.0;', 'normal = mix( texture2D( normalMap, vNormalMapUv ).xyz * 2.0 - 1.0, vec3( 0.0, 0.0, 1.0 ), uTf2BaseAlphaPhongMask );');
}

// Patched into three's chunk because the surrounding light loop stays.
function lightsPhongPars(): string {
  return THREE.ShaderChunk.lights_phong_pars_fragment
    .replace('float specularStrength;\n', 'float specularStrength;\n\tfloat tf2RimMask;\n')
    .replace(
      'vec3 irradiance = dotNL * directLight.color;',
      `float tf2Half = saturate( dot( geometryNormal, directLight.direction ) * 0.5 + 0.5 );
\tfloat tf2DiffuseScalar = mix( dotNL, tf2Half * tf2Half, uTf2HalfLambert );
\tvec3 tf2Warp = 2.0 * texture2D( uTf2LightwarpMap, vec2( mix( dotNL, tf2Half, uTf2HalfLambert ), 0.5 ) ).rgb;
\tvec3 irradiance = directLight.color * mix( vec3( tf2DiffuseScalar ), tf2Warp, uTf2UseLightwarp );`,
    )
    .replace(
      'reflectedLight.directDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );',
      'reflectedLight.directDiffuse += irradiance * material.diffuseColor;',
    )
    .replace(
      'reflectedLight.directSpecular += irradiance * BRDF_BlinnPhong( directLight.direction, geometryViewDir, geometryNormal, material.specularColor, material.specularShininess ) * material.specularStrength;',
      `float tf2NdotV = saturate( dot( geometryNormal, geometryViewDir ) );
\tfloat tf2Facing = 1.0 - tf2NdotV; tf2Facing *= tf2Facing;
\tfloat tf2Fresnel = tf2Facing > 0.5
\t\t? mix( uTf2Fresnel.y, uTf2Fresnel.z, 2.0 * tf2Facing - 1.0 )
\t\t: mix( uTf2Fresnel.x, uTf2Fresnel.y, 2.0 * tf2Facing );
\tvec3 tf2Reflect = reflect( -geometryViewDir, geometryNormal );
\tfloat tf2LdotR = saturate( dot( tf2Reflect, directLight.direction ) );
\tvec3 tf2Specular = directLight.color * dotNL * pow( tf2LdotR, material.specularShininess )
\t\t* material.specularColor * material.specularStrength * tf2Fresnel;
\tfloat tf2RimFacing = tf2Facing * tf2Facing;
\tvec3 tf2Rim = directLight.color * dotNL * pow( tf2LdotR, max( uTf2RimExponent, 0.001 ) )
\t\t* material.specularColor * tf2RimFacing * material.tf2RimMask * uTf2RimLight;
\treflectedLight.directSpecular += max( tf2Specular, tf2Rim );`,
    )
    .replace(
      'reflectedLight.indirectDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );',
      'reflectedLight.indirectDiffuse += irradiance * material.diffuseColor;',
    );
}

export function installTf2VertexLit(shader: THREE.WebGLProgramParametersWithUniforms): void {
  for (const [marker, source] of CHUNKS) {
    shader.fragmentShader = shader.fragmentShader.replace(marker, source);
  }
  shader.fragmentShader = shader.fragmentShader.replace('#include <normal_fragment_maps>', normalFragmentMaps());
  shader.fragmentShader = shader.fragmentShader.replace('#include <lights_phong_pars_fragment>', lightsPhongPars());
}
