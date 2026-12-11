package preview

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"tfsweep/internal/pcf"
	"tfsweep/internal/schema"
	"tfsweep/internal/vpk"
)

func TestParticleSystemsConversion(t *testing.T) {
	child := &pcf.Element{Type: "DmeParticleSystemDefinition", Name: "child"}
	wrapper := &pcf.Element{Type: "DmeParticleChild", Name: "wrapper", Attrs: []pcf.Attr{{Name: "child", Value: child}}}
	named := &pcf.Element{Type: "DmeParticleOperator", Name: "Movement Basic", Attrs: []pcf.Attr{
		{Name: "functionName", Value: "Movement Basic"},
		{Name: "gravity", Value: []float32{0, 0, -400}},
		{Name: "drag", Value: float32(0.1)},
		{Name: "data", Value: []byte{1}},
	}}
	unnamed := &pcf.Element{Type: "DmeParticleOperator", Name: "Lifespan Decay", Attrs: []pcf.Attr{
		{Name: "target", Value: child},
		{Name: "none", Value: (*pcf.Element)(nil)},
		{Name: "nan", Value: float32(math.NaN())},
		{Name: "list", Value: []any{int32(1), []byte{2}, "x"}},
	}}
	root := &pcf.Element{Type: "DmeParticleSystemDefinition", Name: "root", Attrs: []pcf.Attr{
		{Name: "material", Value: `effects\glow.vmt`},
		{Name: "max_particles", Value: int32(16)},
		{Name: "color", Value: pcf.Color{255, 128, 0, 255}},
		{Name: "preventNameBasedLookup", Value: false},
		{Name: "children", Value: []*pcf.Element{wrapper, nil}},
		{Name: "operators", Value: []*pcf.Element{named, nil, unnamed}},
		{Name: "emitters", Value: []*pcf.Element{}},
		{Name: "radius", Value: float32(5)},
		{Name: "radius", Value: []byte{0}}, // the last of a repeated name wins, even when it is left out
		{Name: "id", Value: pcf.ObjectID{}},
	}}
	systems := particleSystems([]*pcf.Element{{Type: "DmElement", Name: "file"}, root, wrapper, child, named, unnamed})
	if len(systems) != 2 || systems["child"] == nil {
		t.Fatalf("systems %v", systems)
	}

	data, err := json.Marshal(systems["root"])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"attributes":{"color":[255,128,0,255],"material":"effects/glow.vmt","max_particles":16},` +
		`"children":["child"],"initializers":[],` +
		`"operators":[{"functionName":"Movement Basic","params":{"drag":0.10000000149011612,"gravity":[0,0,-400]}},` +
		`{"functionName":"Lifespan Decay","params":{"list":[1,"x"],"nan":null,"none":null,"target":"child"}}],` +
		`"emitters":[],"renderers":[],"forces":[],"constraints":[]}`
	if string(data) != want {
		t.Errorf("root:\n got %s\nwant %s", data, want)
	}
}

func TestPreviewRoot(t *testing.T) {
	files := map[string][]string{
		"hat":                  {"a"},
		"fx_teamcolor_red":     {"a"},
		"fx_teamcolor_blue":    {"a"},
		"solo_teamcolor_blue":  {"a"},
		"only_vm_vm":           {"a"},
		"w_rocketlauncher":     {"b"},
		"w_rocketlauncher_vm":  {"b"},
		"v_rocketlauncher_vm":  {"b"},
		"v_scattergun_vm":      {"b"},
		"x_scattergun":         {"b"},
		"x_bat":                {"b"},
		"x_bat_vm":             {"b"},
		"y_minigun_vm":         {"b"},
		"y_flamethrower_vm":    {"b"},
		"no_variants":          {"b"},
		"no_variants_unrelate": {},
	}
	effect := func(group, system string, systems ...string) Effect {
		return Effect{Effect: schema.Effect{Group: group, System: system}, Systems: systems}
	}
	const hat, weapon = "cosmetic_unusual_effects", "weapon_unusual_effects"
	cases := []struct {
		e    Effect
		want string
	}{
		{effect(hat, "hat", "hat"), "hat"},
		{effect(hat, "fx_teamcolor_red", "fx_teamcolor_red", "fx_teamcolor_blue"), "fx_teamcolor_red"},
		{effect(hat, "fx_TeamColor_Blue", "fx_teamcolor_blue", "fx_teamcolor_red"), "fx_teamcolor_red"},
		{effect(hat, "solo_teamcolor_blue", "solo_teamcolor_blue"), "solo_teamcolor_blue"}, // no RED system
		{effect(hat, "only_vm", "only_vm_vm"), "only_vm_vm"},
		{effect(hat, "gone"), ""},
		{effect(weapon, "w"), "w_rocketlauncher"},
		{effect(weapon, "v"), "v_rocketlauncher_vm"},
		{effect(weapon, "x"), "x_bat"},             // first world model variant by name
		{effect(weapon, "y"), "y_flamethrower_vm"}, // only viewmodel variants
		{effect(weapon, "no_variants"), "no_variants"},
		{effect(weapon, "z"), ""},
	}
	for _, c := range cases {
		if got := previewRoot(c.e, files); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.e.Group, c.e.System, got, c.want)
		}
	}
}

func TestPreviewFile(t *testing.T) {
	g := &Previewer{
		systemFiles: map[string][]string{
			"a": {"particles/a_dx80.pcf", "particles/b.pcf"},
			"b": {"particles/a.pcf", "particles/b.pcf"},
			"c": {"particles/c_dx80.pcf"},
		},
		modifiedPCFs: map[string]bool{"particles/a.pcf": true},
	}
	for system, want := range map[string]string{"a": "particles/b.pcf", "b": "particles/b.pcf", "c": "particles/c_dx80.pcf", "d": ""} {
		if got := g.previewFile(system); got != want {
			t.Errorf("%s: %q, want %q", system, got, want)
		}
	}
}

func TestReadParticleVMT(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	noVertex := ParticleShading{NoVertexColor: true, NoVertexAlpha: true}
	cases := []struct {
		vmt  string
		want particleVMT
	}{
		{`"SpriteCard" { "$basetexture" "Effects\Glow.vtf" "$additive" "1" }`, particleVMT{shader: "SpriteCard", additive: true, texture: "effects/glow"}},
		{`UnlitGeneric { $basetexture "materials/effects/smoke" }`, particleVMT{shader: "UnlitGeneric", texture: "effects/smoke", shading: noVertex}},
		{`"Refract" { "$normalmap" "effects/warp_normal" "$additive" "0.0" }`, particleVMT{shader: "Refract", texture: "effects/warp_normal"}},
		{`"SpriteCard" { "$basetexture" "" "$normalmap" "n" "$additive" "yes" }`, particleVMT{shader: "SpriteCard", additive: true, texture: "n"}},
		{`#include "base.vmt"` + "\n" + `"patch" { "include" "materials/x.vmt" "insert" { "$additive" "1" "$basetexture" "inner" } "$basetexture" "outer" }`,
			particleVMT{shader: "patch", additive: true, texture: "inner"}},
		// The srgb? variant wins; default values are left out.
		{`"SpriteCard" { "$basetexture" "g" "$overbrightfactor" "4" "srgb?$overbrightfactor" "2.5" "$addself" "0.5" }`,
			particleVMT{shader: "SpriteCard", overbright: f(2.5), addSelf: f(0.5), texture: "g"}},
		{`"SpriteCard" { "$basetexture" "g" "$overbrightfactor" "1" "$addself" "0" }`, particleVMT{shader: "SpriteCard", texture: "g"}},
		// Only SpriteCard has them.
		{`"UnlitGeneric" { "$basetexture" "g" "$overbrightfactor" "3" }`, particleVMT{shader: "UnlitGeneric", texture: "g", shading: noVertex}},
	}
	for _, c := range cases {
		got, err := readParticleVMT([]byte(c.vmt))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v", c.vmt, got, err, c.want)
		}
	}
	if _, err := readParticleVMT([]byte(`"SpriteCard" { "$basetexture" "x"`)); err == nil {
		t.Error("an unterminated VMT parsed")
	}
}

