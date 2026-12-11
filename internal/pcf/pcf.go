// Package pcf reads and writes TF2 particle files: binary DMX, encoding version 2, format "pcf".
//
// The layout of a version 2 binary DMX file:
//
//	header      null-terminated text, "<!-- dmx encoding binary 2 format pcf 1 -->\n\0"
//	strings     uint16 count, then that many null-terminated strings
//	elements    int32 count, then per element: uint16 type (string index),
//	            null-terminated name, 16-byte GUID
//	attributes  per element, in element order: int32 count, then per attribute:
//	            uint16 name (string index), uint8 type, value
//
// Attribute names and element types index the string table; string values are written
// inline. The parsed form keeps the original string table, element order, attribute order
// and the encoded bytes of every value, so an unmodified file is written back byte for byte.
// Trailing space padding after the data, present in some game files, is kept as well.
package pcf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// headerPrefix is the only encoding supported: binary 1 has no string table, and binary 3 and
// later store string values as table indices.
const headerPrefix = "<!-- dmx encoding binary 2 format pcf "

// Attribute value types, as in the Source datamodel.
const (
	typeElement      = 1
	typeInt          = 2
	typeFloat        = 3
	typeBool         = 4
	typeString       = 5
	typeBinary       = 6
	typeObjectID     = 7
	typeColor        = 8
	typeVector2      = 9
	typeVector3      = 10
	typeVector4      = 11
	typeQAngle       = 12
	typeQuaternion   = 13
	typeMatrix       = 14
	typeElementArray = 15
	typeLastArray    = 28
	arrayOffset      = typeElementArray - typeElement
)

var fixedSizes = map[byte]int{
	typeInt:        4,
	typeFloat:      4,
	typeBool:       1,
	typeObjectID:   16,
	typeColor:      4,
	typeVector2:    8,
	typeVector3:    12,
	typeVector4:    16,
	typeQAngle:     12,
	typeQuaternion: 16,
	typeMatrix:     64,
}

const nullElement = -1

// File is a parsed binary DMX particle file.
type File struct {
	header   []byte // header text including its terminating null byte
	strings  []string
	elements []*element
	padding  []byte // spaces after the last element, written back unchanged
}

type element struct {
	typ   uint16 // string table index of the element type
	name  string
	guid  [16]byte
	attrs []*attribute
}

// attribute keeps element references decoded (Subset renumbers them) and every other
// value as its encoded bytes, which re-encode unchanged.
type attribute struct {
	name uint16 // string table index
	typ  byte
	refs []int32 // typeElement (one entry) and typeElementArray
	raw  []byte  // encoded value for all other types
}

// Parse reads a binary DMX version 2 particle file. The input is copied.
func Parse(data []byte) (*File, error) {
	data = bytes.Clone(data)
	headerEnd := bytes.IndexByte(data, 0)
	if headerEnd < 0 {
		return nil, errors.New("pcf: header is not null-terminated")
	}
	if !bytes.HasPrefix(data, []byte(headerPrefix)) {
		return nil, fmt.Errorf("pcf: unsupported header %q", truncate(data[:headerEnd], 80))
	}
	f := &File{header: data[:headerEnd+1]}
	r := &reader{data: data, off: headerEnd + 1}

	stringCount, err := r.u16()
	if err != nil {
		return nil, fmt.Errorf("pcf: string table: %w", err)
	}
	f.strings = make([]string, stringCount)
	for i := range f.strings {
		if f.strings[i], err = r.cstring(); err != nil {
			return nil, fmt.Errorf("pcf: string %d: %w", i, err)
		}
	}

	elementCount, err := r.i32()
	if err != nil {
		return nil, fmt.Errorf("pcf: element count: %w", err)
	}
	// Every element needs at least 2+1+16 bytes, which bounds the count before allocating.
	if elementCount < 0 || int64(elementCount)*19 > int64(r.remaining()) {
		return nil, fmt.Errorf("pcf: invalid element count %d", elementCount)
	}
	f.elements = make([]*element, elementCount)
	for i := range f.elements {
		e, err := f.readElementHeader(r)
		if err != nil {
			return nil, fmt.Errorf("pcf: element %d: %w", i, err)
		}
		f.elements[i] = e
	}
	for i, e := range f.elements {
		if err := f.readAttributes(r, e); err != nil {
			return nil, fmt.Errorf("pcf: element %d (%q) attributes: %w", i, e.name, err)
		}
	}
	// Some game files end in spaces after the last element; they are kept so the file round
	// trips exactly. Anything else after the data is corruption.
	f.padding = r.data[r.off:]
	if len(bytes.Trim(f.padding, " ")) != 0 {
		return nil, fmt.Errorf("pcf: %d unexpected bytes after the last element", r.remaining())
	}
	return f, nil
}

