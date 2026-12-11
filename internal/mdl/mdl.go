// Package mdl reads Source engine studio model headers (.mdl, studiohdr_t versions 44 to 49), patches
// the internal model name and the skin table, and reads the checksums that tie a .mdl to its .vvd,
// .dx90.vtx and .phy files.
//
// Layouts follow the Source SDK 2013 headers (studio.h, optimize.h, phyfile.h). All values are
// little-endian.
package mdl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// studiohdr_t field offsets. The struct is 408 bytes on disk for every supported version; fields that
// older versions did not use are zero there.
const (
	studioHeaderSize = 408

	offID              = 0
	offVersion         = 4
	offChecksum        = 8
	offName            = 12
	offLength          = 76
	offNumBones        = 156
	offNumTextures     = 204
	offTextureIndex    = 208
	offNumCDTextures   = 212
	offCDTextureIndex  = 216
	offNumSkinFamilies = 224 // the skin table's other fields, offSkinRefs and offSkinIndex, are in mesh.go
	offNumBodyParts    = 232
	offBodyPartIndex   = 236
	offStudioHdr2Index = 400

	nameSize = 64 // char name[64], null-terminated, so at most 63 bytes of name

	minVersion = 44
	maxVersion = 49
)

// Sizes and field offsets of the structures ReadHeader walks.
const (
	textureSize  = 64 // mstudiotexture_t (32-bit layout, as compiled into the file)
	bodyPartSize = 16 // mstudiobodyparts_t

	// studiohdr2_t.sznameindex, after five 4-byte fields; relative to the studiohdr2_t.
	hdr2OffNameIndex = 20
	hdr2MinSize      = hdr2OffNameIndex + 4
)

// .vvd, .dx90.vtx and .phy header constants.
const (
	vvdHeaderSize   = 64 // vertexFileHeader_t: 4 ints, numLODVertexes[8], 4 ints
	vvdVersion      = 4  // MODEL_VERTEX_FILE_VERSION
	vvdOffChecksum  = 8
	vtxHeaderSize   = 36 // OptimizedModel::FileHeader_t, pack(1)
	vtxVersion      = 7  // OPTIMIZED_MODEL_FILE_VERSION
	vtxOffChecksum  = 16 // after version, vertCacheSize, two unsigned shorts and maxBonesPerVert
	phyHeaderSize   = 16 // phyheader_t; its first field holds this size
	phyOffChecksum  = 12
	studioMagic     = "IDST"
	vertexFileMagic = "IDSV"
)

// Header holds the parts of a studio model header that tfsweep needs.
type Header struct {
	Version  int
	Checksum int32
	// Name is the internal name as the engine reports it: the studiohdr2 long name if any, else the
	// 64-byte field. It is returned as stored, so it may use backslashes or mixed case.
	Name            string
	NumBones        int
	BodyParts       []string
	Materials       []string // texture (material) names, relative to the MaterialDirs
	MaterialDirs    []string // $cdmaterials search directories
	NumSkinFamilies int
}

// ReadHeader parses the studio header of a .mdl file. Every offset it follows is bounds checked.
func ReadHeader(mdl []byte) (*Header, error) {
	if err := checkStudioHeader(mdl); err != nil {
		return nil, err
	}
	r := reader{data: mdl}

	name, err := modelName(r)
	if err != nil {
		return nil, err
	}
	h := &Header{
		Version:         int(r.int32(offVersion)),
		Checksum:        r.int32(offChecksum),
		Name:            name,
		NumBones:        int(r.int32(offNumBones)),
		NumSkinFamilies: int(r.int32(offNumSkinFamilies)),
	}
	if h.NumBones < 0 {
		return nil, fmt.Errorf("mdl: negative bone count %d", h.NumBones)
	}
	if h.NumSkinFamilies < 0 {
		return nil, fmt.Errorf("mdl: negative skin family count %d", h.NumSkinFamilies)
	}

	// mstudiobodyparts_t and mstudiotexture_t both start with sznameindex, relative to the struct itself.
	if h.BodyParts, err = r.structNames(offNumBodyParts, offBodyPartIndex, bodyPartSize, "body part"); err != nil {
		return nil, err
	}
	if h.Materials, err = r.structNames(offNumTextures, offTextureIndex, textureSize, "texture"); err != nil {
		return nil, err
	}
	if h.MaterialDirs, err = materialDirs(r); err != nil {
		return nil, err
	}
	return h, nil
}

