package mdl

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// Mesh reading, ported from warpaint-viewer's model tools. Layouts follow public/studio.h and
// public/optimize.h (pack(1)).

// Mesh is the LOD 0 geometry of a model in model space (the bind pose), for previews.
type Mesh struct {
	Bones       []Bone
	Attachments []Attachment
	Hitboxes    []Hitbox // the first hitbox set
	Parts       []Part   // one per material, in the order the materials are first used
}

// Bone is one mstudiobone_t.
type Bone struct {
	Name   string
	Parent int // -1 for a root bone
	// PoseToBone is the row-major 3x4 matrix from model space to the bone (the inverse bind pose).
	PoseToBone [12]float32
}

// Attachment is one mstudioattachment_t: a named point placed relative to a bone.
type Attachment struct {
	Name  string
	Bone  int
	Local [12]float32 // row-major 3x4 matrix from the attachment to the bone
}

// Hitbox is one mstudiobbox_t: a box in a bone's space.
type Hitbox struct {
	Bone     int
	Min, Max [3]float32
}

// Eyeball is one mstudioeyeball_t: the sphere an eye material's iris is projected onto. Positions and
// directions are in the space of Bone.
type Eyeball struct {
	Bone              int
	Origin, Up, Front [3]float32
	ZOffset, Radius   float32
	IrisScale         float32
}

// Part is the triangles of one material. Positions and normals hold three values per vertex, UVs two.
type Part struct {
	Material  string   // the texture name as stored in the model, relative to its material dirs
	Eyeball   *Eyeball // set for an eye: a mesh the model marks as one (materialtype 1)
	Positions []float32
	Normals   []float32
	UVs       []float32
	Indices   []uint32
	// Skinning, three entries per vertex; unused entries weigh 0.
	Bones   []uint8
	Weights []float32
}

const (
	offBoneIndex        = 160
	offSkinRefs         = 220
	offSkinIndex        = 228
	offAttachmentCount  = 240
	offAttachmentIndex  = 244
	offHitboxSetCount   = 172
	offHitboxSetIndex   = 176
	hitboxSize          = 68
	boneSize            = 216
	attachmentSize      = 92
	modelSize           = 148
	meshSize            = 116
	eyeballSize         = 172
	materialTypeEyeball = 1
	vvdVertexSize       = 48
	vtxStripGroupSize   = 25
	vtxStripSize        = 27
	vtxExtraSize        = 8 // the topology fields some compilers add to strip groups and strips
	vtxVertexSize       = 9
	stripIsTriList      = 0x01
	stripIsTriStrip     = 0x02
	maxPreviewTriangles = 1 << 21
)

