import * as THREE from 'three';
import { colorFromArray, numOr } from './util';

interface UnusualFunctionEntry {
  functionName: string;
  params: Record<string, unknown>;
}

export interface UnusualSystemDef {
  attributes: Record<string, unknown>;
  children: string[];
  initializers: UnusualFunctionEntry[];
  operators: UnusualFunctionEntry[];
  emitters: UnusualFunctionEntry[];
  renderers: UnusualFunctionEntry[];
  forces?: UnusualFunctionEntry[];
  constraints?: UnusualFunctionEntry[];
}

function normalizeParams(params: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(params)) out[k.trim().toLowerCase().replace(/\s+/g, '_')] = v;
  return out;
}

// PCF function names vary in case and spacing between files.
function normalizeFunctionName(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]/g, '');
}
const normName = normalizeFunctionName;

function boolOr(v: unknown, def: boolean): boolean {
  if (typeof v === 'boolean') return v;
  if (typeof v === 'number') return v !== 0;
  return def;
}

type Vec3Tuple = [number, number, number];

function arrOr3(v: unknown, def: Vec3Tuple): Vec3Tuple {
  if (Array.isArray(v) && v.length >= 3 && v.every((n) => typeof n === 'number')) {
    return [v[0], v[1], v[2]];
  }
  return def;
}

// Source world vectors are Z-up; the scene is Y-up.
function swizzleSourceWorld(v: Vec3Tuple): THREE.Vector3 {
  return new THREE.Vector3(v[0], v[2], v[1]);
}

// Attribute ids from particles.h.
export const FIELD = {
  XYZ: 0,
  LIFE_DURATION: 1,
  PREV_XYZ: 2,
  RADIUS: 3,
  ROTATION: 4,
  ROTATION_SPEED: 5,
  TINT_RGB: 6,
  ALPHA: 7,
  CREATION_TIME: 8,
  SEQUENCE_NUMBER: 9,
  TRAIL_LENGTH: 10,
  YAW: 12,
  ALPHA2: 16,
} as const;

// Null when all are zero: full strength, always running.
export interface OperatorFade {
  startIn: number;
  endIn: number;
  startOut: number;
  endOut: number;
  oscillate: number;
}

function parseOperatorFade(p: Record<string, unknown>): OperatorFade | null {
  const fade: OperatorFade = {
    startIn: numOr(p.operator_start_fadein, 0),
    endIn: numOr(p.operator_end_fadein, 0),
    startOut: numOr(p.operator_start_fadeout, 0),
    endOut: numOr(p.operator_end_fadeout, 0),
    oscillate: numOr(p.operator_fade_oscillate, 0),
  };
  const any = fade.startIn !== 0 || fade.endIn !== 0 || fade.startOut !== 0 || fade.endOut !== 0 || fade.oscillate !== 0;
  return any ? fade : null;
}

interface SphereInit {
  cp: number;
  distMin: number;
  distMax: number;
  bias: Vec3Tuple;
  biasAbs: Vec3Tuple;
  localBias: boolean;
  speedMin: number;
  speedMax: number;
  speedExp: number;
  localSpeedMin: Vec3Tuple | null;
  localSpeedMax: Vec3Tuple | null;
}

type RangeConfig = { min: number; max: number; exp: number };

export interface PathConfig {
  startCp: number;
  endCp: number;
  maxDistance: number;
  bulge: number;
  bulgeControl: number;
  midPoint: number;
}

interface DistanceRemapConfig {
  cp: number;
  distMin: number;
  distMax: number;
  outField: number;
  outMin: number;
  outMax: number;
  scalarOfInitial: boolean;
  onlyActiveWithin: boolean;
}

export type ParsedInit =
  | { kind: 'sphere'; sphere: SphereInit }
  | { kind: 'velocityRandom'; sphere: SphereInit }
  | { kind: 'offset'; offset: { cp: number; min: Vec3Tuple; max: Vec3Tuple; local: boolean } }
  | { kind: 'warp'; warp: { cp: number; min: Vec3Tuple; max: Vec3Tuple; reverse: boolean; startTime: number; transitionTime: number } }
  | { kind: 'positionModel'; positionModel: { cp: number; bboxScale: number; tries: number; bias: Vec3Tuple } }
  | { kind: 'lifetime'; range: RangeConfig }
  | { kind: 'alpha'; range: RangeConfig }
  | { kind: 'radius'; range: RangeConfig }
  | { kind: 'trailLength'; range: RangeConfig }
  | { kind: 'colorRandom'; colors: { c1: THREE.Color; c2: THREE.Color } }
  | { kind: 'rotationRandom'; rotation: { initial: number; offMin: number; offMax: number; exp: number } }
  | { kind: 'rotationSpeed'; rotationSpeed: { constant: number; min: number; max: number; exp: number; flip: boolean } }
  | { kind: 'yawFlip'; flipPercent: number }
  | { kind: 'remapScalar'; remap: { inField: number; outField: number; inMin: number; inMax: number; outMin: number; outMax: number; scalar: boolean; activeRange: boolean } }
  | {
    kind: 'velocityNoise';
    noise: {
      min: Vec3Tuple; max: Vec3Tuple; local: boolean; cp: number;
      timeScale: number; timeOffset: number; spatialScale: number; spatialOffset: Vec3Tuple;
      abs: boolean[]; invertAbs: boolean[];
    };
  }
  | { kind: 'velocityInherit'; inherit: { cp: number; scale: number } }
  | { kind: 'sequence'; sequenceRange: { min: number; max: number } }
  | { kind: 'fromParent'; fromParent: { velocityScale: number; random: boolean } }
  | { kind: 'box'; box: { cp: number; min: Vec3Tuple; max: Vec3Tuple } }
  | { kind: 'pathRandom'; path: PathConfig }
  | { kind: 'pathSequential'; path: PathConfig; sequential: { count: number; loop: boolean; cpPairs: boolean } }
  | { kind: 'remapScalarToVector'; remapVector: { inField: number; inMin: number; inMax: number; outField: number; outMin: Vec3Tuple; outMax: Vec3Tuple; cp: number; local: boolean } }
  | { kind: 'lifetimeFromSequence'; fps: number }
  | { kind: 'remapCpToScalar'; remapCp: { cp: number; component: number; inMin: number; inMax: number; outField: number; outMin: number; outMax: number; scalarOfInitial: boolean } }
  | { kind: 'remapCpToVector'; remapCpVector: { cp: number; inMin: Vec3Tuple; inMax: Vec3Tuple; outField: number; outMin: Vec3Tuple; outMax: Vec3Tuple; scalarOfInitial: boolean } }
  | { kind: 'remapNoiseToScalar'; noiseRemap: { timeScale: number; timeOffset: number; spatialScale: number; spatialOffset: Vec3Tuple; abs: boolean; invertAbs: boolean; outField: number; outMin: number; outMax: number } }
  | { kind: 'remapInitialDistance'; distance: DistanceRemapConfig };

