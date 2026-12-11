package ui

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"tfsweep/internal/preview"
)

// figureJSON is preview.Figure for the page. Vertex arrays are base64 of little-endian float32 (index
// arrays uint32), to read straight into typed arrays.
type figureJSON struct {
	Player *modelJSON `json:"player"`
	Hat    *modelJSON `json:"hat"`
	Weapon *modelJSON `json:"weapon"`
}

type modelJSON struct {
	Path        string           `json:"path"`
	Bones       []boneJSON       `json:"bones"`
	Attachments []attachmentJSON `json:"attachments"`
	Hitboxes    []hitboxJSON     `json:"hitboxes"`
	Parts       []partJSON       `json:"parts"`
}

type boneJSON struct {
	Name       string      `json:"name"`
	Parent     int         `json:"parent"`
	PoseToBone [12]float32 `json:"pose_to_bone"`
}

type attachmentJSON struct {
	Name  string      `json:"name"`
	Bone  int         `json:"bone"`
	Local [12]float32 `json:"local"`
}

type hitboxJSON struct {
	Bone int        `json:"bone"`
	Min  [3]float32 `json:"min"`
	Max  [3]float32 `json:"max"`
}

type partJSON struct {
	Material  *materialJSON `json:"material"` // null when the model's material is missing
	Eyeball   *eyeballJSON  `json:"eyeball,omitempty"`
	Positions string        `json:"positions"`
	Normals   string        `json:"normals"`
	UVs       string        `json:"uvs"`
	Indices   string        `json:"indices"`
}

// materialJSON is preview.ModelMaterial with its textures as /api/texture URLs. The eye's cube map is its
// six faces, in Source's order (+x, -x, +y, -y, +z, -z).
type materialJSON struct {
	preview.ModelMaterial
	Envmap []string `json:"envmap,omitempty"`
}

type eyeballJSON struct {
	Bone      int        `json:"bone"`
	Origin    [3]float32 `json:"origin"`
	Up        [3]float32 `json:"up"`
	Front     [3]float32 `json:"front"`
	ZOffset   float32    `json:"z_offset"`
	Radius    float32    `json:"radius"`
	IrisScale float32    `json:"iris_scale"`
}

func textureURL(path string, face int) string {
	if path == "" {
		return ""
	}
	return "/api/texture?path=" + url.QueryEscape(path) + "&face=" + strconv.Itoa(face)
}

func materialToJSON(m *preview.ModelMaterial) *materialJSON {
	if m == nil {
		return nil
	}
	out := &materialJSON{ModelMaterial: *m}
	for _, t := range []*string{&out.BaseTexture, &out.NormalMap, &out.PhongExponentTexture, &out.LightwarpTexture, &out.Iris, &out.CorneaTexture, &out.AmbientOcclTexture} {
		*t = textureURL(*t, 0)
	}
	if m.Envmap != "" {
		for face := range 6 {
			out.Envmap = append(out.Envmap, textureURL(m.Envmap, face))
		}
	}
	return out
}

// handleTexture serves one face of a game texture (build.Game.Texture) as a PNG.
func (s *server) handleTexture(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	face, err := strconv.Atoi(q.Get("face"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid face %q", q.Get("face")))
		return
	}
	data, err := s.g.Texture(q.Get("path"), face)
	switch {
	case errors.Is(err, preview.ErrBadTexturePath):
		writeError(w, http.StatusBadRequest, err)
		return
	case errors.Is(err, preview.ErrNotInVPKs):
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

// handleFigure returns a posed class model with an example hat and weapon (preview.Figure).
func (s *server) handleFigure(w http.ResponseWriter, r *http.Request) {
	f, err := s.g.Figure(r.URL.Query().Get("class"))
	switch {
	case errors.Is(err, preview.ErrUnknownClass):
		writeError(w, http.StatusBadRequest, err)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, figureJSON{Player: modelToJSON(f.Player), Hat: modelToJSON(f.Hat), Weapon: modelToJSON(f.Weapon)})
}

func modelToJSON(m *preview.Model) *modelJSON {
	if m == nil {
		return nil
	}
	out := &modelJSON{Path: m.Path, Bones: []boneJSON{}, Attachments: []attachmentJSON{}, Hitboxes: []hitboxJSON{}, Parts: []partJSON{}}
	for _, b := range m.Bones {
		out.Bones = append(out.Bones, boneJSON{Name: b.Name, Parent: b.Parent, PoseToBone: b.PoseToBone})
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, attachmentJSON{Name: a.Name, Bone: a.Bone, Local: a.Local})
	}
	for _, h := range m.Hitboxes {
		out.Hitboxes = append(out.Hitboxes, hitboxJSON{Bone: h.Bone, Min: h.Min, Max: h.Max})
	}
	for _, p := range m.Parts {
		pj := partJSON{Material: materialToJSON(p.Material), Positions: floats(p.Positions), Normals: floats(p.Normals), UVs: floats(p.UVs), Indices: uints(p.Indices)}
		if e := p.Eyeball; e != nil {
			pj.Eyeball = &eyeballJSON{Bone: e.Bone, Origin: e.Origin, Up: e.Up, Front: e.Front, ZOffset: e.ZOffset, Radius: e.Radius, IrisScale: e.IrisScale}
		}
		out.Parts = append(out.Parts, pj)
	}
	return out
}

func floats(v []float32) string {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func uints(v []uint32) string {
	b := make([]byte, 4*len(v))
	for i, n := range v {
		binary.LittleEndian.PutUint32(b[4*i:], n)
	}
	return base64.StdEncoding.EncodeToString(b)
}
