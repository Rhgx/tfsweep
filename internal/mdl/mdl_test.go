package mdl

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Fixtures in testdata are stock TF2 models. soldier_hat's studiohdr2 has no long name and its name
// uses backslashes; c_crusaders_crossbow_xmas_proj has a 72-byte long name, differing RED and BLU
// skin families, and no .phy.
const (
	shortModel = "soldier_hat"
	longModel  = "c_crusaders_crossbow_xmas_proj"
	longName   = "weapons/c_models/c_crusaders_crossbow/c_crusaders_crossbow_xmas_proj.mdl"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustHeader(t *testing.T, mdl []byte) *Header {
	t.Helper()
	h, err := ReadHeader(mdl)
	if err != nil {
		t.Fatalf("ReadHeader: %v", err)
	}
	return h
}

func TestReadHeaderShortName(t *testing.T) {
	h := mustHeader(t, readFixture(t, shortModel+".mdl"))
	if h.Version != 48 {
		t.Errorf("Version = %d, want 48", h.Version)
	}
	if h.Checksum != 829311080 {
		t.Errorf("Checksum = %d, want 829311080", h.Checksum)
	}
	if want := `player\items\soldier\soldier_hat.mdl`; h.Name != want {
		t.Errorf("Name = %q, want %q", h.Name, want)
	}
	if !slices.Equal(h.BodyParts, []string{"Body"}) {
		t.Errorf("BodyParts = %q, want [Body]", h.BodyParts)
	}
	if h.NumBones < 1 || len(h.Materials) == 0 || len(h.MaterialDirs) == 0 || h.NumSkinFamilies < 1 {
		t.Errorf("implausible header: %+v", h)
	}
	t.Logf("%+v", h)
}

func TestReadHeaderLongName(t *testing.T) {
	data := readFixture(t, longModel+".mdl")
	h := mustHeader(t, data)
	if h.Name != longName {
		t.Errorf("Name = %q, want %q", h.Name, longName)
	}
	// The 64-byte field holds the first 63 bytes of the name, as studiomdl writes it.
	field := data[offName : offName+nameSize]
	if want := longName[:nameSize-1] + "\x00"; string(field) != want {
		t.Errorf("name field = %q, want %q", field, want)
	}
	if h.Checksum != 112185533 {
		t.Errorf("Checksum = %d, want 112185533", h.Checksum)
	}
	if !slices.Equal(h.BodyParts, []string{"Body"}) {
		t.Errorf("BodyParts = %q, want [Body]", h.BodyParts)
	}
	t.Logf("%+v", h)
}

func TestChecksumsMatch(t *testing.T) {
	for _, model := range []string{shortModel, longModel} {
		t.Run(model, func(t *testing.T) {
			checkCompanionChecksums(t, func(ext string) ([]byte, error) {
				return os.ReadFile(filepath.Join("testdata", model+ext))
			})
		})
	}
}

// checkCompanionChecksums verifies that the .vvd, .dx90.vtx and .phy (when present) carry the .mdl checksum.
func checkCompanionChecksums(t *testing.T, read func(ext string) ([]byte, error)) {
	t.Helper()
	mdl, err := read(".mdl")
	if err != nil {
		t.Fatal(err)
	}
	want := mustHeader(t, mdl).Checksum

	checks := []struct {
		ext      string
		checksum func([]byte) (int32, error)
		optional bool
	}{
		{".vvd", VVDChecksum, false},
		{".dx90.vtx", VTXChecksum, false},
		{".phy", PHYChecksum, true},
	}
	for _, c := range checks {
		data, err := read(c.ext)
		if err != nil {
			if c.optional && os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		got, err := c.checksum(data)
		if err != nil {
			t.Errorf("%s: %v", c.ext, err)
			continue
		}
		if got != want {
			t.Errorf("%s checksum = %d, want %d", c.ext, got, want)
		}
	}
}

func TestPatchName(t *testing.T) {
	short := "player/items/soldier/tfsweep_stub.mdl"
	long := "workshop/player/items/all_class/some_really_long_directory_name/some_really_long_file_name.mdl"

	tests := []struct {
		model, name string
		grows       bool // whether a new long-name string is appended
	}{
		{shortModel, short, false}, // no long-name slot, name fits: only the 64-byte field changes
		{shortModel, long, true},   // no long-name slot yet, but studiohdr2 exists: one is created
		{longModel, short, true},   // existing long-name slot must follow the new name
		{longModel, long, true},
	}
	for _, tt := range tests {
		t.Run(tt.model+"/"+tt.name, func(t *testing.T) {
			orig := readFixture(t, tt.model+".mdl")
			snapshot := bytes.Clone(orig)
			before := mustHeader(t, orig)

			out, err := PatchName(orig, tt.name)
			if err != nil {
				t.Fatalf("PatchName: %v", err)
			}
			if !bytes.Equal(orig, snapshot) {
				t.Fatal("PatchName modified its input")
			}

			after := mustHeader(t, out)
			if after.Name != tt.name {
				t.Errorf("Name = %q, want %q", after.Name, tt.name)
			}
			if after.Checksum != before.Checksum {
				t.Errorf("Checksum = %d, want %d", after.Checksum, before.Checksum)
			}
			if !slices.Equal(after.BodyParts, before.BodyParts) || !slices.Equal(after.Materials, before.Materials) ||
				!slices.Equal(after.MaterialDirs, before.MaterialDirs) || after.NumBones != before.NumBones {
				t.Errorf("header changed beyond the name:\nbefore %+v\nafter  %+v", before, after)
			}

			field := out[offName : offName+nameSize]
			wantField := make([]byte, nameSize)
			copy(wantField[:nameSize-1], tt.name)
			if !bytes.Equal(field, wantField) {
				t.Errorf("name field = %q, want %q", field, wantField)
			}

			if grows := len(out) > len(orig); grows != tt.grows {
				t.Errorf("file grew = %v, want %v (%d -> %d bytes)", grows, tt.grows, len(orig), len(out))
			}
			if len(out)%4 != 0 {
				t.Errorf("patched size %d is not a multiple of 4", len(out))
			}
			if got := int(binary.LittleEndian.Uint32(out[offLength:])); got != len(out) {
				t.Errorf("length field = %d, want %d", got, len(out))
			}
			assertOnlyNameChanged(t, orig, out)
		})
	}
}

// assertOnlyNameChanged checks that, within the original file size, the patched file differs only in
// the 64-byte name field, the length field and studiohdr2::sznameindex.
func assertOnlyNameChanged(t *testing.T, orig, out []byte) {
	t.Helper()
	allowed := func(i int) bool {
		if i >= offName && i < offName+nameSize || i >= offLength && i < offLength+4 {
			return true
		}
		hdr2 := int(binary.LittleEndian.Uint32(orig[offStudioHdr2Index:]))
		return hdr2 != 0 && i >= hdr2+hdr2OffNameIndex && i < hdr2+hdr2OffNameIndex+4
	}
	for i := range orig {
		if orig[i] != out[i] && !allowed(i) {
			t.Fatalf("byte %d changed: %#x -> %#x", i, orig[i], out[i])
		}
	}
}

func TestPatchNameTwice(t *testing.T) {
	first, err := PatchName(readFixture(t, longModel+".mdl"), longName+"x")
	if err != nil {
		t.Fatal(err)
	}
	second, err := PatchName(first, "a.mdl")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustHeader(t, second).Name; got != "a.mdl" {
		t.Errorf("Name = %q, want %q", got, "a.mdl")
	}
}

func TestPatchNameErrors(t *testing.T) {
	hat := readFixture(t, shortModel+".mdl")

	noHdr2 := bytes.Clone(hat)
	binary.LittleEndian.PutUint32(noHdr2[offStudioHdr2Index:], 0)
	if _, err := PatchName(noHdr2, "short.mdl"); err != nil {
		t.Errorf("short name without studiohdr2: %v", err)
	}
	if _, err := PatchName(noHdr2, strings.Repeat("a", 64)); err == nil {
		t.Error("64-byte name without studiohdr2: want error")
	}

	if _, err := PatchName(hat, ""); err == nil {
		t.Error("empty name: want error")
	}
	if _, err := PatchName(hat, "a\x00b.mdl"); err == nil {
		t.Error("name with NUL: want error")
	}

	withTrailer := append(bytes.Clone(hat), 0, 0, 0, 0)
	if _, err := PatchName(withTrailer, "a.mdl"); err == nil {
		t.Error("length field mismatch: want error")
	}

	if _, err := PatchName(hat[:100], "a.mdl"); err == nil {
		t.Error("truncated model: want error")
	}
}

func TestReadHeaderErrors(t *testing.T) {
	hat := readFixture(t, shortModel+".mdl")
	long := readFixture(t, longModel+".mdl")

	put := func(base []byte, off int, v int32) []byte {
		b := bytes.Clone(base)
		binary.LittleEndian.PutUint32(b[off:], uint32(v))
		return b
	}
	hdr2 := int(binary.LittleEndian.Uint32(long[offStudioHdr2Index:]))
	bodyParts := int(binary.LittleEndian.Uint32(hat[offBodyPartIndex:]))

	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"truncated header", hat[:studioHeaderSize-1]},
		{"wrong magic", append([]byte("IDSV"), hat[4:]...)},
		{"version too old", put(hat, offVersion, 43)},
		{"version too new", put(hat, offVersion, 50)},
		{"negative bones", put(hat, offNumBones, -1)},
		{"body part index out of range", put(hat, offBodyPartIndex, int32(len(hat)))},
		{"body part count too large", put(hat, offNumBodyParts, 1<<20)},
		{"negative body part count", put(hat, offNumBodyParts, -1)},
		{"body part name out of range", put(hat, bodyParts, 1<<30)},
		{"body part name negative", put(hat, bodyParts, int32(-bodyParts-1))},
		{"texture index negative", put(hat, offTextureIndex, -64)},
		{"cdtexture string out of range", put(hat, int(binary.LittleEndian.Uint32(hat[offCDTextureIndex:])), int32(len(hat)))},
		{"studiohdr2 inside header", put(hat, offStudioHdr2Index, 4)},
		{"studiohdr2 past end", put(hat, offStudioHdr2Index, int32(len(hat)-8))},
		{"long name out of range", put(long, hdr2+hdr2OffNameIndex, int32(len(long)))},
		{"unterminated long name", unterminated(t, long)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if h, err := ReadHeader(tt.data); err == nil {
				t.Errorf("want error, got %+v", h)
			}
		})
	}
}

