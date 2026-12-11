package pcf

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pcfDirEnv names a directory holding the game's particle files (extracted from
// tf2_misc_dir.vpk, any layout below it). Tests that need it skip when it is unset.
const pcfDirEnv = "TFSWEEP_PCF_DIR"

func readTestdata(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "nemesis.pcf"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustParse(t *testing.T, data []byte) *File {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func reparse(t *testing.T, f *File) *File {
	t.Helper()
	data, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return mustParse(t, data)
}

func gamePCFs(t *testing.T) map[string]string {
	t.Helper()
	dir := os.Getenv(pcfDirEnv)
	if dir == "" {
		t.Skipf("%s is not set", pcfDirEnv)
	}
	files := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".pcf") {
			files[strings.ToLower(d.Name())] = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no .pcf files under %s", dir)
	}
	return files
}

func system(t *testing.T, f *File, name string) *element {
	t.Helper()
	for _, e := range f.elements {
		if f.isSystem(e) && e.name == name {
			return e
		}
	}
	t.Fatalf("system %q not found", name)
	return nil
}

func attr(f *File, e *element, name string) *attribute {
	for _, a := range e.attrs {
		if f.strings[a.name] == name {
			return a
		}
	}
	return nil
}

func intAttr(t *testing.T, f *File, e *element, name string) int32 {
	t.Helper()
	a := attr(f, e, name)
	if a == nil || a.typ != typeInt {
		t.Fatalf("%s.%s: missing or not an int", e.name, name)
	}
	return int32(binary.LittleEndian.Uint32(a.raw))
}

func arrayLen(f *File, e *element, name string) int {
	if a := attr(f, e, name); a != nil {
		return len(a.refs)
	}
	return 0
}

// sameTree compares two elements, possibly in different files, following references recursively.
func sameTree(fa *File, a *element, fb *File, b *element, seen map[*element]bool) bool {
	if seen[a] {
		return true
	}
	seen[a] = true
	if fa.strings[a.typ] != fb.strings[b.typ] || a.name != b.name || a.guid != b.guid || len(a.attrs) != len(b.attrs) {
		return false
	}
	for i, x := range a.attrs {
		y := b.attrs[i]
		if fa.strings[x.name] != fb.strings[y.name] || x.typ != y.typ || !bytes.Equal(x.raw, y.raw) || len(x.refs) != len(y.refs) {
			return false
		}
		for j, rx := range x.refs {
			ry := y.refs[j]
			if (rx == nullElement) != (ry == nullElement) {
				return false
			}
			if rx != nullElement && !sameTree(fa, fa.elements[rx], fb, fb.elements[ry], seen) {
				return false
			}
		}
	}
	return true
}

func TestRoundTripTestdata(t *testing.T) {
	data := readTestdata(t)
	f := mustParse(t, data)
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Fatal("round trip changed the bytes")
	}
	want := []string{"particle_nemesis_blue", "particle_nemesis_burst_blue", "particle_nemesis_red", "particle_nemesis_burst_red"}
	if got := f.SystemNames(); !slices.Equal(got, want) {
		t.Fatalf("SystemNames = %v, want %v", got, want)
	}
	if !f.Has("particle_nemesis_red") || f.Has("particle_nemesis") || f.Has("PARTICLE_NEMESIS_RED") {
		t.Fatal("Has gives wrong answers")
	}
}

func TestParseDoesNotAliasInput(t *testing.T) {
	data := readTestdata(t)
	f := mustParse(t, data)
	orig := slices.Clone(data)
	clear(data)
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, orig) {
		t.Fatal("File changed after the caller reused the input buffer")
	}
}

func TestRoundTripGame(t *testing.T) {
	files := gamePCFs(t)
	var total int64
	var notV2 []string
	typeCounts := make(map[byte]int)
	nullRefs, padded := 0, 0
	start := time.Now()
	for name, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		total += int64(len(data))
		if !bytes.HasPrefix(data, []byte(headerPrefix)) {
			notV2 = append(notV2, name)
			continue
		}
		f, err := Parse(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		out, err := f.Bytes()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(out, data) {
			t.Errorf("%s: round trip changed the bytes (%d in, %d out)", name, len(data), len(out))
		}
		if len(f.padding) > 0 {
			padded++
		}
		for _, e := range f.elements {
			for _, a := range e.attrs {
				typeCounts[a.typ]++
				for _, r := range a.refs {
					if r == nullElement {
						nullRefs++
					}
				}
			}
		}
	}
	t.Logf("round-tripped %d files (%d bytes) in %v; not binary v2: %v", len(files)-len(notV2), total, time.Since(start), notV2)
	t.Logf("attribute types used: %v; null element references: %d; files with trailing space padding: %d", typeCounts, nullRefs, padded)
	if len(notV2) > 0 {
		t.Errorf("files that are not binary DMX v2: %v", notV2)
	}
}

