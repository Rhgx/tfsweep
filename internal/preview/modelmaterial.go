package preview

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"tfsweep/internal/kv"
)

// ModelMaterial is what the page draws a model material with; its VertexLitGeneric fields mirror
// warpaint-viewer's WeaponMaterial type. Textures are VTF game paths.
type ModelMaterial struct {
	Shader      string `json:"shader"` // lowercase, "vertexlitgeneric" when the VMT names none
	BaseTexture string `json:"baseTexture,omitempty"`

	NormalMap                string      `json:"normalMap,omitempty"`
	Phong                    bool        `json:"phong"`
	PhongExponent            *float64    `json:"phongExponent"` // nil: the exponent texture or the shader default
	PhongBoost               float64     `json:"phongBoost"`
	PhongExponentTexture     string      `json:"phongExponentTexture,omitempty"`
	PhongExponentFactor      *float64    `json:"phongExponentFactor"`
	LightwarpTexture         string      `json:"lightwarpTexture,omitempty"`
	HalfLambert              bool        `json:"halfLambert"`
	BaseMapAlphaPhongMask    bool        `json:"baseMapAlphaPhongMask"`
	NormalMapAlphaEnvmapMask bool        `json:"normalMapAlphaEnvmapMask"`
	PhongAlbedoTint          bool        `json:"phongAlbedoTint"`
	PhongTint                *[3]float64 `json:"phongTint"`
	PhongFresnelRanges       [3]float64  `json:"phongFresnelRanges"`
	RimLight                 bool        `json:"rimLight"`
	RimLightExponent         float64     `json:"rimLightExponent"`
	RimLightBoost            float64     `json:"rimLightBoost"`
	RimMask                  bool        `json:"rimMask"`
	SelfIllum                bool        `json:"selfIllum"`
	SelfIllumTint            [3]float64  `json:"selfIllumTint"`
	EnvmapTint               [3]float64  `json:"envmapTint"`
	AlphaTest                bool        `json:"alphaTest"`
	AlphaTestReference       float64     `json:"alphaTestReference"`
	Translucent              bool        `json:"translucent"`
	Additive                 bool        `json:"additive"`
	NoCull                   bool        `json:"noCull"`

	// EyeRefract.
	Iris               string     `json:"iris,omitempty"`
	CorneaTexture      string     `json:"corneaTexture,omitempty"`
	AmbientOcclTexture string     `json:"ambientOcclTexture,omitempty"`
	Envmap             string     `json:"envmap,omitempty"`
	EyeballRadius      float64    `json:"eyeballRadius,omitempty"`
	Dilation           float64    `json:"dilation,omitempty"`
	Glossiness         float64    `json:"glossiness,omitempty"`
	ParallaxStrength   float64    `json:"parallaxStrength,omitempty"`
	CorneaBumpStrength float64    `json:"corneaBumpStrength,omitempty"`
	AmbientOcclColor   [3]float64 `json:"ambientOcclColor"`
}

// modelMaterial reads a VMT (a game path) into a ModelMaterial. A patch material is applied over the
// material it includes.
func (pv *Previewer) modelMaterial(vmtPath string) (*ModelMaterial, error) {
	vals, shader, err := pv.vmtValues(vmtPath, 0)
	if err != nil {
		return nil, err
	}
	v := vmtReader(vals)
	m := &ModelMaterial{
		Shader:      shader,
		BaseTexture: v.texture("$basetexture"),
		// VertexLitGeneric's defaults, as warpaint-viewer sets them.
		NormalMap:                v.texture("$bumpmap"),
		Phong:                    v.bool("$phong"),
		PhongExponent:            v.optFloat("$phongexponent"),
		PhongBoost:               v.float("$phongboost", 1),
		PhongExponentTexture:     v.texture("$phongexponenttexture"),
		PhongExponentFactor:      v.optFloat("$phongexponentfactor"),
		LightwarpTexture:         v.texture("$lightwarptexture"),
		HalfLambert:              v.bool("$halflambert"),
		BaseMapAlphaPhongMask:    v.bool("$basemapalphaphongmask"),
		NormalMapAlphaEnvmapMask: v.bool("$normalmapalphaenvmapmask"),
		PhongAlbedoTint:          v.bool("$phongalbedotint"),
		PhongFresnelRanges:       v.vec("$phongfresnelranges", [3]float64{0, 0.5, 1}),
		RimLight:                 v.bool("$rimlight"),
		RimLightExponent:         v.float("$rimlightexponent", 4),
		RimLightBoost:            v.float("$rimlightboost", 1),
		RimMask:                  v.bool("$rimmask"),
		SelfIllum:                v.bool("$selfillum"),
		SelfIllumTint:            v.vec("$selfillumtint", [3]float64{1, 1, 1}),
		AlphaTest:                v.bool("$alphatest"),
		AlphaTestReference:       v.float("$alphatestreference", 0.5),
		Translucent:              v.bool("$translucent"),
		Additive:                 v.bool("$additive"),
		NoCull:                   v.bool("$nocull"),
	}
	// $phong draws with the skin shader, which always lights diffuse half-Lambert.
	m.HalfLambert = m.HalfLambert || m.Phong
	if _, ok := vals["$phongtint"]; ok {
		t := v.vec("$phongtint", [3]float64{1, 1, 1})
		m.PhongTint = &t
	}
	// $envmaptint only applies with an $envmap; without a tint the cube map reflects at full strength.
	if _, ok := vals["$envmap"]; ok {
		m.EnvmapTint = v.vec("$envmaptint", [3]float64{1, 1, 1})
	}
	if shader == "eyerefract" {
		m.Iris = v.texture("$iris")
		m.CorneaTexture = v.texture("$corneatexture")
		m.AmbientOcclTexture = v.texture("$ambientoccltexture")
		m.Envmap = v.texture("$envmap")
		m.EyeballRadius = v.float("$eyeballradius", 0.5)
		m.Dilation = v.float("$dilation", 0.5)
		m.Glossiness = v.float("$glossiness", 1)
		m.ParallaxStrength = v.float("$parallaxstrength", 0.25)
		m.CorneaBumpStrength = v.float("$corneabumpstrength", 1)
		m.AmbientOcclColor = v.vec("$ambientocclcolor", [3]float64{0.33, 0.33, 0.33})
		m.EnvmapTint = [3]float64{}
	}
	return m, nil
}

