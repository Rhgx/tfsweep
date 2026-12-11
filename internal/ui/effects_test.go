package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tfsweep/internal/preview"
	"tfsweep/internal/ui/fakegame"
)

func TestEffectPreview(t *testing.T) {
	e := newTestEnv(t)
	b := decode[preview.EffectBundle](t, e.do(t, "GET", "/api/effect?id=13", nil))
	if b.Root == "" || b.Systems[b.Root] == nil {
		t.Fatalf("bundle %+v", b)
	}
	m, ok := b.Materials[fakegame.FakeSprite+".vmt"]
	if !ok || m.File != "/api/particle-sprite?name=effects%2Ffake_sprite" {
		t.Fatalf("materials %+v", b.Materials)
	}
	w := e.do(t, "GET", m.File, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(w.Body.String(), "\x89PNG") {
		t.Errorf("sprite: status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}

	cases := map[string]int{
		"/api/effect?id=99":                            http.StatusNotFound,
		"/api/effect?id=abc":                           http.StatusBadRequest,
		"/api/effect?id=-1":                            http.StatusBadRequest,
		"/api/effect":                                  http.StatusBadRequest,
		"/api/particle-sprite?name=effects/other":      http.StatusNotFound,
		"/api/particle-sprite?name=..%2F..%2Fsecret":   http.StatusBadRequest,
		"/api/particle-sprite?name=%2Fetc%2Fpasswd":    http.StatusBadRequest,
		"/api/particle-sprite?name=c:%5Cwindows%5Cwin": http.StatusBadRequest,
		"/api/particle-sprite":                         http.StatusBadRequest,
	}
	for path, code := range cases {
		if w := e.do(t, "GET", path, nil); w.Code != code {
			t.Errorf("%s: status %d, want %d", path, w.Code, code)
		}
	}
	if w := e.do(t, "POST", "/api/effect?id=13", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/effect: status %d", w.Code)
	}

	for _, path := range []string{"/api/effect?id=13", m.File} {
		w := httptest.NewRecorder()
		e.s.ServeHTTP(w, httptest.NewRequest("GET", "http://"+testHost+path, nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s without a token: status %d", path, w.Code)
		}
	}

	// The page builds textures from fetched sprites, possibly through blob URLs.
	if csp := e.do(t, "GET", "/api/effect?id=13", nil).Header().Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self' data: blob:") {
		t.Errorf("CSP %q", csp)
	}
}

// A material's detail and second texture are fetched like its sprite, and rewriting them leaves the
// backend's cached materials alone.
func TestMaterialURLs(t *testing.T) {
	in := map[string]preview.ParticleMaterial{"effects/aurora.vmt": {
		File: "effects/aurora",
		ParticleShading: preview.ParticleShading{
			Detail:   &preview.ParticleDetail{ParticleTexture: preview.ParticleTexture{File: "effects/grad.vtf"}, Scale: 4, Factor: 1},
			Texture2: &preview.ParticleTexture{File: "effects/lines.vtf"},
		},
	}}
	m := materialURLs(in)["effects/aurora.vmt"]
	if m.File != "/api/particle-sprite?name=effects%2Faurora" || m.Detail.File != "/api/particle-sprite?name=effects%2Fgrad.vtf" ||
		m.Texture2.File != "/api/particle-sprite?name=effects%2Flines.vtf" || m.Detail.Scale != 4 {
		t.Errorf("rewritten %+v, detail %+v, texture2 %+v", m, m.Detail, m.Texture2)
	}
	if src := in["effects/aurora.vmt"]; src.File != "effects/aurora" || src.Detail.File != "effects/grad.vtf" || src.Texture2.File != "effects/lines.vtf" {
		t.Errorf("source changed: %+v", src)
	}
}
