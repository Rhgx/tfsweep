// Package vmt edits Valve material files in place, keeping every byte it does not change.
package vmt

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"tfsweep/internal/kv"
)

// RemoveProxy deletes the named proxy block (case-insensitive) from "Proxies", including nested ones,
// and reports whether anything was removed.
func RemoveProxy(data []byte, proxy string) ([]byte, bool, error) {
	found, err := findProxies(data, proxy)
	if err != nil {
		return nil, false, err
	}
	if len(found) == 0 {
		return data, false, nil
	}
	out := make([]byte, 0, len(data))
	prev := 0
	for _, n := range found {
		from, to := removalRange(data, n.Start, n.End)
		from = max(from, prev)
		out = append(out, data[prev:from]...)
		prev = to
	}
	out = append(out, data[prev:]...)
	return out, true, nil
}

// HasProxy reports whether "Proxies" contains the named proxy (case-insensitive), nested or not.
func HasProxy(data []byte, proxy string) (bool, error) {
	found, err := findProxies(data, proxy)
	if err != nil {
		return false, err
	}
	return len(found) > 0, nil
}

// SetParam sets every shader parameter named param (case-insensitive) outside "Proxies" to value,
// including in patch materials' insert and replace blocks, keeping each entry's conditional.
func SetParam(data []byte, param, value string) ([]byte, bool, error) {
	root, err := kv.Parse(data)
	if err != nil {
		return nil, false, fmt.Errorf("vmt: %w", err)
	}
	var found []*kv.Node
	var walk func(n *kv.Node)
	walk = func(n *kv.Node) {
		for _, c := range n.Children {
			switch {
			case c.IsBlock() && strings.EqualFold(c.Key, "Proxies"):
			case c.IsBlock():
				walk(c)
			case strings.EqualFold(c.Key, param) && c.Value != value:
				found = append(found, c)
			}
		}
	}
	walk(root)
	if len(found) == 0 {
		return data, false, nil
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Start < found[j].Start })

	out := make([]byte, 0, len(data)+8*len(found))
	prev := 0
	for _, n := range found {
		out = append(out, data[prev:n.Start]...)
		out = append(out, '"')
		out = append(out, n.Key...)
		out = append(out, `" "`...)
		out = append(out, value...)
		out = append(out, '"')
		if n.Cond != "" {
			out = append(out, ' ')
			out = append(out, n.Cond...)
		}
		prev = n.End
	}
	out = append(out, data[prev:]...)
	return out, true, nil
}

func findProxies(data []byte, proxy string) ([]*kv.Node, error) {
	root, err := kv.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("vmt: %w", err)
	}
	var found []*kv.Node
	var walk func(n *kv.Node)
	walk = func(n *kv.Node) {
		for _, c := range n.Children {
			if strings.EqualFold(c.Key, "Proxies") && c.IsBlock() {
				found = append(found, matchesIn(c, proxy)...)
				continue
			}
			walk(c)
		}
	}
	walk(root)
	sort.Slice(found, func(i, j int) bool { return found[i].Start < found[j].Start })
	return found, nil
}

func matchesIn(block *kv.Node, proxy string) []*kv.Node {
	var out []*kv.Node
	for _, c := range block.Children {
		if strings.EqualFold(c.Key, proxy) {
			out = append(out, c)
			continue
		}
		out = append(out, matchesIn(c, proxy)...)
	}
	return out
}

// removalRange widens [start, end) to the whole line when the entry is alone on it, so removal never
// leaves a blank line behind or touches neighbouring text.
func removalRange(data []byte, start, end int) (int, int) {
	lineStart := start
	for lineStart > 0 && (data[lineStart-1] == ' ' || data[lineStart-1] == '\t') {
		lineStart--
	}
	if lineStart > 0 && data[lineStart-1] != '\n' {
		return start, end
	}
	lineEnd := end
	for lineEnd < len(data) && (data[lineEnd] == ' ' || data[lineEnd] == '\t') {
		lineEnd++
	}
	switch {
	case lineEnd == len(data):
		return lineStart, lineEnd
	case data[lineEnd] == '\n':
		return lineStart, lineEnd + 1
	case data[lineEnd] == '\r' && lineEnd+1 < len(data) && data[lineEnd+1] == '\n':
		return lineStart, lineEnd + 2
	}
	return start, end
}

// Param returns a shader parameter (case-insensitive) set directly in the shader block.
func Param(data []byte, param string) (string, bool, error) {
	shader, err := shaderBlock(data)
	if err != nil {
		return "", false, err
	}
	for _, c := range shader.Children {
		if !c.IsBlock() && strings.EqualFold(c.Key, param) {
			return c.Value, true, nil
		}
	}
	return "", false, nil
}

// SetParams sets shader parameters directly in the shader block (not nested blocks), adding missing
// ones right after its opening brace in the order given.
func SetParams(data []byte, params [][2]string) ([]byte, error) {
	shader, err := shaderBlock(data)
	if err != nil {
		return nil, err
	}
	type edit struct {
		at, end int
		text    string
	}
	var edits []edit
	var missing [][2]string
	for _, p := range params {
		found := false
		for _, c := range shader.Children {
			if c.IsBlock() || !strings.EqualFold(c.Key, p[0]) {
				continue
			}
			found = true
			text := `"` + c.Key + `" "` + p[1] + `"`
			if c.Cond != "" {
				text += " " + c.Cond
			}
			edits = append(edits, edit{c.Start, c.End, text})
		}
		if !found {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		brace := bytes.IndexByte(data[shader.Start:shader.End], '{')
		if brace < 0 {
			return nil, fmt.Errorf("vmt: no opening brace in the shader block")
		}
		at := shader.Start + brace + 1
		newline := "\n"
		if bytes.Contains(data, []byte("\r\n")) {
			newline = "\r\n"
		}
		var b strings.Builder
		for _, p := range missing {
			b.WriteString(newline + "\t\"" + p[0] + `" "` + p[1] + `"`)
		}
		edits = append(edits, edit{at, at, b.String()})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].at < edits[j].at })

	out := make([]byte, 0, len(data)+64*len(params))
	prev := 0
	for _, e := range edits {
		out = append(out, data[prev:e.at]...)
		out = append(out, e.text...)
		prev = e.end
	}
	out = append(out, data[prev:]...)
	return out, nil
}

func shaderBlock(data []byte) (*kv.Node, error) {
	root, err := kv.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("vmt: %w", err)
	}
	if len(root.Children) == 0 || !root.Children[0].IsBlock() {
		return nil, fmt.Errorf("vmt: no shader block")
	}
	return root.Children[0], nil
}

// Resolve returns the lowercase "materials/....vmt" path in the first of the model's $cdmaterials
// directories where has reports it exists, as the engine does, or "".
func Resolve(name string, dirs []string, has func(path string) bool) string {
	name = strings.ToLower(strings.ReplaceAll(name, `\`, "/"))
	for _, dir := range dirs {
		dir = strings.Trim(strings.ToLower(strings.ReplaceAll(dir, `\`, "/")), "/")
		p := "materials/" + name + ".vmt"
		if dir != "" {
			p = "materials/" + dir + "/" + name + ".vmt"
		}
		if has(p) {
			return p
		}
	}
	return ""
}