export type ParsedConstraint = (
  | {
    kind: 'pathBetweenCps';
    path: {
      startCp: number;
      endCp: number;
      travelTime: number;
      minDistance: number;
      maxDistance: number;
      maxDistanceMiddle: number;
      maxDistanceEnd: number;
      midPointPosition: number;
    };
  }
  | { kind: 'distanceToCp'; distance: { cp: number; min: number; max: number; offset: Vec3Tuple } }
  | { kind: 'collision'; collision: { bounce: number; slide: number; kill: boolean; radiusScale: number } }
  | { kind: 'plane'; plane: { cp: number; point: Vec3Tuple; normal: Vec3Tuple; globalOrigin: boolean; globalNormal: boolean } }
) & { opFade: OperatorFade | null };

type FadeConfig = { min: number; max: number; proportional: boolean; ease: boolean };

export interface OscillateScalarConfig {
  field: number;
  rateMin: number;
  rateMax: number;
  freqMin: number;
  freqMax: number;
  multiplier: number;
  startPhase: number;
  proportional: boolean;
  windowProportional: boolean;
  startMin: number;
  startMax: number;
  endMin: number;
  endMax: number;
}

type ParsedOpBody =
  | { kind: 'movement'; movement: { gravity: THREE.Vector3; drag: number } }
  | { kind: 'lifespanDecay' }
  | { kind: 'fadeAndKill'; fadeAndKill: { startFadeIn: number; endFadeIn: number; startFadeOut: number; endFadeOut: number; startAlphaFactor: number; endAlphaFactor: number } }
  | { kind: 'fadeIn'; fade: FadeConfig }
  | { kind: 'fadeOut'; fade: FadeConfig }
  | { kind: 'radiusScale'; radiusScale: { start: number; end: number; startTime: number; endTime: number; bias: number; ease: boolean } }
  | { kind: 'colorFade'; colorFade: { color: THREE.Color; start: number; end: number; ease: boolean } }
  | { kind: 'spin'; spin: { rate: number; stopTime: number; rateMin: number } }
  | { kind: 'spinYaw'; spin: { rate: number; stopTime: number; rateMin: number } }
  | { kind: 'rotationBasic' }
  // cp -1 orients by the velocity, else by the direction from that control point.
  | { kind: 'orient2d'; orient: { cp: number; offsetDeg: number; spinStrength: number } }
  | { kind: 'cullModel'; cullModel: { cp: number; outside: boolean; boundingBox: boolean } }
  | { kind: 'lock'; lock: { cp: number; startMin: number; startMax: number; endMin: number; endMax: number; lockRot: boolean } }
  | { kind: 'lockToBone'; lockBone: { cp: number; fadeStart: number; fadeEnd: number } }
  | { kind: 'rotAxis'; rotAxis: { axis: Vec3Tuple; rate: number; cp: number; local: boolean } }
  | { kind: 'oscillate'; oscillate: { field: number; rateMin: Vec3Tuple; rateMax: Vec3Tuple; freqMin: Vec3Tuple; freqMax: Vec3Tuple; multiplier: number; startPhase: number } }
  | { kind: 'oscillateScalar'; oscillateScalar: OscillateScalarConfig }
  | { kind: 'maxVelocity'; maxVelocity: number }
  | { kind: 'remapDistanceScalar'; distance: DistanceRemapConfig }
  | { kind: 'remapCpDistance'; distance: DistanceRemapConfig & { endCp: number } }
  | { kind: 'remapScalarOp'; remap: { inField: number; inMin: number; inMax: number; outField: number; outMin: number; outMax: number } }
  | { kind: 'noiseScalar'; noise: { outField: number; outMin: number; outMax: number; scale: number } }
  | { kind: 'remapDistanceVector'; distanceVector: { cp: number; distMin: number; distMax: number; outField: number; outMin: Vec3Tuple; outMax: Vec3Tuple; onlyActiveWithin: boolean } }
  | { kind: 'cullPlane'; plane: { cp: number; offset: number; normal: Vec3Tuple } }
  | { kind: 'matchVelocities'; match: { dirStrength: number; speedStrength: number } }
  | { kind: 'dampenToCp'; dampen: { cp: number; range: number; scale: number } }
  | { kind: 'maintainPath'; maintainPath: { startCp: number; endCp: number; count: number; cohesion: number } }
  // Run after the particle loop, feeding children.
  | { kind: 'setChildCps'; setChildCps: { firstCp: number; count: number; firstParticle: number; orientation: boolean } }
  | { kind: 'setCpPositions'; setCpPositions: { entries: Array<{ cp: number; location: Vec3Tuple }>; worldSpace: boolean; offsetFromCp: number } }
  | { kind: 'setCpToPlayer'; player: { cp: number; offset: Vec3Tuple } }
  | { kind: 'cpSpeedToCp'; cpSpeed: { inCp: number; outCp: number; component: number; inMin: number; inMax: number; outMin: number; outMax: number } }
  | { kind: 'cpToCenter'; center: { cp: number; offset: Vec3Tuple } };

