package preview

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"tfsweep/internal/mdl"
)

// Figures are posed like TF2's loadout panel: the class plays its weapon's stand sequence at frame 0
// and the weapon and hat bone-merge onto the player's bones. The result is skinned into the player's
// bind pose space, the space the page draws in.

// figureWeapons is the stock weapon each class holds. The Soldier holds his shotgun: on his shoulder,
// the rocket launcher would hide the head, where most effects play.
var figureWeapons = map[string]int{
	"scout":    13, // Scattergun
	"soldier":  10, // Shotgun
	"pyro":     21, // Flame Thrower
	"demoman":  19, // Grenade Launcher
	"heavy":    15, // Minigun
	"engineer": 9,  // Shotgun
	"medic":    17, // Syringe Gun
	"sniper":   14, // Sniper Rifle
	"spy":      24, // Revolver
}

// mat34 is a row-major 3x4 affine transform, like Source's matrix3x4_t.
type mat34 [12]float64

func mat34From(m [12]float32) mat34 {
	var out mat34
	for i, v := range m {
		out[i] = float64(v)
	}
	return out
}

func (m mat34) float32s() [12]float32 {
	var out [12]float32
	for i, v := range m {
		out[i] = float32(v)
	}
	return out
}

// mul returns a*b (b applied first).
func (a mat34) mul(b mat34) mat34 {
	var out mat34
	for r := range 3 {
		for c := range 4 {
			v := a[4*r]*b[c] + a[4*r+1]*b[4+c] + a[4*r+2]*b[8+c]
			if c == 3 {
				v += a[4*r+3]
			}
			out[4*r+c] = v
		}
	}
	return out
}

func (m mat34) inverse() mat34 {
	a, b, c := m[0], m[1], m[2]
	d, e, f := m[4], m[5], m[6]
	g, h, i := m[8], m[9], m[10]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	if det == 0 {
		return mat34{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0}
	}
	inv := mat34{
		(e*i - f*h) / det, (c*h - b*i) / det, (b*f - c*e) / det, 0,
		(f*g - d*i) / det, (a*i - c*g) / det, (c*d - a*f) / det, 0,
		(d*h - e*g) / det, (b*g - a*h) / det, (a*e - b*d) / det, 0,
	}
	for r := range 3 {
		inv[4*r+3] = -(inv[4*r]*m[3] + inv[4*r+1]*m[7] + inv[4*r+2]*m[11])
	}
	return inv
}

func quatMatrix(q mdl.Quat, p [3]float32) mat34 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	return mat34{
		1 - 2*y*y - 2*z*z, 2*x*y - 2*w*z, 2*x*z + 2*w*y, float64(p[0]),
		2*x*y + 2*w*z, 1 - 2*x*x - 2*z*z, 2*y*z - 2*w*x, float64(p[1]),
		2*x*z - 2*w*y, 2*y*z + 2*w*x, 1 - 2*x*x - 2*y*y, float64(p[2]),
	}
}

// chain places each bone from its local transform and its parent's placement.
func chain(bones []mdl.AnimBone, local func(i int) mat34) []mat34 {
	out := make([]mat34, len(bones))
	for i, b := range bones {
		out[i] = local(i)
		if b.Parent >= 0 && b.Parent < i {
			out[i] = out[b.Parent].mul(out[i])
		}
	}
	return out
}

// animSources returns a model's animation data and that of its includes, in the order the game
// merges them. An include that cannot be read is left out, as in the game.
func (pv *Previewer) animSources(path string) ([]*mdl.Animations, error) {
	var out []*mdl.Animations
	seen := map[string]bool{}
	var visit func(path string, top bool) error
	visit = func(path string, top bool) error {
		path = strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
		if !strings.HasPrefix(path, "models/") {
			path = "models/" + path
		}
		if seen[path] {
			return nil
		}
		seen[path] = true
		data, err := pv.readGameFile(path)
		if err != nil {
			if top {
				return err
			}
			return nil
		}
		a, err := mdl.ReadAnimations(data)
		if err != nil {
			return fmt.Errorf("preview: %s: %w", path, err)
		}
		out = append(out, a)
		for _, inc := range a.Includes {
			if err := visit(inc, false); err != nil {
				return err
			}
		}
		return nil
	}
	return out, visit(path, true)
}

