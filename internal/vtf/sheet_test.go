package vtf

import (
	"bytes"
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

func TestDecodeFramesAndInfo(t *testing.T) {
	// 2x1 RGBA, two mip levels, three frames. buildVTF fills frames after the first with 0xAB.
	large := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	small := bytes.Repeat([]byte{0xEE}, 4)
	for _, minor := range []uint32{1, 4} {
		data := buildVTF(vtfSpec{minor: minor, format: FormatRGBA8888, w: 2, h: 1, mips: [][]byte{large, small}, frames: 3, thumb: true})
		info, err := ReadInfo(data)
		if err != nil {
			t.Fatal(err)
		}
		if info != (Info{Width: 2, Height: 1, Frames: 3, Faces: 1, Format: FormatRGBA8888}) {
			t.Errorf("7.%d: info %+v", minor, info)
		}
		if img, err := DecodeFace(data, 0); err != nil || !bytes.Equal(img.Pix, large) {
			t.Errorf("7.%d: face 0: %v, %v", minor, img, err)
		}
		if _, err := DecodeFace(data, 1); err == nil {
			t.Errorf("7.%d: face 1 of a flat texture decoded", minor)
		}
		frames, err := DecodeFrames(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) != 3 || !bytes.Equal(frames[0].Pix, large) || !bytes.Equal(frames[2].Pix, bytes.Repeat([]byte{0xAB}, 8)) {
			t.Errorf("7.%d: frames %v", minor, frames)
		}

		cut := data[:len(data)-1]
		if _, err := ReadInfo(cut); err == nil {
			t.Errorf("7.%d: ReadInfo accepted a truncated last frame", minor)
		}
		if _, err := DecodeFrames(cut); err == nil {
			t.Errorf("7.%d: DecodeFrames accepted a truncated last frame", minor)
		}
		if _, err := Decode(cut); err != nil {
			t.Errorf("7.%d: Decode: %v", minor, err)
		}
	}
	if _, err := ReadInfo(buildVTF(vtfSpec{minor: 4, format: 24, w: 1, h: 1, mips: [][]byte{make([]byte, 8)}})); err == nil {
		t.Error("ReadInfo accepted an unsupported format")
	}
}

func sheetVTF(minor uint32, sheet []byte) []byte {
	le := binary.LittleEndian
	hdr := make([]byte, 88)
	copy(hdr, "VTF\x00")
	le.PutUint32(hdr[4:], 7)
	le.PutUint32(hdr[8:], minor)
	le.PutUint32(hdr[12:], 88)
	le.PutUint16(hdr[16:], 4)
	le.PutUint16(hdr[18:], 4)
	le.PutUint16(hdr[24:], 1)
	hdr[56] = 1
	le.PutUint32(hdr[68:], 1)
	hdr[80] = resourceSheet
	le.PutUint32(hdr[84:], 88)
	return append(append(hdr, le.AppendUint32(nil, uint32(len(sheet)))...), sheet...)
}

func sheetData(version int32, seqs ...[]float32) []byte {
	le := binary.LittleEndian
	b := le.AppendUint32(nil, uint32(version))
	b = le.AppendUint32(b, uint32(len(seqs)))
	for i, s := range seqs {
		b = le.AppendUint32(b, uint32(i))
		b = le.AppendUint32(b, uint32(i%2)) // odd sequences clamp
		per := 5
		if version == 1 {
			per = 17
		}
		b = le.AppendUint32(b, uint32(len(s)/per))
		b = le.AppendUint32(b, math.Float32bits(1))
		for _, f := range s {
			b = le.AppendUint32(b, math.Float32bits(f))
		}
	}
	return b
}

func TestReadSheet(t *testing.T) {
	v0 := sheetData(0,
		[]float32{0.1, 0, 0, 0.5, 0.5, 0.1, 0.5, 0, 1, 0.5},
		[]float32{0.2, 0, 0.5, 1, 1},
	)
	got := ReadSheet(sheetVTF(4, v0))
	want := &Sheet{Sequences: []SheetSequence{
		{Clamp: false, Frames: []SheetFrame{{0.1, [4]float32{0, 0, 0.5, 0.5}}, {0.1, [4]float32{0.5, 0, 1, 0.5}}}},
		{Clamp: true, Frames: []SheetFrame{{0.2, [4]float32{0, 0.5, 1, 1}}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("version 0: %+v", got)
	}

	frame := []float32{0.3, 0, 0, 0.25, 0.25}
	for range 3 {
		frame = append(frame, 0.9, 0.9, 1, 1)
	}
	v1 := sheetData(1, frame)
	got = ReadSheet(sheetVTF(5, v1))
	if got == nil || len(got.Sequences) != 1 || got.Sequences[0].Frames[0] != (SheetFrame{0.3, [4]float32{0, 0, 0.25, 0.25}}) {
		t.Errorf("version 1: %+v", got)
	}

	for name, data := range map[string][]byte{
		"no sheet in 7.2":       sheetVTF(2, v0),
		"coordinate above 1":    sheetVTF(4, sheetData(0, []float32{0.1, 0, 0, 1.5, 1})),
		"no sequences":          sheetVTF(4, sheetData(0)),
		"unknown version":       sheetVTF(4, sheetData(2, []float32{0.1, 0, 0, 1, 1})),
		"truncated":             sheetVTF(4, v0[:len(v0)-2]),
		"truncated version 1":   sheetVTF(4, v1[:len(v1)-4]),
		"infinite display time": sheetVTF(4, sheetData(0, []float32{float32(math.Inf(1)), 0, 0, 1, 1})),
		"plain texture":         buildVTF(vtfSpec{minor: 4, format: FormatRGBA8888, w: 1, h: 1, mips: [][]byte{make([]byte, 4)}}),
	} {
		if s := ReadSheet(data); s != nil {
			t.Errorf("%s: %+v", name, s)
		}
	}
}
