// Package kv parses Valve KeyValues text. Entries keep file order, duplicate keys and byte spans for
// in-place edits. Conditionals such as [$WIN32] are recorded but never evaluated, and #base or #include
// lines are ordinary entries.
package kv

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Node is one KeyValues entry. Blocks have Children; leaves have Value.
type Node struct {
	Key        string // as written
	Value      string
	Children   []*Node
	Cond       string // optional conditional like "[$WIN32]", empty if none
	Start, End int    // byte span of the whole entry in the parsed input
}

const utf8BOM = "\xef\xbb\xbf"

// Parse returns a synthetic root block whose children are the top-level entries. Offsets index into
// data, including any leading BOM, and End covers a trailing conditional.
func Parse(data []byte) (*Node, error) {
	if len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff) {
		return nil, errors.New("kv: input is UTF-16, convert it with DecodeText first")
	}
	// One string conversion up front lets every token without escapes share this memory.
	p := &parser{src: string(data)}
	if strings.HasPrefix(p.src, utf8BOM) {
		p.pos = len(utf8BOM)
	}
	root := &Node{Children: []*Node{}, Start: 0, End: len(data)}
	if err := p.parseBlock(root, true); err != nil {
		return nil, err
	}
	return root, nil
}

// DecodeText converts UTF-16 (with BOM) or UTF-8 text to a Go string. UTF-16LE without a BOM is
// recognized when the second byte is zero and the first is not, as in ASCII-leading resource files.
func DecodeText(data []byte) string {
	switch {
	case len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe:
		return decodeUTF16(data[2:], false)
	case len(data) >= 2 && data[0] == 0xfe && data[1] == 0xff:
		return decodeUTF16(data[2:], true)
	case len(data) >= 3 && string(data[:3]) == utf8BOM:
		return string(data[3:])
	case len(data) >= 2 && data[0] != 0 && data[1] == 0:
		return decodeUTF16(data, false)
	}
	return string(data)
}

func decodeUTF16(data []byte, bigEndian bool) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		lo, hi := data[2*i], data[2*i+1]
		if bigEndian {
			lo, hi = hi, lo
		}
		units[i] = uint16(lo) | uint16(hi)<<8
	}
	return string(utf16.Decode(units))
}

func (n *Node) IsBlock() bool {
	return n != nil && n.Children != nil
}

// Get returns the first child with this key (case-insensitive) or nil. It is nil-safe for chaining.
func (n *Node) Get(key string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) {
			return c
		}
	}
	return nil
}

func (n *Node) All(key string) []*Node {
	if n == nil {
		return nil
	}
	var out []*Node
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) {
			out = append(out, c)
		}
	}
	return out
}

func (n *Node) String(key string) string {
	if c := n.Get(key); c != nil {
		return c.Value
	}
	return ""
}

// Int returns the first child's value as an integer, or def when it is missing or invalid.
func (n *Node) Int(key string, def int) int {
	c := n.Get(key)
	if c == nil {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(c.Value))
	if err != nil {
		return def
	}
	return v
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokString
	tokOpen
	tokClose
	tokCond
)

type token struct {
	kind       tokenKind
	text       string
	start, end int
}

type parser struct {
	src  string
	pos  int
	slab []Node // nodes are allocated in chunks to keep large files cheap to parse
}

func (p *parser) newNode() *Node {
	if len(p.slab) == cap(p.slab) {
		p.slab = make([]Node, 0, 1024)
	}
	p.slab = append(p.slab, Node{})
	return &p.slab[len(p.slab)-1]
}

func (p *parser) lineAt(off int) int {
	return 1 + strings.Count(p.src[:off], "\n")
}

func (p *parser) errorf(off int, format string, args ...any) error {
	return fmt.Errorf("kv: line %d: %s", p.lineAt(off), fmt.Sprintf(format, args...))
}

