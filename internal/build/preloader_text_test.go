package build

import "testing"

func TestReadableDate(t *testing.T) {
	for in, want := range map[string]string{"2026-12-09": "December 9, 2026", "2017-10-20": "October 20, 2017", "soon": "soon"} {
		if got := readableDate(in); got != want {
			t.Errorf("readableDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJoinAnd(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"war paints"}, "war paints"},
		{[]string{"war paints", "sheens"}, "war paints and sheens"},
		{[]string{"war paints", "sheens", "zombie skins"}, "war paints, sheens and zombie skins"},
	} {
		if got := joinAnd(c.in); got != c.want {
			t.Errorf("joinAnd(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
