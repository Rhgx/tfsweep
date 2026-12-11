package vtf

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"

	"tfsweep/internal/steam"
	"tfsweep/internal/vpk"
)

// vtfSpec describes a synthetic file. mips lists the image data of the first frame, largest level first.
type vtfSpec struct {
	minor  uint32
	format int32
	w, h   int
	mips   [][]byte
	frames int  // extra frames are filled with 0xAB so a wrong offset shows up
	thumb  bool // include a 4x4 DXT1 low resolution image
}

func buildVTF(s vtfSpec) []byte {
	frames := max(1, s.frames)
	var thumb []byte
	if s.thumb {
		thumb = bytes.Repeat([]byte{0xCD}, 8)
	}
	var img bytes.Buffer
	for i := len(s.mips) - 1; i >= 0; i-- {
		img.Write(s.mips[i])
		for range frames - 1 {
			img.Write(bytes.Repeat([]byte{0xAB}, len(s.mips[i])))
		}
	}

	headerSize := 64
	if s.minor >= 2 {
		headerSize = 80
	}
	if s.minor >= 3 {
		headerSize = 80 + 2*8
	}
	hdr := make([]byte, headerSize)
	le := binary.LittleEndian
	copy(hdr, "VTF\x00")
	le.PutUint32(hdr[4:], 7)
	le.PutUint32(hdr[8:], s.minor)
	le.PutUint32(hdr[12:], uint32(headerSize))
	le.PutUint16(hdr[16:], uint16(s.w))
	le.PutUint16(hdr[18:], uint16(s.h))
	le.PutUint16(hdr[24:], uint16(frames))
	le.PutUint32(hdr[52:], uint32(s.format))
	hdr[56] = byte(len(s.mips))
	if s.thumb {
		le.PutUint32(hdr[57:], FormatDXT1)
		hdr[61], hdr[62] = 4, 4
	} else {
		le.PutUint32(hdr[57:], 0xffffffff)
	}
	if s.minor >= 2 {
		le.PutUint16(hdr[63:], 1)
	}
	if s.minor >= 3 {
		le.PutUint32(hdr[68:], 2)
		hdr[80] = 0x01
		le.PutUint32(hdr[84:], uint32(headerSize))
		hdr[88] = resourceHighRes
		le.PutUint32(hdr[92:], uint32(headerSize+len(thumb)))
	}
	out := append(hdr, thumb...)
	return append(out, img.Bytes()...)
}

func pixelsOf(img image.Image) []color.NRGBA {
	b := img.Bounds()
	var out []color.NRGBA
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out = append(out, color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA))
		}
	}
	return out
}