func TestReadParticleShading(t *testing.T) {
	cases := []struct {
		vmt      string
		additive bool
		want     ParticleShading
	}{
		// sc_softglow: limits set, the others at their defaults; frame blending off.
		{`"Spritecard" { "$basetexture" "Effects/softglow" "$additive" 1 $maxsize .35 $startfadesize .475 $endfadesize .65 $blendframes 0 }`, true,
			ParticleShading{NoFrameBlend: true, ScreenSize: &[4]float64{0, 0.35, 0.475, 0.65}}},
		{`"SpriteCard" { "$basetexture" "x" "$maxdistance" 1600 "$ignorez" 1 }`, false,
			ParticleShading{FarFade: &[2]float64{1600, 400}, IgnoreZ: true}},
		// whirl_glow: additive by its render mode, in gamma space.
		{`"Sprite" { "$basetexture" "x" "$vertexcolor" 1 "$spriterendermode" 5 }`, true, ParticleShading{Gamma: true}},
		{`"Sprite" { "$basetexture" "x" "$spriterendermode" 9 "$nosrgb" 0 "$additive" 0 }`, true, ParticleShading{IgnoreZ: true}},
		{`"Sprite" { "$basetexture" "x" "$additive" 1 }`, false, ParticleShading{Gamma: true, NoVertexColor: true, NoVertexAlpha: true}},
		{`"UnlitGeneric" { "$basetexture" "x" "$vertexcolor" 1 }`, false, ParticleShading{NoVertexAlpha: true}},
		// aurora_beam_3d_base1: a scrolling detail texture over a scrolling base.
		{`"UnlitGeneric" { "$basetexture" "b" "$detail" "effects/workshop/aurora_grad_color" "$detailscale" "1" "$detailblendmode" "2"
			"$vertexalpha" 1 "$additive" 1
			"Proxies" { "TextureScroll" { "texturescrollvar" "$basetexturetransform" "texturescrollrate" .025 "texturescrollangle" 0 }
				"TextureScroll" { "texturescrollvar" "$detailtexturetransform" "texturescrollrate" "-.012" "texturescrollangle" 90 } } }`, true,
			ParticleShading{
				Transform: &ParticleTransform{Matrix: [6]float64{1, 0, 0, 0, 1, 0}, Scroll: &[2]float64{0.025, 0}},
				Detail: &ParticleDetail{ParticleTexture: ParticleTexture{File: "effects/workshop/aurora_grad_color",
					Transform: &ParticleTransform{Matrix: [6]float64{1, 0, 0, 0, 1, 0}, Scroll: &[2]float64{-0.012 * math.Cos(math.Pi/2), -0.012}}},
					Mode: 2, Scale: 1, Factor: 1},
			}},
		// classicfortress: no vertex color, a second texture scrolled by the default scale.
		{`"UnlitTwoTexture" { "$basetexture" "a" "$texture2" "Effects/b.vtf" "Proxies" { "TextureScroll" { "texturescrollvar" "$texture2transform" "texturescrollrate" 0.10 "texturescrollangle" 0 } } }`, false,
			ParticleShading{NoVertexColor: true, NoVertexAlpha: true, Texture2: &ParticleTexture{File: "effects/b",
				Transform: &ParticleTransform{Matrix: [6]float64{1, 0, 0, 0, 1, 0}, Scroll: &[2]float64{0.1, 0}}}}},
		// light_cone01: turned half way about the center, then moved up.
		{`"UnlitGeneric" { "$basetexture" "x" "$vertexcolor" 1 "$vertexalpha" 1 "$angle" 180.0 "$translate" "[0.0 -0.05]" "$center" "[0.5 0.5]"
			"Proxies" { "TextureTransform" { "translateVar" "$translate" "rotateVar" "$angle" "centerVar" "$center" "resultVar" "$basetexturetransform" } } }`, false,
			ParticleShading{Transform: &ParticleTransform{Matrix: [6]float64{-1, 0, 1, 0, -1, 0.95}}}},
		// ar2_altfire1_d.
		{`"UnlitGeneric" { "$basetexture" "x" "$vertexcolor" 1 "Proxies" { "AnimatedOffsetTexture" { "animatedtexturevar" "$basetexture" "animatedtextureframenumvar" "$frame" "animatedtextureframerate" 25.00 } } }`, false,
			ParticleShading{NoVertexAlpha: true, FrameRate: 25}},
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	sameTransform := func(a, b *ParticleTransform) bool {
		if a == nil || b == nil {
			return a == b
		}
		for i := range a.Matrix {
			if !near(a.Matrix[i], b.Matrix[i]) {
				return false
			}
		}
		if a.Scroll == nil || b.Scroll == nil {
			return a.Scroll == b.Scroll
		}
		return near(a.Scroll[0], b.Scroll[0]) && near(a.Scroll[1], b.Scroll[1])
	}
	for _, c := range cases {
		m, err := readParticleVMT([]byte(c.vmt))
		if err != nil {
			t.Fatalf("%s: %v", c.vmt, err)
		}
		got, want := m.shading, c.want
		ok := m.additive == c.additive && sameTransform(got.Transform, want.Transform)
		if got.Detail != nil && want.Detail != nil {
			ok = ok && sameTransform(got.Detail.Transform, want.Detail.Transform)
			got.Detail, want.Detail = &ParticleDetail{ParticleTexture: ParticleTexture{File: got.Detail.File}, Mode: got.Detail.Mode, Scale: got.Detail.Scale, Factor: got.Detail.Factor},
				&ParticleDetail{ParticleTexture: ParticleTexture{File: want.Detail.File}, Mode: want.Detail.Mode, Scale: want.Detail.Scale, Factor: want.Detail.Factor}
		}
		if got.Texture2 != nil && want.Texture2 != nil {
			ok = ok && sameTransform(got.Texture2.Transform, want.Texture2.Transform)
			got.Texture2, want.Texture2 = &ParticleTexture{File: got.Texture2.File}, &ParticleTexture{File: want.Texture2.File}
		}
		got.Transform, want.Transform = nil, nil
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\nadditive %v, got %+v\nwant %+v", c.vmt, m.additive, m.shading, c.want)
		}
	}
}

