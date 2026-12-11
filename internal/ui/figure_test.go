package ui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"tfsweep/internal/preview"
	"tfsweep/internal/ui/fakegame"
)

func TestFigure(t *testing.T) {
	e := newTestEnv(t)
	f := decode[figureJSON](t, e.do(t, "GET", "/api/figure?class=soldier", nil))
	if f.Player == nil || f.Hat == nil || len(f.Player.Parts) != 1 || f.Hat.Bones[0].Name != "bip_head" {
		t.Fatalf("figure %+v", f)
	}
	p := f.Player.Parts[0]
	if p.Material == nil || p.Material.BaseTexture != textureURL(fakegame.FakeTexture, 0) || p.Material.Shader != "vertexlitgeneric" {
		t.Fatalf("material %+v", p.Material)
	}
	// A box: 24 vertices of three floats, 36 indexes.
	for name, want := range map[string]struct {
		v string
		n int
	}{"positions": {p.Positions, 24 * 3 * 4}, "normals": {p.Normals, 24 * 3 * 4}, "uvs": {p.UVs, 24 * 2 * 4}, "indices": {p.Indices, 36 * 4}} {
		if b, err := base64.StdEncoding.DecodeString(want.v); err != nil || len(b) != want.n {
			t.Errorf("%s: %d bytes, %v", name, len(b), err)
		}
	}
	for path, code := range map[string]int{
		"/api/figure?class=ninja": http.StatusBadRequest,
		"/api/figure":             http.StatusBadRequest,
		p.Material.BaseTexture:    http.StatusOK,
		"/api/texture?path=" + url.QueryEscape(fakegame.FakeTexture) + "&face=6":  http.StatusBadRequest,
		"/api/texture?path=" + url.QueryEscape(fakegame.FakeTexture):              http.StatusBadRequest,
		"/api/texture?path=materials%2F..%2Fsecret.vtf&face=0":                    http.StatusBadRequest,
		"/api/texture?path=" + url.QueryEscape("materials/other.vtf") + "&face=0": http.StatusNotFound,
	} {
		w := e.do(t, "GET", path, nil)
		if w.Code != code {
			t.Errorf("%s: status %d, want %d", path, w.Code, code)
		}
		if code == http.StatusOK && w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: content type %q", path, w.Header().Get("Content-Type"))
		}
	}
}

func TestMaterialToJSON(t *testing.T) {
	m := materialToJSON(&preview.ModelMaterial{Shader: "eyerefract", Iris: "materials/eye/iris.vtf", Envmap: "materials/eye/cube.vtf"})
	b, err := json.Marshal(m)
	if err != nil || !strings.Contains(string(b), `"envmap":["/api/texture?`) {
		t.Errorf("json %s, %v", b, err)
	}
	if len(m.Envmap) != 6 || m.Envmap[5] != textureURL("materials/eye/cube.vtf", 5) || m.Iris != textureURL("materials/eye/iris.vtf", 0) || m.NormalMap != "" {
		t.Errorf("material %+v", m)
	}
}