// unterminated returns a copy of the long model with its long name's terminator and everything after
// it removed, so the name runs off the end of the data.
func unterminated(t *testing.T, long []byte) []byte {
	t.Helper()
	i := bytes.Index(long, []byte(longName+"\x00"))
	if i < studioHeaderSize {
		t.Fatal("long name not found in string table")
	}
	return bytes.Clone(long[:i+len(longName)])
}

func TestCompanionChecksumErrors(t *testing.T) {
	vvd := readFixture(t, shortModel+".vvd")
	vtx := readFixture(t, shortModel+".dx90.vtx")
	phy := readFixture(t, shortModel+".phy")

	if _, err := VVDChecksum(vvd[:vvdHeaderSize-1]); err == nil {
		t.Error("truncated vvd: want error")
	}
	if _, err := VVDChecksum(append([]byte("IDST"), vvd[4:]...)); err == nil {
		t.Error("vvd with wrong magic: want error")
	}
	if _, err := VTXChecksum(vtx[:vtxHeaderSize-1]); err == nil {
		t.Error("truncated vtx: want error")
	}
	if _, err := VTXChecksum(vvd); err == nil {
		t.Error("vvd passed as vtx: want error")
	}
	if _, err := PHYChecksum(phy[:phyHeaderSize-1]); err == nil {
		t.Error("truncated phy: want error")
	}
	if _, err := PHYChecksum(vtx); err == nil {
		t.Error("vtx passed as phy: want error")
	}
}