// PatchName returns a copy of mdl whose internal name is name; the checksum is unchanged.
//
// The 64-byte field gets the name truncated to 63 bytes, as studiomdl writes it. The engine prefers the
// studiohdr2 long name when one exists, so if the model has one or the name does not fit, the name is
// appended to the end of the file (4-byte aligned) and pointed at. The old string stays unreferenced
// so no other offset moves. A name over 63 bytes without a studiohdr2 is an error, and the length
// field must match len(mdl).
func PatchName(mdl []byte, name string) ([]byte, error) {
	if name == "" {
		return nil, fmt.Errorf("mdl: patch name: empty name")
	}
	if bytes.IndexByte([]byte(name), 0) >= 0 {
		return nil, fmt.Errorf("mdl: patch name %q: name contains a NUL byte", name)
	}
	// ReadHeader validates every offset, including studiohdr2index, before anything is written.
	if _, err := ReadHeader(mdl); err != nil {
		return nil, err
	}
	r := reader{data: mdl}
	if length := r.int32(offLength); int(length) != len(mdl) {
		return nil, fmt.Errorf("mdl: patch name: length field %d does not match data size %d", length, len(mdl))
	}

	longName := len(name) > nameSize-1
	hdr2 := int(r.int32(offStudioHdr2Index))
	hasLongSlot := hdr2 != 0 && r.int32(hdr2+hdr2OffNameIndex) != 0
	if longName && hdr2 == 0 {
		return nil, fmt.Errorf("mdl: patch name %q: longer than %d bytes and the model has no studiohdr2 to hold it", name, nameSize-1)
	}

	out := make([]byte, len(mdl), len(mdl)+len(name)+4)
	copy(out, mdl)

	field := out[offName : offName+nameSize]
	clear(field)
	copy(field[:nameSize-1], name)

	if hdr2 != 0 && (hasLongSlot || longName) {
		start := len(out)
		out = append(out, name...)
		out = append(out, 0)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		if len(out) > math.MaxInt32 {
			return nil, fmt.Errorf("mdl: patch name: model too large (%d bytes)", len(out))
		}
		binary.LittleEndian.PutUint32(out[hdr2+hdr2OffNameIndex:], uint32(int32(start-hdr2)))
		binary.LittleEndian.PutUint32(out[offLength:], uint32(int32(len(out))))
	}
	return out, nil
}

// SkinFamilies returns, per skin family, the Header.Materials index each skin reference draws with.
// The table is numskinfamilies rows of numskinref shorts at skinindex.
func SkinFamilies(mdl []byte) ([][]int, error) {
	h, err := ReadHeader(mdl)
	if err != nil {
		return nil, err
	}
	r := reader{data: mdl}
	refs, base, err := skinTable(r)
	if err != nil {
		return nil, err
	}
	out := make([][]int, h.NumSkinFamilies)
	for f := range out {
		out[f] = make([]int, refs)
		for i := range refs {
			t := int(binary.LittleEndian.Uint16(mdl[base+2*(f*refs+i):]))
			if t >= len(h.Materials) {
				return nil, fmt.Errorf("mdl: skin family %d uses texture %d of %d", f, t, len(h.Materials))
			}
			out[f][i] = t
		}
	}
	return out, nil
}

// CopySkinFamilies returns a copy of mdl in which each skin family that is a key of from draws like the
// family from[key]. Only the skin table changes, so the checksum still matches the model's other files.
func CopySkinFamilies(mdl []byte, from map[int]int) ([]byte, error) {
	families, err := SkinFamilies(mdl)
	if err != nil {
		return nil, err
	}
	refs, base, err := skinTable(reader{data: mdl})
	if err != nil {
		return nil, err
	}
	out := bytes.Clone(mdl)
	for dst, src := range from {
		if dst < 0 || dst >= len(families) || src < 0 || src >= len(families) {
			return nil, fmt.Errorf("mdl: copy skin family %d to %d: the model has %d", src, dst, len(families))
		}
		copy(out[base+2*dst*refs:base+2*(dst+1)*refs], mdl[base+2*src*refs:base+2*(src+1)*refs])
	}
	return out, nil
}

// skinTable returns the number of skin references and the offset of the skin table, bounds checked.
func skinTable(r reader) (refs, base int, err error) {
	refs = int(r.int32(offSkinRefs))
	families := int(r.int32(offNumSkinFamilies))
	base = int(r.int32(offSkinIndex))
	if refs < 0 || families < 0 {
		return 0, 0, fmt.Errorf("mdl: negative skin table size %d x %d", families, refs)
	}
	if size := 2 * refs * families; base < 0 || base > len(r.data) || size > len(r.data)-base {
		return 0, 0, fmt.Errorf("mdl: skin table of %d x %d at offset %d out of range (file is %d bytes)", families, refs, base, len(r.data))
	}
	return refs, base, nil
}

// VVDChecksum returns the checksum stored in a .vvd file (vertexFileHeader_t).
func VVDChecksum(vvd []byte) (int32, error) {
	if len(vvd) < vvdHeaderSize {
		return 0, fmt.Errorf("vvd: header truncated: %d bytes, need %d", len(vvd), vvdHeaderSize)
	}
	if id := string(vvd[:4]); id != vertexFileMagic {
		return 0, fmt.Errorf("vvd: bad magic %q, want %q", id, vertexFileMagic)
	}
	r := reader{data: vvd}
	if v := r.int32(4); v != vvdVersion {
		return 0, fmt.Errorf("vvd: unsupported version %d, want %d", v, vvdVersion)
	}
	return r.int32(vvdOffChecksum), nil
}

