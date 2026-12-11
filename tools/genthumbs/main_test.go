package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

const fixture = `// comment
"WeaponVersionUpdates"
{
	"2007-10-10"
	{
		"image"	"wv_updates/2007-10-10"
		"line"	"Release"
	}
	"2007-10-25"
	{
		"patch"	"2007-10-25"
	}
	"2010-09-30"
	{
		"image"	"wv_updates\mannconomy"
	}
}
`

func TestUpdateImages(t *testing.T) {
	images, err := updateImages([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || images["2007-10-10"] != "wv_updates/2007-10-10" || images["2010-09-30"] != "wv_updates/mannconomy" {
		t.Errorf("images = %v", images)
	}
	if _, err := updateImages([]byte(`"WeaponVersionUpdates" { "2007-10-10" { "image" "../../secret" } }`)); err == nil {
		t.Error("an image outside materials/vgui should be rejected")
	}
	if _, err := updateImages([]byte(`"Other" { }`)); err == nil {
		t.Error("a file without the WeaponVersionUpdates block should be rejected")
	}
}

func TestThumbnailTrimsBorder(t *testing.T) {
	// A 300x100 red picture inside a 512x256 texture padded with the border color.
	border := color.RGBA{30, 28, 27, 255}
	src := image.NewRGBA(image.Rect(0, 0, 512, 256))
	draw.Draw(src, src.Rect, image.NewUniform(border), image.Point{}, draw.Src)
	art := image.Rect(106, 78, 406, 178)
	draw.Draw(src, art, image.NewUniform(color.RGBA{200, 0, 0, 255}), image.Point{}, draw.Src)

	if got := artBounds(src); got != art {
		t.Errorf("artBounds = %v, want %v", got, art)
	}
	thumb := thumbnail(src, 144, 96)
	if thumb.Rect.Dx() != 144 || thumb.Rect.Dy() != 48 {
		t.Fatalf("thumbnail is %v, want 144x48", thumb.Rect)
	}
	for _, p := range []image.Point{{0, 0}, {143, 47}, {72, 24}} {
		if c := thumb.RGBAAt(p.X, p.Y); c != (color.RGBA{200, 0, 0, 255}) {
			t.Errorf("pixel %v = %v, the border should be gone", p, c)
		}
	}

	// Art smaller than the thumbnail is not scaled up; an image of one color is kept whole.
	small := image.NewRGBA(image.Rect(0, 0, 64, 32))
	draw.Draw(small, small.Rect, image.NewUniform(border), image.Point{}, draw.Src)
	if got := thumbnail(small, 144, 96); got.Rect.Dx() != 64 || got.Rect.Dy() != 32 {
		t.Errorf("small image became %v", got.Rect)
	}
}
