// Package preview reads what the page needs to draw unusual effects as the game does: particle
// systems with their sprites, and a posed class model to play them on.
//
// The page draws with warpaint-viewer's particle engine (github.com/Rhgx/warpaint-viewer);
// EffectBundle produces the data its tools extract offline, at run time from the player's own files.
// Nothing is read until the page asks, and results are cached for the life of the Previewer.
package preview

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"tfsweep/internal/pcf"
	"tfsweep/internal/schema"
	"tfsweep/internal/vmt"
	"tfsweep/internal/vpk"
)

// Source is the loaded game a Previewer reads. Its values are only read, never changed.
type Source struct {
	TFDir    string
	Archives []*vpk.Archive // the game's own VPKs in search order; the Previewer does not close them
	Schema   *schema.Schema
	Effects  []Effect // the effects EffectBundle knows
	// System name -> its particle files sorted by path, and the particle files modified in place.
	SystemFiles  map[string][]string
	ModifiedPCFs map[string]bool
}

// Effect is an unusual effect with the systems it creates that exist in the game files.
type Effect struct {
	schema.Effect
	Systems []string
}

// Previewer serves effect previews from one loaded game. It is safe for concurrent use.
type Previewer struct {
	tfDir        string
	archives     []*vpk.Archive
	schema       *schema.Schema
	effects      []Effect
	systemFiles  map[string][]string
	modifiedPCFs map[string]bool

	cache cache
}

// New returns a Previewer for src.
func New(src Source) *Previewer {
	return &Previewer{
		tfDir:        src.TFDir,
		archives:     src.Archives,
		schema:       src.Schema,
		effects:      src.Effects,
		systemFiles:  src.SystemFiles,
		modifiedPCFs: src.ModifiedPCFs,
	}
}

// Close closes the HL2 VPKs opened for sprites. The game's own VPKs belong to the Source.
func (pv *Previewer) Close() error {
	var errs []error
	for _, a := range pv.cache.hl2 {
		errs = append(errs, a.Close())
	}
	pv.cache.hl2 = nil
	return errors.Join(errs...)
}

func (pv *Previewer) readGameFile(path string) ([]byte, error) {
	for _, a := range pv.archives {
		if a.Has(path) {
			return a.ReadFile(path)
		}
	}
	return nil, fmt.Errorf("preview: %s is not in the game VPKs", path)
}

// resolveMaterial finds a model material in the game VPKs; see vmt.Resolve.
func (pv *Previewer) resolveMaterial(name string, dirs []string) string {
	return vmt.Resolve(name, dirs, func(path string) bool {
		return slices.ContainsFunc(pv.archives, func(a *vpk.Archive) bool { return a.Has(path) })
	})
}

// ErrUnknownEffect is returned for an effect id that is unknown or has no particle system in the game.
var ErrUnknownEffect = errors.New("unknown effect")

// EffectBundle is one effect for the particle engine: the system the preview starts and every system
// it reaches through children, plus a sprite entry for every material those systems name.
type EffectBundle struct {
	Root    string                     `json:"root"`
	Systems map[string]*ParticleSystem `json:"systems"`
	// Keyed by the systems' "material" attribute as written there.
	Materials map[string]ParticleMaterial `json:"materials"`
	File      string                      `json:"particle_file"` // the particle file the systems come from
	// Another tool modified the particle file in place, so the effect may not look stock.
	Modified bool `json:"modified,omitempty"`
	// Seconds between re-creations of a taunt effect (the schema's refire_time), 0 for one creation.
	RefireTime float64 `json:"refire_time,omitempty"`
}

// ParticleSystem is one system definition as the viewer's buildParticleFile writes it, with the
// file's own attribute names. Colors are 0-255 integers and binary values are left out.
type ParticleSystem struct {
	Attributes   map[string]any     `json:"attributes"`
	Children     []string           `json:"children"`
	Initializers []ParticleFunction `json:"initializers"`
	Operators    []ParticleFunction `json:"operators"`
	Emitters     []ParticleFunction `json:"emitters"`
	Renderers    []ParticleFunction `json:"renderers"`
	Forces       []ParticleFunction `json:"forces"`
	Constraints  []ParticleFunction `json:"constraints"`
}

