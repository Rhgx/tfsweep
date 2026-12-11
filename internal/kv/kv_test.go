package kv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func mustParse(t *testing.T, text string) *Node {
	t.Helper()
	root, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return root
}

func TestParseBasics(t *testing.T) {
	text := `// leading comment
"Root"
{
	"quoted"	"value one" // trailing comment
	bare	token
	"Nested" { "a" "1" }
	"empty" {}
	"esc" "line\nnext\ttab \\ \"q\" \x"
	#base "other.txt"
	"vec" [0]
	"multi" "spans
two lines"
}
`
	root := mustParse(t, text)
	if root.Key != "" || !root.IsBlock() || len(root.Children) != 1 {
		t.Fatalf("root: %+v", root)
	}
	r := root.Get("root")
	if r == nil || r.Key != "Root" {
		t.Fatalf("case-insensitive Get failed: %+v", r)
	}
	if got := r.String("quoted"); got != "value one" {
		t.Errorf("quoted = %q", got)
	}
	if got := r.String("BARE"); got != "token" {
		t.Errorf("bare = %q", got)
	}
	if got := r.Get("nested").Int("a", -1); got != 1 {
		t.Errorf("nested a = %d", got)
	}
	if e := r.Get("empty"); !e.IsBlock() || len(e.Children) != 0 {
		t.Errorf("empty block: %+v", e)
	}
	if got := r.String("esc"); got != "line\nnext\ttab \\ \"q\" \\x" {
		t.Errorf("esc = %q", got)
	}
	if got := r.String("vec"); got != "[0]" || r.Get("vec").Cond != "" {
		t.Errorf("vec = %q", got)
	}
	if got := r.String("#base"); got != "other.txt" {
		t.Errorf("#base = %q", got)
	}
	if got := r.String("multi"); got != "spans\ntwo lines" {
		t.Errorf("multi = %q", got)
	}
	if r.Get("missing") != nil || r.String("missing") != "" || r.Int("missing", 7) != 7 {
		t.Error("missing key lookups")
	}
	if r.Get("nested").IsBlock() != true || r.Get("quoted").IsBlock() {
		t.Error("IsBlock")
	}
	var nilNode *Node
	if nilNode.Get("x").Get("y") != nil || nilNode.String("x") != "" || nilNode.All("x") != nil {
		t.Error("nil-safe chaining")
	}
}

func TestOffsets(t *testing.T) {
	text := "\xef\xbb\xbf\"a\"\r\n{\r\n\t\"b\" \"c\"\r\n\t\"d\"\r\n\t{\r\n\t\t\"e\" \"f\"\r\n\t}\r\n}\r\n"
	root := mustParse(t, text)
	check := func(n *Node, want string) {
		t.Helper()
		if got := text[n.Start:n.End]; got != want {
			t.Errorf("span of %q = %q, want %q", n.Key, got, want)
		}
	}
	a := root.Get("a")
	check(a, text[3:len(text)-2])
	check(a.Get("b"), `"b" "c"`)
	check(a.Get("d"), "\"d\"\r\n\t{\r\n\t\t\"e\" \"f\"\r\n\t}")
	check(a.Get("d").Get("e"), `"e" "f"`)
	if root.Start != 0 || root.End != len(text) {
		t.Errorf("root span %d..%d", root.Start, root.End)
	}
}

func TestDuplicateKeysAndConditionals(t *testing.T) {
	text := `"x"
{
	"k" "1"
	"K" "2" [$WIN32]
	"k" [!$X360] "3"
	"blk" [$OSX] { "a" "b" }
	"blk2" { "a" "b" } [$LINUX]
	"k" "4"
}`
	x := mustParse(t, text).Get("x")
	all := x.All("k")
	if len(all) != 4 {
		t.Fatalf("All(k) = %d entries", len(all))
	}
	for i, want := range []string{"1", "2", "3", "4"} {
		if all[i].Value != want {
			t.Errorf("k[%d] = %q, want %q", i, all[i].Value, want)
		}
	}
	if all[1].Cond != "[$WIN32]" || all[2].Cond != "[!$X360]" || all[0].Cond != "" {
		t.Errorf("conds: %q %q %q", all[0].Cond, all[1].Cond, all[2].Cond)
	}
	if text[all[1].Start:all[1].End] != `"K" "2" [$WIN32]` {
		t.Errorf("span with cond = %q", text[all[1].Start:all[1].End])
	}
	if b := x.Get("blk"); b.Cond != "[$OSX]" || b.String("a") != "b" {
		t.Errorf("blk: %+v", b)
	}
	if b := x.Get("blk2"); b.Cond != "[$LINUX]" || !strings.HasSuffix(text[b.Start:b.End], "[$LINUX]") {
		t.Errorf("blk2: %+v", b)
	}
	if got := len(x.Children); got != 6 {
		t.Errorf("children = %d", got)
	}
}