// TestClassModels reads the nine stock class models from TFSWEEP_MDL_DIR, a directory holding
// extracted game files at their game paths (models/player/soldier.mdl and so on).
func TestClassModels(t *testing.T) {
	dir := os.Getenv("TFSWEEP_MDL_DIR")
	if dir == "" {
		t.Skip("TFSWEEP_MDL_DIR not set")
	}
	// The class model files use "demo" for the demoman.
	classes := []string{"scout", "soldier", "pyro", "demo", "heavy", "engineer", "medic", "sniper", "spy"}
	for _, class := range classes {
		t.Run(class, func(t *testing.T) {
			base := filepath.Join(dir, "models", "player", class)
			read := func(ext string) ([]byte, error) { return os.ReadFile(base + ext) }
			mdl, err := read(".mdl")
			if err != nil {
				t.Fatal(err)
			}
			h := mustHeader(t, mdl)
			if want := "player/" + class + ".mdl"; h.Name != want {
				t.Errorf("Name = %q, want %q", h.Name, want)
			}
			if h.NumBones < 10 || len(h.BodyParts) < 2 {
				t.Errorf("implausible class model header: %+v", h)
			}
			t.Logf("version %d, %d bones, %d skin families, body parts %q", h.Version, h.NumBones, h.NumSkinFamilies, h.BodyParts)
			checkCompanionChecksums(t, read)

			patched, err := PatchName(mdl, "player/items/"+class+"/patched.mdl")
			if err != nil {
				t.Fatal(err)
			}
			if after := mustHeader(t, patched); after.Checksum != h.Checksum || !slices.Equal(after.BodyParts, h.BodyParts) {
				t.Errorf("patched header differs: %+v", after)
			}
		})
	}

	soldier := filepath.Join(dir, "models", "player", "soldier.mdl")
	data, err := os.ReadFile(soldier)
	if err != nil {
		t.Fatal(err)
	}
	parts := mustHeader(t, data).BodyParts
	for _, want := range []string{"hat", "grenades", "medal"} {
		if !slices.Contains(parts, want) {
			t.Errorf("soldier body parts %q lack %q", parts, want)
		}
	}
}