// VTXChecksum returns the checksum stored in a .vtx file (OptimizedModel::FileHeader_t).
func VTXChecksum(vtx []byte) (int32, error) {
	if len(vtx) < vtxHeaderSize {
		return 0, fmt.Errorf("vtx: header truncated: %d bytes, need %d", len(vtx), vtxHeaderSize)
	}
	r := reader{data: vtx}
	if v := r.int32(0); v != vtxVersion {
		return 0, fmt.Errorf("vtx: unsupported version %d, want %d", v, vtxVersion)
	}
	return r.int32(vtxOffChecksum), nil
}

// PHYChecksum returns the checksum stored in a .phy file (phyheader_t).
func PHYChecksum(phy []byte) (int32, error) {
	if len(phy) < phyHeaderSize {
		return 0, fmt.Errorf("phy: header truncated: %d bytes, need %d", len(phy), phyHeaderSize)
	}
	r := reader{data: phy}
	if size := r.int32(0); size != phyHeaderSize {
		return 0, fmt.Errorf("phy: header size field is %d, want %d", size, phyHeaderSize)
	}
	return r.int32(phyOffChecksum), nil
}

// checkStudioHeader validates the fixed part of studiohdr_t: size, magic, version and the studiohdr2 offset.
func checkStudioHeader(mdl []byte) error {
	if len(mdl) < studioHeaderSize {
		return fmt.Errorf("mdl: header truncated: %d bytes, need %d", len(mdl), studioHeaderSize)
	}
	if id := string(mdl[offID : offID+4]); id != studioMagic {
		return fmt.Errorf("mdl: bad magic %q, want %q", id, studioMagic)
	}
	r := reader{data: mdl}
	if v := r.int32(offVersion); v < minVersion || v > maxVersion {
		return fmt.Errorf("mdl: unsupported version %d, want %d to %d", v, minVersion, maxVersion)
	}
	if hdr2 := int(r.int32(offStudioHdr2Index)); hdr2 != 0 {
		if hdr2 < studioHeaderSize || hdr2 > len(mdl)-hdr2MinSize {
			return fmt.Errorf("mdl: studiohdr2 offset %d out of range (file is %d bytes)", hdr2, len(mdl))
		}
	}
	return nil
}

// modelName returns the studiohdr2 long name when present, otherwise the 64-byte name field.
func modelName(r reader) (string, error) {
	if hdr2 := int(r.int32(offStudioHdr2Index)); hdr2 != 0 {
		if rel := r.int32(hdr2 + hdr2OffNameIndex); rel != 0 {
			name, err := r.cstring(int64(hdr2) + int64(rel))
			if err != nil {
				return "", fmt.Errorf("mdl: studiohdr2 long name: %w", err)
			}
			return name, nil
		}
	}
	field := r.data[offName : offName+nameSize]
	if i := bytes.IndexByte(field, 0); i >= 0 {
		field = field[:i]
	}
	return string(field), nil
}

// materialDirs reads the $cdmaterials list: an int array at cdtextureindex whose entries are offsets
// from the start of the file to NUL-terminated strings.
func materialDirs(r reader) ([]string, error) {
	count, base, err := r.array(offNumCDTextures, offCDTextureIndex, 4, "material dir")
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, count)
	for i := range count {
		off := r.int32(base + 4*i)
		dir, err := r.cstring(int64(off))
		if err != nil {
			return nil, fmt.Errorf("mdl: material dir %d: %w", i, err)
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

// reader reads little-endian values from a byte slice. int32 must only be called with offsets the
// caller has already bounds checked.
type reader struct {
	data []byte
}

func (r reader) int32(off int) int32 {
	return int32(binary.LittleEndian.Uint32(r.data[off:]))
}

// array validates a studiohdr_t count/index pair of size-byte structs and returns count and offset.
func (r reader) array(countOff, indexOff, size int, what string) (count, base int, err error) {
	count = int(r.int32(countOff))
	base = int(r.int32(indexOff))
	if count < 0 {
		return 0, 0, fmt.Errorf("mdl: negative %s count %d", what, count)
	}
	if count == 0 {
		return 0, 0, nil
	}
	if base < 0 || base > len(r.data) || count > (len(r.data)-base)/size {
		return 0, 0, fmt.Errorf("mdl: %d %ss at offset %d out of range (file is %d bytes)", count, what, base, len(r.data))
	}
	return count, base, nil
}

// structNames reads the names of structs whose first field is a struct-relative sznameindex.
func (r reader) structNames(countOff, indexOff, size int, what string) ([]string, error) {
	count, base, err := r.array(countOff, indexOff, size, what)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, count)
	for i := range count {
		at := base + i*size
		name, err := r.cstring(int64(at) + int64(r.int32(at)))
		if err != nil {
			return nil, fmt.Errorf("mdl: %s %d name: %w", what, i, err)
		}
		names = append(names, name)
	}
	return names, nil
}

func (r reader) cstring(off int64) (string, error) {
	if off < 0 || off >= int64(len(r.data)) {
		return "", fmt.Errorf("string offset %d out of range (file is %d bytes)", off, len(r.data))
	}
	rest := r.data[off:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return "", fmt.Errorf("string at offset %d is not terminated", off)
	}
	return string(rest[:end]), nil
}