func TestHollowTestdata(t *testing.T) {
	f := mustParse(t, readTestdata(t))
	before := mustParse(t, readTestdata(t))

	changed := f.Hollow([]string{"particle_nemesis_blue", "no_such_system", "particle_nemesis_blue"}, 0)
	if !slices.Equal(changed, []string{"particle_nemesis_blue"}) {
		t.Fatalf("Hollow returned %v", changed)
	}
	g := reparse(t, f)
	blue := system(t, g, "particle_nemesis_blue")
	for _, name := range hollowedArrays {
		if n := arrayLen(g, blue, name); n != 0 {
			t.Errorf("%s still has %d entries", name, n)
		}
	}
	if v := intAttr(t, g, blue, maxParticlesAttr); v != 0 {
		t.Errorf("max_particles = %d", v)
	}
	if v := intAttr(t, g, blue, initialParticleAtt); v != 0 {
		t.Errorf("initial_particles = %d", v)
	}
	for _, name := range []string{"particle_nemesis_red", "particle_nemesis_burst_blue", "particle_nemesis_burst_red"} {
		if !sameTree(before, system(t, before, name), g, system(t, g, name), map[*element]bool{}) {
			t.Errorf("%s changed", name)
		}
	}
	if !slices.Equal(rootSystems(g), rootSystems(before)) {
		t.Errorf("root lists %v, want %v", rootSystems(g), rootSystems(before))
	}
	if len(g.elements) >= len(before.elements) {
		t.Errorf("element count %d, want fewer than %d", len(g.elements), len(before.elements))
	}
	if len(g.strings) > len(before.strings) {
		t.Errorf("string table grew from %d to %d", len(before.strings), len(g.strings))
	}
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if orig := readTestdata(t); len(out) >= len(orig) {
		t.Errorf("hollowed file is %d bytes, original %d", len(out), len(orig))
	}
	again, err := g.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, out) {
		t.Error("hollowed file does not round trip byte for byte")
	}
}

func TestHollowNothingKeepsBytes(t *testing.T) {
	data := readTestdata(t)
	f := mustParse(t, data)
	if changed := f.Hollow([]string{"no_such_system"}, 1); len(changed) != 0 {
		t.Fatalf("Hollow returned %v", changed)
	}
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Error("a Hollow that changed nothing changed the bytes")
	}
}

func rootSystems(f *File) []string {
	var names []string
	root := f.elements[f.rootIndex()]
	for _, ref := range attr(f, root, definitionsAttr).refs {
		names = append(names, f.elements[ref].name)
	}
	return names
}

// sharedFile builds a file where system "a" shares an operator with "b", starts "c" (which
// the root also lists) as a child, and one operator is referenced by nothing at all.
func sharedFile() *File {
	f := &File{header: []byte(headerPrefix + "1 -->\n\x00")}
	for _, s := range []string{"DmElement", definitionsAttr, systemType, "operators", "children",
		"DmeParticleOperator", "DmeParticleChild", "child", "unused_string"} {
		f.stringIndex(s)
	}
	el := func(typ, name string, attrs ...*attribute) *element {
		e := &element{typ: f.stringIndex(typ), name: name, attrs: attrs}
		e.guid[0] = byte(len(f.elements) + 1)
		f.elements = append(f.elements, e)
		return e
	}
	refs := func(name string, typ byte, r ...int32) *attribute {
		return &attribute{name: f.stringIndex(name), typ: typ, refs: r}
	}
	el("DmElement", "untitled", refs(definitionsAttr, typeElementArray, 1, 2, 3)) // 0
	el(systemType, "a", refs("operators", typeElementArray, 4, 5), refs("children", typeElementArray, 6))
	el(systemType, "b", refs("operators", typeElementArray, 5))
	el(systemType, "c", refs("operators", typeElementArray, 7))
	el("DmeParticleOperator", "only_a") // 4
	el("DmeParticleOperator", "shared")
	el("DmeParticleChild", "a_to_c", refs("child", typeElement, 3))
	el("DmeParticleOperator", "only_c")
	el("DmeParticleOperator", "orphan") // 8
	return f
}

