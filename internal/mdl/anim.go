package mdl

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Animation reading, for posing a model: bone defaults, sequences and single frames of animation.
// Layouts follow public/studio.h and the decoding public/bone_setup.cpp.

const (
	offNumLocalAnim   = 180
	offLocalAnimIndex = 184
	offNumLocalSeq    = 188
	offLocalSeqIndex  = 192
	offNumPoseParams  = 300
	offPoseParamIndex = 304
	offNumIncludes    = 336
	offIncludeIndex   = 340
	seqDescSize       = 212
	animDescSize      = 100
	poseParamSize     = 20
	autoLayerSize     = 24
	includeSize       = 8
	sectionSize       = 8
)

// Sequence and animation flags (STUDIO_DELTA, STUDIO_POST, STUDIO_OVERRIDE).
const (
	FlagDelta    = 0x4
	FlagPost     = 0x10
	FlagOverride = 0x800
)

// mstudioanim_t flags.
const (
	animRawPos  = 0x01 // Vector48
	animRawRot  = 0x02 // Quaternion48
	animAnimPos = 0x04 // compressed values
	animAnimRot = 0x08 // compressed values
	animDelta   = 0x10
	animRawRot2 = 0x20 // Quaternion64
)

const boneFixedAlignment = 0x00100000 // BONE_FIXED_ALIGNMENT

// Quat is a quaternion as Source stores it: x, y, z, w.
type Quat [4]float32

// AnimBone is a bone's default local transform (relative to its parent) and the scales its compressed
// animation values are stored with.
type AnimBone struct {
	Name               string
	Parent             int // -1 for a root bone
	Pos                [3]float32
	Quat               Quat
	Rot                [3]float32 // the default rotation as a RadianEuler
	PosScale, RotScale [3]float32
	Flags              int32
	Alignment          Quat
}

// PoseParam is one mstudioposeparamdesc_t.
type PoseParam struct {
	Name             string
	Start, End, Loop float32
}

// AutoLayer is one mstudioautolayer_t: a sequence the game plays on top of another.
type AutoLayer struct {
	Sequence               int // local sequence index
	Pose                   int // local pose parameter, for STUDIO_AL_POSE layers
	Flags                  int32
	Start, Peak, Tail, End float32
}

// Sequence is one mstudioseqdesc_t. Its animations form a GroupSize[0] x GroupSize[1] blend grid,
// x varying fastest, each blended by a pose parameter.
type Sequence struct {
	Label, Activity      string
	Flags                int32
	GroupSize            [2]int
	ParamIndex           [2]int // local pose parameter of each blend axis, -1 for none
	ParamStart, ParamEnd [2]float32
	Anims                []int     // local animation indexes
	PoseKeys             []float32 // GroupSize[0] keys of the x axis, then GroupSize[1] of the y axis
	Weights              []float32 // per local bone: bones with weight 0 are not animated
	Layers               []AutoLayer
}

// AnimDesc is one mstudioanimdesc_t.
type AnimDesc struct {
	Name      string
	Flags     int32
	NumFrames int
	at        int
}

// Animations is the animation data of one model file. The game merges it by name with the data of
// the models it Includes.
type Animations struct {
	data       []byte
	Bones      []AnimBone
	PoseParams []PoseParam
	Sequences  []Sequence
	Anims      []AnimDesc
	Includes   []string // included model paths, in order
}

