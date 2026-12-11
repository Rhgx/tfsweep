package vpk

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeTestVPK(t *testing.T, files map[string][]byte) string {
	t.Helper()
	w := NewWriter()
	for p, data := range files {
		if err := w.Add(p, data); err != nil {
			t.Fatalf("Add(%q): %v", p, err)
		}
	}
	if w.Len() != len(files) {
		t.Fatalf("Len = %d, want %d", w.Len(), len(files))
	}
	out := filepath.Join(t.TempDir(), "test.vpk")
	if err := w.WriteFile(out); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return out
}

func openTest(t *testing.T, path string) *Archive {
	t.Helper()
	a, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestRoundTrip(t *testing.T) {
	stub := bytes.Repeat([]byte("stub model data "), 100)
	files := map[string][]byte{
		"models/player/items/a.mdl":         stub,
		"models/player/items/b.mdl":         stub,
		"models/workshop/c.mdl":             stub,
		"materials/x/y.vmt":                 []byte(`"VertexLitGeneric" {}`),
		"materials/x/empty.vtf":             {},
		"particles/empty_too.pcf":           {},
		"readme.txt":                        []byte("no directory"),
		"scripts/noext":                     []byte("no extension"),
		"toplevel_noext":                    []byte("neither"),
		"sound/a/b/c/d/deep.wav":            []byte{0, 1, 2, 3, 255},
		"models/player/items/dupe_of_y.vmt": []byte(`"VertexLitGeneric" {}`),
	}
	out := writeTestVPK(t, files)
	a := openTest(t, out)

	want := slices.Sorted(maps.Keys(files))
	if got := a.Paths(); !slices.Equal(got, want) {
		t.Fatalf("Paths =\n%q\nwant\n%q", got, want)
	}

	for p, data := range files {
		if !a.Has(p) {
			t.Errorf("Has(%q) = false", p)
		}
		size, ok := a.Size(p)
		if !ok || size != int64(len(data)) {
			t.Errorf("Size(%q) = %d, %v, want %d", p, size, ok, len(data))
		}
		got, err := a.ReadFile(p)
		if err != nil {
			t.Errorf("ReadFile(%q): %v", p, err)
			continue
		}
		if !bytes.Equal(got, data) {
			t.Errorf("ReadFile(%q) = %q, want %q", p, got, data)
		}
		if e := a.entries[p]; e.crc != crc32.ChecksumIEEE(data) || e.archive != embeddedArchive || len(e.preload) != 0 {
			t.Errorf("%q: entry crc %08x archive %x preload %d", p, e.crc, e.archive, len(e.preload))
		}
		if crc, ok := a.CRC(strings.ToUpper(p)); !ok || crc != crc32.ChecksumIEEE(data) {
			t.Errorf("CRC(%q) = %08x, %v, want %08x", p, crc, ok, crc32.ChecksumIEEE(data))
		}
	}

	if !a.Has(`Models\Player\Items\A.MDL`) {
		t.Error("Has with uppercase and backslashes = false")
	}

	// Dedup: identical contents share one offset and are stored once.
	if a.entries["models/player/items/a.mdl"].offset != a.entries["models/workshop/c.mdl"].offset {
		t.Error("identical contents have different offsets")
	}
	var unique int64
	for _, d := range [][]byte{stub, []byte(`"VertexLitGeneric" {}`), []byte("no directory"), []byte("no extension"), []byte("neither"), {0, 1, 2, 3, 255}} {
		unique += int64(len(d))
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != a.dataStart+unique+otherMD5Size {
		t.Errorf("file size %d, want header+tree %d + unique data %d + checksums %d", info.Size(), a.dataStart, unique, otherMD5Size)
	}

	if _, err := a.ReadFile("missing/file.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadFile(missing) error = %v, want ErrNotExist", err)
	}
	if _, ok := a.Size("missing/file.txt"); ok {
		t.Error("Size(missing) ok = true")
	}
	if _, ok := a.CRC("missing/file.txt"); ok {
		t.Error("CRC(missing) ok = true")
	}
}

func TestHeaderIsV2WithChecksums(t *testing.T) {
	out := writeTestVPK(t, map[string][]byte{"a/b.txt": []byte("x"), "c/d.txt": []byte("hello")})
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	u := func(i int) int { return int(binary.LittleEndian.Uint32(data[i*4:])) }
	if u(0) != signature {
		t.Errorf("signature %08x", u(0))
	}
	if u(1) != 2 {
		t.Fatalf("version %d, want 2", u(1))
	}
	tree, embedded, archiveMD5, otherMD5, sig := u(2), u(3), u(4), u(5), u(6)
	if embedded != len("x")+len("hello") || archiveMD5 != 0 || otherMD5 != otherMD5Size || sig != 0 {
		t.Fatalf("sections: embedded %d, archive md5 %d, other md5 %d, signature %d", embedded, archiveMD5, otherMD5, sig)
	}
	otherStart := headerSizeV2 + tree + embedded
	if len(data) != otherStart+otherMD5Size {
		t.Fatalf("file is %d bytes, want %d", len(data), otherStart+otherMD5Size)
	}
	treeSum := md5.Sum(data[headerSizeV2 : headerSizeV2+tree])
	archiveSum := md5.Sum(nil)
	wholeSum := md5.Sum(data[:otherStart+2*md5.Size])
	other := data[otherStart:]
	if !bytes.Equal(other[:16], treeSum[:]) || !bytes.Equal(other[16:32], archiveSum[:]) || !bytes.Equal(other[32:], wholeSum[:]) {
		t.Error("checksum section does not match the file")
	}
}

func TestWriterDeterministic(t *testing.T) {
	files := map[string][]byte{}
	for i := range 200 {
		files[fmt.Sprintf("d/%c/file%d.e%d", 'a'+i%26, i, i%3)] = []byte{byte(i % 5)}
	}
	first, err := os.ReadFile(writeTestVPK(t, files))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, err := os.ReadFile(writeTestVPK(t, files))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, again) {
			t.Fatal("output differs between runs")
		}
	}
}