func TestSpriteName(t *testing.T) {
	for in, want := range map[string]string{
		`effects\tp_sparkle2.vmt`:        "effects/tp_sparkle2",
		"Materials/Effects/Glow.VMT":     "effects/glow",
		"vgui/white":                     "vgui/white",
		"effects/comball_d/ar2_altfire1": "effects/comball_d/ar2_altfire1",
		"../secret":                      "",
		"/etc/passwd":                    "",
		"c:/windows/x":                   "",
		"effects/a?b":                    "",
		"":                               "",
	} {
		got, ok := SpriteName(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestCleanBackgroundFloor(t *testing.T) {
	// A uniform (10,2,0) border becomes black and the center is rescaled.
	img := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{10, 2, 0, 255})
	}
	copy(img.Pix[4*4:], []byte{200, 100, 50, 255})
	cleanBackgroundFloor(img)
	if !bytes.Equal(img.Pix[:4], []byte{0, 0, 0, 255}) {
		t.Errorf("border %v", img.Pix[:4])
	}
	// round((200-10)*255/245), round((100-2)*255/253), 50 unchanged (its floor is 0).
	if !bytes.Equal(img.Pix[16:20], []byte{198, 99, 50, 255}) {
		t.Errorf("center %v", img.Pix[16:20])
	}

	// A bright or uneven border is real content and stays.
	for _, border := range [][]byte{{40, 40, 40, 255}, {0, 0, 0, 255}} {
		img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:], border)
		}
		img.Pix[0] = border[0] + 30
		before := bytes.Clone(img.Pix)
		cleanBackgroundFloor(img)
		if !bytes.Equal(img.Pix, before) {
			t.Errorf("border %v changed to %v", border, img.Pix)
		}
	}
}