export type ParsedOp = ParsedOpBody & { opFade: OperatorFade | null };

export type ParsedForce = (
  | { kind: 'randomForce'; min: Vec3Tuple; max: Vec3Tuple }
  | { kind: 'pull'; cp: number; amount: number; falloff: number }
  | { kind: 'twist'; cp: number; axis: Vec3Tuple; amount: number; local: boolean }
) & { opFade: OperatorFade | null };

export interface EmitterConfig {
  mode: 'continuous' | 'instant' | 'noise';
  rate: number;
  duration: number;
  startTime: number;
  count: number;
  noise: { min: number; max: number; timeScale: number; timeOffset: number; abs: boolean; invertAbs: boolean } | null;
}

export interface SpriteRendererConfig {
  kind: 'sprites';
  animationRate: number;
  fitLifetime: boolean;
  rateAsFps: boolean;
  velocityRotate: { forwardAngleDeg: number } | null;
  orientation: { type: 0 | 1 | 2 | 3; cp: number };
}

export interface TrailRendererConfig {
  kind: 'trail';
  animationRate: number;
  lengthFadeIn: number;
  minLength: number;
  maxLength: number;
}

export interface RopeRendererConfig {
  kind: 'rope';
  scrollRate: number;
  texelSize: number;
  subdivisions: number;
}

export type ParsedRenderer = SpriteRendererConfig | TrailRendererConfig | RopeRendererConfig;

function pathConfig(p: Record<string, unknown>): PathConfig {
  return {
    startCp: numOr(p.start_control_point_number, 0),
    endCp: numOr(p.end_control_point_number, 0),
    maxDistance: numOr(p.maximum_distance, 0),
    bulge: numOr(p.bulge, 0),
    bulgeControl: numOr(p['bulge_control_0=random_1=orientation_of_start_pnt_2=orientation_of_end_point'], 0),
    midPoint: numOr(p.mid_point_position, 0.5),
  };
}

function distanceRemapConfig(p: Record<string, unknown>): DistanceRemapConfig {
  return {
    cp: numOr(p.control_point, 0),
    distMin: numOr(p.distance_minimum, 0),
    distMax: numOr(p.distance_maximum, 128),
    outField: numOr(p.output_field, FIELD.RADIUS),
    outMin: numOr(p.output_minimum, 0),
    outMax: numOr(p.output_maximum, 1),
    scalarOfInitial: boolOr(p.output_is_scalar_of_initial_random_range, false),
    onlyActiveWithin: boolOr(p.only_active_within_specified_distance, false),
  };
}

