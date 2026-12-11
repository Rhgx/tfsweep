package preview

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"tfsweep/internal/kv"
	"tfsweep/internal/vpk"
	"tfsweep/internal/vtf"
)

// Particle sprites, resolved and decoded like warpaint-viewer's extractor does.

var (
	ErrBadSpriteName = errors.New("invalid particle sprite name")
	ErrNoSprite      = errors.New("particle sprite not found")
)

// hl2VPKs are the Half-Life 2 base VPKs TF2 also mounts, searched after the game's own. Several
// particle materials (vgui/white, the smoke sprites, fleck_glass3) exist only there.
var hl2VPKs = []string{"hl2_misc_dir.vpk", "hl2_textures_dir.vpk"}

// SpriteName normalizes a particle system's material reference into the sprite name ParticleSprite
// takes. It reports false for anything that is not a plain relative game path.
func SpriteName(material string) (string, bool) {
	n := strings.ToLower(strings.ReplaceAll(material, `\`, "/"))
	n = strings.TrimSuffix(strings.TrimPrefix(n, "materials/"), ".vmt")
	if n == "" || len(n) > 256 || strings.HasPrefix(n, "/") || strings.Contains(n, "..") {
		return "", false
	}
	for _, r := range n {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./ ", r)
		if !ok {
			return "", false
		}
	}
	return n, true
}

type spriteSource struct {
	entry   ParticleMaterial
	archive *vpk.Archive // holds texture
	texture string       // game path of the VTF; "" when the material is missing
}

func (pv *Previewer) particleMaterial(ref string) (ParticleMaterial, error) {
	name, ok := SpriteName(ref)
	if !ok {
		return ParticleMaterial{Error: ErrBadSpriteName.Error()}, nil
	}
	src, err := pv.spriteSource(name)
	if err != nil {
		return ParticleMaterial{}, err
	}
	return src.entry, nil
}

// spriteSource resolves a sprite name once, as the viewer does: the VMT's $basetexture (else
// $normalmap), else the material path itself as a VTF. Without a readable VMT it blends additively.
func (pv *Previewer) spriteSource(name string) (*spriteSource, error) {
	return cached(&pv.cache.mu, &pv.cache.sources, name, func() (*spriteSource, error) {
		archives, err := pv.spriteArchives()
		if err != nil {
			return nil, err
		}
		find := func(path string) *vpk.Archive {
			for _, a := range archives {
				if a.Has(path) {
					return a
				}
			}
			return nil
		}

		// A .vtf name is a material's detail or second texture.
		if strings.HasSuffix(name, ".vtf") {
			src := &spriteSource{}
			if a := find("materials/" + name); a != nil {
				src.archive, src.texture = a, "materials/"+name
			}
			return src, pv.readSpriteTexture(src, name)
		}

		src := &spriteSource{entry: ParticleMaterial{Additive: true}}
		vmtPath := "materials/" + name + ".vmt"
		if a := find(vmtPath); a != nil {
			data, err := a.ReadFile(vmtPath)
			if err != nil {
				return nil, err
			}
			// A VMT that does not parse is treated as absent, as the viewer does.
			if m, err := readParticleVMT(data); err == nil {
				src.entry.Shader, src.entry.Additive = m.shader, m.additive
				src.entry.Overbright, src.entry.AddSelf = m.overbright, m.addSelf
				src.entry.ParticleShading = m.shading
				if m.texture != "" {
					path := "materials/" + m.texture + ".vtf"
					if a := find(path); a != nil {
						src.archive, src.texture = a, path
					}
				}
				// A missing detail or second texture is left out.
				second := func(t *ParticleTexture) (bool, error) {
					s, err := pv.spriteSource(t.File + ".vtf")
					if err != nil || s.entry.File == "" {
						return false, err
					}
					t.File, t.RepeatS, t.RepeatT = s.entry.File, s.entry.RepeatS, s.entry.RepeatT
					return true, nil
				}
				if d := src.entry.Detail; d != nil {
					if ok, err := second(&d.ParticleTexture); err != nil {
						return nil, err
					} else if !ok {
						src.entry.Detail = nil
					}
				}
				if t := src.entry.Texture2; t != nil {
					if ok, err := second(t); err != nil {
						return nil, err
					} else if !ok {
						src.entry.Texture2 = nil
					}
				}
			}
		}
		if src.texture == "" {
			path := "materials/" + name + ".vtf"
			if a := find(path); a != nil {
				src.archive, src.texture = a, path
			}
		}
		return src, pv.readSpriteTexture(src, name)
	})
}

// readSpriteTexture fills a sprite entry from its texture. A source without one becomes Missing.
func (pv *Previewer) readSpriteTexture(src *spriteSource, name string) error {
	if src.texture == "" {
		src.entry = ParticleMaterial{Missing: true}
		return nil
	}
	data, err := src.archive.ReadFile(src.texture)
	if err != nil {
		return err
	}
	info, err := vtf.ReadInfo(data)
	if err != nil {
		src.entry.Error = fmt.Sprintf("%s: %v", src.texture, err)
		return nil
	}
	src.entry.File, src.entry.Frames = name, info.Frames
	src.entry.Width, src.entry.Height = info.Width, info.Height
	src.entry.RepeatS, src.entry.RepeatT = info.Flags&vtf.FlagClampS == 0, info.Flags&vtf.FlagClampT == 0
	if sheet := vtf.ReadSheet(data); sheet != nil {
		src.entry.Sheet = particleSheet(sheet)
	}
	return nil
}

// spriteArchives returns the game's VPKs followed by the HL2 base VPKs, opened on first use if present.
func (pv *Previewer) spriteArchives() ([]*vpk.Archive, error) {
	c := &pv.cache
	c.hl2Once.Do(func() {
		dir := filepath.Join(filepath.Dir(pv.tfDir), "hl2")
		for _, name := range hl2VPKs {
			a, err := vpk.Open(filepath.Join(dir, name))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				c.hl2Err = err
				return
			}
			c.hl2 = append(c.hl2, a)
		}
	})
	if c.hl2Err != nil {
		return nil, c.hl2Err
	}
	return append(pv.archives[:len(pv.archives):len(pv.archives)], c.hl2...), nil
}

type particleVMT struct {
	shader     string
	additive   bool
	overbright *float64 // nil: the default, 1
	addSelf    *float64 // nil: the default, 0
	texture    string   // normalized like a sprite name, "" when the VMT names none
	// Detail and Texture2 name their texture like texture until spriteSource resolves them.
	shading ParticleShading
}

// jsFloatPrefix matches what JavaScript's parseFloat reads from the start of a string.
var jsFloatPrefix = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?`)

func readParticleVMT(data []byte) (particleVMT, error) {
	root, err := kv.Parse([]byte(kv.DecodeText(data)))
	if err != nil {
		return particleVMT{}, err
	}
	var m particleVMT
	var body, insert *kv.Node
	for _, c := range root.Children {
		if !c.IsBlock() && strings.HasPrefix(c.Key, "#") {
			continue // #base and #include lines
		}
		m.shader, body = c.Key, c
		break
	}
	if b := body.Get("insert"); b.IsBlock() {
		insert = b
	}
	// Values in a patch material's insert block win over the body's own.
	value := func(key string) (string, bool) {
		for _, n := range []*kv.Node{insert, body} {
			if c := n.Get(key); c != nil && !c.IsBlock() {
				return c.Value, true
			}
		}
		return "", false
	}

	// The viewer's test is parseFloat(value) !== 0, so a value that is not a number counts as additive.
	if v, ok := value("$additive"); ok {
		m.additive = true
		if num := jsFloatPrefix.FindString(strings.TrimLeft(v, " \t\r\n")); num != "" {
			f, err := strconv.ParseFloat(num, 64)
			m.additive = err != nil || f != 0
		}
	}
	// Kept only when they differ from the defaults. A "srgb?" variant wins: PC TF2 blends in linear light.
	if strings.EqualFold(m.shader, "spritecard") {
		read := func(key string) (float64, bool) {
			v, ok := value("srgb?" + key)
			if !ok {
				v, ok = value(key)
			}
			if !ok {
				return 0, false
			}
			return parseLeadingFloat(v)
		}
		if f, ok := read("$overbrightfactor"); ok && f != 1 {
			m.overbright = &f
		}
		if f, ok := read("$addself"); ok && f != 0 {
			m.addSelf = &f
		}
	}
	textureName := func(key string) string {
		tex, _ := value(key)
		if tex == "" {
			return ""
		}
		tex = strings.ToLower(strings.ReplaceAll(tex, `\`, "/"))
		tex = strings.TrimPrefix(tex, "materials/")
		for _, ext := range []string{".vtf", ".tga", ".psd"} {
			tex = strings.TrimSuffix(tex, ext)
		}
		return tex
	}
	m.texture = textureName("$basetexture")
	if m.texture == "" {
		m.texture = textureName("$normalmap")
	}
	readShading(&m, value, textureName, body.Get("proxies"))
	return m, nil
}

// readShading fills m.shading, and m.additive for the Sprite shader, whose blend comes from its
// render mode.
func readShading(m *particleVMT, value func(string) (string, bool), textureName func(string) string, proxies *kv.Node) {
	num := func(key string) (float64, bool) {
		v, ok := value(key)
		if !ok {
			return 0, false
		}
		return parseLeadingFloat(v)
	}
	flag := func(key string) bool {
		f, ok := num(key)
		return ok && f != 0
	}
	// set reports whether any of keys was in the VMT.
	floats := func(keys []string, out []float64) (set bool) {
		for i, key := range keys {
			if f, ok := num(key); ok {
				out[i], set = f, true
			}
		}
		return set
	}

	sh := &m.shading
	sh.IgnoreZ = flag("$ignorez")
	switch strings.ToLower(m.shader) {
	case "spritecard":
		if f, ok := num("$blendframes"); ok && f == 0 {
			sh.NoFrameBlend = true
		}
		size := [4]float64{0, 20, 10, 20}
		if floats([]string{"$minsize", "$maxsize", "$startfadesize", "$endfadesize"}, size[:]) {
			sh.ScreenSize = &size
		}
		far := [2]float64{100000, 400}
		if floats([]string{"$maxdistance", "$farfadeinterval"}, far[:]) {
			sh.FarFade = &far
		}
	case "sprite":
		// Glows also skip the depth test. Normal mode (0) uses no vertex color, and
		// $ignorevertexcolors drops it from additive mode (5).
		mode, _ := num("$spriterendermode")
		switch int(mode) {
		case 3, 9: // kRenderGlow, kRenderWorldGlow
			m.additive, sh.IgnoreZ = true, true
		case 5, 7: // kRenderTransAdd, kRenderTransAddFrameBlend
			m.additive = true
		default:
			m.additive = false
		}
		if int(mode) == 0 || int(mode) == 5 && flag("$ignorevertexcolors") {
			sh.NoVertexColor, sh.NoVertexAlpha = true, true
		}
		if f, ok := num("$nosrgb"); !ok || f != 0 {
			sh.Gamma = true
		}
	case "unlitgeneric":
		// Either flag brings in the vertex color; only $vertexalpha its alpha.
		sh.NoVertexAlpha = !flag("$vertexalpha")
		sh.NoVertexColor = sh.NoVertexAlpha && !flag("$vertexcolor")
		if tex := textureName("$detail"); tex != "" {
			d := &ParticleDetail{ParticleTexture: ParticleTexture{File: tex}, Scale: 4, Factor: 1}
			if f, ok := num("$detailblendmode"); ok {
				d.Mode = int(f)
			}
			if f, ok := num("$detailscale"); ok {
				d.Scale = f
			}
			if f, ok := num("$detailblendfactor"); ok {
				d.Factor = f
			}
			sh.Detail = d
		}
	case "unlittwotexture":
		sh.NoVertexColor = !flag("$vertexcolor")
		sh.NoVertexAlpha = sh.NoVertexColor
		if tex := textureName("$texture2"); tex != "" {
			sh.Texture2 = &ParticleTexture{File: tex}
		}
	}

	// Texture proxies, keyed by the variable they write.
	transforms := map[string]*ParticleTransform{}
	var proxyNodes []*kv.Node
	if proxies.IsBlock() {
		proxyNodes = proxies.Children
	}
	for _, p := range proxyNodes {
		if !p.IsBlock() {
			continue
		}
		param := func(key string, def float64) float64 {
			if f, ok := parseLeadingFloat(p.String(key)); ok {
				return f
			}
			return def
		}
		switch strings.ToLower(p.Key) {
		case "texturescroll":
			rate, scale := param("texturescrollrate", 1), param("texturescale", 1)
			angle := param("texturescrollangle", 0) * math.Pi / 180
			transforms[strings.ToLower(p.String("texturescrollvar"))] = &ParticleTransform{
				Matrix: [6]float64{scale, 0, 0, 0, scale, 0},
				Scroll: &[2]float64{rate * math.Cos(angle), rate * math.Sin(angle)},
			}
		case "texturetransform":
			vec := func(key string, def [2]float64) [2]float64 {
				v, ok := value(p.String(key))
				if !ok {
					return def
				}
				fields := strings.Fields(strings.Trim(strings.TrimSpace(v), "[]{}"))
				if len(fields) == 1 {
					if f, ok := parseLeadingFloat(fields[0]); ok {
						return [2]float64{f, f}
					}
				}
				if len(fields) >= 2 {
					x, okX := parseLeadingFloat(fields[0])
					y, okY := parseLeadingFloat(fields[1])
					if okX && okY {
						return [2]float64{x, y}
					}
				}
				return def
			}
			center := vec("centervar", [2]float64{0.5, 0.5})
			scale := vec("scalevar", [2]float64{1, 1})
			translate := vec("translatevar", [2]float64{0, 0})
			angle := 0.0
			if v, ok := value(p.String("rotatevar")); ok {
				angle, _ = parseLeadingFloat(v)
			}
			c, s := math.Cos(angle*math.Pi/180), math.Sin(angle*math.Pi/180)
			// Rotate(angle) * Scale applied to (st - center), then + center + translate.
			a, b := c*scale[0], -s*scale[1]
			d, e := s*scale[0], c*scale[1]
			transforms[strings.ToLower(p.String("resultvar"))] = &ParticleTransform{Matrix: [6]float64{
				a, b, center[0] + translate[0] - a*center[0] - b*center[1],
				d, e, center[1] + translate[1] - d*center[0] - e*center[1],
			}}
		case "animatedtexture", "animatedoffsettexture":
			// frame = rate * time, wrapped.
			if strings.EqualFold(p.String("animatedtexturevar"), "$basetexture") {
				sh.FrameRate = param("animatedtextureframerate", 15)
			}
		}
	}
	sh.Transform = transforms["$basetexturetransform"]
	if sh.Detail != nil {
		sh.Detail.Transform = transforms["$detailtexturetransform"]
	}
	if sh.Texture2 != nil {
		sh.Texture2.Transform = transforms["$texture2transform"]
	}
}

func particleSheet(s *vtf.Sheet) *ParticleSheet {
	out := &ParticleSheet{Sequences: make([]ParticleSequence, len(s.Sequences))}
	for i, seq := range s.Sequences {
		frames := make([][4]float64, len(seq.Frames))
		times := make([]float64, len(seq.Frames))
		for j, f := range seq.Frames {
			for k, c := range f.UV {
				frames[j][k] = float64(c)
			}
			times[j] = float64(f.DisplayTime)
		}
		out.Sequences[i] = ParticleSequence{Clamp: seq.Clamp, Frames: frames, Times: times}
	}
	return out
}

// spriteCacheLimit bounds the PNGs kept in memory (all sprites total about 145 MB); when it is
// reached the cache starts over.
const spriteCacheLimit = 64 << 20

// ParticleSprite returns a material's sprite as a PNG with every frame stacked top to bottom.
func (pv *Previewer) ParticleSprite(name string) ([]byte, error) {
	name, ok := SpriteName(name)
	if !ok {
		return nil, ErrBadSpriteName
	}
	c := &pv.cache
	c.mu.Lock()
	data, ok := c.sprites[name]
	c.mu.Unlock()
	if ok {
		return data, nil
	}

	// Two requests for the same sprite at once both render it; the page asks for each sprite once.
	data, err := pv.renderSprite(name)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sprites == nil || c.spriteBytes+len(data) > spriteCacheLimit {
		c.sprites, c.spriteBytes = map[string][]byte{}, 0
	}
	if _, ok := c.sprites[name]; !ok {
		c.sprites[name] = data
		c.spriteBytes += len(data)
	}
	return data, nil
}

func (pv *Previewer) renderSprite(name string) ([]byte, error) {
	src, err := pv.spriteSource(name)
	if err != nil {
		return nil, err
	}
	if src.texture == "" {
		return nil, fmt.Errorf("%w: %s", ErrNoSprite, name)
	}
	data, err := src.archive.ReadFile(src.texture)
	if err != nil {
		return nil, err
	}
	info, err := vtf.ReadInfo(data)
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", src.texture, err)
	}
	frames, err := vtf.DecodeFrames(data)
	if err != nil {
		return nil, fmt.Errorf("preview: %s: %w", src.texture, err)
	}
	strip := image.NewNRGBA(image.Rect(0, 0, info.Width, info.Height*len(frames)))
	for i, f := range frames {
		if info.Format == vtf.FormatA8 {
			// The viewer decodes alpha-only textures as white, so the particle color shows through.
			for p := 0; p < len(f.Pix); p += 4 {
				f.Pix[p], f.Pix[p+1], f.Pix[p+2] = 255, 255, 255
			}
		}
		if src.entry.Additive {
			cleanBackgroundFloor(f)
		}
		copy(strip.Pix[i*len(f.Pix):], f.Pix)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, strip); err != nil {
		return nil, fmt.Errorf("preview: encode %s: %w", src.texture, err)
	}
	return buf.Bytes(), nil
}

// cleanBackgroundFloor is the viewer's fix for additive textures whose background is not black,
// which shows as faint squares: a uniform dark border is rescaled to black.
func cleanBackgroundFloor(img *image.NRGBA) {
	const borderTolerance, floorMaxChannel = 6, 24
	w, h := img.Rect.Dx(), img.Rect.Dy()
	pix := img.Pix
	var border []int // pixel indexes, in the viewer's order (corners and thin images repeat)
	for x := range w {
		border = append(border, x, (h-1)*w+x)
	}
	for y := 1; y < h-1; y++ {
		border = append(border, y*w, y*w+w-1)
	}

	var mean [3]float64
	for _, i := range border {
		for c := range 3 {
			mean[c] += float64(pix[i*4+c])
		}
	}
	for c := range mean {
		mean[c] /= float64(len(border))
	}
	if max(mean[0], mean[1], mean[2]) >= floorMaxChannel {
		return
	}
	for _, i := range border {
		for c := range 3 {
			if math.Abs(float64(pix[i*4+c])-mean[c]) > borderTolerance {
				return
			}
		}
	}
	var floor [3]float64
	for c := range floor {
		floor[c] = math.Floor(mean[c] + 0.5) // Math.round
	}
	if floor == [3]float64{} {
		return
	}
	for i := range w * h {
		for c := range 3 {
			v := float64(pix[i*4+c])
			pix[i*4+c] = byte(math.Floor(max(0, v-floor[c])*255/(255-floor[c]) + 0.5))
		}
	}
}
