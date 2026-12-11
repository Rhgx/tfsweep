package main

import (
	"bytes"
	"testing"

	"tfsweep/internal/eras"
)

const fixture = `// comment
"WeaponVersionEras"
{
	"updates"
	{
		"2007-10-10"	"Release"
		"2007-09-28"	"Patch"
		"2010-06-10"	"Love & War"
	}
	"current_since"
	{
		"wrench"	"2015-12-17"
	}
	"released"
	{
		"378"	"2010-09-30"
		"13"	"2007-10-10"
		"9"	"2007-10-10"
	}
	"unusual_effect_dates"
	{
		"13"	"2010-09-30"
		"4"	"2010-06-10"
	}
}
`

func TestConvertAndEncode(t *testing.T) {
	data, err := convert([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	out, err := encode(data, 123)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "source": "` + source + `",
  "generated_from_patch": 123,
  "updates": [
    {"date": "2007-09-28", "name": "Patch"},
    {"date": "2007-10-10", "name": "Release"},
    {"date": "2010-06-10", "name": "Love & War"}
  ],
  "released": {
    "9": "2007-10-10",
    "13": "2007-10-10",
    "378": "2010-09-30"
  },
  "effect_released": {
    "4": "2010-06-10",
    "13": "2010-09-30"
  }
}
`
	if string(out) != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
	again, _ := encode(data, 123)
	if !bytes.Equal(out, again) {
		t.Error("output is not deterministic")
	}
	d, err := eras.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if d.Released[378] != "2010-09-30" || len(d.Updates) != 3 || d.GeneratedFromPatch != 123 || d.EffectReleased[13] != "2010-09-30" {
		t.Errorf("round trip: %+v", d)
	}
}

func TestConvertErrors(t *testing.T) {
	for _, text := range []string{
		`"Other" {}`,
		`"WeaponVersionEras" { "updates" { "2007-10-10" "Release" } }`,
		`"WeaponVersionEras" { "updates" { "soon" "Release" } "released" {} }`,
		`"WeaponVersionEras" { "updates" {} "released" { "x" "2007-10-10" } }`,
		`"WeaponVersionEras" { "updates" {} "released" { "1" "2007-10-10" "1" "2008-01-01" } }`,
		`"WeaponVersionEras" { "updates" {} "released" {} "unusual_effect_dates" { "0" "2010-06-10" } }`,
		`"WeaponVersionEras" { "updates" {} "released" {} "unusual_effect_dates" "x" }`,
	} {
		if _, err := convert([]byte(text)); err == nil {
			t.Errorf("convert(%q) accepted bad input", text)
		}
	}
}