export function parseInitializers(list: UnusualFunctionEntry[]): ParsedInit[] {
  const out: ParsedInit[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    switch (normName(entry.functionName)) {
      case 'positionwithinsphererandom':
        out.push({
          kind: 'sphere',
          sphere: {
            cp: numOr(p.control_point_number, 0),
            distMin: numOr(p.distance_min, 0),
            distMax: numOr(p.distance_max, numOr(p.distance_min, 0)),
            bias: arrOr3(p.distance_bias, [1, 1, 1]),
            biasAbs: arrOr3(p.distance_bias_absolute_value, [0, 0, 0]),
            localBias: boolOr(p.bias_in_local_system, false),
            speedMin: numOr(p.speed_min, 0),
            speedMax: numOr(p.speed_max, numOr(p.speed_min, 0)),
            speedExp: numOr(p.speed_random_exponent, 1),
            localSpeedMin: Array.isArray(p.speed_in_local_coordinate_system_min)
              ? arrOr3(p.speed_in_local_coordinate_system_min, [0, 0, 0]) : null,
            localSpeedMax: Array.isArray(p.speed_in_local_coordinate_system_max)
              ? arrOr3(p.speed_in_local_coordinate_system_max, [0, 0, 0]) : null,
          },
        });
        break;
      case 'positionmodifyoffsetrandom':
        out.push({
          kind: 'offset',
          offset: {
            cp: numOr(p.control_point_number, 0),
            min: arrOr3(p.offset_min, [0, 0, 0]),
            max: arrOr3(p.offset_max, [0, 0, 0]),
            local: boolOr(p['offset_in_local_space_0/1'], false),
          },
        });
        break;
      case 'positionmodifywarprandom':
        out.push({
          kind: 'warp',
          warp: {
            cp: numOr(p.control_point_number, 0),
            min: arrOr3(p.warp_min, [1, 1, 1]),
            max: arrOr3(p.warp_max, [1, 1, 1]),
            reverse: boolOr(p['reverse_warp_(0/1)'], false),
            startTime: numOr(p.warp_transition_start_time, 0),
            transitionTime: numOr(p['warp_transition_time_(treats_min/max_as_start/end_sizes)'], 0),
          },
        });
        break;
      case 'positiononmodelrandom':
        out.push({
          kind: 'positionModel',
          positionModel: {
            cp: numOr(p.control_point_number, 0),
            bboxScale: numOr(p.hitbox_scale, 1),
            tries: numOr(p.force_to_be_inside_model, 0),
            bias: arrOr3(p.direction_bias, [0, 0, 0]),
          },
        });
        break;
      case 'positionfromparentparticles':
        out.push({
          kind: 'fromParent',
          fromParent: {
            velocityScale: numOr(p.inherited_velocity_scale, 0),
            random: boolOr(p.random_parent_particle_distribution, false),
          },
        });
        break;
      case 'positionwithinboxrandom':
        out.push({
          kind: 'box',
          box: { cp: numOr(p.control_point_number, 0), min: arrOr3(p.min, [0, 0, 0]), max: arrOr3(p.max, [0, 0, 0]) },
        });
        break;
      case 'positionalongpathrandom':
        out.push({ kind: 'pathRandom', path: pathConfig(p) });
        break;
      case 'positionalongpathsequential':
        out.push({
          kind: 'pathSequential',
          path: pathConfig(p),
          sequential: {
            count: Math.max(1, Math.round(numOr(p.particles_to_map_from_start_to_end, 100))),
            loop: boolOr(p['restart_behavior_(0_=_bounce,_1_=_loop_)'], true),
            cpPairs: boolOr(p.use_sequential_cp_pairs_between_start_and_end_point, false),
          },
        });
        break;
      case 'lifetimerandom':
        out.push({ kind: 'lifetime', range: { min: numOr(p.lifetime_min, 1), max: numOr(p.lifetime_max, numOr(p.lifetime_min, 1)), exp: numOr(p.lifetime_random_exponent, 1) } });
        break;
      case 'lifetimefromsequence':
        out.push({ kind: 'lifetimeFromSequence', fps: numOr(p.frames_per_second, 30) });
        break;
      case 'alpharandom':
        out.push({ kind: 'alpha', range: { min: numOr(p.alpha_min, 255), max: numOr(p.alpha_max, 255), exp: numOr(p.alpha_random_exponent, 1) } });
        break;
      case 'radiusrandom':
        out.push({ kind: 'radius', range: { min: numOr(p.radius_min, 1), max: numOr(p.radius_max, numOr(p.radius_min, 1)), exp: numOr(p.radius_random_exponent, 1) } });
        break;
      case 'traillengthrandom':
        out.push({ kind: 'trailLength', range: { min: numOr(p.length_min, 0.1), max: numOr(p.length_max, numOr(p.length_min, 0.1)), exp: numOr(p.length_random_exponent, 1) } });
        break;
      case 'colorrandom': {
        const c1 = colorFromArray(p.color1);
        const c2 = colorFromArray(p.color2);
        if (c1 && c2) out.push({ kind: 'colorRandom', colors: { c1, c2 } });
        break;
      }
      case 'rotationrandom':
        out.push({ kind: 'rotationRandom', rotation: { initial: numOr(p.rotation_initial, 0), offMin: numOr(p.rotation_offset_min, 0), offMax: numOr(p.rotation_offset_max, 0), exp: numOr(p.rotation_random_exponent, 1) } });
        break;
      case 'rotationspeedrandom':
        out.push({
          kind: 'rotationSpeed',
          rotationSpeed: {
            constant: numOr(p.rotation_speed_constant, 0),
            min: numOr(p.rotation_speed_random_min, 0),
            max: numOr(p.rotation_speed_random_max, 360),
            exp: numOr(p.rotation_speed_random_exponent, 1),
            flip: boolOr(p.randomly_flip_direction, true),
          },
        });
        break;
      case 'rotationyawrandom':
        // YAW only affects oriented sprites; screen-aligned points ignore it.
        break;
      case 'rotationyawfliprandom':
        out.push({ kind: 'yawFlip', flipPercent: numOr(p.flip_percentage, 0.5) });
        break;
      case 'sequencerandom':
        out.push({
          kind: 'sequence',
          sequenceRange: { min: numOr(p.sequence_min, 0), max: numOr(p.sequence_max, numOr(p.sequence_min, 0)) },
        });
        break;
      case 'remapinitialscalar':
        out.push({
          kind: 'remapScalar',
          remap: {
            inField: numOr(p.input_field, FIELD.CREATION_TIME),
            outField: numOr(p.output_field, FIELD.RADIUS),
            inMin: numOr(p.input_minimum, 0),
            inMax: numOr(p.input_maximum, 1),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
            scalar: boolOr(p.output_is_scalar_of_initial_random_range, false),
            activeRange: boolOr(p.only_active_within_specified_input_range, false),
          },
        });
        break;
      case 'remapscalartovector':
        out.push({
          kind: 'remapScalarToVector',
          remapVector: {
            inField: numOr(p.input_field, FIELD.CREATION_TIME),
            inMin: numOr(p.input_minimum, 0),
            inMax: numOr(p.input_maximum, 1),
            outField: numOr(p.output_field, FIELD.XYZ),
            outMin: arrOr3(p.output_minimum, [0, 0, 0]),
            outMax: arrOr3(p.output_maximum, [1, 1, 1]),
            cp: numOr(p.control_point_number, 0),
            local: boolOr(p.use_local_system, true),
          },
        });
        break;
      case 'remapcontrolpointtoscalar':
        out.push({
          kind: 'remapCpToScalar',
          remapCp: {
            cp: numOr(p.input_control_point_number, 0),
            component: Math.max(0, Math.min(2, Math.round(numOr(p['input_field_0-2_x/y/z'], 0)))),
            inMin: numOr(p.input_minimum, 0),
            inMax: numOr(p.input_maximum, 1),
            outField: numOr(p.output_field, FIELD.RADIUS),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
            scalarOfInitial: boolOr(p.output_is_scalar_of_initial_random_range, false),
          },
        });
        break;
      case 'remapcontrolpointtovector':
        out.push({
          kind: 'remapCpToVector',
          remapCpVector: {
            cp: numOr(p.input_control_point_number, 0),
            inMin: arrOr3(p.input_minimum, [0, 0, 0]),
            inMax: arrOr3(p.input_maximum, [1, 1, 1]),
            outField: numOr(p.output_field, FIELD.TINT_RGB),
            outMin: arrOr3(p.output_minimum, [0, 0, 0]),
            outMax: arrOr3(p.output_maximum, [1, 1, 1]),
            scalarOfInitial: boolOr(p.output_is_scalar_of_initial_random_range, false),
          },
        });
        break;
      case 'remapnoisetoscalar':
        out.push({
          kind: 'remapNoiseToScalar',
          noiseRemap: {
            timeScale: numOr(p.time_noise_coordinate_scale, 1),
            timeOffset: numOr(p.time_coordinate_offset, 0),
            spatialScale: numOr(p.spatial_noise_coordinate_scale, 0.001),
            spatialOffset: arrOr3(p.spatial_coordinate_offset, [0, 0, 0]),
            abs: boolOr(p.absolute_value, false),
            invertAbs: boolOr(p.invert_absolute_value, false),
            outField: numOr(p.output_field, FIELD.RADIUS),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
          },
        });
        break;
      case 'remapinitialdistancetocontrolpointtoscalar':
        out.push({ kind: 'remapInitialDistance', distance: distanceRemapConfig(p) });
        break;
      case 'velocitynoise':
        out.push({
          kind: 'velocityNoise',
          noise: {
            min: arrOr3(p.output_minimum, [0, 0, 0]),
            max: arrOr3(p.output_maximum, [0, 0, 0]),
            local: boolOr(p['apply_velocity_in_local_space_(0/1)'], false),
            cp: numOr(p.control_point_number, 0),
            timeScale: numOr(p.time_noise_coordinate_scale, 1),
            timeOffset: numOr(p.time_coordinate_offset, 0),
            spatialScale: numOr(p.spatial_noise_coordinate_scale, 0.01),
            spatialOffset: arrOr3(p.spatial_coordinate_offset, [0, 0, 0]),
            abs: arrOr3(p.absolute_value, [0, 0, 0]).map((v) => v !== 0),
            invertAbs: arrOr3(p.invert_abs_value, [0, 0, 0]).map((v) => v !== 0),
          },
        });
        break;
      case 'velocityinheritfromcontrolpoint':
        out.push({ kind: 'velocityInherit', inherit: { cp: numOr(p.control_point_number, 0), scale: numOr(p.velocity_scale, 1) } });
        break;
      case 'velocityrandom':
        out.push({
          kind: 'velocityRandom',
          sphere: {
            cp: numOr(p.control_point_number, 0),
            distMin: 0, distMax: 0, bias: [1, 1, 1], biasAbs: [0, 0, 0], localBias: false,
            speedMin: numOr(p.random_speed_min, 0),
            speedMax: numOr(p.random_speed_max, numOr(p.random_speed_min, 0)),
            speedExp: 1,
            localSpeedMin: Array.isArray(p.speed_in_local_coordinate_system_min)
              ? arrOr3(p.speed_in_local_coordinate_system_min, [0, 0, 0]) : null,
            localSpeedMax: Array.isArray(p.speed_in_local_coordinate_system_max)
              ? arrOr3(p.speed_in_local_coordinate_system_max, [0, 0, 0]) : null,
          },
        });
        break;
      default:
        break;
    }
  }
  return offsetsAfterPositions(out);
}