// ReadMesh reads the geometry of a model from its .mdl, .vvd and .dx90.vtx files. bodygroups picks a
// submodel by body part name (submodel 0 for the others); skin picks the skin family.
func ReadMesh(mdlData, vvdData, vtxData []byte, bodygroups map[string]int, skin int) (*Mesh, error) {
	h, err := ReadHeader(mdlData)
	if err != nil {
		return nil, err
	}
	if c, err := VVDChecksum(vvdData); err != nil {
		return nil, err
	} else if c != h.Checksum {
		return nil, fmt.Errorf("mdl: .vvd checksum %d does not match the model's %d", c, h.Checksum)
	}
	if c, err := VTXChecksum(vtxData); err != nil {
		return nil, err
	} else if c != h.Checksum {
		return nil, fmt.Errorf("mdl: .vtx checksum %d does not match the model's %d", c, h.Checksum)
	}

	m := &buf{data: mdlData}
	out := &Mesh{}
	for i := range m.count(offNumBones, offBoneIndex, boneSize) {
		at := int(m.i32(offBoneIndex)) + i*boneSize
		b := Bone{Name: m.name(at), Parent: int(m.i32(at + 4))}
		for k := range b.PoseToBone {
			b.PoseToBone[k] = m.f32(at + 96 + 4*k)
		}
		out.Bones = append(out.Bones, b)
	}
	for i := range m.count(offAttachmentCount, offAttachmentIndex, attachmentSize) {
		at := int(m.i32(offAttachmentIndex)) + i*attachmentSize
		a := Attachment{Name: m.name(at), Bone: int(m.i32(at + 8))}
		for k := range a.Local {
			a.Local[k] = m.f32(at + 12 + 4*k)
		}
		out.Attachments = append(out.Attachments, a)
	}

	if m.count(offHitboxSetCount, offHitboxSetIndex, 12) > 0 {
		set := int(m.i32(offHitboxSetIndex))
		n, index := int(m.i32(set+4)), int(m.i32(set+8))
		for i := range max(0, min(n, len(mdlData)/hitboxSize)) {
			at := set + index + i*hitboxSize
			out.Hitboxes = append(out.Hitboxes, Hitbox{
				Bone: int(m.i32(at)),
				Min:  [3]float32{m.f32(at + 8), m.f32(at + 12), m.f32(at + 16)},
				Max:  [3]float32{m.f32(at + 20), m.f32(at + 24), m.f32(at + 28)},
			})
		}
	}

	// The skin table maps a mesh's material to a texture per family.
	skinRefs := int(m.i32(offSkinRefs))
	families := h.NumSkinFamilies
	material := func(ref int) string {
		tex := ref
		if skin >= 0 && skin < families && ref >= 0 && ref < skinRefs {
			tex = int(m.i16(int(m.i32(offSkinIndex)) + 2*(skin*skinRefs+ref)))
		}
		if tex < 0 || tex >= len(h.Materials) {
			return ""
		}
		return h.Materials[tex]
	}

	verts, err := readVVD(vvdData)
	if err != nil {
		return nil, err
	}
	vtx, err := readVTX(vtxData)
	if err != nil {
		return nil, err
	}

	parts := map[string]*part{}
	var order []string
	triangles := 0
	for bp := range m.count(offNumBodyParts, offBodyPartIndex, bodyPartSize) {
		at := int(m.i32(offBodyPartIndex)) + bp*bodyPartSize
		name := m.name(at)
		numModels := int(m.i32(at + 4))
		sub := bodygroups[name]
		if sub < 0 || sub >= numModels || bp >= len(vtx) || sub >= len(vtx[bp]) {
			continue
		}
		model := at + int(m.i32(at+12)) + sub*modelSize
		numMeshes := int(m.i32(model + 72))
		meshIndex := int(m.i32(model + 76))
		vertexStart := int(m.i32(model+84)) / vvdVertexSize
		numEyeballs, eyeballIndex := int(m.i32(model+100)), int(m.i32(model+104))
		vtxMeshes := vtx[bp][sub]
		for mi := 0; mi < numMeshes && mi < len(vtxMeshes); mi++ {
			mesh := model + meshIndex + mi*meshSize
			matName := material(int(m.i32(mesh)))
			base := vertexStart + int(m.i32(mesh+12))
			key := matName
			var eye *Eyeball
			if m.i32(mesh+24) == materialTypeEyeball {
				if i := int(m.i32(mesh + 28)); i >= 0 && i < numEyeballs {
					eye = readEyeball(m, model+eyeballIndex+i*eyeballSize)
					key = fmt.Sprintf("%s|eye %d %d", matName, bp, i)
				}
			}
			p := parts[key]
			if p == nil {
				p = &part{Part: Part{Material: matName, Eyeball: eye}, local: map[int]uint32{}}
				parts[key] = p
				order = append(order, key)
			}
			tris := vtxMeshes[mi]
			triangles += len(tris) / 3
			if triangles > maxPreviewTriangles {
				return nil, fmt.Errorf("mdl: more than %d triangles", maxPreviewTriangles)
			}
			for _, orig := range tris {
				idx, err := p.vertex(verts, base+int(orig))
				if err != nil {
					return nil, err
				}
				p.Indices = append(p.Indices, idx)
			}
		}
		if m.err != nil {
			return nil, m.err
		}
	}
	if m.err != nil {
		return nil, m.err
	}
	for _, name := range order {
		p := parts[name]
		fixWinding(&p.Part)
		out.Parts = append(out.Parts, p.Part)
	}
	return out, nil
}

