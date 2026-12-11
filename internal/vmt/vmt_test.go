package vmt

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"tfsweep/internal/kv"
)

const weaponSkin = "WeaponSkin"

// Fixtures in testdata are materials from the game's VPKs, below materials/models/:
//   - weapons/c_models/c_wrench/c_wrench.vmt and weapons/c_items/c_scattergun.vmt (as
//     c_items_scattergun.vmt, which has no WeaponSkin proxy);
//   - weapons/c_models/c_rocketlauncher/c_rocketlauncher_factory_new.vmt, a war paint wear material
//     whose WeaponSkin block opens on the line of its name and nests many blocks;
//   - player/items/all_class/yeti_hardhat/yeti_hardhat.vmt (Yeti Park Hardhat), the only material in
//     the game files with a commented-out WeaponSkin block beside a live one.

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkRemoval(t *testing.T, name string, in, out []byte, proxy string) {
	t.Helper()
	if _, err := kv.Parse(out); err != nil {
		t.Errorf("%s: result does not parse: %v", name, err)
		return
	}
	if has, err := HasProxy(out, proxy); err != nil || has {
		t.Errorf("%s: result still has %s (err %v)", name, proxy, err)
	}
	prefix := 0
	for prefix < len(out) && in[prefix] == out[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(out)-prefix && in[len(in)-1-suffix] == out[len(out)-1-suffix] {
		suffix++
	}
	if prefix+suffix != len(out) {
		t.Errorf("%s: more than one region changed", name)
		return
	}
	removed := in[prefix : len(in)-suffix]
	root, err := kv.Parse(removed)
	if err != nil || len(root.Children) != 1 || !strings.EqualFold(root.Children[0].Key, proxy) {
		t.Errorf("%s: removed text is not a single %s entry: %q", name, proxy, removed)
	}
}

func TestRemoveFromRealMaterials(t *testing.T) {
	for _, name := range []string{"c_wrench.vmt", "c_rocketlauncher_factory_new.vmt", "yeti_hardhat.vmt"} {
		in := readTestdata(t, name)
		has, err := HasProxy(in, weaponSkin)
		if err != nil || !has {
			t.Errorf("%s: HasProxy = %v, %v", name, has, err)
			continue
		}
		out, removed, err := RemoveProxy(in, "weaponskin")
		if err != nil || !removed {
			t.Errorf("%s: RemoveProxy = %v, %v", name, removed, err)
			continue
		}
		checkRemoval(t, name, in, out, weaponSkin)
	}
}

func TestRemoveExactBytes(t *testing.T) {
	in := readTestdata(t, "c_wrench.vmt")
	// The checkout decides the line endings (the repository stores LF).
	nl := "\n"
	if bytes.Contains(in, []byte("\r\n")) {
		nl = "\r\n"
	}
	block := "\t\t\"WeaponSkin\"" + nl + "\t\t{" + nl + "\t\t}" + nl
	if bytes.Count(in, []byte(block)) != 1 {
		t.Fatal("fixture does not contain the expected block")
	}
	want := bytes.Replace(in, []byte(block), nil, 1)
	out, removed, err := RemoveProxy(in, weaponSkin)
	if err != nil || !removed {
		t.Fatalf("RemoveProxy = %v, %v", removed, err)
	}
	if !bytes.Equal(out, want) {
		t.Errorf("unexpected result:\n%s", out)
	}
}

func TestCommentedProxyIsKept(t *testing.T) {
	in := readTestdata(t, "yeti_hardhat.vmt")
	out, _, err := RemoveProxy(in, weaponSkin)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("//\t\t\"WeaponSkin\"")) {
		t.Error("the commented-out WeaponSkin block should be left alone")
	}
}

func TestNestedInEmpty(t *testing.T) {
	in := "\"VertexLitGeneric\"\r\n{\r\n\t\"$basetexture\" \"x\"\r\n\t\"Proxies\"\r\n\t{\r\n" +
		"\t\t\"Empty\"\r\n\t\t{\r\n\t\t\t\"WeaponSkin\"\r\n\t\t\t{\r\n\t\t\t}\r\n\t\t}\r\n" +
		"\t\t\"invis\"\r\n\t\t{\r\n\t\t}\r\n\t}\r\n}\r\n"
	want := "\"VertexLitGeneric\"\r\n{\r\n\t\"$basetexture\" \"x\"\r\n\t\"Proxies\"\r\n\t{\r\n" +
		"\t\t\"Empty\"\r\n\t\t{\r\n\t\t}\r\n" +
		"\t\t\"invis\"\r\n\t\t{\r\n\t\t}\r\n\t}\r\n}\r\n"
	if has, err := HasProxy([]byte(in), weaponSkin); err != nil || !has {
		t.Fatalf("HasProxy = %v, %v", has, err)
	}
	out, removed, err := RemoveProxy([]byte(in), weaponSkin)
	if err != nil || !removed {
		t.Fatalf("RemoveProxy = %v, %v", removed, err)
	}
	if string(out) != want {
		t.Errorf("got:\n%q\nwant:\n%q", out, want)
	}
}