// boneMap maps each bone of from to the bone of to with the same name, or -1.
func boneMap(from, to []mdl.AnimBone) []int {
	byName := map[string]int{}
	for i, b := range to {
		if _, ok := byName[strings.ToLower(b.Name)]; !ok {
			byName[strings.ToLower(b.Name)] = i
		}
	}
	out := make([]int, len(from))
	for i, b := range from {
		out[i] = -1
		if j, ok := byName[strings.ToLower(b.Name)]; ok {
			out[i] = j
		}
	}
	return out
}

// findSequence returns the first sequence that match accepts. Sequences merge by label: the first
// definition stays unless it is only declared (STUDIO_OVERRIDE), then a later one replaces it.
func findSequence(files []*mdl.Animations, match func(mdl.Sequence) bool) (file, seq int, ok bool) {
	type ref struct{ file, seq int }
	var seqs []ref
	byLabel := map[string]int{}
	for f, a := range files {
		for i, s := range a.Sequences {
			key := strings.ToLower(s.Label)
			k, seen := byLabel[key]
			switch {
			case !seen:
				byLabel[key] = len(seqs)
				seqs = append(seqs, ref{f, i})
			case files[seqs[k].file].Sequences[seqs[k].seq].Flags&mdl.FlagOverride != 0:
				seqs[k] = ref{f, i}
			}
		}
	}
	for _, r := range seqs {
		if match(files[r.file].Sequences[r.seq]) {
			return r.file, r.seq, true
		}
	}
	return 0, 0, false
}

// findAnim returns the first animation of a name; animations merge by name, the first kept.
func findAnim(files []*mdl.Animations, name string) (file, anim int, ok bool) {
	for f, a := range files {
		for i, d := range a.Anims {
			if strings.EqualFold(d.Name, name) {
				return f, i, true
			}
		}
	}
	return 0, 0, false
}

// standPose returns each bone of files[0] placed in model space at the first frame of the activity's
// sequence and its layers.
func standPose(files []*mdl.Animations, activity string) ([]mat34, error) {
	master := files[0].Bones
	pos := make([][3]float32, len(master))
	rot := make([]mdl.Quat, len(master))
	for i, b := range master {
		pos[i], rot[i] = b.Pos, b.Quat
	}
	sf, si, ok := findSequence(files, func(s mdl.Sequence) bool { return strings.EqualFold(s.Activity, activity) })
	if !ok {
		return nil, fmt.Errorf("preview: no %s sequence", activity)
	}
	seq := files[sf].Sequences[si]
	if seq.Flags&mdl.FlagDelta != 0 {
		return nil, fmt.Errorf("preview: sequence %q is a delta sequence", seq.Label)
	}
	if _, err := animate(files, files[sf], seq, pos, rot); err != nil {
		return nil, err
	}

	// Layers play on top at full weight: those of a stand sequence span its whole cycle (start == end).
	// A layer's sequence index is local to the sequence's model and resolved by label.
	for _, l := range seq.Layers {
		if l.Sequence < 0 || l.Sequence >= len(files[sf].Sequences) {
			continue
		}
		label := files[sf].Sequences[l.Sequence].Label
		lf, li, ok := findSequence(files, func(s mdl.Sequence) bool { return strings.EqualFold(s.Label, label) })
		if !ok {
			continue
		}
		layer := files[lf].Sequences[li]
		lpos := slices.Clone(pos)
		lrot := slices.Clone(rot)
		weights, err := animate(files, files[lf], layer, lpos, lrot)
		if err != nil {
			return nil, err
		}
		for i, w := range weights {
			switch {
			case w <= 0:
			case layer.Flags&mdl.FlagDelta == 0:
				pos[i], rot[i] = lpos[i], lrot[i]
			default:
				// A delta layer's weighted change goes after the pose for STUDIO_POST, before it otherwise.
				for k := range 3 {
					pos[i][k] += lpos[i][k] * w
				}
				change := quatScale(lrot[i], w)
				if layer.Flags&mdl.FlagPost != 0 {
					rot[i] = quatMult(rot[i], change)
				} else {
					rot[i] = quatMult(change, rot[i])
				}
			}
		}
	}
	return chain(master, func(i int) mat34 { return quatMatrix(rot[i], pos[i]) }), nil
}