const POSITION_SETTERS = new Set<ParsedInit['kind']>(['sphere', 'box', 'positionModel', 'fromParent', 'pathRandom', 'pathSequential']);

// Offsets move to just after the last position setter, wherever the def lists them.
function offsetsAfterPositions(inits: ParsedInit[]): ParsedInit[] {
  let lastSetter = -1;
  inits.forEach((init, index) => { if (POSITION_SETTERS.has(init.kind)) lastSetter = index; });
  const late = inits.filter((init, index) => init.kind === 'offset' && index < lastSetter);
  if (late.length === 0) return inits;
  const rest = inits.filter((init) => !late.includes(init));
  const insertAt = rest.indexOf(inits[lastSetter]) + 1;
  rest.splice(insertAt, 0, ...late);
  return rest;
}

export function parseOperators(list: UnusualFunctionEntry[]): ParsedOp[] {
  const out: ParsedOp[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    const fade = parseOperatorFade(p);
    const push = (body: ParsedOpBody) => out.push({ ...body, opFade: fade });
    switch (normName(entry.functionName)) {
      case 'movementbasic': {
        const g = arrOr3(p.gravity, [0, 0, 0]);
        push({ kind: 'movement', movement: { gravity: swizzleSourceWorld(g), drag: numOr(p.drag, 0) } });
        break;
      }
      case 'lifespandecay':
        push({ kind: 'lifespanDecay' });
        break;
      case 'alphafadeanddecay':
      case 'fadeandkill':
        // Death ignores the fade-out window, so fade-outs authored above 1 never fire.
        push({
          kind: 'fadeAndKill',
          fadeAndKill: {
            startFadeIn: numOr(p.start_fade_in_time, 0),
            endFadeIn: numOr(p.end_fade_in_time, 0.5),
            startFadeOut: numOr(p.start_fade_out_time, 0.5),
            endFadeOut: numOr(p.end_fade_out_time, 1),
            startAlphaFactor: numOr(p.start_alpha, 1),
            endAlphaFactor: numOr(p.end_alpha, 0),
          },
        });
        break;
      case 'alphafadeinrandom':
        push({
          kind: 'fadeIn',
          fade: {
            min: numOr(p.fade_in_time_min, 0),
            max: numOr(p.fade_in_time_max, numOr(p.fade_in_time_min, 0)),
            proportional: boolOr(p['proportional_0/1'], true),
            ease: false,
          },
        });
        break;
      case 'alphafadeoutrandom':
        push({
          kind: 'fadeOut',
          fade: {
            min: numOr(p.fade_out_time_min, 0),
            max: numOr(p.fade_out_time_max, numOr(p.fade_out_time_min, 0)),
            proportional: boolOr(p['proportional_0/1'], true),
            ease: boolOr(p.ease_in_and_out, false),
          },
        });
        break;
      case 'radiusscale':
        push({
          kind: 'radiusScale',
          radiusScale: {
            start: numOr(p.radius_start_scale, 1),
            end: numOr(p.radius_end_scale, 1),
            startTime: numOr(p.start_time, 0),
            endTime: numOr(p.end_time, 1),
            bias: numOr(p.scale_bias, 0.5),
            ease: boolOr(p.ease_in_and_out, false),
          },
        });
        break;
      case 'colorfade': {
        const c = colorFromArray(p.color_fade);
        if (c) {
          push({
            kind: 'colorFade',
            colorFade: { color: c, start: numOr(p.fade_start_time, 0), end: numOr(p.fade_end_time, 1), ease: boolOr(p.ease_in_and_out, false) },
          });
        }
        break;
      }
      case 'rotationspinroll':
        push({ kind: 'spin', spin: { rate: numOr(p.spin_rate_degrees, 0), stopTime: numOr(p.spin_stop_time, 0), rateMin: numOr(p.spin_rate_min, 0) } });
        break;
      case 'rotationspinyaw':
        push({ kind: 'spinYaw', spin: { rate: numOr(p.yaw_rate_degrees, 0), stopTime: numOr(p.yaw_stop_time, 0), rateMin: numOr(p.yaw_rate_min, 0) } });
        break;
      case 'rotationbasic':
        push({ kind: 'rotationBasic' });
        break;
      case 'rotationorientto2ddirection':
        push({ kind: 'orient2d', orient: { cp: -1, offsetDeg: numOr(p.rotation_offset, 0), spinStrength: numOr(p.spin_strength, 1) } });
        break;
      case 'rotationorientrelativetocp':
        push({
          kind: 'orient2d',
          orient: { cp: numOr(p.control_point, 0), offsetDeg: numOr(p.rotation_offset, 0), spinStrength: numOr(p.spin_strength, 1) },
        });
        break;
      case 'cullrelativetomodel':
        push({
          kind: 'cullModel',
          cullModel: {
            cp: numOr(p.control_point_number, 0),
            outside: boolOr(p.cull_outside_instead_of_inside, false),
            boundingBox: boolOr(p.use_only_bounding_box, false),
          },
        });
        break;
      case 'movementlocktocontrolpoint':
        push({
          kind: 'lock',
          lock: {
            cp: numOr(p.control_point_number, 0),
            startMin: numOr(p.start_fadeout_min, 1),
            startMax: numOr(p.start_fadeout_max, numOr(p.start_fadeout_min, 1)),
            endMin: numOr(p.end_fadeout_min, 1),
            endMax: numOr(p.end_fadeout_max, numOr(p.end_fadeout_min, 1)),
            lockRot: boolOr(p.lock_rotation, false),
          },
        });
        break;
      case 'movementlocktobone':
        push({
          kind: 'lockToBone',
          lockBone: {
            cp: numOr(p.control_point_number, 0),
            fadeStart: numOr(p.lifetime_fade_start, 0),
            fadeEnd: numOr(p.lifetime_fade_end, 0),
          },
        });
        break;
      case 'movementrotateparticlearoundaxis':
        push({
          kind: 'rotAxis',
          rotAxis: {
            axis: arrOr3(p.rotation_axis, [0, 0, 1]),
            rate: numOr(p.rotation_rate, 0),
            cp: numOr(p.control_point, 0),
            local: boolOr(p.use_local_space, false),
          },
        });
        break;
      case 'oscillatevector':
        push({
          kind: 'oscillate',
          oscillate: {
            field: numOr(p.oscillation_field, 0),
            rateMin: arrOr3(p.oscillation_rate_min, [0, 0, 0]),
            rateMax: arrOr3(p.oscillation_rate_max, [0, 0, 0]),
            freqMin: arrOr3(p.oscillation_frequency_min, [1, 1, 1]),
            freqMax: arrOr3(p.oscillation_frequency_max, [1, 1, 1]),
            multiplier: numOr(p.oscillation_multiplier, 1),
            startPhase: numOr(p.oscillation_start_phase, 0),
          },
        });
        break;
      case 'oscillatescalar':
        push({
          kind: 'oscillateScalar',
          oscillateScalar: {
            field: numOr(p.oscillation_field, FIELD.ALPHA),
            rateMin: numOr(p.oscillation_rate_min, 0),
            rateMax: numOr(p.oscillation_rate_max, 0),
            freqMin: numOr(p.oscillation_frequency_min, 1),
            freqMax: numOr(p.oscillation_frequency_max, 1),
            multiplier: numOr(p.oscillation_multiplier, 2),
            startPhase: numOr(p.oscillation_start_phase, 0.5),
            proportional: boolOr(p['proportional_0/1'], true),
            windowProportional: boolOr(p['start/end_proportional'], true),
            startMin: numOr(p.start_time_min, 0),
            startMax: numOr(p.start_time_max, 0),
            endMin: numOr(p.end_time_min, 1),
            endMax: numOr(p.end_time_max, 1),
          },
        });
        break;
      case 'movementmaxvelocity':
        push({ kind: 'maxVelocity', maxVelocity: numOr(p.maximum_velocity, 0) });
        break;
      case 'remapdistancetocontrolpointtoscalar':
        push({ kind: 'remapDistanceScalar', distance: distanceRemapConfig(p) });
        break;
      case 'remapdistancebetweentwocontrolpointstoscalar':
        push({
          kind: 'remapCpDistance',
          distance: {
            ...distanceRemapConfig(p),
            cp: numOr(p.starting_control_point, 0),
            endCp: numOr(p.ending_control_point, 1),
          },
        });
        break;
      case 'remapscalar':
        push({
          kind: 'remapScalarOp',
          remap: {
            inField: numOr(p.input_field, FIELD.ALPHA),
            inMin: numOr(p.input_minimum, 0),
            inMax: numOr(p.input_maximum, 1),
            outField: numOr(p.output_field, FIELD.RADIUS),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
          },
        });
        break;
      case 'noisescalar':
        push({
          kind: 'noiseScalar',
          noise: {
            outField: numOr(p.output_field, FIELD.RADIUS),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
            scale: numOr(p.noise_coordinate_scale, 0.1),
          },
        });
        break;
      case 'remapdistancetocontrolpointtovector':
        push({
          kind: 'remapDistanceVector',
          distanceVector: {
            cp: numOr(p.control_point, 0),
            distMin: numOr(p.distance_minimum, 0),
            distMax: numOr(p.distance_maximum, 128),
            outField: numOr(p.output_field, FIELD.TINT_RGB),
            outMin: arrOr3(p.output_minimum, [0, 0, 0]),
            outMax: arrOr3(p.output_maximum, [1, 1, 1]),
            onlyActiveWithin: boolOr(p.only_active_within_specified_distance, false),
          },
        });
        break;
      case 'cullwhencrossingplane':
        push({
          kind: 'cullPlane',
          plane: {
            cp: numOr(p.control_point_for_point_on_plane, 0),
            offset: numOr(p.cull_plane_offset, 0),
            normal: arrOr3(p.plane_normal, [0, 0, 1]),
          },
        });
        break;
      case 'movementmatchparticlevelocities':
        push({
          kind: 'matchVelocities',
          match: {
            dirStrength: numOr(p.direction_matching_strength, 0.25),
            speedStrength: numOr(p.speed_matching_strength, 0.25),
          },
        });
        break;
      case 'movementdampenrelativetocontrolpoint':
        push({
          kind: 'dampenToCp',
          dampen: { cp: numOr(p.control_point_number, 0), range: numOr(p.falloff_range, 100), scale: numOr(p.dampen_scale, 1) },
        });
        break;
      case 'movementmaintainpositionalongpath':
        push({
          kind: 'maintainPath',
          maintainPath: {
            startCp: numOr(p.start_control_point_number, 0),
            endCp: numOr(p.end_control_point_number, 0),
            count: Math.max(1, Math.round(numOr(p.particles_to_map_from_start_to_end, 1))),
            cohesion: numOr(p.cohesion_strength, 1),
          },
        });
        break;
      case 'setchildcontrolpointsfromparticlepositions':
        push({
          kind: 'setChildCps',
          setChildCps: {
            firstCp: numOr(p.first_control_point_to_set, 0),
            count: Math.max(1, Math.round(numOr(p['#_of_control_points_to_set'], 1))),
            firstParticle: Math.max(0, Math.round(numOr(p.first_particle_to_copy, 0))),
            orientation: boolOr(p.set_cp_orientation_for_particles, false),
          },
        });
        break;
      case 'setcontrolpointpositions': {
        const entries: Array<{ cp: number; location: Vec3Tuple }> = [];
        for (const ord of ['first', 'second', 'third', 'fourth']) {
          const cp = p[`${ord}_control_point_number`];
          const loc = p[`${ord}_control_point_location`];
          if (typeof cp === 'number' && Array.isArray(loc)) {
            entries.push({ cp, location: arrOr3(loc, [0, 0, 0]) });
          }
        }
        push({
          kind: 'setCpPositions',
          setCpPositions: {
            entries,
            worldSpace: boolOr(p.set_positions_in_world_space, false),
            offsetFromCp: numOr(p.control_point_to_offset_positions_from, 0),
          },
        });
        break;
      }
      case 'setcontrolpointtoplayer':
        push({ kind: 'setCpToPlayer', player: { cp: numOr(p.control_point_number, 1), offset: arrOr3(p.control_point_offset, [0, 0, 0]) } });
        break;
      case 'setcontrolpointtoparticlescenter':
        push({ kind: 'cpToCenter', center: { cp: numOr(p.control_point_number_to_set, 1), offset: arrOr3(p.center_offset, [0, 0, 0]) } });
        break;
      case 'remapcpspeedtocp':
        push({
          kind: 'cpSpeedToCp',
          cpSpeed: {
            inCp: numOr(p.input_control_point, 0),
            outCp: numOr(p.output_control_point, 1),
            component: Math.max(0, Math.min(2, Math.round(numOr(p['output_field_0-2_x/y/z'], 0)))),
            inMin: numOr(p.input_minimum, 0),
            inMax: numOr(p.input_maximum, 1),
            outMin: numOr(p.output_minimum, 0),
            outMax: numOr(p.output_maximum, 1),
          },
        });
        break;
      default:
        break;
    }
  }
  return out;
}

