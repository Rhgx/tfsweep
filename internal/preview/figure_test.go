package preview_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"tfsweep/internal/preview"
)

func TestGameFigure(t *testing.T) {
	g := loadTestGame(t).Previewer()
	if _, err := g.Figure("ninja"); !errors.Is(err, preview.ErrUnknownClass) {
		t.Errorf("unknown class: %v", err)
	}
	if _, err := g.Texture("../secret.vtf", 0); !errors.Is(err, preview.ErrBadTexturePath) {
		t.Errorf("bad texture path: %v", err)
	}
	if _, err := g.Texture("materials/no/such/texture.vtf", 0); !errors.Is(err, preview.ErrNotInVPKs) {
		t.Errorf("missing texture: %v", err)
	}
	decoded := map[string]bool{}
	decode := func(path string, faces int) {
		for face := range faces {
			if path == "" || decoded[path] {
				return
			}
			if _, err := g.Texture(path, face); err != nil {
				t.Errorf("%s face %d: %v", path, face, err)
			}
		}
		decoded[path] = true
	}
	for _, class := range []string{"scout", "sniper", "soldier", "demoman", "medic", "heavy", "pyro", "spy", "engineer"} {
		f, err := g.Figure(class)
		if err != nil {
			t.Fatalf("%s: %v", class, err)
		}
		if f.Hat == nil {
			t.Fatalf("%s: no hat", class)
		}
		if f.Weapon == nil {
			t.Fatalf("%s: no weapon", class)
		}
		// Bone merge: a hat or weapon bone named like a player bone is placed where the player's is.
		placed := map[string][3]float32{}
		for _, b := range f.Player.Bones {
			placed[strings.ToLower(b.Name)] = preview.BoneOrigin(b.PoseToBone)
		}
		for _, m := range []*preview.Model{f.Hat, f.Weapon} {
			for _, b := range m.Bones {
				want, ok := placed[strings.ToLower(b.Name)]
				if !ok {
					continue
				}
				got := preview.BoneOrigin(b.PoseToBone)
				for i := range got {
					if math.Abs(float64(got[i]-want[i])) > 0.01 {
						t.Errorf("%s: %s bone %s at %v, the player's at %v", class, m.Path, b.Name, got, want)
						break
					}
				}
			}
		}
		eyes := 0
		for _, m := range []*preview.Model{f.Player, f.Hat, f.Weapon} {
			tris := 0
			for _, p := range m.Parts {
				tris += len(p.Indices) / 3
				mat := p.Part.Material
				if len(p.Positions) != len(p.Normals) || len(p.UVs)*3 != len(p.Positions)*2 {
					t.Errorf("%s: part %s has %d positions, %d normals, %d uvs", m.Path, mat, len(p.Positions), len(p.Normals), len(p.UVs))
				}
				if p.Material == nil {
					t.Errorf("%s: part %s has no material", m.Path, mat)
					continue
				}
				switch p.Material.Shader {
				case "eyerefract":
					if p.Eyeball == nil || p.Material.Iris == "" || p.Material.CorneaTexture == "" {
						t.Errorf("%s: eye %s: eyeball %+v, material %+v", m.Path, mat, p.Eyeball, p.Material)
					}
					eyes++
					decode(p.Material.Iris, 1)
					decode(p.Material.CorneaTexture, 1)
					decode(p.Material.AmbientOcclTexture, 1)
					decode(p.Material.Envmap, 6)
				case "vertexlitgeneric":
					if p.Material.BaseTexture == "" {
						t.Errorf("%s: %s has no base texture", m.Path, mat)
					}
				default:
					t.Logf("%s: %s uses %s", m.Path, mat, p.Material.Shader)
				}
				decode(p.Material.BaseTexture, 1)
				decode(p.Material.NormalMap, 1)
				decode(p.Material.LightwarpTexture, 1)
				decode(p.Material.PhongExponentTexture, 1)
			}
			if tris < 100 || len(m.Bones) == 0 {
				t.Errorf("%s: %d triangles, %d bones", m.Path, tris, len(m.Bones))
			}
		}
		// The Demoman has one eye; the Pyro's mask and the Engineer's goggles cover theirs.
		want := 2
		switch class {
		case "demoman":
			want = 1
		case "pyro", "engineer":
			want = 0
		}
		if eyes != want {
			t.Errorf("%s: %d eyes, want %d", class, eyes, want)
		}
		if len(f.Player.Hitboxes) < 10 {
			t.Errorf("%s: %d hitboxes", class, len(f.Player.Hitboxes))
		}
		head := false
		for _, a := range f.Player.Attachments {
			head = head || a.Name == "eyeglow_L"
		}
		if !head {
			t.Errorf("%s: no eyeglow_L attachment", class)
		}
	}
	t.Logf("%d textures decoded", len(decoded))
}
