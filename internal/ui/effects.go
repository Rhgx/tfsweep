package ui

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"tfsweep/internal/preview"
)

// handleEffect returns the particle data to preview one effect (preview.EffectBundle). The sprite of
// each material, and its detail and second texture, is given as the URL of handleParticleSprite.
func (s *server) handleEffect(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("id")
	id, err := strconv.Atoi(v)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid effect id %q", v))
		return
	}
	b, err := s.g.EffectBundle(id)
	switch {
	case errors.Is(err, preview.ErrUnknownEffect):
		writeError(w, http.StatusNotFound, err)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// The bundle's systems may be shared with the backend's cache; only the materials are rewritten.
	out := *b
	out.Materials = materialURLs(b.Materials)
	writeJSON(w, out)
}

// materialURLs returns copies of materials with their texture files as sprite URLs, leaving the given
// ones as they are.
func materialURLs(in map[string]preview.ParticleMaterial) map[string]preview.ParticleMaterial {
	out := make(map[string]preview.ParticleMaterial, len(in))
	for ref, m := range in {
		if m.File != "" {
			m.File = spriteURL(m.File)
		}
		if m.Detail != nil {
			d := *m.Detail
			d.File = spriteURL(d.File)
			m.Detail = &d
		}
		if m.Texture2 != nil {
			t := *m.Texture2
			t.File = spriteURL(t.File)
			m.Texture2 = &t
		}
		out[ref] = m
	}
	return out
}

func spriteURL(name string) string {
	return "/api/particle-sprite?name=" + url.QueryEscape(name)
}

// handleParticleSprite serves a particle sprite as a PNG, every frame stacked top to bottom.
func (s *server) handleParticleSprite(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if _, ok := preview.SpriteName(name); !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid sprite name %q", name))
		return
	}
	data, err := s.g.ParticleSprite(name)
	switch {
	case errors.Is(err, preview.ErrBadSpriteName):
		writeError(w, http.StatusBadRequest, err)
		return
	case errors.Is(err, preview.ErrNoSprite):
		writeError(w, http.StatusNotFound, err)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(data)
}