func TestUncompressedFormats(t *testing.T) {
	// Two pixels: (10,20,30,40) and (50,60,70,80), written in each format's byte order.
	cases := []struct {
		name   string
		format int32
		data   []byte
		want   []color.NRGBA
	}{
		{"RGBA8888", FormatRGBA8888, []byte{10, 20, 30, 40, 50, 60, 70, 80}, []color.NRGBA{{10, 20, 30, 40}, {50, 60, 70, 80}}},
		{"ABGR8888", FormatABGR8888, []byte{40, 30, 20, 10, 80, 70, 60, 50}, []color.NRGBA{{10, 20, 30, 40}, {50, 60, 70, 80}}},
		{"BGRA8888", FormatBGRA8888, []byte{30, 20, 10, 40, 70, 60, 50, 80}, []color.NRGBA{{10, 20, 30, 40}, {50, 60, 70, 80}}},
		{"BGRX8888", FormatBGRX8888, []byte{30, 20, 10, 0, 70, 60, 50, 0}, []color.NRGBA{{10, 20, 30, 255}, {50, 60, 70, 255}}},
		{"RGB888", FormatRGB888, []byte{10, 20, 30, 50, 60, 70}, []color.NRGBA{{10, 20, 30, 255}, {50, 60, 70, 255}}},
		{"BGR888", FormatBGR888, []byte{30, 20, 10, 70, 60, 50}, []color.NRGBA{{10, 20, 30, 255}, {50, 60, 70, 255}}},
		{"I8", FormatI8, []byte{10, 200}, []color.NRGBA{{10, 10, 10, 255}, {200, 200, 200, 255}}},
		{"IA88", FormatIA88, []byte{10, 40, 200, 80}, []color.NRGBA{{10, 10, 10, 40}, {200, 200, 200, 80}}},
		{"A8", FormatA8, []byte{40, 80}, []color.NRGBA{{0, 0, 0, 40}, {0, 0, 0, 80}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			img, err := Decode(buildVTF(vtfSpec{minor: 4, format: c.format, w: 2, h: 1, mips: [][]byte{c.data}}))
			if err != nil {
				t.Fatal(err)
			}
			got := pixelsOf(img)
			if len(got) != 2 || got[0] != c.want[0] || got[1] != c.want[1] {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func dxt1Block(c0, c1 uint16, indices [16]byte) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[0:], c0)
	binary.LittleEndian.PutUint16(b[2:], c1)
	var bits uint32
	for i, idx := range indices {
		bits |= uint32(idx&3) << (2 * i)
	}
	binary.LittleEndian.PutUint32(b[4:], bits)
	return b
}

const (
	red565  = 0xF800
	blue565 = 0x001F
)

func TestDXT1FourColor(t *testing.T) {
	block := dxt1Block(red565, blue565, [16]byte{0, 1, 2, 3})
	img, err := Decode(buildVTF(vtfSpec{minor: 4, format: FormatDXT1, w: 4, h: 4, mips: [][]byte{block}}))
	if err != nil {
		t.Fatal(err)
	}
	got := pixelsOf(img)
	want := []color.NRGBA{{255, 0, 0, 255}, {0, 0, 255, 255}, {170, 0, 85, 255}, {85, 0, 170, 255}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("pixel %d = %v, want %v", i, got[i], w)
		}
	}
	if got[4] != want[0] {
		t.Errorf("pixel 4 = %v, want index 0 color", got[4])
	}
}

func TestDXT1ThreeColor(t *testing.T) {
	// color0 <= color1 selects three-color mode: index 2 is the midpoint, index 3 is black.
	block := dxt1Block(blue565, red565, [16]byte{0, 1, 2, 3})
	for _, c := range []struct {
		format int32
		alpha  uint8
	}{{FormatDXT1, 255}, {FormatDXT1OneBitAlpha, 0}} {
		img, err := Decode(buildVTF(vtfSpec{minor: 4, format: c.format, w: 4, h: 4, mips: [][]byte{block}}))
		if err != nil {
			t.Fatal(err)
		}
		got := pixelsOf(img)
		if want := (color.NRGBA{127, 0, 127, 255}); got[2] != want {
			t.Errorf("format %d: midpoint = %v, want %v", c.format, got[2], want)
		}
		if want := (color.NRGBA{0, 0, 0, c.alpha}); got[3] != want {
			t.Errorf("format %d: index 3 = %v, want %v", c.format, got[3], want)
		}
	}
}

func TestDXT3(t *testing.T) {
	alpha := make([]byte, 8)
	var bits uint64
	for i := range 16 {
		bits |= uint64(i) << (4 * i)
	}
	binary.LittleEndian.PutUint64(alpha, bits)
	// DXT3 always uses four-color mode, even when color0 <= color1.
	block := append(alpha, dxt1Block(blue565, red565, [16]byte{3, 3, 3})...)
	img, err := Decode(buildVTF(vtfSpec{minor: 4, format: FormatDXT3, w: 4, h: 4, mips: [][]byte{block}}))
	if err != nil {
		t.Fatal(err)
	}
	got := pixelsOf(img)
	for i := range 16 {
		if want := uint8(i<<4 | i); got[i].A != want {
			t.Errorf("pixel %d alpha = %d, want %d", i, got[i].A, want)
		}
	}
	if want := (color.NRGBA{170, 0, 85, 0}); got[0] != want {
		t.Errorf("pixel 0 = %v, want four-color index 3 %v", got[0], want)
	}
}

func dxt5Alpha(a0, a1 byte, indices [16]byte) []byte {
	b := []byte{a0, a1, 0, 0, 0, 0, 0, 0}
	var bits uint64
	for i, idx := range indices {
		bits |= uint64(idx&7) << (3 * i)
	}
	for i := range 6 {
		b[2+i] = byte(bits >> (8 * i))
	}
	return b
}

func TestDXT5(t *testing.T) {
	colors := dxt1Block(red565, red565, [16]byte{})
	cases := []struct {
		name   string
		a0, a1 byte
		want   [8]byte
	}{
		{"eight values", 210, 70, [8]byte{210, 70, 190, 170, 150, 130, 110, 90}},
		{"six values", 50, 200, [8]byte{50, 200, 80, 110, 140, 170, 0, 255}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			block := append(dxt5Alpha(c.a0, c.a1, [16]byte{0, 1, 2, 3, 4, 5, 6, 7}), colors...)
			img, err := Decode(buildVTF(vtfSpec{minor: 4, format: FormatDXT5, w: 4, h: 4, mips: [][]byte{block}}))
			if err != nil {
				t.Fatal(err)
			}
			got := pixelsOf(img)
			for i, w := range c.want {
				if got[i].A != w {
					t.Errorf("pixel %d alpha = %d, want %d", i, got[i].A, w)
				}
			}
			if got[0].R != 255 || got[0].G != 0 || got[0].B != 0 {
				t.Errorf("pixel 0 color = %v, want red", got[0])
			}
		})
	}
}

func TestPartialBlock(t *testing.T) {
	// A 2x2 DXT image still occupies one 4x4 block; only the top-left pixels are used.
	block := dxt1Block(red565, blue565, [16]byte{0, 1, 0, 0, 1, 0})
	img, err := Decode(buildVTF(vtfSpec{minor: 4, format: FormatDXT1, w: 2, h: 2, mips: [][]byte{block}}))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 2 || b.Dy() != 2 {
		t.Fatalf("bounds = %v", b)
	}
	got := pixelsOf(img)
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	if want := []color.NRGBA{red, blue, blue, red}; !slicesEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func slicesEqual(a, b []color.NRGBA) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLargestMipFirstFrameEveryVersion(t *testing.T) {
	// The decoder must skip the smaller level (three frames of it) and return frame 0 of the 4x2 level.
	large := make([]byte, 4*2*4)
	for i := range large {
		large[i] = byte(i)
	}
	small := bytes.Repeat([]byte{0xEE}, 2*1*4)
	for minor := uint32(0); minor <= 5; minor++ {
		for _, thumb := range []bool{false, true} {
			data := buildVTF(vtfSpec{minor: minor, format: FormatRGBA8888, w: 4, h: 2, mips: [][]byte{large, small}, frames: 3, thumb: thumb})
			img, err := Decode(data)
			if err != nil {
				t.Fatalf("7.%d thumb=%v: %v", minor, thumb, err)
			}
			nrgba := img.(*image.NRGBA)
			if !bytes.Equal(nrgba.Pix, large) {
				t.Fatalf("7.%d thumb=%v: wrong pixels %v", minor, thumb, nrgba.Pix[:8])
			}
		}
	}
}

func TestErrors(t *testing.T) {
	valid := buildVTF(vtfSpec{minor: 4, format: FormatRGBA8888, w: 2, h: 2, mips: [][]byte{make([]byte, 16)}})
	badSig := bytes.Clone(valid)
	badSig[0] = 'X'
	badVersion := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(badVersion[8:], 9)
	badFormat := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(badFormat[52:], 24)
	noSize := bytes.Clone(valid)
	binary.LittleEndian.PutUint16(noSize[16:], 0)

	cases := map[string][]byte{
		"empty":       nil,
		"signature":   badSig,
		"version":     badVersion,
		"format":      badFormat,
		"zero size":   noSize,
		"truncated":   valid[:len(valid)-1],
		"header only": valid[:96],
	}
	for name, data := range cases {
		if _, err := Decode(data); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestGameIcons(t *testing.T) {
	tf := os.Getenv("TFSWEEP_TF")
	if tf == "" {
		t.Skip("TFSWEEP_TF not set")
	}
	want := map[string]int{
		"materials/backpack/player/items/soldier/soldier_hat.vtf":                128,
		"materials/backpack/player/items/soldier/soldier_hat_large.vtf":          512,
		"materials/backpack/player/items/all_class/ugc_season9_first_gold.vtf":   128,
		"materials/backpack/crafting/null.vtf":                                   64,
		"materials/backpack/player/items/all_class/ugc_season9_first_iron.vtf":   128,
		"materials/backpack/player/items/all_class/ugc_season9_first_silver.vtf": 128,
	}
	found := map[string]bool{}
	for _, path := range steam.GameVPKs(tf) {
		a, err := vpk.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for icon, size := range want {
			if found[icon] || !a.Has(icon) {
				continue
			}
			found[icon] = true
			data, err := a.ReadFile(icon)
			if err != nil {
				t.Fatal(err)
			}
			img, err := Decode(data)
			if err != nil {
				t.Fatalf("%s: %v", icon, err)
			}
			if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
				t.Errorf("%s: size %v, want %d", icon, b, size)
			}
			if !strings.Contains(icon, "null") && !hasOpaqueAndTransparent(img) {
				t.Errorf("%s: expected both opaque pixels and a transparent background", icon)
			}
		}
		a.Close()
	}
	for icon := range want {
		if !found[icon] {
			t.Errorf("%s not found in the game VPKs", icon)
		}
	}
}

func hasOpaqueAndTransparent(img image.Image) bool {
	var opaque, clear bool
	for _, p := range pixelsOf(img) {
		opaque = opaque || p.A == 255
		clear = clear || p.A == 0
	}
	return opaque && clear
}
