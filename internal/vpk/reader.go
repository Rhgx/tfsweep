// Package vpk reads Valve VPK archives (versions 1 and 2) and writes version 2 single-file VPKs.
package vpk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	signature = 0x55AA1234

	// embeddedArchive marks an entry whose data lives in the directory file itself, after the tree.
	embeddedArchive = 0x7FFF

	entryTerminator = 0xFFFF

	headerSizeV1 = 12
	headerSizeV2 = 28

	// entryFixedSize is CRC32, preload count, archive index, offset, length and terminator.
	entryFixedSize = 4 + 2 + 2 + 4 + 4 + 2

	// placeholder stands in for an empty directory or extension in the tree.
	placeholder = " "
)

// entry's data is preload followed by length bytes at offset in the given archive.
type entry struct {
	crc     uint32
	preload []byte
	archive uint16
	offset  uint32
	length  uint32
}

func (e *entry) size() int64 {
	return int64(len(e.preload)) + int64(e.length)
}

// Archive is an opened VPK (v1 or v2): a "*_dir.vpk" with numbered "_NNN.vpk" archives, or a single file.
type Archive struct {
	path      string
	dataStart int64 // where embedded data begins in the directory file
	entries   map[string]*entry
	paths     []string

	mu     sync.Mutex
	closed bool
	files  map[uint16]*os.File // open archive handles by index, embeddedArchive for the directory file
}

// Open reads the header and directory tree of a VPK. Archive data files are opened on first use.
func Open(path string) (*Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("vpk: open %s: %w", path, err)
	}
	a, err := readDirectory(path, f)
	if err != nil {
		f.Close()
		return nil, err
	}
	// The directory file stays open because embedded entries (archive index 0x7fff) are read from it.
	a.files[embeddedArchive] = f
	return a, nil
}

func readDirectory(path string, f *os.File) (*Archive, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("vpk: stat %s: %w", path, err)
	}
	fileSize := info.Size()

	var head [headerSizeV2]byte
	if _, err := io.ReadFull(f, head[:headerSizeV1]); err != nil {
		return nil, fmt.Errorf("vpk: read header of %s: %w", path, err)
	}
	if sig := binary.LittleEndian.Uint32(head[0:]); sig != signature {
		return nil, fmt.Errorf("vpk: %s: bad signature 0x%08x", path, sig)
	}
	version := binary.LittleEndian.Uint32(head[4:])
	treeSize := int64(binary.LittleEndian.Uint32(head[8:]))

	var headerSize int64
	switch version {
	case 1:
		headerSize = headerSizeV1
	case 2:
		headerSize = headerSizeV2
		if _, err := io.ReadFull(f, head[headerSizeV1:headerSizeV2]); err != nil {
			return nil, fmt.Errorf("vpk: read v2 header of %s: %w", path, err)
		}
	default:
		return nil, fmt.Errorf("vpk: %s: unsupported version %d", path, version)
	}

	if headerSize+treeSize > fileSize {
		return nil, fmt.Errorf("vpk: %s: tree size %d exceeds file size %d", path, treeSize, fileSize)
	}
	tree := make([]byte, treeSize)
	if _, err := io.ReadFull(f, tree); err != nil {
		return nil, fmt.Errorf("vpk: read tree of %s: %w", path, err)
	}

	entries, err := parseTree(tree)
	if err != nil {
		return nil, fmt.Errorf("vpk: %s: %w", path, err)
	}
	paths := make([]string, 0, len(entries))
	for p := range entries {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	return &Archive{
		path:      path,
		dataStart: headerSize + treeSize,
		entries:   entries,
		paths:     paths,
		files:     make(map[uint16]*os.File),
	}, nil
}

type treeReader struct {
	buf []byte
	pos int
}

var errTruncated = errors.New("directory tree is truncated")

func (r *treeReader) cstring() (string, error) {
	n := bytes.IndexByte(r.buf[r.pos:], 0)
	if n < 0 {
		return "", errTruncated
	}
	s := string(r.buf[r.pos : r.pos+n])
	r.pos += n + 1
	return s, nil
}

func (r *treeReader) entry() (*entry, error) {
	if len(r.buf)-r.pos < entryFixedSize {
		return nil, errTruncated
	}
	b := r.buf[r.pos:]
	e := &entry{
		crc:     binary.LittleEndian.Uint32(b[0:]),
		archive: binary.LittleEndian.Uint16(b[6:]),
		offset:  binary.LittleEndian.Uint32(b[8:]),
		length:  binary.LittleEndian.Uint32(b[12:]),
	}
	preloadLen := int(binary.LittleEndian.Uint16(b[4:]))
	if term := binary.LittleEndian.Uint16(b[16:]); term != entryTerminator {
		return nil, fmt.Errorf("bad entry terminator 0x%04x at tree offset %d", term, r.pos+16)
	}
	r.pos += entryFixedSize
	if len(r.buf)-r.pos < preloadLen {
		return nil, errTruncated
	}
	e.preload = r.buf[r.pos : r.pos+preloadLen : r.pos+preloadLen]
	r.pos += preloadLen
	return e, nil
}