func TestMalformed(t *testing.T) {
	cases := map[string]string{
		"unclosed block":      "\"a\"\n{\n\"b\" \"c\"\n",
		"extra close":         "\"a\" \"b\"\n}\n",
		"unterminated string": "\"a\"\n{\n\"b\" \"c\n}\n",
		"missing value":       "\"a\"\n{\n\"b\"\n}\n",
		"key at eof":          "\"a\" \"b\"\n\"c\"",
		"brace without key":   "{\n}",
		"unterminated cond":   "\"a\" \"b\" [$WIN32\n",
		"close inside nested": "\"a\"\n{\n\"b\"\n{\n}\n",
	}
	for name, text := range cases {
		_, err := Parse([]byte(text))
		if err == nil {
			t.Errorf("%s: expected an error", name)
			continue
		}
		if !strings.Contains(err.Error(), "line ") {
			t.Errorf("%s: error has no line number: %v", name, err)
		}
	}
	_, err := Parse([]byte("\"a\"\n{\n\"b\" \"c\n}\n"))
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("unterminated string should point at line 3: %v", err)
	}
}

func encodeUTF16LE(s string, bom bool) []byte {
	var out []byte
	if bom {
		out = append(out, 0xff, 0xfe)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func TestDecodeText(t *testing.T) {
	s := "\"lang\" { \"Tokens\" { \"x\" \"cafÃ© \U0001F600\" } }"
	if got := DecodeText(encodeUTF16LE(s, true)); got != s {
		t.Errorf("UTF-16LE BOM: %q", got)
	}
	if got := DecodeText(encodeUTF16LE(s, false)); got != s {
		t.Errorf("UTF-16LE no BOM: %q", got)
	}
	le := encodeUTF16LE(s, false)
	be := []byte{0xfe, 0xff}
	for i := 0; i < len(le); i += 2 {
		be = append(be, le[i+1], le[i])
	}
	if got := DecodeText(be); got != s {
		t.Errorf("UTF-16BE BOM: %q", got)
	}
	if got := DecodeText([]byte(utf8BOM + s)); got != s {
		t.Errorf("UTF-8 BOM: %q", got)
	}
	if got := DecodeText([]byte(s)); got != s {
		t.Errorf("UTF-8: %q", got)
	}
	if _, err := Parse(encodeUTF16LE(s, true)); err == nil {
		t.Error("Parse should reject UTF-16 input")
	}
}

func tfDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	return dir
}

func TestItemsGame(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(tfDir(t), "scripts", "items", "items_game.txt"))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	root, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("parsed %d bytes in %v", len(data), time.Since(began))

	if len(root.Children) != 1 || root.Children[0].Key != "items_game" {
		t.Fatalf("root children: %d", len(root.Children))
	}
	ig := root.Get("items_game")
	for _, key := range []string{"items", "prefabs", "attribute_controlled_attached_particles"} {
		if !ig.Get(key).IsBlock() {
			t.Errorf("items_game has no %q block", key)
		}
	}
	groups := ig.Get("attribute_controlled_attached_particles")
	want := map[string]int{
		"cosmetic_unusual_effects": 417,
		"taunt_unusual_effects":    251,
		"weapon_unusual_effects":   4,
		"killstreak_eyeglows":      16,
		"other_particles":          5,
	}
	for group, n := range want {
		if got := len(groups.Get(group).Children); got != n {
			t.Errorf("%s: %d entries, want %d", group, got, n)
		}
	}
	items := ig.Get("items")
	if items.Get("0") == nil || len(items.Children) < 1000 {
		t.Errorf("items block looks wrong: %d children", len(items.Children))
	}
	span := string(data[items.Start:items.End])
	if !strings.HasPrefix(span, `"items"`) || !strings.HasSuffix(span, "}") {
		t.Errorf("items span is off: %q ... %q", span[:20], span[len(span)-20:])
	}
}

func TestLocalization(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(tfDir(t), "resource", "tf_english.txt"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := Parse([]byte(DecodeText(data)))
	if err != nil {
		t.Fatal(err)
	}
	tokens := root.Get("lang").Get("Tokens")
	if len(tokens.Children) < 1000 {
		t.Fatalf("only %d tokens", len(tokens.Children))
	}
	if got := tokens.String("TF_Weapon_Scattergun"); got != "Scattergun" {
		t.Errorf("TF_Weapon_Scattergun = %q", got)
	}
}

func BenchmarkItemsGame(b *testing.B) {
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		b.Skip("TFSWEEP_TF is not set")
	}
	data, err := os.ReadFile(filepath.Join(dir, "scripts", "items", "items_game.txt"))
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}