// rgbaVTF is a VTF 7.1 file with one mip level of 32-bit RGBA frames.
func rgbaVTF(w, h int, frames ...[]byte) []byte {
	le := binary.LittleEndian
	hdr := make([]byte, 64)
	copy(hdr, "VTF\x00")
	le.PutUint32(hdr[4:], 7)
	le.PutUint32(hdr[8:], 1)
	le.PutUint32(hdr[12:], 64)
	le.PutUint16(hdr[16:], uint16(w))
	le.PutUint16(hdr[18:], uint16(h))
	le.PutUint16(hdr[24:], uint16(len(frames)))
	hdr[56] = 1                            // mip levels
	le.PutUint32(hdr[57:], math.MaxUint32) // no thumbnail
	return append(hdr, bytes.Join(frames, nil)...)
}

// newPreviewGame is a game whose only VPK holds the nemesis particle file from the pcf tests, with one
// of its two materials.
func newPreviewGame(t *testing.T) *Previewer {
	t.Helper()
	pcfData, err := os.ReadFile(filepath.Join("..", "pcf", "testdata", "nemesis.pcf"))
	if err != nil {
		t.Fatal(err)
	}
	dark, bright := []byte{10, 2, 0, 255}, []byte{200, 100, 50, 255}
	frame0 := bytes.Repeat(dark, 9)
	frame1 := bytes.Join([][]byte{bytes.Repeat(dark, 4), bright, bytes.Repeat(dark, 4)}, nil)
	w := vpk.NewWriter()
	for path, data := range map[string][]byte{
		"particles/nemesis.pcf":                       pcfData,
		"materials/effects/particle_nemesis_blue.vmt": []byte(`"SpriteCard" { "$basetexture" "effects/nemesis_tex" "$additive" "1" }`),
		"materials/effects/nemesis_tex.vtf":           rgbaVTF(3, 3, frame0, frame1),
	} {
		if err := w.Add(path, data); err != nil {
			t.Fatal(err)
		}
	}
	tf := filepath.Join(t.TempDir(), "tf") // no hl2 folder beside it
	if err := os.MkdirAll(tf, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tf, "tf2_misc_dir.vpk")
	if err := w.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	a, err := vpk.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := pcf.Parse(pcfData)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]string{}
	for _, name := range f.SystemNames() {
		files[name] = []string{"particles/nemesis.pcf"}
	}
	g := New(Source{
		TFDir:       tf,
		Archives:    []*vpk.Archive{a},
		SystemFiles: files,
		Effects: []Effect{{
			Effect:  schema.Effect{ID: 7, Group: "cosmetic_unusual_effects", System: "particle_nemesis_blue", RefireTime: 0.9},
			Systems: []string{"particle_nemesis_blue"},
		}},
	})
	t.Cleanup(func() {
		g.Close()
		a.Close()
	})
	return g
}

