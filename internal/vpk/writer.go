package vpk

import (
	"bufio"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Writer builds a version 2 single-file VPK (archive index 0x7fff). Identical contents are stored once.
type Writer struct {
	files map[string]*writerFile
	blobs map[[sha256.Size]byte][]byte // unique contents by hash
}

type writerFile struct {
	dir, name, ext string
	crc            uint32
	sum            [sha256.Size]byte
	data           []byte // the shared copy in Writer.blobs
}

func NewWriter() *Writer {
	return &Writer{
		files: make(map[string]*writerFile),
		blobs: make(map[[sha256.Size]byte][]byte),
	}
}

// Add stores a copy of data under path (normalized). Adding the same path twice is an error.
func (w *Writer) Add(path string, data []byte) error {
	p := normalizePath(path)
	dir, name, ext, err := splitPath(p)
	if err != nil {
		return fmt.Errorf("vpk: add %q: %w", path, err)
	}
	if _, dup := w.files[p]; dup {
		return fmt.Errorf("vpk: add %q: duplicate path", path)
	}

	sum := sha256.Sum256(data)
	stored, ok := w.blobs[sum]
	if !ok {
		stored = slices.Clone(data)
		w.blobs[sum] = stored
	}
	w.files[p] = &writerFile{dir: dir, name: name, ext: ext, crc: crc32.ChecksumIEEE(data), sum: sum, data: stored}
	return nil
}

func (w *Writer) Len() int {
	return len(w.files)
}

// splitPath uses the " " placeholder for a missing directory or extension and rejects paths the tree
// format cannot represent.
func splitPath(p string) (dir, name, ext string, err error) {
	if p == "" {
		return "", "", "", errors.New("empty path")
	}
	if strings.ContainsRune(p, 0) {
		return "", "", "", errors.New("path contains a NUL byte")
	}
	dir, base := placeholder, p
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		dir, base = p[:i], p[i+1:]
		if dir == "" || strings.HasPrefix(dir, "/") || strings.HasSuffix(dir, "/") || strings.Contains(dir, "//") {
			return "", "", "", errors.New("path has an empty directory component")
		}
		if dir == placeholder {
			return "", "", "", errors.New(`directory " " is reserved`)
		}
	}
	name, ext = base, placeholder
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		name, ext = base[:i], base[i+1:]
		if ext == "" {
			return "", "", "", errors.New("path ends with a dot")
		}
		if ext == placeholder {
			return "", "", "", errors.New(`extension " " is reserved`)
		}
	}
	if name == "" {
		return "", "", "", errors.New("empty file name")
	}
	return dir, name, ext, nil
}

// WriteFile writes the VPK to path atomically through a temporary file in the same directory.
func (w *Writer) WriteFile(path string) error {
	tree, data, err := w.layout()
	if err != nil {
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}
	tmpName := tmp.Name()
	if err := writeTo(tmp, tree, data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}
	// CreateTemp makes the file readable by its owner only; a VPK is an ordinary game file, and on Linux
	// the game or another tool may read it as another user.
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("vpk: write %s: %w", path, err)
	}
	return nil
}

// otherMD5Size is the size of the version 2 checksum section: MD5 of the tree, MD5 of the (empty)
// archive checksum section, and MD5 of the whole file up to that last checksum.
const otherMD5Size = 3 * md5.Size

func writeTo(f *os.File, tree []byte, data [][]byte) error {
	var dataSize uint64
	for _, d := range data {
		dataSize += uint64(len(d))
	}
	if dataSize > math.MaxUint32 {
		return errors.New("file data exceeds 4 GiB")
	}

	// Version 2, because the engine only reads data embedded in the directory file when the header
	// gives its size; with a version 1 header it reads past the tree and gets garbage.
	var head [headerSizeV2]byte
	binary.LittleEndian.PutUint32(head[0:], signature)
	binary.LittleEndian.PutUint32(head[4:], 2)
	binary.LittleEndian.PutUint32(head[8:], uint32(len(tree)))
	binary.LittleEndian.PutUint32(head[12:], uint32(dataSize)) // embedded file data
	binary.LittleEndian.PutUint32(head[16:], 0)                // archive checksums: none, there are no archives
	binary.LittleEndian.PutUint32(head[20:], otherMD5Size)
	binary.LittleEndian.PutUint32(head[24:], 0) // no signature

	whole := md5.New()
	bw := bufio.NewWriterSize(io.MultiWriter(f, whole), 1<<20)
	if _, err := bw.Write(head[:]); err != nil {
		return err
	}
	if _, err := bw.Write(tree); err != nil {
		return err
	}
	for _, d := range data {
		if _, err := bw.Write(d); err != nil {
			return err
		}
	}
	treeSum := md5.Sum(tree)
	archiveSum := md5.Sum(nil)
	if _, err := bw.Write(treeSum[:]); err != nil {
		return err
	}
	if _, err := bw.Write(archiveSum[:]); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	if _, err := f.Write(whole.Sum(nil)); err != nil {
		return err
	}
	return f.Sync()
}

// layout encodes the tree sorted and returns the unique contents in storage order, so the output
// depends only on the set of files, not on the order they were added.
func (w *Writer) layout() (tree []byte, data [][]byte, err error) {
	byExt := make(map[string]map[string][]*writerFile) // ext -> dir -> files
	for _, f := range w.files {
		dirs := byExt[f.ext]
		if dirs == nil {
			dirs = make(map[string][]*writerFile)
			byExt[f.ext] = dirs
		}
		dirs[f.dir] = append(dirs[f.dir], f)
	}

	offsets := make(map[[sha256.Size]byte]uint32, len(w.blobs))
	var next uint64
	for _, ext := range slices.Sorted(maps.Keys(byExt)) {
		tree = appendCString(tree, ext)
		dirs := byExt[ext]
		for _, dir := range slices.Sorted(maps.Keys(dirs)) {
			tree = appendCString(tree, dir)
			files := dirs[dir]
			slices.SortFunc(files, func(a, b *writerFile) int { return strings.Compare(a.name, b.name) })
			for _, f := range files {
				off, placed := offsets[f.sum]
				if !placed {
					if next+uint64(len(f.data)) > math.MaxUint32 {
						return nil, nil, errors.New("file data exceeds 4 GiB")
					}
					off = uint32(next)
					offsets[f.sum] = off
					next += uint64(len(f.data))
					data = append(data, f.data)
				}
				tree = appendCString(tree, f.name)
				tree = binary.LittleEndian.AppendUint32(tree, f.crc)
				tree = binary.LittleEndian.AppendUint16(tree, 0) // no preload bytes
				tree = binary.LittleEndian.AppendUint16(tree, embeddedArchive)
				tree = binary.LittleEndian.AppendUint32(tree, off)
				tree = binary.LittleEndian.AppendUint32(tree, uint32(len(f.data)))
				tree = binary.LittleEndian.AppendUint16(tree, entryTerminator)
			}
			tree = append(tree, 0)
		}
		tree = append(tree, 0)
	}
	tree = append(tree, 0)
	if uint64(len(tree)) > math.MaxUint32 {
		return nil, nil, fmt.Errorf("directory tree too large (%d bytes)", len(tree))
	}
	return tree, data, nil
}

func appendCString(buf []byte, s string) []byte {
	return append(append(buf, s...), 0)
}