// vmtValues returns the top-level parameters of a material by lowercase name, and its lowercase shader.
// A "patch" material includes another and overrides it with its insert and replace blocks.
func (pv *Previewer) vmtValues(path string, depth int) (map[string]string, string, error) {
	data, err := pv.readSpriteFile(path)
	if err != nil {
		return nil, "", err
	}
	root, err := kv.Parse([]byte(kv.DecodeText(data)))
	if err != nil {
		return nil, "", err
	}
	var body *kv.Node
	for _, c := range root.Children {
		if c.IsBlock() {
			body = c
			break
		}
	}
	if body == nil {
		return map[string]string{}, "vertexlitgeneric", nil
	}
	shader := strings.ToLower(body.Key)
	vals := map[string]string{}
	if shader == "patch" && depth < 4 {
		include := strings.ToLower(strings.ReplaceAll(body.String("include"), `\`, "/"))
		if vals, shader, err = pv.vmtValues(include, depth+1); err != nil {
			return nil, "", err
		}
		for _, block := range []string{"insert", "replace"} {
			for _, c := range body.Get(block).Children {
				if !c.IsBlock() {
					vals[strings.ToLower(c.Key)] = c.Value
				}
			}
		}
		return vals, shader, nil
	}
	for _, c := range body.Children {
		if !c.IsBlock() {
			vals[strings.ToLower(c.Key)] = c.Value
		}
	}
	return vals, shader, nil
}

// readSpriteFile reads a file from the game VPKs or, failing that, the HL2 ones the game also mounts.
func (pv *Previewer) readSpriteFile(path string) ([]byte, error) {
	archives, err := pv.spriteArchives()
	if err != nil {
		return nil, err
	}
	for _, a := range archives {
		if a.Has(path) {
			return a.ReadFile(path)
		}
	}
	return nil, fmt.Errorf("preview: %s: %w", path, ErrNotInVPKs)
}

// ErrNotInVPKs is returned for a game file that none of the mounted VPKs has.
var ErrNotInVPKs = errors.New("not in the game VPKs")

type vmtReader map[string]string

// texture returns a texture parameter as the game path of its VTF, or "".
func (v vmtReader) texture(key string) string {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v[key]), `\`, "/"))
	if t == "" {
		return ""
	}
	t = strings.TrimPrefix(t, "materials/")
	t = strings.TrimSuffix(t, ".vtf")
	return "materials/" + t + ".vtf"
}

func (v vmtReader) bool(key string) bool {
	f, ok := parseLeadingFloat(v[key])
	return ok && f != 0
}

func (v vmtReader) float(key string, def float64) float64 {
	if f, ok := parseLeadingFloat(v[key]); ok {
		return f
	}
	return def
}

func (v vmtReader) optFloat(key string) *float64 {
	if f, ok := parseLeadingFloat(strings.Trim(v[key], "[]{} ")); ok {
		return &f
	}
	return nil
}

// vec reads "[x y z]" (floats), "{r g b}" (0 to 255) or a single number used for all three.
func (v vmtReader) vec(key string, def [3]float64) [3]float64 {
	s := strings.TrimSpace(v[key])
	if s == "" {
		return def
	}
	scale := 1.0
	if strings.HasPrefix(s, "{") {
		scale = 1.0 / 255
	}
	fields := strings.Fields(strings.Trim(s, "[]{}"))
	var out [3]float64
	switch len(fields) {
	case 1:
		f, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return def
		}
		return [3]float64{f * scale, f * scale, f * scale}
	case 3, 4:
		for i := range 3 {
			f, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				return def
			}
			out[i] = f * scale
		}
		return out
	}
	return def
}

// parseLeadingFloat reads the number a value starts with, as Source's atof does ("1", ".3", "20 // x").
func parseLeadingFloat(s string) (float64, bool) {
	num := jsFloatPrefix.FindString(strings.TrimSpace(s))
	if num == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(num, 64)
	return f, err == nil
}