// ParticleFunction is one initializer, operator, emitter, renderer, force or constraint.
type ParticleFunction struct {
	FunctionName string         `json:"functionName"`
	Params       map[string]any `json:"params"`
}

// ParticleMaterial is the sprite entry of one material, like an entry of the viewer's particles/index.json.
type ParticleMaterial struct {
	// The sprite name to pass to ParticleSprite; "" when there is no sprite to draw.
	File     string `json:"file,omitempty"`
	Frames   int    `json:"frames,omitempty"`
	Width    int    `json:"width,omitempty"`  // one frame
	Height   int    `json:"height,omitempty"` // one frame
	Additive bool   `json:"additive"`
	Shader   string `json:"shader,omitempty"` // the VMT's shader, "" when there is no readable VMT
	// SpriteCard's $overbrightfactor (multiplies the texture color) and $addself (nonzero premultiplies
	// by alpha and adds that much of the color again), when they differ from the defaults 1 and 0.
	Overbright *float64       `json:"overbright,omitempty"`
	AddSelf    *float64       `json:"addSelf,omitempty"`
	Sheet      *ParticleSheet `json:"sheet,omitempty"`
	// The material is in none of the game's VPKs, so the game cannot draw it either.
	Missing bool `json:"missing,omitempty"`
	// The texture exists but cannot be decoded; the engine draws its fallback dot.
	Error string `json:"error,omitempty"`

	// Zero values are the shader's defaults.
	ParticleShading
}

// ParticleShading is the part of a ParticleMaterial beyond its texture and blend.
type ParticleShading struct {
	// The texture repeats in S or T: its VTF lacks the CLAMPS or CLAMPT flag.
	RepeatS bool `json:"repeatS,omitempty"`
	RepeatT bool `json:"repeatT,omitempty"`
	// SpriteCard's $blendframes 0: show each sheet frame whole instead of fading into the next.
	NoFrameBlend bool `json:"noFrameBlend,omitempty"`
	// SpriteCard's screen size limits as fractions of the distance to the eye: $minsize, $maxsize,
	// $startfadesize and $endfadesize, when any is set (defaults 0, 20, 10, 20).
	ScreenSize *[4]float64 `json:"screenSize,omitempty"`
	// SpriteCard's $maxdistance and $farfadeinterval, when either is set (defaults 100000 and 400).
	FarFade *[2]float64 `json:"farFade,omitempty"`
	// Drawn over everything: $ignorez, or a Sprite glow render mode.
	IgnoreZ bool `json:"ignoreZ,omitempty"`
	// The Sprite shader works in gamma space ($nosrgb defaults to 1).
	Gamma bool `json:"gamma,omitempty"`
	// The particle's color or alpha does not reach the shader.
	NoVertexColor bool `json:"noVertexColor,omitempty"`
	NoVertexAlpha bool `json:"noVertexAlpha,omitempty"`
	// $basetexturetransform from a TextureScroll or TextureTransform proxy.
	Transform *ParticleTransform `json:"transform,omitempty"`
	// UnlitGeneric's $detail and UnlitTwoTexture's $texture2.
	Detail   *ParticleDetail  `json:"detail,omitempty"`
	Texture2 *ParticleTexture `json:"texture2,omitempty"`
	// Frames per second of an AnimatedTexture proxy; without one a VTF's frames never change.
	FrameRate float64 `json:"frameRate,omitempty"`
}

// ParticleTransform is a texture coordinate transform in Source's texture space (t down): s' = m0*s +
// m1*t + m2 + scroll0*time and t' = m3*s + m4*t + m5 + scroll1*time, the offsets wrapped to [0, 1).
type ParticleTransform struct {
	Matrix [6]float64  `json:"matrix"`
	Scroll *[2]float64 `json:"scroll,omitempty"`
}

