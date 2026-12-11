package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func TestCleanIconPath(t *testing.T) {
	for in, want := range map[string]string{
		"backpack/player/items/soldier/soldier_hat":    "backpack/player/items/soldier/soldier_hat",
		`Backpack\Player\Items\Soldier\Soldier_Hat`:    "backpack/player/items/soldier/soldier_hat",
		"backpack/workshop/player/items/all_class/x-1": "backpack/workshop/player/items/all_class/x-1",
	} {
		got, ok := cleanIconPath(in)
		if !ok || got != want {
			t.Errorf("%q: got %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "/etc/passwd", "../x", "backpack/../../x", "c:/windows", "a?b", "a%2f"} {
		if _, ok := cleanIconPath(in); ok {
			t.Errorf("%q should be rejected", in)
		}
	}
}

func TestScaleDown(t *testing.T) {
	// 4x2 image: left half opaque red, right half transparent green. Scaling to 2 averages 2x2 boxes.
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for y := range 2 {
		for x := range 4 {
			if x < 2 {
				src.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			} else {
				src.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 0})
			}
		}
	}
	dst := scaleDown(src, 2)
	if b := dst.Bounds(); b.Dx() != 2 || b.Dy() != 1 {
		t.Fatalf("bounds = %v, want 2x1 (aspect kept)", b)
	}
	if got := dst.NRGBAAt(0, 0); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("left = %v", got)
	}
	if got := dst.NRGBAAt(1, 0); got.A != 0 {
		t.Errorf("right = %v, want transparent", got)
	}

	// A box mixing opaque red with transparent green stays pure red at half alpha.
	mixed := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	mixed.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	mixed.SetNRGBA(1, 0, color.NRGBA{255, 0, 0, 255})
	mixed.SetNRGBA(0, 1, color.NRGBA{0, 255, 0, 0})
	mixed.SetNRGBA(1, 1, color.NRGBA{0, 255, 0, 0})
	if got := scaleDown(mixed, 1).NRGBAAt(0, 0); got != (color.NRGBA{255, 0, 0, 127}) {
		t.Errorf("mixed = %v", got)
	}

	if small := scaleDown(src, 64); small != src {
		t.Error("an image smaller than the target should be returned unchanged")
	}
}

func TestGameIcon(t *testing.T) {
	tf := os.Getenv("TFSWEEP_TF")
	if tf == "" {
		t.Skip("TFSWEEP_TF not set")
	}
	s := newIconStore(tf)
	defer s.close()
	data, err := s.png("backpack/player/items/soldier/soldier_hat", 48)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 48 || b.Dy() != 48 {
		t.Errorf("size = %v", b)
	}
	again, err := s.png("backpack/player/items/soldier/soldier_hat", 48)
	if err != nil || !bytes.Equal(again, data) {
		t.Errorf("cached icon differs: %v", err)
	}
	if _, err := s.png("backpack/player/items/soldier/no_such_icon", 48); err != errNoIcon {
		t.Errorf("missing icon: err = %v", err)
	}
}