func TestWithoutProxy(t *testing.T) {
	in := readTestdata(t, "c_items_scattergun.vmt")
	if has, err := HasProxy(in, weaponSkin); err != nil || has {
		t.Errorf("HasProxy = %v, %v", has, err)
	}
	out, removed, err := RemoveProxy(in, weaponSkin)
	if err != nil || removed || !bytes.Equal(out, in) {
		t.Errorf("RemoveProxy changed a material without the proxy (removed %v, err %v)", removed, err)
	}
}

func TestEdgeCases(t *testing.T) {
	cases := []struct {
		name, in, want string
		removed        bool
	}{
		{
			name:    "same line",
			in:      `"LightmappedGeneric" { "Proxies" { "WeaponSkin" { } "Other" { } } }`,
			want:    `"LightmappedGeneric" { "Proxies" {  "Other" { } } }`,
			removed: true,
		},
		{
			name:    "case-insensitive keys and LF",
			in:      "\"x\"\n{\n\t\"proxies\"\n\t{\n\t\t\"WEAPONSKIN\" {}  \n\t}\n}",
			want:    "\"x\"\n{\n\t\"proxies\"\n\t{\n\t}\n}",
			removed: true,
		},
		{
			name:    "two entries",
			in:      "\"x\"\n{\n\t\"Proxies\"\n\t{\n\t\t\"WeaponSkin\"\n\t\t{\n\t\t}\n\t\t\"A\" {}\n\t\t\"WeaponSkin\" {}\n\t}\n}\n",
			want:    "\"x\"\n{\n\t\"Proxies\"\n\t{\n\t\t\"A\" {}\n\t}\n}\n",
			removed: true,
		},
		{
			name: "outside Proxies is not a proxy",
			in:   "\"x\"\n{\n\t\"WeaponSkin\" \"1\"\n\t\"Proxies\"\n\t{\n\t\t\"A\" {}\n\t}\n}\n",
			want: "\"x\"\n{\n\t\"WeaponSkin\" \"1\"\n\t\"Proxies\"\n\t{\n\t\t\"A\" {}\n\t}\n}\n",
		},
		{
			name:    "fallback block",
			in:      "\"x\"\n{\n\t\">=dx90\"\n\t{\n\t\t\"Proxies\" { \"WeaponSkin\" {} }\n\t}\n}\n",
			want:    "\"x\"\n{\n\t\">=dx90\"\n\t{\n\t\t\"Proxies\" {  }\n\t}\n}\n",
			removed: true,
		},
	}
	for _, c := range cases {
		out, removed, err := RemoveProxy([]byte(c.in), weaponSkin)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if removed != c.removed || string(out) != c.want {
			t.Errorf("%s: removed %v, got %q, want %q", c.name, removed, out, c.want)
		}
	}
}

func TestMalformed(t *testing.T) {
	bad := []byte("\"x\"\n{\n\t\"Proxies\"\n\t{\n")
	if _, _, err := RemoveProxy(bad, weaponSkin); err == nil {
		t.Error("RemoveProxy accepted an unbalanced file")
	}
	if _, err := HasProxy(bad, weaponSkin); err == nil {
		t.Error("HasProxy accepted an unbalanced file")
	}
}

func TestGameMaterials(t *testing.T) {
	tf := os.Getenv("TFSWEEP_TF")
	if tf == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	vpks, err := filepath.Glob(filepath.Join(tf, "tf2_*_dir.vpk"))
	if err != nil || len(vpks) == 0 {
		t.Fatalf("no game VPKs in %s (%v)", tf, err)
	}
	var withProxy []string
	for _, vpk := range vpks {
		files, err := readVMTs(vpk, weaponSkin)
		if err != nil {
			t.Fatal(err)
		}
		for path, in := range files {
			has, err := HasProxy(in, weaponSkin)
			if err != nil {
				t.Errorf("%s: %v", path, err)
				continue
			}
			if !has {
				continue
			}
			withProxy = append(withProxy, path)
			out, removed, err := RemoveProxy(in, weaponSkin)
			if err != nil || !removed {
				t.Errorf("%s: RemoveProxy = %v, %v", path, removed, err)
				continue
			}
			checkRemoval(t, path, in, out, weaponSkin)
		}
	}
	sort.Strings(withProxy)
	t.Logf("%d materials use WeaponSkin", len(withProxy))
	if len(withProxy) < 100 {
		t.Errorf("only %d materials use WeaponSkin, expected about 174", len(withProxy))
	}
	const sample = "materials/models/workshop/weapons/c_models/c_winger_pistol/c_winger_pistol.vmt"
	if i := sort.SearchStrings(withProxy, sample); i == len(withProxy) || withProxy[i] != sample {
		t.Errorf("%s not found", sample)
	}
}

