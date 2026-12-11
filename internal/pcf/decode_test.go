package pcf

import (
	"bytes"
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

type testElement struct {
	typ, name string
	attrs     []testAttr
}

type testAttr struct {
	name  string
	typ   byte
	value []byte // encoded
}

func encodeTestPCF(elements []testElement) []byte {
	var strs []string
	index := map[string]uint16{}
	intern := func(s string) uint16 {
		if i, ok := index[s]; ok {
			return i
		}
		index[s] = uint16(len(strs))
		strs = append(strs, s)
		return index[s]
	}
	for _, e := range elements {
		intern(e.typ)
		for _, a := range e.attrs {
			intern(a.name)
		}
	}
	le := binary.LittleEndian
	b := []byte(headerPrefix + "1 -->\n\x00")
	b = le.AppendUint16(b, uint16(len(strs)))
	for _, s := range strs {
		b = append(append(b, s...), 0)
	}
	b = le.AppendUint32(b, uint32(len(elements)))
	for _, e := range elements {
		b = le.AppendUint16(b, index[e.typ])
		b = append(append(b, e.name...), 0)
		b = append(b, make([]byte, 16)...)
	}
	for _, e := range elements {
		b = le.AppendUint32(b, uint32(len(e.attrs)))
		for _, a := range e.attrs {
			b = le.AppendUint16(b, index[a.name])
			b = append(b, a.typ)
			b = append(b, a.value...)
		}
	}
	return b
}

func u32s(vs ...uint32) []byte {
	var b []byte
	for _, v := range vs {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

func f32s(fs ...float32) []byte {
	var b []byte
	for _, f := range fs {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(f))
	}
	return b
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func TestDecodeEveryType(t *testing.T) {
	null := uint32(0xffffffff)
	matrix := make([]float32, 16)
	for i := range matrix {
		matrix[i] = float32(i) / 2
	}
	data := encodeTestPCF([]testElement{
		{"DmElement", "root", []testAttr{{"particleSystemDefinitions", typeElementArray, u32s(1, 1)}}},
		{"DmeParticleSystemDefinition", "system", []testAttr{
			{"int", typeInt, u32s(uint32(0xfffffffe))},
			{"float", typeFloat, f32s(0.1)},
			{"bool", typeBool, []byte{1}},
			{"string", typeString, []byte("effects\\a.vmt\x00")},
			{"binary", typeBinary, cat(u32s(3), []byte{7, 8, 9})},
			{"object", typeObjectID, bytes.Repeat([]byte{0xab}, 16)},
			{"color", typeColor, []byte{1, 2, 3, 4}},
			{"vector2", typeVector2, f32s(1, 2)},
			{"vector3", typeVector3, f32s(1, 2, 3)},
			{"vector4", typeVector4, f32s(1, 2, 3, 4)},
			{"qangle", typeQAngle, f32s(90, 0, -90)},
			{"quaternion", typeQuaternion, f32s(0, 0, 0, 1)},
			{"matrix", typeMatrix, f32s(matrix...)},
			{"child", typeElement, u32s(2)},
			{"none", typeElement, u32s(null)},
			{"children", typeElementArray, u32s(2, 2, null)},
			{"ints", typeInt + arrayOffset, u32s(2, 5, 6)},
			{"strings", typeString + arrayOffset, cat(u32s(2), []byte("a\x00bc\x00"))},
			{"vectors", typeVector3 + arrayOffset, cat(u32s(1), f32s(4, 5, 6))},
			{"colors", typeColor + arrayOffset, cat(u32s(1), []byte{9, 8, 7, 6})},
			{"bool", typeBool, []byte{0}}, // repeated name: the last one wins
		}},
		{"DmeParticleChild", "child", nil},
	})
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	elements, err := f.Decode()
	if err != nil {
		t.Fatal(err)
	}
	if len(elements) != 3 || elements[1].Type != "DmeParticleSystemDefinition" || elements[1].Name != "system" {
		t.Fatalf("elements %+v", elements)
	}
	sys, child := elements[1], elements[2]
	want := map[string]any{
		"int":        int32(-2),
		"float":      float32(0.1),
		"bool":       false,
		"string":     `effects\a.vmt`,
		"binary":     []byte{7, 8, 9},
		"object":     ObjectID(bytes.Repeat([]byte{0xab}, 16)),
		"color":      Color{1, 2, 3, 4},
		"vector2":    []float32{1, 2},
		"vector3":    []float32{1, 2, 3},
		"vector4":    []float32{1, 2, 3, 4},
		"qangle":     []float32{90, 0, -90},
		"quaternion": []float32{0, 0, 0, 1},
		"matrix":     matrix,
		"child":      child,
		"none":       (*Element)(nil),
		"children":   []*Element{child, nil},
		"ints":       []any{int32(5), int32(6)},
		"strings":    []any{"a", "bc"},
		"vectors":    []any{[]float32{4, 5, 6}},
		"colors":     []any{Color{9, 8, 7, 6}},
	}
	for name, w := range want {
		got, ok := sys.Get(name)
		if !ok || !reflect.DeepEqual(got, w) {
			t.Errorf("%s = %#v, want %#v", name, got, w)
		}
	}
	if _, ok := sys.Get("missing"); ok {
		t.Error("Get found a missing attribute")
	}
	if roots, _ := elements[0].Get("particleSystemDefinitions"); !reflect.DeepEqual(roots, []*Element{sys}) {
		t.Errorf("root definitions = %v", roots)
	}

	out, err := f.Bytes()
	if err != nil || !bytes.Equal(out, data) {
		t.Fatalf("Bytes after Decode changed the file (err %v)", err)
	}
}

func TestDecodeTestdata(t *testing.T) {
	data := readTestdata(t)
	f := mustParse(t, data)
	elements, err := f.Decode()
	if err != nil {
		t.Fatal(err)
	}
	var sys *Element
	for _, e := range elements {
		if e.Type == systemType && e.Name == "particle_nemesis_blue" {
			sys = e
		}
	}
	if sys == nil {
		t.Fatal("particle_nemesis_blue not decoded")
	}
	if v, _ := sys.Get("material"); v != `effects\particle_nemesis_blue.vmt` {
		t.Errorf("material = %v", v)
	}
	if v, _ := sys.Get("max_particles"); v != int32(2) {
		t.Errorf("max_particles = %#v", v)
	}
	children, _ := sys.Get("children")
	list, _ := children.([]*Element)
	if len(list) != 1 {
		t.Fatalf("children = %#v", children)
	}
	if c, _ := list[0].Get("child"); c == nil || c.(*Element).Name != "particle_nemesis_burst_blue" {
		t.Errorf("child = %v", c)
	}
	if out, _ := f.Bytes(); !bytes.Equal(out, data) {
		t.Fatal("Decode changed the file")
	}
}
