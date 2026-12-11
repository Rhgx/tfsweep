package eras

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tfsweep/internal/schema"
)

func TestEmbedded(t *testing.T) {
	d, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Source, "CC BY-NC-SA 3.0") {
		t.Errorf("source = %q", d.Source)
	}
	if len(d.Released) < 11000 {
		t.Errorf("released = %d, want at least 11000", len(d.Released))
	}
	if !slices.IsSortedFunc(d.Updates, func(a, b Update) int { return strings.Compare(a.Date, b.Date) }) {
		t.Error("updates are not sorted by date")
	}
	named := d.Named()
	if len(named) == 0 || named[0] != (Update{"2007-09-17", "Pre-Release Beta"}) {
		t.Fatalf("named starts with %v", named[:min(1, len(named))])
	}
	if !slices.Contains(named, Update{"2010-09-30", "Mann-Conomy Update"}) {
		t.Error("Mann-Conomy Update missing from named updates")
	}
	for _, u := range named {
		if u.Name == "Patch" {
			t.Errorf("named contains a patch: %v", u)
		}
	}
	// The Team Captain (378) is dated to the Replay Update, item 4 to the launch.
	// The first unusual effects are dated 2010-06-10 in the data.
	if len(d.EffectReleased) < 500 || d.EffectReleased[1] != "2010-06-10" {
		t.Errorf("effect dates: %d entries, effect 1 = %q", len(d.EffectReleased), d.EffectReleased[1])
	}
	if !d.Kept(4, "2007-10-10") || d.Kept(378, "2011-05-04") || !d.Kept(378, "2011-05-05") {
		t.Errorf("Kept: 4 at launch %v, 378 before %v, 378 on its date %v",
			d.Kept(4, "2007-10-10"), d.Kept(378, "2011-05-04"), d.Kept(378, "2011-05-05"))
	}
	t.Logf("updates %d (named %d), released %d", len(d.Updates), len(named), len(d.Released))
}

func TestRules(t *testing.T) {
	d := &Data{
		Updates: []Update{
			{"2010-09-30", "Mann-Conomy Update"},
			{"2007-10-10", "Release"},
			{"2008-01-01", "Patch"},
		},
		Released:       map[int]string{1: "2007-10-10", 2: "2010-09-30"},
		EffectReleased: map[int]string{4: "2010-06-10"},
	}
	cases := []struct {
		def  int
		era  string
		want bool
	}{
		{1, "", true},
		{2, "", true},
		{3, "", true}, // no date, but today keeps everything
		{1, "2007-10-10", true},
		{2, "2007-10-10", false},
		{2, "2010-09-30", true},
		{3, "2099-01-01", false}, // no date counts as newer than every past era
	}
	for _, c := range cases {
		if got := d.Kept(c.def, c.era); got != c.want {
			t.Errorf("Kept(%d, %q) = %v, want %v", c.def, c.era, got, c.want)
		}
	}
	effects := []struct {
		id   int
		era  string
		want bool
	}{
		{4, "", true},
		{9, "", true},
		{4, "2010-06-09", false},
		{4, "2010-06-10", true},
		{9, "2099-01-01", false}, // no date
	}
	for _, c := range effects {
		if got := d.EffectKept(c.id, c.era); got != c.want {
			t.Errorf("EffectKept(%d, %q) = %v, want %v", c.id, c.era, got, c.want)
		}
	}
	want := []Update{{"2007-10-10", "Release"}, {"2010-09-30", "Mann-Conomy Update"}}
	if got := d.Named(); !slices.Equal(got, want) {
		t.Errorf("Named = %v, want %v", got, want)
	}
	if got := d.Unknown([]int{5, 1, 3, 2}); !slices.Equal(got, []int{5, 3}) {
		t.Errorf("Unknown = %v", got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, text := range []string{
		`{`,
		`{"updates": [{"date": "2010-13-01", "name": "x"}], "released": {}}`,
		`{"updates": [], "released": {"abc": "2010-01-01"}}`,
		`{"updates": [], "released": {"5": "2010-1-1"}}`,
		`{"updates": [], "released": {}, "effect_released": {"0": "2010-01-01"}}`,
		`{"updates": [], "released": {}, "effect_released": {"5": "soon"}}`,
	} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("Parse(%s) accepted bad data", text)
		}
	}
	d, err := Parse([]byte(`{"source": "s", "generated_from_patch": 7, "updates": [{"date": "2011-01-01", "name": "B"}, {"date": "2010-01-01", "name": "A"}], "released": {"5": "2010-01-01"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.GeneratedFromPatch != 7 || d.Updates[0].Name != "A" || d.Released[5] != "2010-01-01" {
		t.Errorf("parsed %+v", d)
	}
}

func TestGameCosmeticsWithoutDate(t *testing.T) {
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	text, err := os.ReadFile(filepath.Join(dir, "scripts", "items", "items_game.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := schema.Load(text)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	var defs []int
	for _, it := range s.CosmeticItems() {
		defs = append(defs, it.DefIndex)
	}
	unknown := d.Unknown(defs)
	t.Logf("cosmetic items %d, without a release date %d: %v", len(defs), len(unknown), unknown)
	if len(unknown) > len(defs)/20 {
		t.Errorf("%d of %d cosmetics have no release date", len(unknown), len(defs))
	}
}
