package assets

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// Checksum offsets: studiohdr_t.checksum, vertexFileHeader_t.checksum,
// OptimizedModel::FileHeader_t.checkSum (pragma pack(1)) and phyheader_t.checkSum.
const (
	mdlChecksumOffset = 8
	vvdChecksumOffset = 8
	vtxChecksumOffset = 16
	phyChecksumOffset = 12

	mdlNumSkinFamiliesOffset = 224
	mdlNumBodyPartsOffset    = 232
)

func readInt32(t *testing.T, what string, data []byte, off int) int32 {
	t.Helper()
	if len(data) < off+4 {
		t.Fatalf("%s: %d bytes, too short to read offset %d", what, len(data), off)
	}
	return int32(binary.LittleEndian.Uint32(data[off:]))
}

// checkModel verifies magic numbers and that every file carries the .mdl checksum.
func checkModel(t *testing.T, name string, m Model, wantPHY bool) {
	t.Helper()
	if len(m.MDL) == 0 || len(m.VVD) == 0 || len(m.VTX) == 0 {
		t.Fatalf("%s: empty file (mdl %d, vvd %d, vtx %d bytes)", name, len(m.MDL), len(m.VVD), len(m.VTX))
	}
	if wantPHY && len(m.PHY) == 0 {
		t.Fatalf("%s: missing .phy", name)
	}
	if string(m.MDL[:4]) != "IDST" || string(m.VVD[:4]) != "IDSV" {
		t.Fatalf("%s: bad magic %q %q", name, m.MDL[:4], m.VVD[:4])
	}
	if v := readInt32(t, name+".dx90.vtx", m.VTX, 0); v != 7 {
		t.Fatalf("%s: vtx version %d, want 7", name, v)
	}
	sum := readInt32(t, name+".mdl", m.MDL, mdlChecksumOffset)
	if got := readInt32(t, name+".vvd", m.VVD, vvdChecksumOffset); got != sum {
		t.Errorf("%s: vvd checksum %d, mdl %d", name, got, sum)
	}
	if got := readInt32(t, name+".dx90.vtx", m.VTX, vtxChecksumOffset); got != sum {
		t.Errorf("%s: vtx checksum %d, mdl %d", name, got, sum)
	}
	if m.PHY != nil {
		if got := readInt32(t, name+".phy", m.PHY, phyChecksumOffset); got != sum {
			t.Errorf("%s: phy checksum %d, mdl %d", name, got, sum)
		}
	}
}

func TestStub(t *testing.T) {
	stub := Stub()
	checkModel(t, "stub", stub, true)
	if n := readInt32(t, "stub.mdl", stub.MDL, mdlNumBodyPartsOffset); n != 1 {
		t.Errorf("degenerate stub has %d body parts, want 1", n)
	}
}

func TestStubCopiesAreIndependent(t *testing.T) {
	a := Stub()
	a.MDL[12] ^= 0xff // a caller patching the internal name must not affect later calls
	b := Stub()
	if a.MDL[12] == b.MDL[12] {
		t.Error("Stub() returned shared backing data")
	}
}

type restoreSetsFile struct {
	MaxSkinIndex int `json:"max_skin_index"`
	SkinFamilies int `json:"skin_families"`
	Sets         []struct {
		Class      string   `json:"class"`
		Bodygroups []string `json:"bodygroups"`
		Parts      []string `json:"parts"`
		Model      string   `json:"model"`
	} `json:"sets"`
	Skipped []struct {
		Class      string   `json:"class"`
		Bodygroups []string `json:"bodygroups"`
	} `json:"skipped"`
}

func loadRestoreSets(t *testing.T) restoreSetsFile {
	t.Helper()
	data, err := os.ReadFile("src/restore_sets.json")
	if err != nil {
		t.Fatal(err)
	}
	var f restoreSetsFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("parse restore_sets.json: %v", err)
	}
	if len(f.Sets) == 0 {
		t.Fatal("restore_sets.json lists no sets")
	}
	return f
}

