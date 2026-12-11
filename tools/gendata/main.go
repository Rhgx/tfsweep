// Command gendata converts the weapon-versions eras.txt into internal/eras/items.json.
//
//	go run ./tools/gendata -eras <path to eras.txt> -out internal/eras/items.json [-patch N]
//
// The output order is fixed, so the same input always gives the same file.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"tfsweep/internal/eras"
	"tfsweep/internal/kv"
)

const source = "Official TF2 Wiki (CC BY-NC-SA 3.0), via the weapon-versions research (eras.txt)"

func main() {
	erasPath := flag.String("eras", "", "path to weapon-versions game/mod_tf/scripts/eras.txt")
	outPath := flag.String("out", "internal/eras/items.json", "output JSON file")
	patch := flag.Int("patch", 0, "game PatchVersion the data was checked against (optional)")
	flag.Parse()
	if *erasPath == "" {
		fmt.Fprintln(os.Stderr, "gendata: -eras is required")
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*erasPath, *outPath, *patch); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(erasPath, outPath string, patch int) error {
	text, err := os.ReadFile(erasPath)
	if err != nil {
		return fmt.Errorf("gendata: %w", err)
	}
	data, err := convert(text)
	if err != nil {
		return err
	}
	out, err := encode(data, patch)
	if err != nil {
		return err
	}
	// Parse the result the way the binary will, so a bad file is never written.
	if _, err := eras.Parse(out); err != nil {
		return fmt.Errorf("gendata: generated data does not load: %w", err)
	}
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		return fmt.Errorf("gendata: %w", err)
	}
	fmt.Printf("gendata: wrote %s: %d updates (%d named), %d released items, %d effect dates\n",
		outPath, len(data.updates), countNamed(data.updates), len(data.released), len(data.effects))
	return nil
}

type release struct {
	def  int
	date string
}

type converted struct {
	updates  []eras.Update
	released []release // item definition index -> date
	effects  []release // unusual effect id -> date
}

// convert reads the updates, released and unusual_effect_dates blocks of eras.txt. The effect block is
// optional, so older eras.txt files still convert.
func convert(text []byte) (*converted, error) {
	root, err := kv.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("gendata: parse eras.txt: %w", err)
	}
	top := root.Get("WeaponVersionEras")
	if !top.IsBlock() {
		return nil, fmt.Errorf("gendata: eras.txt has no WeaponVersionEras block")
	}
	updatesNode, releasedNode := top.Get("updates"), top.Get("released")
	if !updatesNode.IsBlock() || !releasedNode.IsBlock() {
		return nil, fmt.Errorf("gendata: eras.txt needs both an updates and a released block")
	}

	out := &converted{}
	for _, n := range updatesNode.Children {
		if n.IsBlock() || !eras.ValidDate(n.Key) || strings.TrimSpace(n.Value) == "" {
			return nil, fmt.Errorf("gendata: bad update entry %q %q", n.Key, n.Value)
		}
		out.updates = append(out.updates, eras.Update{Date: n.Key, Name: n.Value})
	}
	slices.SortStableFunc(out.updates, func(a, b eras.Update) int { return strings.Compare(a.Date, b.Date) })

	if out.released, err = dated(releasedNode, "released", 0); err != nil {
		return nil, err
	}
	if effects := top.Get("unusual_effect_dates"); effects != nil {
		if !effects.IsBlock() {
			return nil, fmt.Errorf("gendata: unusual_effect_dates is not a block")
		}
		// Effect ids start at 1; the game skips id 0 and negative ids.
		if out.effects, err = dated(effects, "unusual_effect_dates", 1); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func dated(block *kv.Node, what string, minIndex int) ([]release, error) {
	seen := map[int]bool{}
	var out []release
	for _, n := range block.Children {
		index, err := strconv.Atoi(n.Key)
		if n.IsBlock() || err != nil || index < minIndex || !eras.ValidDate(n.Value) {
			return nil, fmt.Errorf("gendata: bad %s entry %q %q", what, n.Key, n.Value)
		}
		if seen[index] {
			return nil, fmt.Errorf("gendata: %d is listed twice in %s", index, what)
		}
		seen[index] = true
		out = append(out, release{index, n.Value})
	}
	slices.SortFunc(out, func(a, b release) int { return a.def - b.def })
	return out, nil
}

// encode writes the JSON by hand so "released" is ordered by definition index (encoding/json would sort
// the keys as strings). One entry per line keeps diffs between data versions readable.
func encode(data *converted, patch int) ([]byte, error) {
	var b bytes.Buffer
	// Quote strings without HTML escaping, so "Love & War Update" stays readable.
	str := func(s string) string {
		var q bytes.Buffer
		enc := json.NewEncoder(&q)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s) // encoding a string cannot fail
		return strings.TrimSuffix(q.String(), "\n")
	}
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"source\": %s,\n", str(source))
	if patch > 0 {
		fmt.Fprintf(&b, "  \"generated_from_patch\": %d,\n", patch)
	}
	b.WriteString("  \"updates\": [\n")
	for i, u := range data.updates {
		fmt.Fprintf(&b, "    {\"date\": %s, \"name\": %s}%s\n", str(u.Date), str(u.Name), comma(i, len(data.updates)))
	}
	b.WriteString("  ],\n  \"released\": {\n")
	for i, r := range data.released {
		fmt.Fprintf(&b, "    \"%d\": %s%s\n", r.def, str(r.date), comma(i, len(data.released)))
	}
	b.WriteString("  }")
	if len(data.effects) > 0 {
		b.WriteString(",\n  \"effect_released\": {\n")
		for i, r := range data.effects {
			fmt.Fprintf(&b, "    \"%d\": %s%s\n", r.def, str(r.date), comma(i, len(data.effects)))
		}
		b.WriteString("  }")
	}
	b.WriteString("\n}\n")
	if !json.Valid(b.Bytes()) {
		return nil, fmt.Errorf("gendata: generated JSON is invalid")
	}
	return b.Bytes(), nil
}

func comma(i, n int) string {
	if i < n-1 {
		return ","
	}
	return ""
}

func countNamed(updates []eras.Update) int {
	n := 0
	for _, u := range updates {
		if u.Name != "Patch" {
			n++
		}
	}
	return n
}
