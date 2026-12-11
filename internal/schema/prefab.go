package schema

import (
	"fmt"
	"strings"

	"tfsweep/internal/kv"
)

// maxPrefabDepth bounds prefab nesting so a prefab cycle is reported instead of recursing forever.
const maxPrefabDepth = 32

type resolver struct {
	prefabs map[string]*kv.Node // lowercase name
}

func newResolver(prefabs *kv.Node) *resolver {
	r := &resolver{prefabs: make(map[string]*kv.Node)}
	if prefabs == nil {
		return r
	}
	for _, p := range prefabs.Children {
		name := strings.ToLower(p.Key)
		// The game looks prefabs up case-insensitively; the first definition of a name is the one found.
		if _, seen := r.prefabs[name]; p.IsBlock() && !seen {
			r.prefabs[name] = p
		}
	}
	return r
}

func (r *resolver) resolve(item *kv.Node) (*kv.Node, error) {
	out := &kv.Node{Key: item.Key, Children: []*kv.Node{}}
	if err := r.merge(out, item, 0); err != nil {
		return nil, err
	}
	return out, nil
}

// hasPrefab reports whether src inherits target (lowercase) directly or through another prefab.
func (r *resolver) hasPrefab(src *kv.Node, target string) bool {
	return r.hasPrefabDepth(src, target, 0)
}

func (r *resolver) hasPrefabDepth(src *kv.Node, target string, depth int) bool {
	if depth > maxPrefabDepth {
		return false
	}
	p := src.Get("prefab")
	if p == nil || p.IsBlock() {
		return false
	}
	for _, name := range strings.Fields(p.Value) {
		lower := strings.ToLower(name)
		if lower == target {
			return true
		}
		if prefab := r.prefabs[lower]; prefab != nil && r.hasPrefabDepth(prefab, target, depth+1) {
			return true
		}
	}
	return false
}

// merge applies src's prefabs, then src's own keys on top. The game walks the prefab list backwards, so
// the first listed prefab overrides the later ones. Unknown prefab names are skipped, as in the game.
func (r *resolver) merge(out, src *kv.Node, depth int) error {
	if depth > maxPrefabDepth {
		return fmt.Errorf("prefabs nested deeper than %d levels (cycle?) at %q", maxPrefabDepth, src.Key)
	}
	if p := src.Get("prefab"); p != nil && !p.IsBlock() {
		names := strings.Fields(p.Value)
		for i := len(names) - 1; i >= 0; i-- {
			prefab := r.prefabs[strings.ToLower(names[i])]
			if prefab == nil {
				continue
			}
			if err := r.merge(out, prefab, depth+1); err != nil {
				return err
			}
		}
	}
	inherit(out, src)
	return nil
}

// inherit copies src's children into out: a leaf replaces the same key (case-insensitive) and a block
// merges key by key, so duplicate keys collapse (the last leaf wins).
func inherit(out, src *kv.Node) {
	for _, c := range src.Children {
		existing := out.Get(c.Key)
		if c.IsBlock() {
			if existing == nil {
				existing = &kv.Node{Key: c.Key, Children: []*kv.Node{}}
				out.Children = append(out.Children, existing)
			} else if !existing.IsBlock() {
				existing.Value = ""
				existing.Children = []*kv.Node{}
			}
			inherit(existing, c)
			continue
		}
		if existing == nil {
			out.Children = append(out.Children, &kv.Node{Key: c.Key, Value: c.Value, Cond: c.Cond})
			continue
		}
		existing.Value = c.Value
		existing.Children = nil
	}
}
