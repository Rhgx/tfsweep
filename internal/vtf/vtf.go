// Package vtf decodes Valve Texture Format files (versions 7.0 to 7.5) into images.
package vtf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
)

// Image formats as numbered in the VTF header.
const (
	FormatRGBA8888        = 0
	FormatABGR8888        = 1
	FormatRGB888          = 2
	FormatBGR888          = 3
	FormatI8              = 5
	FormatIA88            = 6
	FormatA8              = 8
	FormatBGRA8888        = 12
	FormatDXT1            = 13
	FormatDXT3            = 14
	FormatDXT5            = 15
	FormatBGRX8888        = 16
	FormatDXT1OneBitAlpha = 20
)

// Texture flags: the texture clamps rather than repeats in that direction.
const (
	FlagClampS = 0x4
	FlagClampT = 0x8
)

const (
	flagEnvmap      = 0x4000
	resourceHighRes = 0x30 // tag "\x30\0\0": the high resolution image data
	resourceEntries = 80   // offset of the resource dictionary in 7.3+ headers
	maxDimension    = 1 << 14
)

type header struct {
	minor         uint32
	headerSize    uint32
	width, height int
	flags         uint32
	frames        int
	firstFrame    uint16
	format        int32
	mipmaps       int
	lowFormat     int32
	lowW, lowH    int
	depth         int
}

// Info is what the header says about the largest mipmap.
type Info struct {
	Width, Height int
	Frames        int
	Faces         int // 6 for a cube map, 1 otherwise (a sphere map face is not counted)
	Format        int32
	Flags         uint32 // TEXTUREFLAGS_* bits, such as FlagClampS
}

// Decode returns the largest mipmap of the first frame and face of a VTF file.
func Decode(data []byte) (image.Image, error) {
	l, err := readLayout(data, 1)
	if err != nil {
		return nil, err
	}
	return l.frame(data, 0)
}

// ReadInfo checks that every frame of the largest mipmap is present without decoding any pixels.
func ReadInfo(data []byte) (Info, error) {
	l, err := readLayout(data, -1)
	if err != nil {
		return Info{}, err
	}
	return Info{Width: l.h.width, Height: l.h.height, Frames: l.h.frames, Faces: min(faceCount(l.h), 6), Format: l.h.format, Flags: l.h.flags}, nil
}

// DecodeFace returns the largest mipmap of one face of the first frame. Cube map faces are in the
// file's order: right, left, back, front, up, down (+x, -x, +y, -y, +z, -z in Source axes).
func DecodeFace(data []byte, face int) (*image.NRGBA, error) {
	l, err := readLayout(data, 1)
	if err != nil {
		return nil, err
	}
	if face < 0 || face >= min(faceCount(l.h), 6) {
		return nil, fmt.Errorf("vtf: no face %d", face)
	}
	off := l.off + int64(face)*l.size*int64(l.h.depth) // each face holds every depth slice
	if off+l.size > int64(len(data)) {
		return nil, fmt.Errorf("vtf: face %d is past the end of the file", face)
	}
	return decodeImage(data[off:off+l.size], l.h.width, l.h.height, l.h.format)
}