func TestHollowPrunesUnreachable(t *testing.T) {
	data, err := sharedFile().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	before := mustParse(t, data)
	f := mustParse(t, data)
	if changed := f.Hollow([]string{"a"}, 1); !slices.Equal(changed, []string{"a"}) {
		t.Fatalf("Hollow returned %v", changed)
	}
	g := reparse(t, f)
	var names []string
	for _, e := range g.elements {
		names = append(names, e.name)
	}
	if want := []string{"untitled", "a", "b", "c", "shared", "only_c"}; !slices.Equal(names, want) {
		t.Errorf("elements = %v, want %v", names, want)
	}
	for _, name := range []string{"b", "c"} {
		if !sameTree(before, system(t, before, name), g, system(t, g, name), map[*element]bool{}) {
			t.Errorf("%s changed", name)
		}
	}
	if !slices.Equal(rootSystems(g), []string{"a", "b", "c"}) {
		t.Errorf("root lists %v", rootSystems(g))
	}
	for _, s := range []string{"unused_string", "DmeParticleChild", "child"} {
		if slices.Contains(g.strings, s) {
			t.Errorf("string table still holds %q", s)
		}
	}
	if !slices.Contains(g.strings, maxParticlesAttr) {
		t.Error("string table lost max_particles")
	}
}