func TestWriterOverwritesExisting(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.vpk")
	if err := os.WriteFile(out, []byte("old contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := NewWriter()
	if err := w.Add("a/b.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFile(out); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	a := openTest(t, out)
	if got, err := a.ReadFile("a/b.txt"); err != nil || string(got) != "new" {
		t.Fatalf("ReadFile = %q, %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want only the output (temp file left behind?)", len(entries))
	}
}

func TestWriterAddErrors(t *testing.T) {
	w := NewWriter()
	if err := w.Add("a/b.txt", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := w.Add("a/b.txt", []byte("2")); err == nil {
		t.Error("duplicate Add succeeded")
	}
	if err := w.Add(`A\B.TXT`, []byte("2")); err == nil {
		t.Error("duplicate Add differing only in case and slashes succeeded")
	}
	for _, p := range []string{"", "/a.txt", "a//b.txt", "a/", "a/.txt", "a/b.", " /b.txt", "a/b. ", "a\x00b.txt"} {
		if err := w.Add(p, nil); err == nil {
			t.Errorf("Add(%q) succeeded, want error", p)
		}
	}
	if w.Len() != 1 {
		t.Errorf("Len = %d after failed adds, want 1", w.Len())
	}
}

func TestWriterCopiesData(t *testing.T) {
	data := []byte("original")
	w := NewWriter()
	if err := w.Add("a.txt", data); err != nil {
		t.Fatal(err)
	}
	copy(data, "mutated!")
	out := filepath.Join(t.TempDir(), "x.vpk")
	if err := w.WriteFile(out); err != nil {
		t.Fatal(err)
	}
	a := openTest(t, out)
	if got, _ := a.ReadFile("a.txt"); string(got) != "original" {
		t.Errorf("ReadFile = %q, want the data as it was when added", got)
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()
	good, err := os.ReadFile(writeTestVPK(t, map[string][]byte{"a/b.txt": []byte("hello world")}))
	if err != nil {
		t.Fatal(err)
	}
	treeSize := int(binary.LittleEndian.Uint32(good[8:]))

	badSig := slices.Clone(good)
	badSig[0] = 0
	badVersion := slices.Clone(good)
	binary.LittleEndian.PutUint32(badVersion[4:], 3)
	badTerm := slices.Clone(good)
	// The terminator is the last two bytes of the only entry, which is followed by three list ends.
	binary.LittleEndian.PutUint16(badTerm[headerSizeV2+treeSize-3-2:], 0x1234)
	unterminated := slices.Clone(good[:headerSizeV2+treeSize])
	unterminated = unterminated[:len(unterminated)-1] // drop the final list end, keep the header's tree size
	binary.LittleEndian.PutUint32(unterminated[8:], uint32(treeSize-1))

	cases := map[string][]byte{
		"empty":         {},
		"short header":  good[:8],
		"bad signature": badSig,
		"bad version":   badVersion,
		"tree too big":  good[:headerSizeV2+treeSize-1],
		"bad term":      badTerm,
		"unterminated":  unterminated,
	}
	for name, data := range cases {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".vpk")
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if a, err := Open(p); err == nil {
			a.Close()
			t.Errorf("%s: Open succeeded, want error", name)
		}
	}

	if _, err := Open(filepath.Join(dir, "does_not_exist.vpk")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Open(missing) error = %v, want ErrNotExist", err)
	}
}

func TestReadTruncatedData(t *testing.T) {
	src := writeTestVPK(t, map[string][]byte{"a/b.txt": []byte("hello world")})
	good, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "truncated.vpk")
	if err := os.WriteFile(p, good[:len(good)-otherMD5Size-3], 0o644); err != nil {
		t.Fatal(err)
	}
	a := openTest(t, p)
	if _, err := a.ReadFile("a/b.txt"); err == nil {
		t.Error("ReadFile of truncated data succeeded")
	}
}

func TestReadAfterClose(t *testing.T) {
	a, err := Open(writeTestVPK(t, map[string][]byte{"a/b.txt": []byte("x")}))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadFile("a/b.txt"); !errors.Is(err, os.ErrClosed) {
		t.Errorf("ReadFile after Close error = %v, want ErrClosed", err)
	}
}

func checkCRCs(t *testing.T, a *Archive, paths []string) {
	t.Helper()
	for _, p := range paths {
		data, err := a.ReadFile(p)
		if err != nil {
			t.Errorf("ReadFile(%q): %v", p, err)
			continue
		}
		e := a.entries[p]
		if int64(len(data)) != e.size() {
			t.Errorf("%q: read %d bytes, Size %d", p, len(data), e.size())
		}
		if got := crc32.ChecksumIEEE(data); got != e.crc {
			t.Errorf("%q: CRC %08x, tree says %08x", p, got, e.crc)
		}
	}
}

func gameDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF not set")
	}
	return dir
}

func TestGameMisc(t *testing.T) {
	tf := gameDir(t)
	start := time.Now()
	a := openTest(t, filepath.Join(tf, "tf2_misc_dir.vpk"))
	paths := a.Paths()
	t.Logf("tf2_misc_dir.vpk: %d paths, open and list in %v", len(paths), time.Since(start))

	if !slices.IsSorted(paths) {
		t.Error("Paths not sorted")
	}
	for _, p := range paths {
		if p != normalizePath(p) {
			t.Fatalf("path %q is not normalized", p)
		}
	}
	if a.Has("scripts/items/items_game.txt") {
		t.Error("items_game.txt unexpectedly in tf2_misc_dir.vpk")
	}
	const pcf = "particles/item_fx.pcf"
	if size, ok := a.Size(pcf); !ok || size != 846308 {
		t.Errorf("Size(%s) = %d, %v, want 846308", pcf, size, ok)
	}

	// Particle files are skipped in the CRC check: some tools patch them in place, leaving the tree
	// CRC stale.
	if data, err := a.ReadFile(pcf); err != nil {
		t.Errorf("ReadFile(%s): %v", pcf, err)
	} else if !bytes.HasPrefix(data, []byte("<!-- dmx encoding binary")) {
		t.Errorf("%s does not start with a DMX header", pcf)
	} else if crc32.ChecksumIEEE(data) != a.entries[pcf].crc {
		t.Logf("%s CRC differs from the tree: the installed file was modified in place", pcf)
	}

	// A spread of files across several numbered archives: the first and last paths and every 997th.
	var sample []string
	for i, p := range paths {
		if (i%997 == 0 || i == len(paths)-1) && !strings.HasPrefix(p, "particles/") {
			sample = append(sample, p)
		}
	}
	start = time.Now()
	checkCRCs(t, a, sample)
	t.Logf("CRC checked %d files in %v", len(sample), time.Since(start))

	archives := map[uint16]bool{}
	preloads := 0
	for _, e := range a.entries {
		archives[e.archive] = true
		if len(e.preload) > 0 {
			preloads++
		}
	}
	t.Logf("archive indexes used: %d, entries with preload: %d", len(archives), preloads)
}

func TestGameFindsWingerMaterial(t *testing.T) {
	tf := gameDir(t)
	const vmt = "materials/models/workshop/weapons/c_models/c_winger_pistol/c_winger_pistol.vmt"
	for _, name := range []string{"tf2_misc_dir.vpk", "tf2_textures_dir.vpk"} {
		a := openTest(t, filepath.Join(tf, name))
		if a.Has(vmt) {
			t.Logf("%s found in %s", vmt, name)
			checkCRCs(t, a, []string{vmt})
			data, _ := a.ReadFile(vmt)
			if !bytes.Contains(bytes.ToLower(data), []byte("vertexlitgeneric")) {
				t.Errorf("%s does not look like a VMT: %q", vmt, data)
			}
			return
		}
	}
	t.Errorf("%s not found in misc or textures VPK", vmt)
}

func TestGameTextures(t *testing.T) {
	tf := gameDir(t)
	start := time.Now()
	a := openTest(t, filepath.Join(tf, "tf2_textures_dir.vpk"))
	paths := a.Paths()
	t.Logf("tf2_textures_dir.vpk: %d paths, open and list in %v", len(paths), time.Since(start))
	var sample []string
	for i := 0; i < len(paths); i += 4999 {
		sample = append(sample, paths[i])
	}
	checkCRCs(t, a, sample)
}

func TestSampleVPK(t *testing.T) {
	path := os.Getenv("TFSWEEP_SAMPLE_VPK")
	if path == "" {
		t.Skip("TFSWEEP_SAMPLE_VPK not set")
	}
	start := time.Now()
	a := openTest(t, path)
	paths := a.Paths()
	t.Logf("sample: %d paths, open and list in %v", len(paths), time.Since(start))
	if len(paths) != 27154 {
		t.Errorf("sample has %d entries, want 27154", len(paths))
	}
	zero := 0
	for _, p := range paths {
		if size, _ := a.Size(p); size == 0 {
			zero++
		}
	}
	if zero != 15670 {
		t.Errorf("sample has %d zero-length entries, want 15670", zero)
	}
	start = time.Now()
	checkCRCs(t, a, paths)
	t.Logf("sample: read and CRC checked every file in %v", time.Since(start))
}

// TestReadV2MultiArchive covers layouts the writer never produces: preload bytes, a numbered
// archive, an embedded entry and both placeholders.
func TestReadV2MultiArchive(t *testing.T) {
	type rec struct {
		ext, dir, name string
		preload        string
		archive        uint16
		offset, length uint32
		want           string
	}
	recs := []rec{
		{"txt", "Some/Dir", "Split", "AB", 0, 3, 4, "ABcdef"},
		{"txt", "some/dir", "archived", "", 1, 0, 5, "hello"},
		{"txt", " ", "rootfile", "", embeddedArchive, 0, 3, "xyz"},
		{" ", "scripts", "noext", "PRE", embeddedArchive, 3, 0, "PRE"},
	}
	var tree []byte
	for _, ext := range []string{"txt", " "} {
		tree = appendCString(tree, ext)
		lastDir := ""
		for _, r := range recs {
			if r.ext != ext {
				continue
			}
			if r.dir != lastDir {
				if lastDir != "" {
					tree = append(tree, 0)
				}
				tree = appendCString(tree, r.dir)
				lastDir = r.dir
			}
			tree = appendCString(tree, r.name)
			tree = binary.LittleEndian.AppendUint32(tree, crc32.ChecksumIEEE([]byte(r.want)))
			tree = binary.LittleEndian.AppendUint16(tree, uint16(len(r.preload)))
			tree = binary.LittleEndian.AppendUint16(tree, r.archive)
			tree = binary.LittleEndian.AppendUint32(tree, r.offset)
			tree = binary.LittleEndian.AppendUint32(tree, r.length)
			tree = binary.LittleEndian.AppendUint16(tree, entryTerminator)
			tree = append(tree, r.preload...)
		}
		tree = append(tree, 0, 0)
	}
	tree = append(tree, 0)

	embedded := []byte("xyz")
	var dirFile []byte
	for _, v := range []uint32{signature, 2, uint32(len(tree)), uint32(len(embedded)), 0, 0, 0} {
		dirFile = binary.LittleEndian.AppendUint32(dirFile, v)
	}
	dirFile = append(append(dirFile, tree...), embedded...)

	dir := t.TempDir()
	files := map[string]string{"pak_dir.vpk": string(dirFile), "pak_000.vpk": "...cdef", "pak_001.vpk": "hello"}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := openTest(t, filepath.Join(dir, "pak_dir.vpk"))
	want := map[string]string{
		"some/dir/split.txt":    "ABcdef",
		"some/dir/archived.txt": "hello",
		"rootfile.txt":          "xyz",
		"scripts/noext":         "PRE",
	}
	if got := a.Paths(); !slices.Equal(got, slices.Sorted(maps.Keys(want))) {
		t.Fatalf("Paths = %q", got)
	}
	for p, w := range want {
		got, err := a.ReadFile(p)
		if err != nil || string(got) != w {
			t.Errorf("ReadFile(%q) = %q, %v, want %q", p, got, err, w)
		}
		if size, _ := a.Size(p); size != int64(len(w)) {
			t.Errorf("Size(%q) = %d, want %d", p, size, len(w))
		}
	}
	checkCRCs(t, a, a.Paths())
}
