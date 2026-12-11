package pcf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	systemType         = "DmeParticleSystemDefinition"
	definitionsAttr    = "particleSystemDefinitions"
	maxParticlesAttr   = "max_particles"
	initialParticleAtt = "initial_particles"
)

// hollowedArrays hold everything that makes a system spawn, move, draw or start other systems.
var hollowedArrays = []string{"emitters", "renderers", "operators", "initializers", "constraints", "children"}

// SystemNames returns the name of every DmeParticleSystemDefinition in file order, including
// systems only used as children.
func (f *File) SystemNames() []string {
	var names []string
	for _, e := range f.elements {
		if f.isSystem(e) {
			names = append(names, e.name)
		}
	}
	return names
}

// Has reports whether the file defines a particle system with this exact name.
func (f *File) Has(name string) bool {
	for _, e := range f.elements {
		if f.isSystem(e) && e.name == name {
			return true
		}
	}
	return false
}

// Hollow empties the named systems' element arrays, sets max_particles to maxParticles (clamped,
// negative becomes 0) and initial_particles to 0, then prunes unreachable elements and strings.
// Every system the root lists stays, so the game still finds each name. Unknown names are
// skipped; it returns the hollowed names in the order given, without duplicates.
func (f *File) Hollow(names []string, maxParticles int) []string {
	limit := int32(min(max(maxParticles, 0), math.MaxInt32))
	byName := make(map[string][]*element)
	for _, e := range f.elements {
		if f.isSystem(e) {
			byName[e.name] = append(byName[e.name], e)
		}
	}
	var changed []string
	for _, name := range names {
		systems := byName[name]
		if len(systems) == 0 || slices.Contains(changed, name) {
			continue
		}
		for _, e := range systems {
			f.hollow(e, limit)
		}
		changed = append(changed, name)
	}
	if len(changed) > 0 {
		f.prune()
	}
	return changed
}

// prune drops every element the root does not reach and rebuilds the string table. A file
// without a root, or whose string table already overflowed (which Bytes reports), is left as is.
func (f *File) prune() {
	rootIndex := f.rootIndex()
	if rootIndex < 0 || len(f.strings) > math.MaxUint16 {
		return
	}
	var start []int32
	for _, a := range f.elements[rootIndex].attrs {
		start = append(start, a.refs...)
	}
	pruned, err := f.extract(rootIndex, start)
	if err != nil {
		return // cannot happen: the pruned table is a subset of a table within the limit
	}
	*f = *pruned
}

func (f *File) hollow(e *element, maxParticles int32) {
	for _, a := range e.attrs {
		if a.typ == typeElementArray && slices.Contains(hollowedArrays, f.strings[a.name]) {
			a.refs = []int32{}
		}
	}
	f.setInt(e, maxParticlesAttr, maxParticles)
	f.setInt(e, initialParticleAtt, 0)
}

func (f *File) setInt(e *element, name string, v int32) {
	raw := binary.LittleEndian.AppendUint32(nil, uint32(v))
	for _, a := range e.attrs {
		if f.strings[a.name] == name {
			a.typ, a.raw, a.refs = typeInt, raw, nil
			return
		}
	}
	e.attrs = append(e.attrs, &attribute{name: f.stringIndex(name), typ: typeInt, raw: raw})
}

// An index past the uint16 range only happens when the table is already full; Bytes then
// reports the overflow.
func (f *File) stringIndex(s string) uint16 {
	if i := slices.Index(f.strings, s); i >= 0 {
		return uint16(i)
	}
	f.strings = append(f.strings, s)
	return uint16(len(f.strings) - 1)
}

// Subset returns a new file holding only the named systems and every element they reach,
// child systems included. The root is copied and lists only the definitions that made it in.
// Unknown names are an error.
func (f *File) Subset(names []string) (*File, error) {
	rootIndex := f.rootIndex()
	if rootIndex < 0 {
		return nil, fmt.Errorf("pcf: no root element with a %q array", definitionsAttr)
	}
	root := f.elements[rootIndex]

	var start []int32
	var unknown []string
	for _, name := range names {
		found := false
		for i, e := range f.elements {
			if f.isSystem(e) && e.name == name {
				start = append(start, int32(i))
				found = true
			}
		}
		if !found {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("pcf: unknown particle systems: %s", strings.Join(unknown, ", "))
	}
	// Anything else the root points at (none in the game's files) has to come along too.
	for _, a := range root.attrs {
		if f.strings[a.name] != definitionsAttr {
			start = append(start, a.refs...)
		}
	}

	return f.extract(rootIndex, start)
}

// extract returns a new file holding the root (as element 0) and every element reachable from
// start, in their original order, with a rebuilt string table.
func (f *File) extract(rootIndex int, start []int32) (*File, error) {
	included := f.reachable(start, rootIndex)
	newIndex := make([]int32, len(f.elements))
	for i := range newIndex {
		newIndex[i] = nullElement
	}
	newIndex[rootIndex] = 0
	order := []int{rootIndex}
	for i := range f.elements {
		if included[i] {
			newIndex[i] = int32(len(order))
			order = append(order, i)
		}
	}

	sub := &File{header: slices.Clone(f.header)}
	interned := make(map[string]uint16)
	intern := func(s string) uint16 {
		i, ok := interned[s]
		if !ok {
			i = uint16(len(sub.strings))
			interned[s] = i
			sub.strings = append(sub.strings, s)
		}
		return i
	}
	for _, old := range order {
		e := f.elements[old]
		ne := &element{typ: intern(f.strings[e.typ]), name: e.name, guid: e.guid}
		for _, a := range e.attrs {
			na := &attribute{name: intern(f.strings[a.name]), typ: a.typ, raw: a.raw}
			if a.typ == typeElement || a.typ == typeElementArray {
				na.refs = remapRefs(a.refs, newIndex, old == rootIndex && f.strings[a.name] == definitionsAttr)
			}
			ne.attrs = append(ne.attrs, na)
		}
		sub.elements = append(sub.elements, ne)
	}
	if len(sub.strings) > math.MaxUint16 {
		return nil, errors.New("pcf: subset string table exceeds the format limit")
	}
	return sub, nil
}

// remapRefs translates element indices to the subset's numbering. dropExcluded (the root's
// definition list) removes references outside the subset; elsewhere none exist.
func remapRefs(refs []int32, newIndex []int32, dropExcluded bool) []int32 {
	out := make([]int32, 0, len(refs))
	for _, r := range refs {
		if r == nullElement {
			out = append(out, nullElement)
			continue
		}
		if newIndex[r] == nullElement && dropExcluded {
			continue
		}
		out = append(out, newIndex[r])
	}
	return out
}

// reachable marks every element reachable from start through element references. The
// root is never marked; references to it are remapped to the subset's own root.
func (f *File) reachable(start []int32, rootIndex int) []bool {
	seen := make([]bool, len(f.elements))
	queue := slices.Clone(start)
	for len(queue) > 0 {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if i == nullElement || int(i) == rootIndex || seen[i] {
			continue
		}
		seen[i] = true
		for _, a := range f.elements[i].attrs {
			queue = append(queue, a.refs...)
		}
	}
	return seen
}

// rootIndex finds the element that lists the system definitions, or -1. In the game's
// files it is always the first element, typed DmElement or DmeElement.
func (f *File) rootIndex() int {
	for i, e := range f.elements {
		for _, a := range e.attrs {
			if a.typ == typeElementArray && f.strings[a.name] == definitionsAttr {
				return i
			}
		}
	}
	return -1
}

func (f *File) isSystem(e *element) bool {
	return f.strings[e.typ] == systemType
}