// animate poses the bones a sequence weighs at the first frame of its animation, starting from the
// defaults (identity for a delta). It returns each bone's weight, 0 for those it left.
func animate(files []*mdl.Animations, seqFile *mdl.Animations, seq mdl.Sequence, pos [][3]float32, rot []mdl.Quat) ([]float32, error) {
	master := files[0].Bones
	local := gridAnim(seq)
	if local < 0 || local >= len(seqFile.Anims) {
		return nil, fmt.Errorf("preview: sequence %q has no animation", seq.Label)
	}
	af, ai, ok := findAnim(files, seqFile.Anims[local].Name)
	if !ok {
		return nil, fmt.Errorf("preview: sequence %q: no animation %q", seq.Label, seqFile.Anims[local].Name)
	}
	animFile := files[af]
	delta := animFile.Anims[ai].Flags&mdl.FlagDelta != 0

	seqBone := boneMap(master, seqFile.Bones)
	weights := make([]float32, len(master))
	for i := range master {
		j := seqBone[i]
		if j < 0 || j >= len(seq.Weights) || seq.Weights[j] <= 0 {
			continue
		}
		weights[i] = seq.Weights[j]
		if delta {
			pos[i], rot[i] = [3]float32{}, mdl.Quat{0, 0, 0, 1}
		} else {
			pos[i], rot[i] = seqFile.Bones[j].Pos, seqFile.Bones[j].Quat
		}
	}
	toMaster := boneMap(animFile.Bones, master)
	err := animFile.Frame(ai, 0, func(b int, p [3]float32, q mdl.Quat) {
		if i := toMaster[b]; i >= 0 && weights[i] > 0 {
			pos[i], rot[i] = p, q
		}
	})
	if err != nil {
		return nil, err
	}
	return weights, nil
}

// gridAnim returns the blend grid animation whose keys are nearest 0, the default pose parameters.
// Stand sequences' aim layers have a key at 0 on both axes, so no blending is needed.
func gridAnim(seq mdl.Sequence) int {
	if len(seq.Anims) == 0 {
		return -1
	}
	var at [2]int
	for axis, offset := range [2]int{0, seq.GroupSize[0]} {
		n := seq.GroupSize[axis]
		if n < 2 || offset+n > len(seq.PoseKeys) {
			continue
		}
		best := math.Inf(1)
		for k := range n {
			if d := math.Abs(float64(seq.PoseKeys[offset+k])); d < best {
				best, at[axis] = d, k
			}
		}
	}
	return seq.Anims[at[1]*seq.GroupSize[0]+at[0]]
}

// quatScale scales the rotation of q by t, as mathlib's QuaternionScale does.
func quatScale(q mdl.Quat, t float32) mdl.Quat {
	if t == 1 {
		return q
	}
	sinom := min(math.Sqrt(float64(q[0]*q[0]+q[1]*q[1]+q[2]*q[2])), 1)
	sinsom := math.Sin(math.Asin(sinom) * float64(t))
	s := sinsom / (sinom + 1.1920929e-07) // FLT_EPSILON
	w := math.Sqrt(max(0, 1-sinsom*sinsom))
	if q[3] < 0 {
		w = -w
	}
	return mdl.Quat{float32(float64(q[0]) * s), float32(float64(q[1]) * s), float32(float64(q[2]) * s), float32(w)}
}

// quatMult is mathlib's QuaternionMult (p then q, with q turned to p's side), normalized.
func quatMult(p, q mdl.Quat) mdl.Quat {
	var dot float32
	for k := range 4 {
		dot += (p[k] - q[k]) * (p[k] - q[k])
	}
	var sum float32
	for k := range 4 {
		sum += (p[k] + q[k]) * (p[k] + q[k])
	}
	if dot > sum {
		q = mdl.Quat{-q[0], -q[1], -q[2], -q[3]}
	}
	x := float64(p[0]*q[3] + p[1]*q[2] - p[2]*q[1] + p[3]*q[0])
	y := float64(-p[0]*q[2] + p[1]*q[3] + p[2]*q[0] + p[3]*q[1])
	z := float64(p[0]*q[1] - p[1]*q[0] + p[2]*q[3] + p[3]*q[2])
	w := float64(-p[0]*q[0] - p[1]*q[1] - p[2]*q[2] + p[3]*q[3])
	if l := math.Sqrt(x*x + y*y + z*z + w*w); l > 0 {
		x, y, z, w = x/l, y/l, z/l, w/l
	}
	return mdl.Quat{float32(x), float32(y), float32(z), float32(w)}
}