// DecodeFrames returns every frame of the largest mipmap (first face, first depth slice).
func DecodeFrames(data []byte) ([]*image.NRGBA, error) {
	l, err := readLayout(data, -1)
	if err != nil {
		return nil, err
	}
	out := make([]*image.NRGBA, l.h.frames)
	for i := range out {
		if out[i], err = l.frame(data, i); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type layout struct {
	h      header
	off    int64 // first frame
	size   int64 // one image
	stride int64 // from one frame to the next: every face and depth slice
}

// readLayout checks that the first frames (all of them when frames < 0) are inside the data.
func readLayout(data []byte, frames int) (layout, error) {
	h, err := readHeader(data)
	if err != nil {
		return layout{}, err
	}
	fs, ok := formatSize(h.format)
	if !ok {
		return layout{}, fmt.Errorf("vtf: unsupported image format %d", h.format)
	}

	start, err := imageDataOffset(data, h)
	if err != nil {
		return layout{}, err
	}

	// Mipmaps are stored smallest first; the largest (level 0) is last. Skip every smaller level.
	// Within a level the order is frames, then faces, then depth slices.
	faces := faceCount(h)
	off := int64(start)
	for level := h.mipmaps - 1; level >= 1; level-- {
		w, ht, d := mipSize(h.width, level), mipSize(h.height, level), mipSize(h.depth, level)
		off += fs.size(w, ht) * int64(h.frames) * int64(faces) * int64(d)
	}
	size := fs.size(h.width, h.height)
	l := layout{h: h, off: off, size: size, stride: size * int64(faces) * int64(h.depth)}
	if frames < 0 {
		frames = h.frames
	}
	need := int64(frames-1)*l.stride + size
	if off < 0 || off+need > int64(len(data)) {
		return layout{}, fmt.Errorf("vtf: image data for %dx%d format %d needs %d bytes at %d, file has %d",
			h.width, h.height, h.format, need, off, len(data))
	}
	return l, nil
}

func (l layout) frame(data []byte, i int) (*image.NRGBA, error) {
	off := l.off + int64(i)*l.stride
	return decodeImage(data[off:off+l.size], l.h.width, l.h.height, l.h.format)
}

func readHeader(data []byte) (header, error) {
	var h header
	if len(data) < 64 {
		return h, errors.New("vtf: file too short for a header")
	}
	if string(data[0:4]) != "VTF\x00" {
		return h, errors.New("vtf: missing VTF signature")
	}
	le := binary.LittleEndian
	major, minor := le.Uint32(data[4:]), le.Uint32(data[8:])
	if major != 7 || minor > 5 {
		return h, fmt.Errorf("vtf: unsupported version %d.%d", major, minor)
	}
	h.minor = minor
	h.headerSize = le.Uint32(data[12:])
	h.width = int(le.Uint16(data[16:]))
	h.height = int(le.Uint16(data[18:]))
	h.flags = le.Uint32(data[20:])
	h.frames = int(le.Uint16(data[24:]))
	h.firstFrame = le.Uint16(data[26:])
	h.format = int32(le.Uint32(data[52:]))
	h.mipmaps = int(data[56])
	h.lowFormat = int32(le.Uint32(data[57:]))
	h.lowW = int(data[61])
	h.lowH = int(data[62])
	h.depth = 1
	if minor >= 2 {
		if len(data) < 65 {
			return h, errors.New("vtf: file too short for a 7.2 header")
		}
		if d := int(le.Uint16(data[63:])); d > 1 {
			h.depth = d
		}
	}
	if h.width == 0 || h.height == 0 || h.width > maxDimension || h.height > maxDimension {
		return h, fmt.Errorf("vtf: invalid size %dx%d", h.width, h.height)
	}
	if h.frames == 0 {
		h.frames = 1
	}
	if h.mipmaps == 0 {
		h.mipmaps = 1
	}
	return h, nil
}

func imageDataOffset(data []byte, h header) (int, error) {
	if h.minor >= 3 {
		if len(data) < resourceEntries {
			return 0, errors.New("vtf: file too short for a 7.3 header")
		}
		n := int(binary.LittleEndian.Uint32(data[68:]))
		for i := range n {
			p := resourceEntries + i*8
			if p+8 > len(data) {
				return 0, errors.New("vtf: resource dictionary runs past the end of the file")
			}
			tag := data[p : p+3]
			if tag[0] == resourceHighRes && tag[1] == 0 && tag[2] == 0 {
				return int(binary.LittleEndian.Uint32(data[p+4:])), nil
			}
		}
		return 0, errors.New("vtf: no high resolution image resource")
	}

	// Before 7.3 the low resolution thumbnail (always DXT1) follows the header, then the image data.
	off := int(h.headerSize)
	if h.lowFormat >= 0 && h.lowW > 0 && h.lowH > 0 {
		off += int(blockFormat{block: 8}.size(h.lowW, h.lowH))
	}
	return off, nil
}

// Environment maps have 6 faces, plus a sphere map face in files before 7.5 whose first frame is not
// 0xffff.
func faceCount(h header) int {
	if h.flags&flagEnvmap == 0 {
		return 1
	}
	if h.minor < 5 && h.firstFrame != 0xffff {
		return 7
	}
	return 6
}

func mipSize(n, level int) int {
	return max(1, n>>level)
}

type sizer interface {
	size(w, h int) int64
}

type pixelFormat struct{ bytes int }

func (f pixelFormat) size(w, h int) int64 { return int64(w) * int64(h) * int64(f.bytes) }

type blockFormat struct{ block int }

func (f blockFormat) size(w, h int) int64 {
	return int64(max(1, (w+3)/4)) * int64(max(1, (h+3)/4)) * int64(f.block)
}

func formatSize(format int32) (sizer, bool) {
	switch format {
	case FormatRGBA8888, FormatABGR8888, FormatBGRA8888, FormatBGRX8888:
		return pixelFormat{4}, true
	case FormatRGB888, FormatBGR888:
		return pixelFormat{3}, true
	case FormatIA88:
		return pixelFormat{2}, true
	case FormatI8, FormatA8:
		return pixelFormat{1}, true
	case FormatDXT1, FormatDXT1OneBitAlpha:
		return blockFormat{8}, true
	case FormatDXT3, FormatDXT5:
		return blockFormat{16}, true
	}
	return nil, false
}

func decodeImage(src []byte, w, h int, format int32) (*image.NRGBA, error) {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	switch format {
	case FormatDXT1:
		decodeBlocks(img, src, 8, func(b []byte, out *[16]color.NRGBA) { dxtColor(b, out, false, false) })
	case FormatDXT1OneBitAlpha:
		decodeBlocks(img, src, 8, func(b []byte, out *[16]color.NRGBA) { dxtColor(b, out, true, false) })
	case FormatDXT3:
		decodeBlocks(img, src, 16, dxt3Block)
	case FormatDXT5:
		decodeBlocks(img, src, 16, dxt5Block)
	default:
		decodePixels(img, src, format)
	}
	return img, nil
}

// Channel order in a format's name is byte order in the file.
func decodePixels(img *image.NRGBA, src []byte, format int32) {
	n := img.Rect.Dx() * img.Rect.Dy()
	pix := img.Pix
	for i := range n {
		var r, g, b, a byte
		switch format {
		case FormatRGBA8888:
			s := src[i*4:]
			r, g, b, a = s[0], s[1], s[2], s[3]
		case FormatABGR8888:
			s := src[i*4:]
			a, b, g, r = s[0], s[1], s[2], s[3]
		case FormatBGRA8888:
			s := src[i*4:]
			b, g, r, a = s[0], s[1], s[2], s[3]
		case FormatBGRX8888:
			s := src[i*4:]
			b, g, r, a = s[0], s[1], s[2], 255
		case FormatRGB888:
			s := src[i*3:]
			r, g, b, a = s[0], s[1], s[2], 255
		case FormatBGR888:
			s := src[i*3:]
			b, g, r, a = s[0], s[1], s[2], 255
		case FormatI8:
			r, g, b, a = src[i], src[i], src[i], 255
		case FormatIA88:
			r, g, b, a = src[i*2], src[i*2], src[i*2], src[i*2+1]
		case FormatA8:
			r, g, b, a = 0, 0, 0, src[i]
		}
		p := pix[i*4 : i*4+4]
		p[0], p[1], p[2], p[3] = r, g, b, a
	}
}

func decodeBlocks(img *image.NRGBA, src []byte, blockSize int, decode func([]byte, *[16]color.NRGBA)) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	bw, bh := max(1, (w+3)/4), max(1, (h+3)/4)
	var block [16]color.NRGBA
	for by := range bh {
		for bx := range bw {
			off := (by*bw + bx) * blockSize
			decode(src[off:off+blockSize], &block)
			for py := range 4 {
				y := by*4 + py
				if y >= h {
					break
				}
				for px := range 4 {
					x := bx*4 + px
					if x >= w {
						break
					}
					img.SetNRGBA(x, y, block[py*4+px])
				}
			}
		}
	}
}

// dxtColor decodes an 8-byte DXT color block. In three-color mode (color0 <= color1) index 3 is black,
// transparent only when oneBitAlpha is set. forceFour selects four-color mode, which DXT3 and DXT5 use.
func dxtColor(b []byte, out *[16]color.NRGBA, oneBitAlpha, forceFour bool) {
	c0 := binary.LittleEndian.Uint16(b[0:])
	c1 := binary.LittleEndian.Uint16(b[2:])
	r0, g0, b0 := rgb565(c0)
	r1, g1, b1 := rgb565(c1)

	var palette [4]color.NRGBA
	palette[0] = color.NRGBA{r0, g0, b0, 255}
	palette[1] = color.NRGBA{r1, g1, b1, 255}
	if forceFour || c0 > c1 {
		palette[2] = color.NRGBA{mix(r0, r1, 2, 1), mix(g0, g1, 2, 1), mix(b0, b1, 2, 1), 255}
		palette[3] = color.NRGBA{mix(r0, r1, 1, 2), mix(g0, g1, 1, 2), mix(b0, b1, 1, 2), 255}
	} else {
		palette[2] = color.NRGBA{mix(r0, r1, 1, 1), mix(g0, g1, 1, 1), mix(b0, b1, 1, 1), 255}
		palette[3] = color.NRGBA{0, 0, 0, 255}
		if oneBitAlpha {
			palette[3].A = 0
		}
	}

	indices := binary.LittleEndian.Uint32(b[4:])
	for i := range 16 {
		out[i] = palette[(indices>>(2*i))&3]
	}
}

func dxt3Block(b []byte, out *[16]color.NRGBA) {
	dxtColor(b[8:], out, false, true)
	alpha := binary.LittleEndian.Uint64(b[0:])
	for i := range 16 {
		a := byte((alpha >> (4 * i)) & 0xf)
		out[i].A = a<<4 | a
	}
}

func dxt5Block(b []byte, out *[16]color.NRGBA) {
	dxtColor(b[8:], out, false, true)
	a0, a1 := int(b[0]), int(b[1])
	var palette [8]byte
	palette[0], palette[1] = byte(a0), byte(a1)
	if a0 > a1 {
		for i := 1; i <= 6; i++ {
			palette[i+1] = byte(((7-i)*a0 + i*a1) / 7)
		}
	} else {
		for i := 1; i <= 4; i++ {
			palette[i+1] = byte(((5-i)*a0 + i*a1) / 5)
		}
		palette[6], palette[7] = 0, 255
	}
	// 48 bits of 3-bit indices, little endian.
	var bits uint64
	for i := range 6 {
		bits |= uint64(b[2+i]) << (8 * i)
	}
	for i := range 16 {
		out[i].A = palette[(bits>>(3*i))&7]
	}
}

func rgb565(c uint16) (r, g, b byte) {
	r5, g6, b5 := byte(c>>11&31), byte(c>>5&63), byte(c&31)
	return r5<<3 | r5>>2, g6<<2 | g6>>4, b5<<3 | b5>>2
}

func mix(a, b byte, wa, wb int) byte {
	return byte((wa*int(a) + wb*int(b)) / (wa + wb))
}