func (p *parser) parseBlock(parent *Node, isRoot bool) error {
	for {
		tok, err := p.next()
		if err != nil {
			return err
		}
		switch tok.kind {
		case tokEOF:
			if !isRoot {
				return p.errorf(parent.Start, "block %q is never closed", parent.Key)
			}
			return nil
		case tokClose:
			if isRoot {
				return p.errorf(tok.start, "unexpected closing brace")
			}
			parent.End = tok.end
			return nil
		case tokOpen:
			return p.errorf(tok.start, "unexpected opening brace without a key")
		case tokCond:
			// A conditional after a block's closing brace belongs to that block.
			last := len(parent.Children) - 1
			if last < 0 || parent.Children[last].Cond != "" {
				return p.errorf(tok.start, "unexpected conditional %s", tok.text)
			}
			parent.Children[last].Cond = tok.text
			parent.Children[last].End = tok.end
		case tokString:
			node, err := p.parseEntry(tok)
			if err != nil {
				return err
			}
			parent.Children = append(parent.Children, node)
		}
	}
}

func (p *parser) parseEntry(key token) (*Node, error) {
	node := p.newNode()
	node.Key = key.text
	node.Start = key.start

	tok, err := p.next()
	if err != nil {
		return nil, err
	}
	if tok.kind == tokCond {
		node.Cond = tok.text
		if tok, err = p.next(); err != nil {
			return nil, err
		}
	}
	switch tok.kind {
	case tokOpen:
		node.Children = []*Node{}
		if err := p.parseBlock(node, false); err != nil {
			return nil, err
		}
		return node, nil
	case tokString:
		node.Value = tok.text
		node.End = tok.end
		if node.Cond == "" {
			saved := p.pos
			after, err := p.next()
			if err == nil && after.kind == tokCond {
				node.Cond = after.text
				node.End = after.end
			} else {
				p.pos = saved
			}
		}
		return node, nil
	default:
		return nil, p.errorf(key.start, "key %q has no value", key.text)
	}
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f':
			p.pos++
		case c == '/' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '/':
			end := strings.IndexByte(p.src[p.pos:], '\n')
			if end < 0 {
				p.pos = len(p.src)
			} else {
				p.pos += end + 1
			}
		default:
			return
		}
	}
}

func (p *parser) next() (token, error) {
	p.skipSpace()
	start := p.pos
	if start >= len(p.src) {
		return token{kind: tokEOF, start: start, end: start}, nil
	}
	switch c := p.src[start]; c {
	case '{':
		p.pos++
		return token{kind: tokOpen, start: start, end: p.pos}, nil
	case '}':
		p.pos++
		return token{kind: tokClose, start: start, end: p.pos}, nil
	case '"':
		return p.quoted()
	}
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' || c == '{' || c == '}' || c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f' {
			break
		}
		p.pos++
	}
	text := p.src[start:p.pos]
	kind := tokString
	if isConditional(text) {
		kind = tokCond
	}
	return token{kind: kind, text: text, start: start, end: p.pos}, nil
}

// isConditional matches tokens such as [$WIN32] or [!$X360]; the "$" requirement keeps unquoted values
// such as [0] from being mistaken for one.
func isConditional(text string) bool {
	return len(text) >= 4 && text[len(text)-1] == ']' &&
		(strings.HasPrefix(text, "[$") || strings.HasPrefix(text, "[!$"))
}

// quoted returns strings without escapes as substrings of the input; only those with a backslash are
// rebuilt.
func (p *parser) quoted() (token, error) {
	start := p.pos
	i := start + 1
	for i < len(p.src) {
		switch p.src[i] {
		case '"':
			p.pos = i + 1
			return token{kind: tokString, text: p.src[start+1 : i], start: start, end: p.pos}, nil
		case '\\':
			return p.quotedEscaped(start)
		}
		i++
	}
	return token{}, p.errorf(start, "unterminated quoted string")
}

func (p *parser) quotedEscaped(start int) (token, error) {
	var b strings.Builder
	for i := start + 1; i < len(p.src); i++ {
		c := p.src[i]
		if c == '"' {
			p.pos = i + 1
			return token{kind: tokString, text: b.String(), start: start, end: p.pos}, nil
		}
		if c == '\\' && i+1 < len(p.src) {
			switch p.src[i+1] {
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			case '"':
				b.WriteByte('"')
				i++
				continue
			}
			// Unknown escapes are kept as written.
		}
		b.WriteByte(c)
	}
	return token{}, p.errorf(start, "unterminated quoted string")
}