func TestHollowGame(t *testing.T) {
	path, ok := gamePCFs(t)["halloween2024_unusuals.pcf"]
	if !ok {
		t.Fatal("halloween2024_unusuals.pcf not found")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const target, untouched = "unusual_electricfire_teamcolor_red", "unusual_galactic_fire_parent"
	before := mustParse(t, data)
	orig := system(t, before, target)
	if arrayLen(before, orig, "emitters") == 0 || arrayLen(before, orig, "renderers") == 0 || arrayLen(before, orig, "children") != 3 {
		t.Fatalf("%s does not look as expected: emitters %d, renderers %d, children %d", target,
			arrayLen(before, orig, "emitters"), arrayLen(before, orig, "renderers"), arrayLen(before, orig, "children"))
	}

	f := mustParse(t, data)
	if changed := f.Hollow([]string{target}, 1); !slices.Equal(changed, []string{target}) {
		t.Fatalf("Hollow returned %v", changed)
	}
	g := reparse(t, f)
	e := system(t, g, target)
	for _, name := range hollowedArrays {
		if n := arrayLen(g, e, name); n != 0 {
			t.Errorf("%s still has %d entries", name, n)
		}
	}
	if v := intAttr(t, g, e, maxParticlesAttr); v != 1 {
		t.Errorf("max_particles = %d, want 1", v)
	}
	if v := intAttr(t, g, e, initialParticleAtt); v != 0 {
		t.Errorf("initial_particles = %d, want 0", v)
	}
	if !sameTree(before, system(t, before, untouched), g, system(t, g, untouched), map[*element]bool{}) {
		t.Errorf("%s changed", untouched)
	}
	if !slices.Equal(g.SystemNames(), before.SystemNames()) {
		t.Error("system list changed")
	}
}

func TestHollowGamePrunes(t *testing.T) {
	var sizeBefore, sizeAfter int
	for name, path := range gamePCFs(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before := mustParse(t, data)
		listed := rootSystems(before)
		var hollow, keep []string
		for i, s := range listed {
			if i%2 == 0 {
				hollow = append(hollow, s)
			} else if !slices.Contains(keep, s) {
				keep = append(keep, s)
			}
		}
		f := mustParse(t, data)
		f.Hollow(hollow, 1)
		out, err := f.Bytes()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		g := mustParse(t, out)
		if !slices.Equal(rootSystems(g), listed) {
			t.Errorf("%s: root list changed", name)
			continue
		}
		// A kept system may start a hollowed one as a child; the walk stops at hollowed systems.
		hollowed := map[*element]bool{}
		for _, e := range before.elements {
			if before.isSystem(e) && slices.Contains(hollow, e.name) {
				hollowed[e] = true
			}
		}
		for _, s := range keep {
			if slices.Contains(hollow, s) {
				continue // a duplicate name, hollowed with its twin
			}
			if !sameTree(before, system(t, before, s), g, system(t, g, s), maps.Clone(hollowed)) {
				t.Errorf("%s: %s changed", name, s)
			}
		}
		if len(hollow) > 0 && len(out) >= len(data) {
			t.Errorf("%s: %d bytes after hollowing, %d before", name, len(out), len(data))
		}
		sizeBefore += len(data)
		sizeAfter += len(out)
	}
	t.Logf("every other system hollowed: %d bytes before, %d after", sizeBefore, sizeAfter)
}

func TestHollowAddsMissingAttributes(t *testing.T) {
	f := mustParse(t, synthetic(synthOptions{}))
	if slices.Contains(f.strings, maxParticlesAttr) || slices.Contains(f.strings, initialParticleAtt) {
		t.Fatal("synthetic file should not name the particle counts")
	}
	if changed := f.Hollow([]string{"test_system"}, 5); !slices.Equal(changed, []string{"test_system"}) {
		t.Fatalf("Hollow returned %v", changed)
	}
	g := reparse(t, f)
	e := system(t, g, "test_system")
	if v := intAttr(t, g, e, maxParticlesAttr); v != 5 {
		t.Errorf("max_particles = %d, want 5", v)
	}
	if v := intAttr(t, g, e, initialParticleAtt); v != 0 {
		t.Errorf("initial_particles = %d, want 0", v)
	}
	if n := arrayLen(g, e, "emitters"); n != 0 {
		t.Errorf("emitters has %d entries", n)
	}
	if a := attr(g, e, "material"); a == nil || string(a.raw) != "x.vmt\x00" {
		t.Error("material attribute lost")
	}
}

func TestSubsetTestdata(t *testing.T) {
	f := mustParse(t, readTestdata(t))
	sub, err := f.Subset([]string{"particle_nemesis_blue"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := sub.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	g := mustParse(t, data)
	want := []string{"particle_nemesis_blue", "particle_nemesis_burst_blue"}
	if got := g.SystemNames(); !slices.Equal(got, want) {
		t.Fatalf("SystemNames = %v, want %v", got, want)
	}
	root := g.elements[g.rootIndex()]
	if n := arrayLen(g, root, definitionsAttr); n != 2 {
		t.Errorf("root lists %d definitions, want 2", n)
	}
	if !sameTree(f, system(t, f, "particle_nemesis_blue"), g, system(t, g, "particle_nemesis_blue"), map[*element]bool{}) {
		t.Error("subset system differs from the original")
	}
	if len(g.strings) > len(f.strings) {
		t.Errorf("subset string table has %d strings, original %d", len(g.strings), len(f.strings))
	}
	again, err := g.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, data) {
		t.Error("subset does not round trip byte for byte")
	}
	if _, err := f.Subset([]string{"particle_nemesis_blue", "missing"}); err == nil {
		t.Error("Subset accepted an unknown name")
	}
}

func TestSubsetGame(t *testing.T) {
	files := gamePCFs(t)
	path, ok := files["halloween2024_unusuals.pcf"]
	if !ok {
		t.Fatal("halloween2024_unusuals.pcf not found")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f := mustParse(t, data)
	const target = "unusual_electricfire_teamcolor_red"
	sub, err := f.Subset([]string{target})
	if err != nil {
		t.Fatal(err)
	}
	g := reparse(t, sub)
	names := g.SystemNames()
	if !slices.Contains(names, target) || len(names) != 4 {
		t.Errorf("subset systems = %v, want %s and its 3 children", names, target)
	}
	if !sameTree(f, system(t, f, target), g, system(t, g, target), map[*element]bool{}) {
		t.Error("subset system differs from the original")
	}

	for name, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f := mustParse(t, data)
		all := f.SystemNames()
		sub, err := f.Subset(all)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		g := reparse(t, sub)
		if !slices.Equal(g.SystemNames(), all) {
			t.Errorf("%s: subset of all systems lost some", name)
			continue
		}
		for _, s := range all {
			if !sameTree(f, system(t, f, s), g, system(t, g, s), map[*element]bool{}) {
				t.Errorf("%s: %s differs after Subset", name, s)
			}
		}
	}
}

type synthOptions struct {
	ref       int32  // the root's single definition reference (default 1)
	nameIndex uint16 // the root attribute's name index (default 1)
	attrType  byte   // the system's "material" attribute type (default typeString)
	trailing  []byte
}

// synthetic encodes a minimal two-element file: a root listing one system that has an
// empty emitters array and a material string, and no particle count attributes.
func synthetic(o synthOptions) []byte {
	if o.ref == 0 {
		o.ref = 1
	}
	if o.nameIndex == 0 {
		o.nameIndex = 1
	}
	if o.attrType == 0 {
		o.attrType = typeString
	}
	var b bytes.Buffer
	u16 := func(v uint16) { b.Write(binary.LittleEndian.AppendUint16(nil, v)) }
	i32 := func(v int32) { b.Write(binary.LittleEndian.AppendUint32(nil, uint32(v))) }
	cstr := func(s string) { b.WriteString(s); b.WriteByte(0) }

	cstr(headerPrefix + "1 -->\n")
	strs := []string{"DmElement", definitionsAttr, systemType, "emitters", "material"}
	u16(uint16(len(strs)))
	for _, s := range strs {
		cstr(s)
	}
	i32(2)
	u16(0)
	cstr("untitled")
	b.Write(bytes.Repeat([]byte{1}, 16))
	u16(2)
	cstr("test_system")
	b.Write(bytes.Repeat([]byte{2}, 16))

	i32(1) // root attributes
	u16(o.nameIndex)
	b.WriteByte(typeElementArray)
	i32(1)
	i32(o.ref)

	i32(2) // system attributes
	u16(3)
	b.WriteByte(typeElementArray)
	i32(0)
	u16(4)
	b.WriteByte(o.attrType)
	cstr("x.vmt")
	b.Write(o.trailing)
	return b.Bytes()
}

func TestSyntheticRoundTrip(t *testing.T) {
	data := synthetic(synthOptions{})
	f := mustParse(t, data)
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Fatal("synthetic round trip changed the bytes")
	}
	if !slices.Equal(f.SystemNames(), []string{"test_system"}) {
		t.Fatalf("SystemNames = %v", f.SystemNames())
	}
}

func TestMalformed(t *testing.T) {
	valid := synthetic(synthOptions{})
	cases := map[string][]byte{
		"empty":                  nil,
		"no header terminator":   []byte("<!-- dmx encoding binary 2 format pcf 1 -->\n"),
		"text dmx":               []byte("<!-- dmx encoding keyvalues2 1 format pcf 1 -->\n\x00"),
		"binary 5":               append([]byte("<!-- dmx encoding binary 5 format pcf 2 -->\n\x00"), valid[len(headerPrefix)+len("1 -->\n\x00"):]...),
		"element out of range":   synthetic(synthOptions{ref: 2}),
		"external element":       synthetic(synthOptions{ref: -2}),
		"string out of range":    synthetic(synthOptions{nameIndex: 5}),
		"unknown attribute type": synthetic(synthOptions{attrType: 29}),
		"trailing bytes":         synthetic(synthOptions{trailing: []byte{0}}),
	}
	// attrType 0 means "default" in synthOptions, so build the zero-type case by patching.
	zero := slices.Clone(valid)
	zero[len(zero)-len("x.vmt\x00")-1] = 0
	cases["zero attribute type"] = zero

	for name, data := range cases {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: Parse succeeded", name)
		}
	}
}

func TestTruncated(t *testing.T) {
	for _, data := range [][]byte{synthetic(synthOptions{}), readTestdata(t)} {
		for n := range len(data) {
			if _, err := Parse(data[:n]); err == nil {
				t.Fatalf("Parse accepted the first %d of %d bytes", n, len(data))
			}
		}
	}
}

func TestTrailingSpacePadding(t *testing.T) {
	data := synthetic(synthOptions{trailing: []byte("    ")})
	f := mustParse(t, data)
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Fatal("padding was not kept")
	}
	sub, err := f.Subset([]string{"test_system"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.padding) != 0 {
		t.Error("Subset copied the padding")
	}
}
