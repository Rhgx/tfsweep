// Command genthumbs converts the update art of the weapon-versions mod (Era Fortress) into the small
// JPEG thumbnails the UI shows in its update picker.
//
//	go run ./tools/genthumbs -mod <path to weapon-versions game/mod_tf> -out internal/ui/updateart
//
// It writes <date>.jpg for every named update that has an image and removes thumbnails of dates that
// are no longer named updates. The mod folder is only read.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"

	"tfsweep/internal/eras"
	"tfsweep/internal/kv"
	"tfsweep/internal/vtf"
)

// The picker draws a thumbnail inside 72x48 CSS pixels; twice that keeps it sharp on dense screens.
const (
	thumbWidth  = 144
	thumbHeight = 96
	jpegQuality = 85
)

func main() {
	modDir := flag.String("mod", "", "path to weapon-versions game/mod_tf")
	outDir := flag.String("out", "internal/ui/updateart", "output folder for the <date>.jpg files")
	flag.Parse()
	if *modDir == "" {
		fmt.Fprintln(os.Stderr, "genthumbs: -mod is required")
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*modDir, *outDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(modDir, outDir string) error {
	data, err := eras.Embedded()
	if err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(modDir, "scripts", "weapon_version_updates.txt"))
	if err != nil {
		return fmt.Errorf("genthumbs: %w", err)
	}
	images, err := updateImages(text)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("genthumbs: %w", err)
	}

	written := map[string]bool{}
	var missing []string
	var total int
	for _, u := range data.Named() {
		name := images[u.Date]
		if name == "" {
			missing = append(missing, u.Date+" "+u.Name)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(modDir, "materials", "vgui", filepath.FromSlash(name)+".vtf"))
		if err != nil {
			return fmt.Errorf("genthumbs: %s: %w", u.Date, err)
		}
		img, err := vtf.Decode(raw)
		if err != nil {
			return fmt.Errorf("genthumbs: %s.vtf: %w", name, err)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, thumbnail(img, thumbWidth, thumbHeight), &jpeg.Options{Quality: jpegQuality}); err != nil {
			return fmt.Errorf("genthumbs: encode %s: %w", u.Date, err)
		}
		file := u.Date + ".jpg"
		if err := os.WriteFile(filepath.Join(outDir, file), buf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("genthumbs: %w", err)
		}
		written[file] = true
		total += buf.Len()
	}

	old, err := filepath.Glob(filepath.Join(outDir, "*.jpg"))
	if err != nil {
		return fmt.Errorf("genthumbs: %w", err)
	}
	for _, path := range old {
		if !written[filepath.Base(path)] {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("genthumbs: %w", err)
			}
			fmt.Println("genthumbs: removed", filepath.Base(path))
		}
	}

	fmt.Printf("genthumbs: wrote %d thumbnails to %s (%d KB)\n", len(written), outDir, total/1024)
	for _, m := range missing {
		fmt.Println("genthumbs: no image for", m)
	}
	return nil
}

// updateImages reads weapon_version_updates.txt and returns date -> "image" (a path below
// materials/vgui, without extension).
func updateImages(text []byte) (map[string]string, error) {
	root, err := kv.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("genthumbs: parse weapon_version_updates.txt: %w", err)
	}
	top := root.Get("WeaponVersionUpdates")
	if !top.IsBlock() {
		return nil, fmt.Errorf("genthumbs: weapon_version_updates.txt has no WeaponVersionUpdates block")
	}
	out := map[string]string{}
	for _, n := range top.Children {
		if !n.IsBlock() || !eras.ValidDate(n.Key) {
			continue
		}
		image := strings.ReplaceAll(n.String("image"), "\\", "/")
		if image == "" {
			continue
		}
		if strings.HasPrefix(image, "/") || strings.Contains(image, "..") || strings.Contains(image, ":") {
			return nil, fmt.Errorf("genthumbs: %s has an image outside materials/vgui: %q", n.Key, image)
		}
		out[n.Key] = image
	}
	return out, nil
}

// thumbnail trims the images' plain border and box-scales the art to fit maxW x maxH. Transparent
// pixels are drawn on black, as JPEG has no alpha.
func thumbnail(src image.Image, maxW, maxH int) *image.RGBA {
	b := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Rect, image.Black, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, src, b.Min, draw.Over)

	art := artBounds(flat)
	sw, sh := art.Dx(), art.Dy()
	w, h := maxW, max(sh*maxW/sw, 1)
	if h > maxH {
		w, h = max(sw*maxH/sh, 1), maxH
	}
	if w >= sw || h >= sh { // never scale up
		w, h = sw, sh
	}

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := art.Min.Y+y*sh/h, art.Min.Y+max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := art.Min.X+x*sw/w, art.Min.X+max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, n uint32
			for sy := y0; sy < y1; sy++ {
				row := flat.Pix[sy*flat.Stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4:]
					r += uint32(p[0])
					g += uint32(p[1])
					bl += uint32(p[2])
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = byte(r/n), byte(g/n), byte(bl/n), 0xff
		}
	}
	return dst
}

// borderTolerance is how far a channel may be from the border color and still count as border; the
// source textures are compressed, so the border is not perfectly flat.
const borderTolerance = 10

// artBounds returns the smallest rectangle holding every pixel that differs from the top left (border)
// pixel. An image of one color is returned whole.
func artBounds(img *image.RGBA) image.Rectangle {
	border := img.Pix[:3]
	differs := func(p []byte) bool {
		for i := range 3 {
			if d := int(p[i]) - int(border[i]); d > borderTolerance || d < -borderTolerance {
				return true
			}
		}
		return false
	}
	box := image.Rectangle{}
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if differs(img.Pix[y*img.Stride+x*4:]) {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		return img.Rect
	}
	return box
}