func readEyeball(m *buf, at int) *Eyeball {
	vec := func(off int) [3]float32 { return [3]float32{m.f32(at + off), m.f32(at + off + 4), m.f32(at + off + 8)} }
	return &Eyeball{
		Bone:      int(m.i32(at + 4)),
		Origin:    vec(8),
		ZOffset:   m.f32(at + 20),
		Radius:    m.f32(at + 24),
		Up:        vec(28),
		Front:     vec(40),
		IrisScale: m.f32(at + 60),
	}
}

// part collects one material's vertices, each VVD vertex once.
type part struct {
	Part
	local map[int]uint32 // VVD vertex index -> index in the part
}

func (p *part) vertex(verts []vvdVertex, global int) (uint32, error) {
	if i, ok := p.local[global]; ok {
		return i, nil
	}
	if global < 0 || global >= len(verts) {
		return 0, fmt.Errorf("mdl: vertex %d out of range (the .vvd has %d)", global, len(verts))
	}
	v := verts[global]
	i := uint32(len(p.Positions) / 3)
	p.Positions = append(p.Positions, v.pos[:]...)
	n := v.normal
	if l := float32(math.Sqrt(float64(n[0]*n[0] + n[1]*n[1] + n[2]*n[2]))); l > 0 {
		n = [3]float32{n[0] / l, n[1] / l, n[2] / l}
	}
	p.Normals = append(p.Normals, n[:]...)
	p.UVs = append(p.UVs, v.uv[:]...)
	p.Bones = append(p.Bones, v.bones[:]...)
	p.Weights = append(p.Weights, v.weights[:]...)
	p.local[global] = i
	return i, nil
}

