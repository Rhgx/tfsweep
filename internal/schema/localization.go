package schema

import (
	"fmt"
	"strings"

	"tfsweep/internal/kv"
)

// LoadLocalization reads a resource file such as tf_english.txt (UTF-16 or UTF-8) into lowercase token
// without "#" -> text. The first of duplicate tokens wins; console-only entries are skipped.
func LoadLocalization(data []byte) (map[string]string, error) {
	root, err := kv.Parse([]byte(kv.DecodeText(data)))
	if err != nil {
		return nil, fmt.Errorf("schema: parse localization: %w", err)
	}
	tokens := root.Get("lang").Get("tokens")
	if !tokens.IsBlock() {
		return nil, fmt.Errorf("schema: localization has no lang/Tokens block")
	}
	out := make(map[string]string, len(tokens.Children))
	for _, t := range tokens.Children {
		if t.IsBlock() || consoleOnly(t.Cond) {
			continue
		}
		key := strings.ToLower(t.Key)
		if _, seen := out[key]; !seen {
			out[key] = t.Value
		}
	}
	return out, nil
}

// Localize returns the text for a token such as "#TF_TheTeamCaptain" ("#" optional), or "".
func Localize(tokens map[string]string, token string) string {
	return tokens[strings.ToLower(strings.TrimPrefix(token, "#"))]
}

func consoleOnly(cond string) bool {
	switch strings.ToUpper(cond) {
	case "[$X360]", "[$PS3]", "[$GAMECONSOLE]":
		return true
	}
	return false
}