// ParticleTexture is a second texture a material draws with. File is a name for ParticleSprite.
type ParticleTexture struct {
	File      string             `json:"file"`
	RepeatS   bool               `json:"repeatS,omitempty"`
	RepeatT   bool               `json:"repeatT,omitempty"`
	Transform *ParticleTransform `json:"transform,omitempty"`
}

// ParticleDetail is a detail texture with $detailblendmode, $detailscale and $detailblendfactor
// (defaults 0, 4 and 1).
type ParticleDetail struct {
	ParticleTexture
	Mode   int     `json:"mode"`
	Scale  float64 `json:"scale"`
	Factor float64 `json:"factor"`
}

// ParticleSheet is a texture's sprite sheet: per sequence, whether it clamps and each frame's
// rectangle [u0, v0, u1, v1].
type ParticleSheet struct {
	Sequences []ParticleSequence `json:"sequences"`
}

// ParticleSequence is one sequence of a ParticleSheet.
type ParticleSequence struct {
	Clamp  bool         `json:"clamp"`
	Frames [][4]float64 `json:"frames"`
	// How long each frame shows, in the sheet's own time units.
	Times []float64 `json:"times"`
}

// cache holds what effect previews have read so far, under its own lock.
type cache struct {
	mu           sync.Mutex
	pcfs         map[string]*lazy[map[string]*ParticleSystem] // particle file -> its systems by name
	sources      map[string]*lazy[*spriteSource]              // sprite name -> its texture
	figures      map[string]*lazy[*Figure]                    // class -> its figure
	textures     map[string][]byte                            // "name#face" -> PNG, see textureCacheLimit
	textureBytes int
	sprites      map[string][]byte // sprite name -> PNG, see spriteCacheLimit
	spriteBytes  int               // size of the PNGs in sprites

	hl2Once sync.Once
	hl2     []*vpk.Archive
	hl2Err  error
}

type lazy[T any] struct {
	once sync.Once
	val  T
	err  error
}

// cached returns the value for key in m, computing it on first use. Concurrent callers for one key
// wait for the same computation; other keys are not blocked. Errors are cached as well.
func cached[T any](mu *sync.Mutex, m *map[string]*lazy[T], key string, compute func() (T, error)) (T, error) {
	mu.Lock()
	if *m == nil {
		*m = map[string]*lazy[T]{}
	}
	l := (*m)[key]
	if l == nil {
		l = &lazy[T]{}
		(*m)[key] = l
	}
	mu.Unlock()
	l.once.Do(func() { l.val, l.err = compute() })
	return l.val, l.err
}

// previewWeapon picks which per-weapon variant ("<system>_<particle_suffix>") of a weapon unusual is
// shown; the viewer's bundles use the rocket launcher's.
const previewWeapon = "rocketlauncher"

