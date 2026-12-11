package vtf

import (
	"encoding/binary"
	"math"
)

// resourceSheet is the tag "\x10\0\0": the sprite sheet of an animated particle texture.
const resourceSheet = 0x10

// Sheet is the sprite sheet resource of a VTF 7.3+ file.
type Sheet struct {
	Sequences []SheetSequence
}

// SheetSequence is one animation. Clamp holds the last frame instead of looping.
type SheetSequence struct {
	Clamp  bool
	Frames []SheetFrame
}

// SheetFrame is one frame: how long it shows and its texture rectangle [u0, v0, u1, v1].
type SheetFrame struct {
	DisplayTime float32
	UV          [4]float32
}

// ReadSheet returns the sprite sheet of a VTF file, or nil when there is none or it does not look like
// one (1 to 64 sequences, at most 4096 frames each, finite times, and coordinates in [0, 1]).
func ReadSheet(data []byte) *Sheet {
	h, err := readHeader(data)
	if err != nil || h.minor < 3 || len(data) < resourceEntries {
		return nil
	}
	le := binary.LittleEndian
	n := int(le.Uint32(data[68:]))
	for i := range n {
		p := resourceEntries + i*8
		if p+8 > len(data) {
			return nil
		}
		if data[p] == resourceSheet && data[p+1] == 0 && data[p+2] == 0 {
			// The resource data starts with its size; the sheet follows.
			return parseSheet(data, int64(le.Uint32(data[p+4:]))+4)
		}
	}
	return nil
}

func parseSheet(data []byte, off int64) *Sheet {
	ok := true
	i32 := func() int32 {
		if off < 0 || off+4 > int64(len(data)) {
			ok = false
			return 0
		}
		v := int32(binary.LittleEndian.Uint32(data[off:]))
		off += 4
		return v
	}
	f32 := func() float32 { return math.Float32frombits(uint32(i32())) }
	finite := func(f float32) bool { return !math.IsNaN(float64(f)) && !math.IsInf(float64(f), 0) }

	version, count := i32(), i32()
	if !ok || count < 1 || count > 64 || (version != 0 && version != 1) {
		return nil
	}
	s := &Sheet{Sequences: make([]SheetSequence, count)}
	for i := range s.Sequences {
		i32() // sequence number
		clamp, frames, total := i32(), i32(), f32()
		if !ok || frames < 0 || frames > 4096 || !finite(total) {
			return nil
		}
		seq := SheetSequence{Clamp: clamp != 0, Frames: make([]SheetFrame, frames)}
		for j := range seq.Frames {
			fr := SheetFrame{DisplayTime: f32()}
			for k := range fr.UV {
				fr.UV[k] = f32()
			}
			// Version 1 stores four rectangles per frame, for multi-image sprites; the engine uses the first.
			if version == 1 {
				off += 48
			}
			if !ok || !finite(fr.DisplayTime) {
				return nil
			}
			for _, c := range fr.UV {
				if !finite(c) || c < 0 || c > 1 {
					return nil
				}
			}
			seq.Frames[j] = fr
		}
		s.Sequences[i] = seq
	}
	if off > int64(len(data)) {
		return nil
	}
	return s
}