export function parseForces(list: UnusualFunctionEntry[]): ParsedForce[] {
  const out: ParsedForce[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    const fade = parseOperatorFade(p);
    switch (normName(entry.functionName)) {
      case 'randomforce':
        out.push({ kind: 'randomForce', min: arrOr3(p.min_force, [0, 0, 0]), max: arrOr3(p.max_force, [0, 0, 0]), opFade: fade });
        break;
      case 'pulltowardscontrolpoint':
        out.push({ kind: 'pull', cp: numOr(p.control_point_number, 0), amount: numOr(p.amount_of_force, 0), falloff: numOr(p.falloff_power, 2), opFade: fade });
        break;
      case 'twistaroundaxis':
        out.push({
          kind: 'twist',
          cp: numOr(p.control_point_number, 0),
          axis: arrOr3(p.twist_axis, [0, 0, 1]),
          amount: numOr(p.amount_of_force, 0),
          local: boolOr(p['object_local_space_axis_0/1'], false),
          opFade: fade,
        });
        break;
      default:
        break;
    }
  }
  return out;
}

// Unrecognized constraints are ignored, as unrecognized operators are.
export function parseConstraints(list: UnusualFunctionEntry[]): ParsedConstraint[] {
  const out: ParsedConstraint[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    const fade = parseOperatorFade(p);
    switch (normName(entry.functionName)) {
      case 'constraindistancetopathbetweentwocontrolpoints':
        out.push({
          kind: 'pathBetweenCps',
          path: {
            startCp: numOr(p.start_control_point_number, 0),
            endCp: numOr(p.end_control_point_number, 0),
            travelTime: Math.max(1e-4, numOr(p.travel_time, 1)),
            minDistance: numOr(p.minimum_distance, 0),
            maxDistance: numOr(p.maximum_distance, 100),
            maxDistanceMiddle: numOr(p.maximum_distance_middle, -1),
            maxDistanceEnd: numOr(p.maximum_distance_end, -1),
            midPointPosition: numOr(p.mid_point_position, 0.5),
          },
          opFade: fade,
        });
        break;
      case 'constraindistancetocontrolpoint':
        out.push({
          kind: 'distanceToCp',
          distance: {
            cp: numOr(p.control_point_number, 0),
            min: numOr(p.minimum_distance, 0),
            max: numOr(p.maximum_distance, 100),
            offset: arrOr3(p.offset_of_center, [0, 0, 0]),
          },
          opFade: fade,
        });
        break;
      case 'collisionviatraces':
        out.push({
          kind: 'collision',
          collision: {
            bounce: numOr(p.amount_of_bounce, 0),
            slide: numOr(p.amount_of_slide, 0),
            kill: boolOr(p.kill_particle_on_collision, false),
            radiusScale: numOr(p.radius_scale, 1),
          },
          opFade: fade,
        });
        break;
      case 'preventpassingthroughaplane':
        out.push({
          kind: 'plane',
          plane: {
            cp: numOr(p.control_point_number, 0),
            point: arrOr3(p.plane_point, [0, 0, 0]),
            normal: arrOr3(p.plane_normal, [0, 0, 1]),
            globalOrigin: boolOr(p.global_origin, false),
            globalNormal: boolOr(p.global_normal, false),
          },
          opFade: fade,
        });
        break;
      default:
        break;
    }
  }
  return out;
}