// EffectBundle returns the preview data of an effect from Effects.
func (pv *Previewer) EffectBundle(id int) (*EffectBundle, error) {
	i := slices.IndexFunc(pv.effects, func(e Effect) bool { return e.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("%w %d", ErrUnknownEffect, id)
	}
	root := previewRoot(pv.effects[i], pv.systemFiles)
	if root == "" {
		return nil, fmt.Errorf("%w %d: none of its particle systems is in the game files", ErrUnknownEffect, id)
	}
	b, err := pv.systemBundle(root)
	if err != nil {
		return nil, err
	}
	b.RefireTime = pv.effects[i].RefireTime
	return b, nil
}

// previewRoot picks the one system a preview starts, or "" when none exists. Weapon unusuals use
// the previewWeapon variant (world model first, then _vm, then the first by name), and team colored
// effects are always shown in RED's colors.
func previewRoot(e Effect, files map[string][]string) string {
	exists := func(name string) bool { return len(files[name]) > 0 }
	if e.Group == "weapon_unusual_effects" {
		world := e.System + "_" + previewWeapon
		if exists(world) {
			return world
		}
		if exists(world + "_vm") {
			return world + "_vm"
		}
		var worlds, vms []string
		for name := range files {
			switch {
			case !strings.HasPrefix(name, e.System+"_") || !exists(name):
			case strings.HasSuffix(name, "_vm"):
				vms = append(vms, name)
			default:
				worlds = append(worlds, name)
			}
		}
		if len(worlds) == 0 {
			worlds = vms
		}
		if len(worlds) > 0 {
			return slices.Min(worlds)
		}
		if exists(e.System) {
			return e.System
		}
		return ""
	}

	if i := strings.Index(strings.ToLower(e.System), "_teamcolor_blue"); i >= 0 {
		red := e.System[:i] + "_teamcolor_red" + e.System[i+len("_teamcolor_blue"):]
		if exists(red) {
			return red
		}
	}
	if exists(e.System) {
		return e.System
	}
	if len(e.Systems) > 0 {
		return e.Systems[0] // a variant the game creates, such as the _vm one
	}
	return ""
}

// systemBundle builds the bundle starting at root, read from the particle file that defines it.
func (pv *Previewer) systemBundle(root string) (*EffectBundle, error) {
	path := pv.previewFile(root)
	if path == "" {
		return nil, fmt.Errorf("preview: particle system %q is not in the game files", root)
	}
	all, err := pv.particleSystems(path)
	if err != nil {
		return nil, err
	}
	if all[root] == nil {
		return nil, fmt.Errorf("preview: particle system %q is not in %s", root, path)
	}

	// Children are followed by name within the file, each once.
	systems := map[string]*ParticleSystem{}
	var visit func(name string)
	visit = func(name string) {
		s := all[name]
		if s == nil || systems[name] != nil {
			return
		}
		systems[name] = s
		for _, c := range s.Children {
			visit(c)
		}
	}
	visit(root)

	materials := map[string]ParticleMaterial{}
	for _, s := range systems {
		ref, _ := s.Attributes["material"].(string)
		if ref == "" {
			continue
		}
		if _, done := materials[ref]; done {
			continue
		}
		m, err := pv.particleMaterial(ref)
		if err != nil {
			return nil, err
		}
		materials[ref] = m
	}
	return &EffectBundle{Root: root, Systems: systems, Materials: materials, File: path, Modified: pv.modifiedPCFs[path]}, nil
}

// previewFile returns the particle file to read a system from: unmodified files first, then files
// other than the "_dx80" DirectX 8 fallback, then the first by path.
func (pv *Previewer) previewFile(system string) string {
	files := slices.Clone(pv.systemFiles[system]) // sorted by path
	rank := func(f string) int {
		r := 0
		if pv.modifiedPCFs[f] {
			r += 2
		}
		if strings.HasSuffix(f, "_dx80.pcf") {
			r++
		}
		return r
	}
	slices.SortStableFunc(files, func(a, b string) int { return rank(a) - rank(b) })
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// particleSystems returns every system of a particle file, parsed once.
func (pv *Previewer) particleSystems(path string) (map[string]*ParticleSystem, error) {
	return cached(&pv.cache.mu, &pv.cache.pcfs, path, func() (map[string]*ParticleSystem, error) {
		data, err := pv.readGameFile(path)
		if err != nil {
			return nil, err
		}
		f, err := pcf.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("preview: %s: %w", path, err)
		}
		elements, err := f.Decode()
		if err != nil {
			return nil, fmt.Errorf("preview: %s: %w", path, err)
		}
		return particleSystems(elements), nil
	})
}

// structuralKeys are the system attributes that have fields of their own, not "attributes".
var structuralKeys = map[string]bool{
	"renderers": true, "operators": true, "initializers": true, "emitters": true, "forces": true,
	"constraints": true, "children": true, "preventNameBasedLookup": true,
}

// particleSystems converts the system definitions of a decoded file the way the viewer's
// buildParticleFile does. A name defined twice keeps its last definition.
func particleSystems(elements []*pcf.Element) map[string]*ParticleSystem {
	out := map[string]*ParticleSystem{}
	for _, e := range elements {
		if e.Type != "DmeParticleSystemDefinition" {
			continue
		}
		s := &ParticleSystem{Attributes: jsonAttrs(e, structuralKeys), Children: []string{}}
		if ref, ok := s.Attributes["material"].(string); ok && ref != "" {
			s.Attributes["material"] = strings.ReplaceAll(ref, `\`, "/")
		}
		if list, ok := attrValue(e, "children").([]*pcf.Element); ok {
			for _, c := range list {
				if c == nil {
					continue
				}
				if child, ok := attrValue(c, "child").(*pcf.Element); ok && child != nil && child.Name != "" {
					s.Children = append(s.Children, child.Name)
				}
			}
		}
		s.Initializers = functionList(attrValue(e, "initializers"))
		s.Operators = functionList(attrValue(e, "operators"))
		s.Emitters = functionList(attrValue(e, "emitters"))
		s.Renderers = functionList(attrValue(e, "renderers"))
		s.Forces = functionList(attrValue(e, "forces"))
		s.Constraints = functionList(attrValue(e, "constraints"))
		out[e.Name] = s
	}
	return out
}

func attrValue(e *pcf.Element, name string) any {
	v, _ := e.Get(name)
	return v
}

// functionList converts an element array of operators; anything else gives an empty list.
func functionList(v any) []ParticleFunction {
	list, _ := v.([]*pcf.Element)
	out := []ParticleFunction{}
	for _, op := range list {
		if op == nil {
			continue
		}
		name := op.Name
		if fn, ok := attrValue(op, "functionName").(string); ok {
			name = fn
		}
		out = append(out, ParticleFunction{FunctionName: name, Params: jsonAttrs(op, map[string]bool{"functionName": true})})
	}
	return out
}

// jsonAttrs converts an element's attributes, except the skipped names. Like reading them into an
// object, the last of repeated names wins, also when it is a value that is left out.
func jsonAttrs(e *pcf.Element, skip map[string]bool) map[string]any {
	out := map[string]any{}
	for _, a := range e.Attrs {
		if skip[a.Name] {
			continue
		}
		if v, ok := jsonValue(a.Value); ok {
			out[a.Name] = v
		} else {
			delete(out, a.Name)
		}
	}
	return out
}

// jsonValue converts a decoded value the way the viewer's serializeParamValue does, and reports false
// for the values it leaves out (binary data and object ids).
func jsonValue(v any) (any, bool) {
	switch v := v.(type) {
	case *pcf.Element:
		if v == nil {
			return nil, true
		}
		return v.Name, true
	case []*pcf.Element:
		out := make([]any, len(v))
		for i, e := range v {
			out[i], _ = jsonValue(e)
		}
		return out, true
	case []any:
		out := make([]any, 0, len(v))
		for _, x := range v {
			if jv, ok := jsonValue(x); ok {
				out = append(out, jv)
			}
		}
		return out, true
	case []byte, pcf.ObjectID:
		return nil, false
	case float32:
		return jsonFloat(v), true
	case []float32:
		out := make([]any, len(v))
		for i, f := range v {
			out[i] = jsonFloat(f)
		}
		return out, true
	case pcf.Color:
		return []int{int(v[0]), int(v[1]), int(v[2]), int(v[3])}, true
	}
	return v, true // int32, bool, string
}

// jsonFloat widens a float to the double JavaScript reads, so the JSON text matches the viewer's.
// JSON has no NaN or infinity; JSON.stringify writes null for them.
func jsonFloat(f float32) any {
	d := float64(f)
	if math.IsNaN(d) || math.IsInf(d, 0) {
		return nil
	}
	return d
}