// bindPose returns each bone placed in model space at its defaults.
func bindPose(bones []mdl.AnimBone) []mat34 {
	return chain(bones, func(i int) mat34 { return quatMatrix(bones[i].Quat, bones[i].Pos) })
}

// mergedPose places the bones of an attached model: bones named like the parent's take its placement,
// the others follow their own parents as the model's sequence 0 places them.
func mergedPose(follower *mdl.Animations, parent []mdl.AnimBone, parentPose []mat34) ([]mat34, error) {
	bones := follower.Bones
	pos := make([][3]float32, len(bones))
	rot := make([]mdl.Quat, len(bones))
	for i, b := range bones {
		pos[i], rot[i] = b.Pos, b.Quat
	}
	if len(follower.Sequences) > 0 && len(follower.Sequences[0].Anims) > 0 {
		if _, err := animate([]*mdl.Animations{follower}, follower, follower.Sequences[0], pos, rot); err != nil {
			return nil, err
		}
	}
	// Merged bones copy the parent's placement, already in model space; only the others chain.
	match := boneMap(bones, parent)
	out := make([]mat34, len(bones))
	for i, b := range bones {
		switch {
		case match[i] >= 0:
			out[i] = parentPose[match[i]]
		case b.Parent >= 0 && b.Parent < i:
			out[i] = out[b.Parent].mul(quatMatrix(rot[i], pos[i]))
		default:
			out[i] = quatMatrix(rot[i], pos[i])
		}
	}
	return out, nil
}

// skinned returns a copy of m with its vertices moved by its bones, each now placed at pose (in the
// space m's vertices are drawn in), and each bone's PoseToBone the inverse of its new placement.
func skinned(m *Model, pose []mat34) *Model {
	out := *m
	out.Bones = slices.Clone(m.Bones)
	skin := make([]mat34, len(m.Bones))
	for i, b := range m.Bones {
		skin[i] = pose[i].mul(mat34From(b.PoseToBone))
		out.Bones[i].PoseToBone = pose[i].inverse().float32s()
	}
	out.Parts = make([]ModelPart, len(m.Parts))
	for pi, p := range m.Parts {
		np := p
		np.Positions = make([]float32, len(p.Positions))
		np.Normals = make([]float32, len(p.Normals))
		for v := range len(p.Positions) / 3 {
			var blend mat34
			total := 0.0
			for k := range 3 {
				w := float64(p.Weights[3*v+k])
				b := int(p.Bones[3*v+k])
				if w == 0 || b >= len(skin) {
					continue
				}
				for e := range blend {
					blend[e] += w * skin[b][e]
				}
				total += w
			}
			if total == 0 && len(skin) > 0 {
				blend = skin[0]
			}
			x, y, z := float64(p.Positions[3*v]), float64(p.Positions[3*v+1]), float64(p.Positions[3*v+2])
			nx, ny, nz := float64(p.Normals[3*v]), float64(p.Normals[3*v+1]), float64(p.Normals[3*v+2])
			var n [3]float64
			for r := range 3 {
				np.Positions[3*v+r] = float32(blend[4*r]*x + blend[4*r+1]*y + blend[4*r+2]*z + blend[4*r+3])
				n[r] = blend[4*r]*nx + blend[4*r+1]*ny + blend[4*r+2]*nz
			}
			if l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2]); l > 0 {
				n[0], n[1], n[2] = n[0]/l, n[1]/l, n[2]/l
			}
			for r := range 3 {
				np.Normals[3*v+r] = float32(n[r])
			}
		}
		out.Parts[pi] = np
	}
	return &out
}