export function parseEmitters(list: UnusualFunctionEntry[]): EmitterConfig[] {
  const out: EmitterConfig[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    const name = normName(entry.functionName);
    if (name === 'emitcontinuously') {
      out.push({
        mode: 'continuous',
        rate: Math.max(0, numOr(p.emission_rate, 0)),
        duration: numOr(p.emission_duration, 0),
        startTime: numOr(p.emission_start_time, 0),
        count: 0,
        noise: null,
      });
    } else if (name === 'emitinstantaneously') {
      out.push({
        mode: 'instant',
        rate: 0,
        duration: 0,
        startTime: numOr(p.emission_start_time, 0),
        count: Math.max(0, Math.round(numOr(p.num_to_emit, 0))),
        noise: null,
      });
    } else if (name === 'emitnoise') {
      out.push({
        mode: 'noise',
        rate: 0,
        duration: numOr(p.emission_duration, 0),
        startTime: numOr(p.emission_start_time, 0),
        count: 0,
        noise: {
          min: numOr(p.emission_minimum, 0),
          max: numOr(p.emission_maximum, 100),
          timeScale: numOr(p.time_noise_coordinate_scale, 0.1),
          timeOffset: numOr(p.time_coordinate_offset, 0),
          abs: boolOr(p.absolute_value, false),
          invertAbs: boolOr(p.invert_absolute_value, false),
        },
      });
    }
  }
  return out;
}