func TestEffectBundleAndSprite(t *testing.T) {
	g := newPreviewGame(t)
	b, err := g.EffectBundle(7)
	if err != nil {
		t.Fatal(err)
	}
	if b.Root != "particle_nemesis_blue" || b.File != "particles/nemesis.pcf" || b.Modified || b.RefireTime != 0.9 {
		t.Errorf("bundle %s from %s, modified %v, refire %v", b.Root, b.File, b.Modified, b.RefireTime)
	}
	// The red systems are in the file but not reachable from the root.
	if len(b.Systems) != 2 || b.Systems["particle_nemesis_burst_blue"] == nil {
		t.Fatalf("systems %v", b.Systems)
	}
	root := b.Systems[b.Root]
	if !reflect.DeepEqual(root.Children, []string{"particle_nemesis_burst_blue"}) || len(root.Operators) != 6 || root.Emitters[0].FunctionName != "emit_instantaneously" {
		t.Errorf("root: children %v, %d operators, emitters %v", root.Children, len(root.Operators), root.Emitters)
	}
	for _, key := range []string{"children", "operators", "preventNameBasedLookup"} {
		if _, ok := root.Attributes[key]; ok {
			t.Errorf("attribute %q kept", key)
		}
	}
	want := map[string]ParticleMaterial{
		"effects/particle_nemesis_blue.vmt": {File: "effects/particle_nemesis_blue", Frames: 2, Width: 3, Height: 3, Additive: true, Shader: "SpriteCard",
			ParticleShading: ParticleShading{RepeatS: true, RepeatT: true}},
		"effects/particle_nemesis_burst.vmt": {Missing: true},
	}
	if !reflect.DeepEqual(b.Materials, want) {
		t.Errorf("materials %+v", b.Materials)
	}
	if _, err := json.Marshal(b); err != nil {
		t.Fatal(err)
	}

	// The particle file is parsed once.
	again, err := g.EffectBundle(7)
	if err != nil || again.Systems[again.Root] != root {
		t.Errorf("second bundle was rebuilt (err %v)", err)
	}

	data, err := g.ParticleSprite(`effects\particle_nemesis_blue.vmt`)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// Both frames stacked; the additive floor (10,2,0) is cleaned to black in each.
	if img.Bounds() != image.Rect(0, 0, 3, 6) {
		t.Fatalf("sprite size %v", img.Bounds())
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	if at(0, 0) != (color.NRGBA{0, 0, 0, 255}) || at(0, 3) != (color.NRGBA{0, 0, 0, 255}) || at(1, 4) != (color.NRGBA{198, 99, 50, 255}) {
		t.Errorf("sprite pixels %v %v %v", at(0, 0), at(0, 3), at(1, 4))
	}

	for name, wantErr := range map[string]error{
		"effects/particle_nemesis_burst": ErrNoSprite,
		"../materials/x":                 ErrBadSpriteName,
	} {
		if _, err := g.ParticleSprite(name); !errors.Is(err, wantErr) {
			t.Errorf("%s: %v, want %v", name, err, wantErr)
		}
	}
	if _, err := g.EffectBundle(8); !errors.Is(err, ErrUnknownEffect) {
		t.Errorf("unknown effect: %v", err)
	}
}