// fixWinding reverses the triangles when most of them face away from their shading normals, so that
// front faces are counter-clockwise as WebGL expects. It samples up to about 500 triangles.
func fixWinding(p *Part) {
	pos, nrm, idx := p.Positions, p.Normals, p.Indices
	step := max(3, len(idx)/3/500*3)
	agree, disagree := 0, 0
	for t := 0; t+2 < len(idx); t += step {
		a, b, c := int(idx[t])*3, int(idx[t+1])*3, int(idx[t+2])*3
		e1 := [3]float32{pos[b] - pos[a], pos[b+1] - pos[a+1], pos[b+2] - pos[a+2]}
		e2 := [3]float32{pos[c] - pos[a], pos[c+1] - pos[a+1], pos[c+2] - pos[a+2]}
		g := [3]float32{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
		var dot float32
		for k := range 3 {
			dot += g[k] * (nrm[a+k] + nrm[b+k] + nrm[c+k])
		}
		if dot >= 0 {
			agree++
		} else {
			disagree++
		}
	}
	if disagree > agree {
		for t := 0; t+2 < len(idx); t += 3 {
			idx[t+1], idx[t+2] = idx[t+2], idx[t+1]
		}
	}
}

type vvdVertex struct {
	pos, normal [3]float32
	uv          [2]float32
	bones       [3]uint8
	weights     [3]float32
}

// readVVD returns the LOD 0 vertices, with the fixup table applied.
func readVVD(data []byte) ([]vvdVertex, error) {
	b := &buf{data: data}
	lod0 := int(b.i32(16))
	numFixups := int(b.i32(48))
	fixups := int(b.i32(52))
	start := int(b.i32(56))
	if b.err != nil {
		return nil, b.err
	}
	read := func(i int) vvdVertex {
		p := start + i*vvdVertexSize
		v := vvdVertex{
			pos:    [3]float32{b.f32(p + 16), b.f32(p + 20), b.f32(p + 24)},
			normal: [3]float32{b.f32(p + 28), b.f32(p + 32), b.f32(p + 36)},
			uv:     [2]float32{b.f32(p + 40), b.f32(p + 44)},
		}
		// mstudioboneweight_t: float weight[3], char bone[3], byte numbones.
		for k := range min(3, int(b.u8(p+15))) {
			v.bones[k] = b.u8(p + 12 + k)
			v.weights[k] = b.f32(p + 4*k)
		}
		return v
	}
	if lod0 < 0 || lod0 > len(data)/vvdVertexSize {
		return nil, fmt.Errorf("vvd: implausible vertex count %d", lod0)
	}
	verts := make([]vvdVertex, 0, lod0)
	if numFixups <= 0 {
		for i := range lod0 {
			verts = append(verts, read(i))
		}
	} else {
		for i := range numFixups {
			f := fixups + i*12
			lod, src, n := int(b.i32(f)), int(b.i32(f+4)), int(b.i32(f+8))
			if b.err != nil || n < 0 || len(verts)+n > lod0 {
				return nil, fmt.Errorf("vvd: bad fixup %d", i)
			}
			if lod >= 0 {
				for v := range n {
					verts = append(verts, read(src+v))
				}
			}
		}
	}
	if b.err != nil {
		return nil, fmt.Errorf("vvd: %w", b.err)
	}
	return verts, nil
}

// readVTX returns the LOD 0 triangles of every body part, submodel and mesh, as indexes into the mesh's
// vertices (origMeshVertID).
func readVTX(data []byte) ([][][][]uint16, error) {
	b := &buf{data: data}
	numBodyParts := int(b.i32(28))
	bodyPartOffset := int(b.i32(32))
	if b.err != nil {
		return nil, fmt.Errorf("vtx: %w", b.err)
	}
	// Strip groups and strips may carry the topology fields; use that layout only when the plain one
	// does not add up and it does.
	extra := !vtxLayoutValid(b, numBodyParts, bodyPartOffset, false) && vtxLayoutValid(b, numBodyParts, bodyPartOffset, true)
	b.err = nil
	sgSize, stripSize := vtxStripGroupSize, vtxStripSize
	if extra {
		sgSize, stripSize = sgSize+vtxExtraSize, stripSize+vtxExtraSize
	}

	var out [][][][]uint16
	for bp := range max(0, min(numBodyParts, len(data)/8)) {
		bpAt := bodyPartOffset + bp*8
		numModels, modelOffset := int(b.i32(bpAt)), int(b.i32(bpAt+4))
		var models [][][]uint16
		for mo := range max(0, min(numModels, len(data)/8)) {
			mAt := bpAt + modelOffset + mo*8
			lod := mAt + int(b.i32(mAt+4)) // LOD 0
			numMeshes, meshOffset := int(b.i32(lod)), int(b.i32(lod+4))
			var meshes [][]uint16
			for me := range max(0, min(numMeshes, len(data)/9)) {
				meAt := lod + meshOffset + me*9
				numGroups, groupOffset := int(b.i32(meAt)), int(b.i32(meAt+4))
				var tris []uint16
				for sg := range max(0, min(numGroups, len(data)/sgSize)) {
					sgAt := meAt + groupOffset + sg*sgSize
					vertAt := sgAt + int(b.i32(sgAt+4))
					idxAt := sgAt + int(b.i32(sgAt+12))
					numStrips, stripOffset := int(b.i32(sgAt+16)), int(b.i32(sgAt+20))
					orig := func(i uint16) uint16 { return b.u16(vertAt + int(i)*vtxVertexSize + 4) }
					index := func(i int) uint16 { return b.u16(idxAt + 2*i) }
					for s := range max(0, min(numStrips, len(data)/stripSize)) {
						stAt := sgAt + stripOffset + s*stripSize
						n, first := int(b.i32(stAt)), int(b.i32(stAt+4))
						flags := b.u8(stAt + 18)
						if b.err != nil || n < 0 || n > len(data) {
							return nil, fmt.Errorf("vtx: bad strip in body part %d", bp)
						}
						if flags&stripIsTriStrip != 0 {
							for i := 0; i+2 < n; i++ {
								x, y, z := index(first+i), index(first+i+1), index(first+i+2)
								if x == y || y == z || x == z {
									continue
								}
								if i&1 != 0 {
									y, z = z, y
								}
								tris = append(tris, orig(x), orig(y), orig(z))
							}
						} else {
							for i := 0; i+2 < n; i += 3 {
								tris = append(tris, orig(index(first+i)), orig(index(first+i+1)), orig(index(first+i+2)))
							}
						}
					}
				}
				meshes = append(meshes, tris)
			}
			models = append(models, meshes)
		}
		out = append(out, models)
	}
	if b.err != nil {
		return nil, fmt.Errorf("vtx: %w", b.err)
	}
	return out, nil
}

// vtxLayoutValid reports whether every strip group's strips add up to its indexes under one layout.
func vtxLayoutValid(b *buf, numBodyParts, bodyPartOffset int, extra bool) bool {
	sgSize, stripSize := vtxStripGroupSize, vtxStripSize
	if extra {
		sgSize, stripSize = sgSize+vtxExtraSize, stripSize+vtxExtraSize
	}
	b.err = nil
	checked := 0
	for bp := range max(0, min(numBodyParts, 1024)) {
		bpAt := bodyPartOffset + bp*8
		numModels, modelOffset := int(b.i32(bpAt)), int(b.i32(bpAt+4))
		for mo := range max(0, min(numModels, 1024)) {
			mAt := bpAt + modelOffset + mo*8
			lod := mAt + int(b.i32(mAt+4))
			numMeshes, meshOffset := int(b.i32(lod)), int(b.i32(lod+4))
			for me := range max(0, min(numMeshes, 1024)) {
				meAt := lod + meshOffset + me*9
				numGroups, groupOffset := int(b.i32(meAt)), int(b.i32(meAt+4))
				for sg := range max(0, min(numGroups, 1024)) {
					sgAt := meAt + groupOffset + sg*sgSize
					numIndices := int(b.i32(sgAt + 8))
					numStrips, stripOffset := int(b.i32(sgAt+16)), int(b.i32(sgAt+20))
					if numStrips <= 0 || numStrips > 100000 {
						return false
					}
					sum := 0
					for s := range numStrips {
						stAt := sgAt + stripOffset + s*stripSize
						n, first := int(b.i32(stAt)), int(b.i32(stAt+4))
						flags := b.u8(stAt + 18)
						if b.err != nil || n < 0 || first < 0 || first+n > numIndices || flags&(stripIsTriList|stripIsTriStrip) == 0 {
							return false
						}
						sum += n
						checked++
					}
					if sum != numIndices {
						return false
					}
				}
			}
		}
	}
	return b.err == nil && checked > 0
}

// buf reads little-endian values; a read out of range returns zero and records an error, so a parser can
// read a run of fields and check once.
type buf struct {
	data []byte
	err  error
}

func (b *buf) at(off, n int) []byte {
	if off < 0 || off > len(b.data)-n {
		if b.err == nil {
			b.err = fmt.Errorf("read of %d bytes at offset %d out of range (file is %d bytes)", n, off, len(b.data))
		}
		return nil
	}
	return b.data[off : off+n]
}

func (b *buf) i32(off int) int32 {
	if s := b.at(off, 4); s != nil {
		return int32(binary.LittleEndian.Uint32(s))
	}
	return 0
}

func (b *buf) f32(off int) float32 {
	if s := b.at(off, 4); s != nil {
		return math.Float32frombits(binary.LittleEndian.Uint32(s))
	}
	return 0
}

func (b *buf) i16(off int) int16 {
	return int16(b.u16(off))
}

func (b *buf) u16(off int) uint16 {
	if s := b.at(off, 2); s != nil {
		return binary.LittleEndian.Uint16(s)
	}
	return 0
}

func (b *buf) u8(off int) byte {
	if s := b.at(off, 1); s != nil {
		return s[0]
	}
	return 0
}

// count returns the length of a studiohdr_t array, or 0 (with the error recorded) when it does not fit.
func (b *buf) count(countOff, indexOff, size int) int {
	n, base := int(b.i32(countOff)), int(b.i32(indexOff))
	if n <= 0 {
		return 0
	}
	if base < 0 || base > len(b.data) || n > (len(b.data)-base)/size {
		if b.err == nil {
			b.err = fmt.Errorf("mdl: %d entries at offset %d out of range", n, base)
		}
		return 0
	}
	return n
}

// name reads the name of a struct whose first field is a sznameindex relative to the struct.
func (b *buf) name(at int) string {
	return b.str(at, 0)
}

// str reads a string whose offset, relative to the struct at base, is the int at base+field.
func (b *buf) str(base, field int) string {
	off := base + int(b.i32(base+field))
	if off < 0 || off >= len(b.data) {
		if b.err == nil {
			b.err = fmt.Errorf("mdl: name offset %d out of range", off)
		}
		return ""
	}
	s := b.data[off:]
	if i := strings.IndexByte(string(s[:min(len(s), 256)]), 0); i >= 0 {
		return string(s[:i])
	}
	return string(s[:min(len(s), 256)])
}