// ReadAnimations reads a model's bones, sequences, animations and included models.
func ReadAnimations(mdlData []byte) (*Animations, error) {
	if err := checkStudioHeader(mdlData); err != nil {
		return nil, err
	}
	m := &buf{data: mdlData}
	a := &Animations{data: mdlData}
	vec := func(at int) [3]float32 { return [3]float32{m.f32(at), m.f32(at + 4), m.f32(at + 8)} }
	quat := func(at int) Quat { return Quat{m.f32(at), m.f32(at + 4), m.f32(at + 8), m.f32(at + 12)} }

	for i := range m.count(offNumBones, offBoneIndex, boneSize) {
		at := int(m.i32(offBoneIndex)) + i*boneSize
		a.Bones = append(a.Bones, AnimBone{
			Name:      m.name(at),
			Parent:    int(m.i32(at + 4)),
			Pos:       vec(at + 32),
			Quat:      quat(at + 44),
			Rot:       vec(at + 60),
			PosScale:  vec(at + 72),
			RotScale:  vec(at + 84),
			Alignment: quat(at + 144),
			Flags:     m.i32(at + 160),
		})
	}
	for i := range m.count(offNumPoseParams, offPoseParamIndex, poseParamSize) {
		at := int(m.i32(offPoseParamIndex)) + i*poseParamSize
		a.PoseParams = append(a.PoseParams, PoseParam{Name: m.name(at), Start: m.f32(at + 8), End: m.f32(at + 12), Loop: m.f32(at + 16)})
	}
	for i := range m.count(offNumIncludes, offIncludeIndex, includeSize) {
		a.Includes = append(a.Includes, m.str(int(m.i32(offIncludeIndex))+i*includeSize, 4))
	}
	for i := range m.count(offNumLocalAnim, offLocalAnimIndex, animDescSize) {
		at := int(m.i32(offLocalAnimIndex)) + i*animDescSize
		a.Anims = append(a.Anims, AnimDesc{Name: m.str(at, 4), Flags: m.i32(at + 12), NumFrames: int(m.i32(at + 16)), at: at})
	}
	for i := range m.count(offNumLocalSeq, offLocalSeqIndex, seqDescSize) {
		at := int(m.i32(offLocalSeqIndex)) + i*seqDescSize
		s := Sequence{
			Label:      m.str(at, 4),
			Activity:   m.str(at, 8),
			Flags:      m.i32(at + 12),
			GroupSize:  [2]int{int(m.i32(at + 68)), int(m.i32(at + 72))},
			ParamIndex: [2]int{int(m.i32(at + 76)), int(m.i32(at + 80))},
			ParamStart: [2]float32{m.f32(at + 84), m.f32(at + 88)},
			ParamEnd:   [2]float32{m.f32(at + 92), m.f32(at + 96)},
		}
		// A forward declared sequence (STUDIO_OVERRIDE) may have no blend grid at all.
		if s.GroupSize[0] > 0 && s.GroupSize[1] > 0 && s.GroupSize[0]*s.GroupSize[1] <= 1024 {
			anims := at + int(m.i32(at+60))
			for k := range s.GroupSize[0] * s.GroupSize[1] {
				s.Anims = append(s.Anims, int(m.i16(anims+2*k)))
			}
			if keys := int(m.i32(at + 160)); keys != 0 {
				for k := range s.GroupSize[0] + s.GroupSize[1] {
					s.PoseKeys = append(s.PoseKeys, m.f32(at+keys+4*k))
				}
			}
		}
		weights := at + int(m.i32(at+156))
		for k := range a.Bones {
			s.Weights = append(s.Weights, m.f32(weights+4*k))
		}
		layers := at + int(m.i32(at+152))
		for k := range max(0, min(int(m.i32(at+148)), 64)) {
			l := layers + k*autoLayerSize
			s.Layers = append(s.Layers, AutoLayer{
				Sequence: int(m.i16(l)), Pose: int(m.i16(l + 2)), Flags: m.i32(l + 4),
				Start: m.f32(l + 8), Peak: m.f32(l + 12), Tail: m.f32(l + 16), End: m.f32(l + 20),
			})
		}
		a.Sequences = append(a.Sequences, s)
	}
	if m.err != nil {
		return nil, fmt.Errorf("mdl: %w", m.err)
	}
	return a, nil
}

// Frame decodes one frame of a local animation, calling bone with the local position and rotation of
// every bone it has data for. Animation stored in .ani blocks is not supported.
func (a *Animations) Frame(anim, frame int, bone func(index int, pos [3]float32, q Quat)) error {
	if anim < 0 || anim >= len(a.Anims) {
		return fmt.Errorf("mdl: animation %d out of range", anim)
	}
	d := a.Anims[anim]
	m := &buf{data: a.data}
	frame = max(0, min(frame, d.NumFrames-1))
	block, index := int(m.i32(d.at+52)), int(m.i32(d.at+56))
	if sectionFrames := int(m.i32(d.at + 84)); sectionFrames > 0 {
		// mstudioanimdesc_t::pAnim: the last frame of a long animation is stored apart.
		section := frame / sectionFrames
		if d.NumFrames > sectionFrames && frame == d.NumFrames-1 {
			section, frame = d.NumFrames/sectionFrames+1, 0
		} else {
			frame -= section * sectionFrames
		}
		s := d.at + int(m.i32(d.at+80)) + section*sectionSize
		block, index = int(m.i32(s)), int(m.i32(s+4))
	}
	if block != 0 {
		return fmt.Errorf("mdl: animation %q is stored in block %d, outside the model", d.Name, block)
	}
	at := d.at + index
	for n := 0; n < len(a.Bones) && m.err == nil; n++ {
		b, flags := int(m.u8(at)), m.u8(at+1)
		if b >= 255 {
			break
		}
		if b < len(a.Bones) {
			pos, q := a.boneValue(m, at, frame, &a.Bones[b], flags)
			bone(b, pos, q)
		}
		next := int(m.i16(at + 2))
		if next == 0 {
			break
		}
		at += next
	}
	if m.err != nil {
		return fmt.Errorf("mdl: animation %q: %w", d.Name, m.err)
	}
	return nil
}

