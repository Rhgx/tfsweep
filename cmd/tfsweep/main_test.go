package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"tfsweep/internal/build"
)

func TestParseIDs(t *testing.T) {
	got, err := parseIDs("keep", " 1, 2,,2,30 ")
	if err != nil || !slices.Equal(got, []int{1, 2, 30}) {
		t.Errorf("parseIDs = %v, %v", got, err)
	}
	for _, bad := range []string{"1,x", "-3"} {
		if _, err := parseIDs("keep", bad); err == nil {
			t.Errorf("parseIDs(%q) accepted", bad)
		}
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []build.Mode{build.ModeOff, build.ModeEra, build.ModeAll} {
		if got, err := parseMode("cosmetics", string(m)); err != nil || got != m {
			t.Errorf("parseMode(%q) = %q, %v", m, got, err)
		}
	}
	for _, bad := range []string{"some", "", "true"} {
		if _, err := parseMode("cosmetics", bad); err == nil {
			t.Errorf("parseMode accepted %q", bad)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	for _, cmd := range []string{"version", "-version", "--version"} {
		var out bytes.Buffer
		if err := run(cmd, nil, &out); err != nil || out.String() != "tfsweep "+build.ToolVersion+"\n" {
			t.Errorf("%s: %q, %v", cmd, out.String(), err)
		}
	}
}

func TestErasCommand(t *testing.T) {
	var out bytes.Buffer
	if err := run("eras", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "2010-09-30  Mann-Conomy Update") || strings.Contains(out.String(), "Patch") {
		t.Errorf("eras output:\n%s", out.String())
	}
	out.Reset()
	if err := run("eras", []string{"-all"}, &out); err != nil || !strings.Contains(out.String(), "Patch") {
		t.Errorf("eras -all: %v\n%s", err, out.String())
	}
}

// Mode flags take a value: the switch form of pre-release versions (-warpaints alone) is gone.
func TestModeFlagsNeedValue(t *testing.T) {
	f := newOptionFlags("plan", true)
	f.fs.SetOutput(io.Discard)
	if err := f.fs.Parse([]string{"-warpaints"}); err == nil {
		t.Error("-warpaints without a value was accepted")
	}
}