func TestSetParam(t *testing.T) {
	in := "\"VertexLitGeneric\"\r\n{\r\n\t\"$sheenPassEnabled\" \"1\"\r\n\t$SHEENPASSENABLED 1 [$WIN32]\r\n\t\"$basetexture\" \"x\"\r\n" +
		"\t\"Proxies\"\r\n\t{\r\n\t\t\"Equals\" { \"$sheenPassEnabled\" \"1\" }\r\n\t}\r\n}"
	want := "\"VertexLitGeneric\"\r\n{\r\n\t\"$sheenPassEnabled\" \"0\"\r\n\t\"$SHEENPASSENABLED\" \"0\" [$WIN32]\r\n\t\"$basetexture\" \"x\"\r\n" +
		"\t\"Proxies\"\r\n\t{\r\n\t\t\"Equals\" { \"$sheenPassEnabled\" \"1\" }\r\n\t}\r\n}"
	out, changed, err := SetParam([]byte(in), "$sheenpassenabled", "0")
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	if string(out) != want {
		t.Errorf("got\n%q\nwant\n%q", out, want)
	}

	for _, data := range []string{want, "\"VertexLitGeneric\" { \"$basetexture\" \"x\" }"} {
		out, changed, err := SetParam([]byte(data), "$sheenPassEnabled", "0")
		if err != nil || changed || string(out) != data {
			t.Errorf("%q: changed %v, err %v", data, changed, err)
		}
	}

	// Patch materials keep their parameters in insert and replace blocks.
	patch := "patch { include \"a.vmt\" replace { \"$sheenPassEnabled\" \"1\" } }"
	out, changed, err = SetParam([]byte(patch), "$sheenPassEnabled", "0")
	if err != nil || !changed || string(out) != "patch { include \"a.vmt\" replace { \"$sheenPassEnabled\" \"0\" } }" {
		t.Errorf("patch: %q, changed %v, err %v", out, changed, err)
	}
}

func TestSetParams(t *testing.T) {
	in := "\"VertexLitGeneric\"\r\n{\r\n\t\"$basetexture\" \"x\"\r\n\t$detailscale 4 [$WIN32]\r\n" +
		"\t\"Proxies\"\r\n\t{\r\n\t\t\"WeaponSkin\" { \"$detail\" \"y\" }\r\n\t}\r\n}"
	want := "\"VertexLitGeneric\"\r\n{\r\n\t\"$detail\" \"x\"\r\n\t\"$detailblendmode\" \"3\"\r\n\t\"$basetexture\" \"x\"\r\n\t\"$detailscale\" \"1\" [$WIN32]\r\n" +
		"\t\"Proxies\"\r\n\t{\r\n\t\t\"WeaponSkin\" { \"$detail\" \"y\" }\r\n\t}\r\n}"
	base, ok, err := Param([]byte(in), "$BaseTexture")
	if err != nil || !ok || base != "x" {
		t.Fatalf("Param: %q, %v, %v", base, ok, err)
	}
	if _, ok, err := Param([]byte(in), "$detail"); err != nil || ok {
		t.Errorf("Param read a nested $detail (%v)", err)
	}
	out, err := SetParams([]byte(in), [][2]string{{"$detail", base}, {"$detailscale", "1"}, {"$detailblendmode", "3"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Errorf("got\n%q\nwant\n%q", out, want)
	}

	out, err = SetParams([]byte("\"VertexLitGeneric\" {\n\t\"$a\" \"1\"\n}"), [][2]string{{"$a", "2"}, {"$b", "3"}})
	if err != nil || string(out) != "\"VertexLitGeneric\" {\n\t\"$b\" \"3\"\n\t\"$a\" \"2\"\n}" {
		t.Errorf("LF: %q, %v", out, err)
	}
	if _, err := SetParams([]byte("\"$a\" \"1\""), [][2]string{{"$a", "2"}}); err == nil {
		t.Error("no error for a material without a shader block")
	}
}