func TestRestoreSetsResolve(t *testing.T) {
	f := loadRestoreSets(t)
	byModel := map[string]Model{}
	for _, s := range f.Sets {
		m, ok := Restore(s.Class, s.Bodygroups)
		if !ok {
			t.Errorf("Restore(%q, %v) not found", s.Class, s.Bodygroups)
			continue
		}
		name := s.Class + " " + strings.Join(s.Bodygroups, ",")
		checkModel(t, name, m, false)
		if n := readInt32(t, name, m.MDL, mdlNumBodyPartsOffset); int(n) != len(s.Parts) {
			t.Errorf("%s: %d body parts, want %d (%v)", name, n, len(s.Parts), s.Parts)
		}
		if n := readInt32(t, name, m.MDL, mdlNumSkinFamiliesOffset); int(n) <= f.MaxSkinIndex {
			t.Errorf("%s: %d skin families, need more than the max skin index %d", name, n, f.MaxSkinIndex)
		}
		if prev, seen := byModel[s.Model]; seen && string(prev.MDL) != string(m.MDL) {
			t.Errorf("%s: sets sharing model %s resolved to different data", name, s.Model)
		}
		byModel[s.Model] = m

		shuffled := slices.Clone(s.Bodygroups)
		slices.Reverse(shuffled)
		for i := range shuffled {
			shuffled[i] = strings.ToUpper(shuffled[i])
		}
		other, ok := Restore(strings.ToUpper(s.Class), shuffled)
		if !ok || string(other.MDL) != string(m.MDL) {
			t.Errorf("Restore(%q, %v) did not match the same model", strings.ToUpper(s.Class), shuffled)
		}
	}
	for _, s := range f.Skipped {
		if _, ok := Restore(s.Class, s.Bodygroups); ok {
			t.Errorf("Restore(%q, %v) found a model for a set with nothing to restore", s.Class, s.Bodygroups)
		}
	}
}

func TestRestoreSetsListing(t *testing.T) {
	f := loadRestoreSets(t)
	want := map[string][]string{}
	for _, s := range f.Sets {
		want[s.Class] = append(want[s.Class], strings.Join(normalize(s.Bodygroups), ","))
	}
	for class, sets := range want {
		var got []string
		for _, s := range RestoreSets(class) {
			got = append(got, strings.Join(s, ","))
		}
		slices.Sort(got)
		slices.Sort(sets)
		if !slices.Equal(got, sets) {
			t.Errorf("RestoreSets(%q) = %v, want %v", class, got, sets)
		}
	}
	if sets := RestoreSets("civilian"); sets != nil {
		t.Errorf("RestoreSets(civilian) = %v, want nil", sets)
	}
	if _, ok := Restore("scout", nil); ok {
		t.Error("Restore with no bodygroups reported ok")
	}
	if _, ok := Restore("scout", []string{"hat", "no_such_group"}); ok {
		t.Error("Restore with an unknown bodygroup reported ok")
	}
}

func TestRestoreReduced(t *testing.T) {
	f := loadRestoreSets(t)
	for _, s := range f.Sets {
		want, _ := Restore(s.Class, s.Bodygroups)
		m, parts, ok := RestoreReduced(s.Class, s.Bodygroups)
		if !ok || string(m.MDL) != string(want.MDL) || !slices.Equal(parts, normalize(s.Parts)) {
			t.Errorf("RestoreReduced(%q, %v) = parts %v, ok %v; want parts %v and the Restore model", s.Class, s.Bodygroups, parts, ok, s.Parts)
		}
	}
	// Skipped sets have nothing to restore.
	for _, s := range f.Skipped {
		if _, parts, ok := RestoreReduced(s.Class, s.Bodygroups); ok || len(parts) != 0 {
			t.Errorf("RestoreReduced(%q, %v) = parts %v, ok %v; want nothing", s.Class, s.Bodygroups, parts, ok)
		}
	}

	// A union the index does not list: demoman never shows "hat" or "dogtags", so this is the grenades model.
	grenades, _ := Restore("demoman", []string{"grenades"})
	m, parts, ok := RestoreReduced("Demoman", []string{"hat", "DOGTAGS", "grenades", "no_such_group"})
	if !ok || !slices.Equal(parts, []string{"grenades"}) || string(m.MDL) != string(grenades.MDL) {
		t.Errorf("demoman union: parts %v, ok %v", parts, ok)
	}
	// Restorable parts without a model for that exact combination: ok is false but the parts are reported.
	if _, parts, ok := RestoreReduced("pyro", []string{"backpack", "grenades", "head"}); ok || len(parts) != 3 {
		t.Errorf("pyro backpack+grenades+head: parts %v, ok %v; want 3 parts and no model", parts, ok)
	}
	if _, parts, ok := RestoreReduced("civilian", []string{"hat"}); ok || parts != nil {
		t.Errorf("unknown class: parts %v, ok %v", parts, ok)
	}
}
