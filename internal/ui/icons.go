package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
	"sync"

	"tfsweep/internal/steam"
	"tfsweep/internal/vpk"
	"tfsweep/internal/vtf"
)

var (
	errBadIconPath = errors.New("invalid icon path")
	errNoIcon      = errors.New("icon not found")
)

// iconStore serves backpack icons from the game's VPKs as PNGs scaled to the requested size. The VPKs
// are opened on the first request; results (including misses) are cached for the life of the server.
type iconStore struct {
	tfDir string

	openOnce sync.Once
	archives []*vpk.Archive
	openErr  error

	mu    sync.Mutex
	cache map[string][]byte // "path@size" -> PNG, nil for a miss
}

func newIconStore(tfDir string) *iconStore {
	return &iconStore{tfDir: tfDir, cache: map[string][]byte{}}
}

func (s *iconStore) open() error {
	s.openOnce.Do(func() {
		if s.tfDir == "" {
			return
		}
		for _, path := range steam.GameVPKs(s.tfDir) {
			a, err := vpk.Open(path)
			if err != nil {
				s.openErr = fmt.Errorf("icons: %w", err)
				return
			}
			s.archives = append(s.archives, a)
		}
	})
	return s.openErr
}

func (s *iconStore) close() error {
	var errs []error
	for _, a := range s.archives {
		errs = append(errs, a.Close())
	}
	return errors.Join(errs...)
}

// png returns the icon at materials/<path>.vtf (or its _large variant) as a PNG that fits size x size.
func (s *iconStore) png(path string, size int) ([]byte, error) {
	path, ok := cleanIconPath(path)
	if !ok {
		return nil, errBadIconPath
	}
	key := path + "@" + strconv.Itoa(size)
	s.mu.Lock()
	data, cached := s.cache[key]
	s.mu.Unlock()
	if cached {
		if data == nil {
			return nil, errNoIcon
		}
		return data, nil
	}

	data, err := s.render(path, size)
	if err != nil && !errors.Is(err, errNoIcon) {
		return nil, err
	}
	s.mu.Lock()
	s.cache[key] = data
	s.mu.Unlock()
	return data, err
}

func (s *iconStore) render(path string, size int) ([]byte, error) {
	if err := s.open(); err != nil {
		return nil, err
	}
	// The small variant (128 px) is enough for a table row; _large (512 px) is the fallback.
	var raw []byte
	var name string
	for _, candidate := range []string{"materials/" + path + ".vtf", "materials/" + path + "_large.vtf"} {
		for _, a := range s.archives {
			if a.Has(candidate) {
				data, err := a.ReadFile(candidate)
				if err != nil {
					return nil, err
				}
				raw, name = data, candidate
				break
			}
		}
		if raw != nil {
			break
		}
	}
	if raw == nil {
		return nil, errNoIcon
	}
	img, err := vtf.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("icons: %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, scaleDown(toNRGBA(img), size)); err != nil {
		return nil, fmt.Errorf("icons: encode %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// cleanIconPath normalizes an image_inventory path and rejects anything that is not a plain relative
// game path.
func cleanIconPath(p string) (string, bool) {
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || len(p) > 256 || strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
		return "", false
	}
	for _, r := range p {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./ ", r)
		if !ok {
			return "", false
		}
	}
	return p, true
}

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		return n
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Rect, img, b.Min, draw.Src)
	return n
}

// scaleDown shrinks src with a box filter so its longer side is size, keeping the aspect ratio. Colors
// are weighted by alpha so transparent pixels do not darken the edges. Smaller images are returned as is.
func scaleDown(src *image.NRGBA, size int) *image.NRGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw <= size && sh <= size {
		return src
	}
	dw, dh := size, size
	if sw > sh {
		dh = max(1, sh*size/sw)
	} else if sh > sw {
		dw = max(1, sw*size/sh)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := y*sh/dh, max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := x*sw/dw, max((x+1)*sw/dw, x*sw/dw+1)
			var r, g, b, a, n uint64
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[(sy-src.Rect.Min.Y)*src.Stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[(sx-src.Rect.Min.X)*4:]
					pa := uint64(p[3])
					r += uint64(p[0]) * pa
					g += uint64(p[1]) * pa
					b += uint64(p[2]) * pa
					a += pa
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			if a > 0 {
				o[0], o[1], o[2] = byte(r/a), byte(g/a), byte(b/a)
			}
			o[3] = byte(a / n)
		}
	}
	return dst
}