// Unknown orientation types (a few defs carry -1) draw camera-facing.
function orientationType(value: number): SpriteRendererConfig['orientation']['type'] {
  return value === 1 || value === 2 || value === 3 ? value : 0;
}

// render_screen_velocity_rotate draws nothing itself; it folds into the sprite renderer.
export function parseRenderers(list: UnusualFunctionEntry[]): ParsedRenderer[] {
  let velocityRotate: SpriteRendererConfig['velocityRotate'] = null;
  for (const entry of list) {
    if (normName(entry.functionName) === 'renderscreenvelocityrotate') {
      velocityRotate = { forwardAngleDeg: numOr(normalizeParams(entry.params).forward_angle, -90) };
    }
  }
  const out: ParsedRenderer[] = [];
  for (const entry of list) {
    const p = normalizeParams(entry.params);
    switch (normName(entry.functionName)) {
      case 'renderanimatedsprites':
        out.push({
          kind: 'sprites',
          animationRate: numOr(p.animation_rate, 0.1),
          fitLifetime: boolOr(p.animation_fit_lifetime, false),
          rateAsFps: boolOr(p.use_animation_rate_as_fps, false),
          velocityRotate,
          orientation: { type: orientationType(numOr(p.orientation_type, 0)), cp: numOr(p.orientation_control_point, -1) },
        });
        break;
      case 'renderspritetrail':
        out.push({
          kind: 'trail',
          animationRate: numOr(p.animation_rate, 0.1),
          lengthFadeIn: numOr(p.length_fade_in_time, 0),
          minLength: numOr(p.min_length, 0),
          maxLength: numOr(p.max_length, 2000),
        });
        break;
      case 'renderrope':
        out.push({
          kind: 'rope',
          scrollRate: numOr(p.texture_scroll_rate, 0),
          texelSize: Math.max(1e-4, numOr(p.texel_size, 4)),
          subdivisions: Math.max(1, Math.round(numOr(p.subdivision_count, 3))),
        });
        break;
      default:
        break;
    }
  }
  if (velocityRotate && !out.some((r) => r.kind === 'sprites')) {
    out.push({ kind: 'sprites', animationRate: 0.1, fitLifetime: false, rateAsFps: false, velocityRotate, orientation: { type: 0, cp: -1 } });
  }
  return out;
}