func (f *File) readElementHeader(r *reader) (*element, error) {
	typ, err := f.readStringIndex(r)
	if err != nil {
		return nil, fmt.Errorf("type: %w", err)
	}
	name, err := r.cstring()
	if err != nil {
		return nil, fmt.Errorf("name: %w", err)
	}
	guid, err := r.take(16)
	if err != nil {
		return nil, fmt.Errorf("guid: %w", err)
	}
	e := &element{typ: typ, name: name}
	copy(e.guid[:], guid)
	return e, nil
}

func (f *File) readAttributes(r *reader, e *element) error {
	count, err := r.i32()
	if err != nil {
		return fmt.Errorf("count: %w", err)
	}
	// Every attribute needs at least 2+1+1 bytes.
	if count < 0 || int64(count)*4 > int64(r.remaining()) {
		return fmt.Errorf("invalid attribute count %d", count)
	}
	e.attrs = make([]*attribute, count)
	for i := range e.attrs {
		a, err := f.readAttribute(r)
		if err != nil {
			return fmt.Errorf("attribute %d: %w", i, err)
		}
		e.attrs[i] = a
	}
	return nil
}

func (f *File) readAttribute(r *reader) (*attribute, error) {
	name, err := f.readStringIndex(r)
	if err != nil {
		return nil, fmt.Errorf("name: %w", err)
	}
	typ, err := r.u8()
	if err != nil {
		return nil, fmt.Errorf("type: %w", err)
	}
	a := &attribute{name: name, typ: typ}
	switch {
	case typ == typeElement:
		a.refs, err = f.readRefs(r, 1)
	case typ == typeElementArray:
		var n int32
		if n, err = r.i32(); err == nil {
			a.refs, err = f.readRefs(r, n)
		}
	case typ >= typeElement && typ <= typeLastArray:
		start := r.off
		if err = r.skipValue(typ); err == nil {
			a.raw = r.data[start:r.off]
		}
	default:
		err = fmt.Errorf("unknown value type %d", typ)
	}
	if err != nil {
		return nil, fmt.Errorf("%q (type %d): %w", f.strings[name], typ, err)
	}
	return a, nil
}

// readRefs reads n element indices, each in range or null. Index -2 (an external element by
// GUID) is rejected: it never appears in the game's particle files.
func (f *File) readRefs(r *reader, n int32) ([]int32, error) {
	if n < 0 || int64(n)*4 > int64(r.remaining()) {
		return nil, fmt.Errorf("invalid element array length %d", n)
	}
	refs := make([]int32, n)
	for i := range refs {
		v, err := r.i32()
		if err != nil {
			return nil, err
		}
		if v != nullElement && (v < 0 || int(v) >= len(f.elements)) {
			return nil, fmt.Errorf("element index %d out of range (%d elements)", v, len(f.elements))
		}
		refs[i] = v
	}
	return refs, nil
}

func (f *File) readStringIndex(r *reader) (uint16, error) {
	i, err := r.u16()
	if err != nil {
		return 0, err
	}
	if int(i) >= len(f.strings) {
		return 0, fmt.Errorf("string index %d out of range (%d strings)", i, len(f.strings))
	}
	return i, nil
}