// boneValue decodes one mstudioanim_t at a whole frame.
func (a *Animations) boneValue(m *buf, at, frame int, def *AnimBone, flags byte) ([3]float32, Quat) {
	data := at + 4
	delta := flags&animDelta != 0

	var q Quat
	switch {
	case flags&animRawRot != 0:
		q = quat48(m.at(data, 6))
	case flags&animRawRot2 != 0:
		q = quat64(m.at(data, 8))
	case flags&animAnimRot == 0:
		if delta {
			q = Quat{0, 0, 0, 1}
		} else {
			q = def.Quat
		}
	default:
		var angle [3]float32
		for k := range 3 {
			angle[k] = animValue(m, data, k, frame, def.RotScale[k])
			if !delta {
				angle[k] += def.Rot[k]
			}
		}
		q = AngleQuaternion(angle)
		if !delta && def.Flags&boneFixedAlignment != 0 {
			q = quaternionAlign(def.Alignment, q)
		}
	}

	var pos [3]float32
	switch {
	case flags&animRawPos != 0:
		raw := data
		if flags&animRawRot != 0 {
			raw += 6
		}
		if flags&animRawRot2 != 0 {
			raw += 8
		}
		if s := m.at(raw, 6); s != nil {
			for k := range 3 {
				pos[k] = halfFloat(binary.LittleEndian.Uint16(s[2*k:]))
			}
		}
	case flags&animAnimPos == 0:
		if !delta {
			pos = def.Pos
		}
	default:
		ptr := data
		if flags&animAnimRot != 0 {
			ptr += 6 // after the rotation's mstudioanim_valueptr_t
		}
		for k := range 3 {
			pos[k] = animValue(m, ptr, k, frame, def.PosScale[k])
			if !delta {
				pos[k] += def.Pos[k]
			}
		}
	}
	return pos, q
}

// animValue decodes the run-length encoded value of axis k at a frame from the valueptr at ptr.
func animValue(m *buf, ptr, k, frame int, scale float32) float32 {
	off := int(m.i16(ptr + 2*k))
	if off <= 0 {
		return 0
	}
	at := ptr + off
	for m.err == nil {
		valid, total := int(m.u8(at)), int(m.u8(at+1))
		if total > frame {
			if valid > frame {
				return float32(m.i16(at+2*(frame+1))) * scale
			}
			return float32(m.i16(at+2*valid)) * scale // the last valid value repeats
		}
		frame -= total
		at += 2 * (valid + 1)
		if m.u8(at+1) == 0 {
			return 0 // past the end of the stream
		}
	}
	return 0
}

// AngleQuaternion converts a RadianEuler (roll, pitch, yaw about x, y and z) as mathlib does.
func AngleQuaternion(angle [3]float32) Quat {
	sr, cr := math.Sincos(float64(angle[0]) * 0.5)
	sp, cp := math.Sincos(float64(angle[1]) * 0.5)
	sy, cy := math.Sincos(float64(angle[2]) * 0.5)
	srXcp, crXsp := sr*cp, cr*sp
	crXcp, srXsp := cr*cp, sr*sp
	return Quat{
		float32(srXcp*cy - crXsp*sy),
		float32(crXsp*cy + srXcp*sy),
		float32(crXcp*sy - srXsp*cy),
		float32(crXcp*cy + srXsp*sy),
	}
}

// quaternionAlign returns q or -q, whichever is closer to p.
func quaternionAlign(p, q Quat) Quat {
	var a, b float32
	for k := range 4 {
		a += (p[k] - q[k]) * (p[k] - q[k])
		b += (p[k] + q[k]) * (p[k] + q[k])
	}
	if a > b {
		return Quat{-q[0], -q[1], -q[2], -q[3]}
	}
	return q
}

// quat48 decodes a Quaternion48: 16 bits each of x and y, 15 of z and the sign of w.
func quat48(s []byte) Quat {
	if s == nil {
		return Quat{0, 0, 0, 1}
	}
	x := (float64(binary.LittleEndian.Uint16(s)) - 32768) / 32768
	y := (float64(binary.LittleEndian.Uint16(s[2:])) - 32768) / 32768
	zw := binary.LittleEndian.Uint16(s[4:])
	z := (float64(zw&0x7fff) - 16384) / 16384
	return withW(x, y, z, zw>>15 != 0)
}

// quat64 decodes a Quaternion64: 21 bits each of x, y and z and the sign of w.
func quat64(s []byte) Quat {
	if s == nil {
		return Quat{0, 0, 0, 1}
	}
	v := binary.LittleEndian.Uint64(s)
	f := func(bits uint64) float64 { return (float64(bits&0x1fffff) - 1048576) * (1 / 1048576.5) }
	return withW(f(v), f(v>>21), f(v>>42), v>>63 != 0)
}

func withW(x, y, z float64, negative bool) Quat {
	w := math.Sqrt(max(0, 1-x*x-y*y-z*z))
	if negative {
		w = -w
	}
	return Quat{float32(x), float32(y), float32(z), float32(w)}
}

// halfFloat converts an IEEE half precision float (Source's float16, as in Vector48).
func halfFloat(h uint16) float32 {
	sign := uint32(h>>15) << 31
	exp := int(h>>10) & 0x1f
	mant := uint32(h & 0x3ff)
	switch {
	case exp == 0 && mant == 0:
		return math.Float32frombits(sign)
	case exp == 0: // subnormal
		f := float32(mant) / (1 << 24)
		if sign != 0 {
			f = -f
		}
		return f
	case exp == 31:
		return math.Float32frombits(sign | 0x7f800000 | mant<<13)
	}
	return math.Float32frombits(sign | uint32(exp-15+127)<<23 | mant<<13)
}