// The tree is nested extension, directory and file name lists, each ended by an empty string.
func parseTree(tree []byte) (map[string]*entry, error) {
	r := &treeReader{buf: tree}
	entries := make(map[string]*entry)
	for {
		ext, err := r.cstring()
		if err != nil {
			return nil, err
		}
		if ext == "" {
			return entries, nil
		}
		for {
			dir, err := r.cstring()
			if err != nil {
				return nil, err
			}
			if dir == "" {
				break
			}
			for {
				name, err := r.cstring()
				if err != nil {
					return nil, err
				}
				if name == "" {
					break
				}
				e, err := r.entry()
				if err != nil {
					return nil, err
				}
				p := joinPath(dir, name, ext)
				// The game uses the first match, so a duplicate later in the tree is ignored.
				if _, dup := entries[p]; !dup {
					entries[p] = e
				}
			}
		}
	}
}

func joinPath(dir, name, ext string) string {
	var sb strings.Builder
	sb.Grow(len(dir) + len(name) + len(ext) + 2)
	if dir != placeholder {
		sb.WriteString(strings.Trim(dir, "/"))
		sb.WriteByte('/')
	}
	sb.WriteString(name)
	if ext != placeholder {
		sb.WriteByte('.')
		sb.WriteString(ext)
	}
	return normalizePath(sb.String())
}

func normalizePath(p string) string {
	return strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
}

func (a *Archive) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	var errs []error
	for idx, f := range a.files {
		if err := f.Close(); err != nil {
			errs = append(errs, fmt.Errorf("vpk: close %s: %w", f.Name(), err))
		}
		delete(a.files, idx)
	}
	return errors.Join(errs...)
}

// Paths returns every file path in the archive, sorted, lowercase, with forward slashes.
func (a *Archive) Paths() []string {
	return slices.Clone(a.paths)
}

func (a *Archive) Has(path string) bool {
	_, ok := a.entries[normalizePath(path)]
	return ok
}

// Size returns the full size of path (preload plus archived bytes).
func (a *Archive) Size(path string) (int64, bool) {
	e, ok := a.entries[normalizePath(path)]
	if !ok {
		return 0, false
	}
	return e.size(), true
}

// CRC returns the CRC32 (IEEE) the tree records for path; a mismatch with the data means an in-place edit.
func (a *Archive) CRC(path string) (uint32, bool) {
	e, ok := a.entries[normalizePath(path)]
	if !ok {
		return 0, false
	}
	return e.crc, true
}

// ReadFile returns the contents of path. It is safe for concurrent use.
func (a *Archive) ReadFile(path string) ([]byte, error) {
	e, ok := a.entries[normalizePath(path)]
	if !ok {
		return nil, fmt.Errorf("vpk: %s: %s: %w", a.path, path, os.ErrNotExist)
	}
	data := make([]byte, e.size())
	copy(data, e.preload)
	if e.length == 0 {
		return data, nil
	}

	f, err := a.archiveFile(e.archive)
	if err != nil {
		return nil, err
	}
	off := int64(e.offset)
	if e.archive == embeddedArchive {
		off += a.dataStart
	}
	if _, err := f.ReadAt(data[len(e.preload):], off); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, fmt.Errorf("vpk: read %s from %s: %w", path, f.Name(), err)
	}
	return data, nil
}

func (a *Archive) archiveFile(index uint16) (*os.File, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, fmt.Errorf("vpk: %s: %w", a.path, os.ErrClosed)
	}
	if f, ok := a.files[index]; ok {
		return f, nil
	}
	name, err := a.archivePath(index)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("vpk: open archive: %w", err)
	}
	a.files[index] = f
	return f, nil
}

// archivePath maps an archive index to its file next to the directory file: "x_dir.vpk" -> "x_007.vpk".
func (a *Archive) archivePath(index uint16) (string, error) {
	dir, base := filepath.Split(a.path)
	lower := strings.ToLower(base)
	if !strings.HasSuffix(lower, "_dir.vpk") {
		return "", fmt.Errorf("vpk: %s: entry refers to archive %d but the file is not named *_dir.vpk", a.path, index)
	}
	prefix := base[:len(base)-len("_dir.vpk")]
	return filepath.Join(dir, fmt.Sprintf("%s_%03d.vpk", prefix, index)), nil
}