// Bytes encodes the file. An unmodified parsed file encodes to its original input.
func (f *File) Bytes() ([]byte, error) {
	if len(f.strings) > math.MaxUint16 {
		return nil, fmt.Errorf("pcf: %d strings exceed the format limit of %d", len(f.strings), math.MaxUint16)
	}
	var b bytes.Buffer
	b.Write(f.header)
	b.Write(binary.LittleEndian.AppendUint16(nil, uint16(len(f.strings))))
	for _, s := range f.strings {
		if err := writeCString(&b, s); err != nil {
			return nil, fmt.Errorf("pcf: string table: %w", err)
		}
	}
	b.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(f.elements))))
	for _, e := range f.elements {
		b.Write(binary.LittleEndian.AppendUint16(nil, e.typ))
		if err := writeCString(&b, e.name); err != nil {
			return nil, fmt.Errorf("pcf: element name: %w", err)
		}
		b.Write(e.guid[:])
	}
	for _, e := range f.elements {
		b.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(e.attrs))))
		for _, a := range e.attrs {
			b.Write(binary.LittleEndian.AppendUint16(nil, a.name))
			b.WriteByte(a.typ)
			switch a.typ {
			case typeElement:
				b.Write(binary.LittleEndian.AppendUint32(nil, uint32(a.refs[0])))
			case typeElementArray:
				b.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(a.refs))))
				for _, ref := range a.refs {
					b.Write(binary.LittleEndian.AppendUint32(nil, uint32(ref)))
				}
			default:
				b.Write(a.raw)
			}
		}
	}
	b.Write(f.padding)
	return b.Bytes(), nil
}

func writeCString(b *bytes.Buffer, s string) error {
	if bytes.IndexByte([]byte(s), 0) >= 0 {
		return fmt.Errorf("%q contains a null byte", s)
	}
	b.WriteString(s)
	b.WriteByte(0)
	return nil
}

type reader struct {
	data []byte
	off  int
}

var errTruncated = errors.New("unexpected end of data")

func (r *reader) remaining() int { return len(r.data) - r.off }

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, errTruncated
	}
	b := r.data[r.off : r.off+n]
	r.off += n
	return b, nil
}

func (r *reader) u8() (byte, error) {
	b, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *reader) u16() (uint16, error) {
	b, err := r.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b), nil
}

func (r *reader) i32() (int32, error) {
	b, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32(b)), nil
}

func (r *reader) cstring() (string, error) {
	end := bytes.IndexByte(r.data[r.off:], 0)
	if end < 0 {
		return "", errTruncated
	}
	s := string(r.data[r.off : r.off+end])
	r.off += end + 1
	return s, nil
}

func (r *reader) skipCString() error {
	_, err := r.cstring()
	return err
}

func (r *reader) skipBinary() error {
	n, err := r.i32()
	if err != nil {
		return err
	}
	if n < 0 {
		return fmt.Errorf("negative binary length %d", n)
	}
	_, err = r.take(int(n))
	return err
}

func (r *reader) skipValue(typ byte) error {
	if typ > typeElementArray {
		return r.skipArray(typ - arrayOffset)
	}
	switch typ {
	case typeString:
		return r.skipCString()
	case typeBinary:
		return r.skipBinary()
	}
	_, err := r.take(fixedSizes[typ])
	return err
}

func (r *reader) skipArray(itemType byte) error {
	n, err := r.i32()
	if err != nil {
		return err
	}
	if n < 0 {
		return fmt.Errorf("negative array length %d", n)
	}
	if size, ok := fixedSizes[itemType]; ok {
		if int64(n)*int64(size) > int64(r.remaining()) {
			return errTruncated
		}
		_, err := r.take(int(n) * size)
		return err
	}
	for range n {
		if err := r.skipValue(itemType); err != nil {
			return err
		}
	}
	return nil
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}