func TestSkinFamilies(t *testing.T) {
	data := readFixture(t, longModel+".mdl")
	h := mustHeader(t, data)
	families, err := SkinFamilies(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(families) != h.NumSkinFamilies || len(families) < 2 || slices.Equal(families[0], families[1]) {
		t.Fatalf("families = %v, want red and blue rows that differ", families)
	}
	t.Logf("%v of %q", families, h.Materials)

	out, err := CopySkinFamilies(data, map[int]int{1: 0})
	if err != nil {
		t.Fatal(err)
	}
	got, err := SkinFamilies(out)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got[1], families[0]) || !slices.Equal(got[0], families[0]) {
		t.Errorf("after copying 0 to 1: %v", got)
	}
	if mustHeader(t, out).Checksum != h.Checksum || bytes.Equal(out, data) {
		t.Error("only the skin table should change")
	}
	refs, base, _ := skinTable(reader{data: data})
	tableEnd := base + 2*refs*len(families)
	if !bytes.Equal(out[:base], data[:base]) || !bytes.Equal(out[tableEnd:], data[tableEnd:]) {
		t.Error("bytes outside the skin table changed")
	}
	if !slices.Equal(families[1], mustFamilies(t, data)[1]) {
		t.Error("the input was modified")
	}
	if _, err := CopySkinFamilies(data, map[int]int{len(families): 0}); err == nil {
		t.Error("copying to a missing family should fail")
	}
}

func mustFamilies(t *testing.T, data []byte) [][]int {
	t.Helper()
	f, err := SkinFamilies(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
