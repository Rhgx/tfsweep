package vmt

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
)

// readVMTs is a minimal VPK reader so this package does not depend on internal/vpk. It returns every
// .vmt whose text contains filter (compared lowercase), keyed by game path.
func readVMTs(dirPath, filter string) (map[string][]byte, error) {
	dir, err := os.ReadFile(dirPath)
	if err != nil {
		return nil, err
	}
	if len(dir) < 12 || binary.LittleEndian.Uint32(dir) != 0x55aa1234 {
		return nil, fmt.Errorf("%s: not a VPK", dirPath)
	}
	version := binary.LittleEndian.Uint32(dir[4:])
	treeSize := int(binary.LittleEndian.Uint32(dir[8:]))
	headerSize := 12
	if version == 2 {
		headerSize = 28
	}
	tree := dir[headerSize : headerSize+treeSize]
	pos := 0
	cstr := func() string {
		end := bytes.IndexByte(tree[pos:], 0)
		s := string(tree[pos : pos+end])
		pos += end + 1
		return s
	}
	archives := map[int]*os.File{}
	defer func() {
		for _, f := range archives {
			f.Close()
		}
	}()
	base := strings.TrimSuffix(dirPath, "_dir.vpk")
	filter = strings.ToLower(filter)
	out := map[string][]byte{}
	for ext := cstr(); ext != ""; ext = cstr() {
		for path := cstr(); path != ""; path = cstr() {
			for name := cstr(); name != ""; name = cstr() {
				e := tree[pos : pos+18]
				pos += 18
				preload := int(binary.LittleEndian.Uint16(e[4:]))
				index := int(binary.LittleEndian.Uint16(e[6:]))
				offset := int64(binary.LittleEndian.Uint32(e[8:]))
				length := int(binary.LittleEndian.Uint32(e[12:]))
				data := append([]byte(nil), tree[pos:pos+preload]...)
				pos += preload
				if ext != "vmt" {
					continue
				}
				if length > 0 {
					buf := make([]byte, length)
					if index == 0x7fff {
						copy(buf, dir[int64(headerSize+treeSize)+offset:])
					} else {
						f, ok := archives[index]
						if !ok {
							if f, err = os.Open(fmt.Sprintf("%s_%03d.vpk", base, index)); err != nil {
								return nil, err
							}
							archives[index] = f
						}
						if _, err := f.ReadAt(buf, offset); err != nil {
							return nil, err
						}
					}
					data = append(data, buf...)
				}
				if !bytes.Contains(bytes.ToLower(data), []byte(filter)) {
					continue
				}
				full := name + "." + ext
				if path != " " {
					full = path + "/" + full
				}
				out[strings.ToLower(full)] = data
			}
		}
	}
	return out, nil
}
