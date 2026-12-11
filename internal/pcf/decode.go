package pcf

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Element is a decoded element: its type, name and attributes in file order.
type Element struct {
	Type  string
	Name  string
	Attrs []Attr
}

// Attr is one decoded attribute. Value holds, by attribute type:
//
//	element                      *Element, nil for a null reference
//	element array                []*Element, with nil for null entries
//	int, float, bool, string     int32, float32, bool, string
//	binary                       []byte
//	object id                    ObjectID
//	color                        Color
//	vector2/3/4, qangle,         []float32 with 2, 3, 4, 3, 4 or 16 values
//	quaternion, matrix
//	other arrays                 []any holding the scalar values above
type Attr struct {
	Name  string
	Value any
}

// Color is an RGBA color with 8-bit channels.
type Color [4]uint8

// ObjectID is a 16-byte object id value.
type ObjectID [16]byte

// Get returns the value of the attribute with this name, or nil and false. A repeated name
// returns the last one.
func (e *Element) Get(name string) (any, bool) {
	for i := len(e.Attrs) - 1; i >= 0; i-- {
		if e.Attrs[i].Name == name {
			return e.Attrs[i].Value, true
		}
	}
	return nil, false
}

// Decode returns every element in file order; element references point into the returned slice.
func (f *File) Decode() ([]*Element, error) {
	out := make([]*Element, len(f.elements))
	for i, e := range f.elements {
		out[i] = &Element{Type: f.strings[e.typ], Name: e.name}
	}
	ref := func(i int32) *Element {
		if i == nullElement {
			return nil
		}
		return out[i]
	}
	for i, e := range f.elements {
		attrs := make([]Attr, len(e.attrs))
		for j, a := range e.attrs {
			attrs[j].Name = f.strings[a.name]
			switch a.typ {
			case typeElement:
				attrs[j].Value = ref(a.refs[0])
			case typeElementArray:
				refs := make([]*Element, len(a.refs))
				for k, r := range a.refs {
					refs[k] = ref(r)
				}
				attrs[j].Value = refs
			default:
				r := &reader{data: a.raw}
				v, err := r.value(a.typ)
				if err == nil && r.remaining() != 0 {
					err = fmt.Errorf("%d bytes left over", r.remaining())
				}
				if err != nil {
					return nil, fmt.Errorf("pcf: element %d (%q) attribute %q: %w", i, e.name, attrs[j].Name, err)
				}
				attrs[j].Value = v
			}
		}
		out[i].Attrs = attrs
	}
	return out, nil
}

func (r *reader) value(typ byte) (any, error) {
	if typ > typeElementArray {
		n, err := r.i32()
		if err != nil {
			return nil, err
		}
		if n < 0 || int(n) > r.remaining() {
			return nil, fmt.Errorf("invalid array length %d", n)
		}
		items := make([]any, n)
		for i := range items {
			if items[i], err = r.value(typ - arrayOffset); err != nil {
				return nil, err
			}
		}
		return items, nil
	}
	switch typ {
	case typeString:
		return r.cstring()
	case typeBinary:
		n, err := r.i32()
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, fmt.Errorf("negative binary length %d", n)
		}
		return r.take(int(n))
	}
	size, ok := fixedSizes[typ]
	if !ok {
		return nil, fmt.Errorf("unknown value type %d", typ)
	}
	b, err := r.take(size)
	if err != nil {
		return nil, err
	}
	switch typ {
	case typeInt:
		return int32(binary.LittleEndian.Uint32(b)), nil
	case typeFloat:
		return math.Float32frombits(binary.LittleEndian.Uint32(b)), nil
	case typeBool:
		return b[0] != 0, nil
	case typeObjectID:
		return ObjectID(b), nil
	case typeColor:
		return Color(b), nil
	}
	// The vector, angle, quaternion and matrix types are runs of floats.
	floats := make([]float32, size/4)
	for i := range floats {
		floats[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return floats, nil
}
