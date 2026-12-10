package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testBase = `{"version":"18.08.58.03",
"families":[
{"items":[[[10,1],[11,199]],[[11,200]]]}
],
"templates":{
"10":{"ql":1,"name":"Pistol","stats":{"79":1}},
"11":{"ql":200,"name":"Pistol","stats":{"79":1}},
"20":{"ql":5,"name":"Single","stats":{"79":2}}
}}
`

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func merge(t *testing.T, patches ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	base, err := LoadExport(writeFile(t, dir, "base.json", testBase))
	if err != nil {
		t.Fatal(err)
	}
	var loaded []*Patch
	for i, content := range patches {
		p, err := LoadPatch(writeFile(t, dir, "p"+string(rune('a'+i))+".json", content))
		if err != nil {
			return "", err
		}
		loaded = append(loaded, p)
	}
	if err := Merge(base, loaded); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := base.WriteCompact(&out); err != nil {
		t.Fatal(err)
	}
	return out.String(), nil
}

func TestRoundTrip(t *testing.T) {
	out, err := merge(t)
	if err != nil {
		t.Fatal(err)
	}
	if out != testBase {
		t.Errorf("output differs from base:\n%s", out)
	}
}

func TestMerge(t *testing.T) {
	out, err := merge(t,
		`{"templates":{"30":{"name":"New <&>","ql":7,"froob_friendly":true,"buffs":{"18":[5,-3],"17":1},"stats":{"79":3,"0":1},"types":["Wrists"]}}}`,
		`{"templates":{"40":{"name":"Low"},"41":{"name":"High"}},"families":[{"name":"Fam","items":[[[40,1],[41,100]]]}]}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":"18.08.58.05",
"families":[
{"items":[[[10,1],[11,199]],[[11,200]]]},
{"name":"Fam","items":[[[40,1],[41,100]]]}
],
"templates":{
"10":{"ql":1,"name":"Pistol","stats":{"79":1}},
"11":{"ql":200,"name":"Pistol","stats":{"79":1}},
"20":{"ql":5,"name":"Single","stats":{"79":2}},
"30":{"ql":7,"name":"New <&>","types":["Wrists"],"buffs":{"17":1,"18":[5,-3]},"stats":{"0":1,"79":3},"froob_friendly":true},
"40":{"name":"Low","stats":{}},
"41":{"name":"High","stats":{}}
}}
`
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string][]string{
		"already exists":          {`{"templates":{"20":{"name":"X","ql":1}}}`},
		"already exists in ":      {`{"templates":{"30":{"name":"X","ql":1}}}`, `{"templates":{"30":{"name":"Y","ql":1}}}`},
		"duplicate key":           {`{"templates":{"30":{"name":"X","ql":1},"30":{"name":"Y","ql":1}}}`},
		"does not exist":          {`{"families":[{"items":[[[99,1]]]}]}`},
		"already in family 1":     {`{"families":[{"items":[[[11,1]]]}]}`},
		"already in family 1 of":  {`{"templates":{"30":{"name":"X"}},"families":[{"items":[[[30,1]]]},{"items":[[[30,2]]]}]}`},
		"outside 1..500":          {`{"families":[{"items":[[[20,501]]]}]}`},
		"above high QL":           {`{"families":[{"items":[[[20,9],[20,8]]]}]}`},
		"steps instead":           {`{"families":[{"items":[[[20,1],[20,2],[20,3]]]}]}`},
		"no ql":                   {`{"templates":{"30":{"name":"X"}}}`},
		"unknown key":             {`{"version":"1","templates":{"30":{"name":"X","ql":1}}}`},
		"unknown field":           {`{"templates":{"30":{"name":"X","ql":1,"qL":2}}}`},
		"unknown field \"Items\"": {`{"families":[{"Items":[[[20,1]]]}]}`},
		"name missing":            {`{"templates":{"30":{"ql":1}}}`},
		"invalid AOID":            {`{"templates":{"030":{"name":"X","ql":1}}}`},
		"adds nothing":            {`{}`},
		"not an integer":          {`{"templates":{"30":{"name":"X","ql":1,"buffs":{"17":[]}}}}`},
	}
	for want, patches := range cases {
		_, err := merge(t, patches...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got error %v, want one containing %q", patches, err, want)
		}
	}
}

func TestBumpVersion(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"18.08.58.03", 4, "18.08.58.07"},
		{"18.08.58.03", 0, "18.08.58.03"},
		{"18.08.58.09", 1, "18.08.58.10"},
	} {
		got, err := BumpVersion(c.in, c.n)
		if err != nil || got != c.want {
			t.Errorf("BumpVersion(%q, %d) = %q, %v; want %q", c.in, c.n, got, err, c.want)
		}
	}
	for _, in := range []string{"18.08.58", "18.08.58.3", "18.08.58.003"} {
		if _, err := BumpVersion(in, 1); err == nil {
			t.Errorf("BumpVersion(%q) accepted", in)
		}
	}
	if _, err := BumpVersion("18.08.58.98", 2); err == nil {
		t.Error("overflow accepted")
	}
}

func TestUpdateSHA256SUMS(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "SHA256SUMS", "aa  rk4-items.json\nbb  rk5-items.json\ncc  rk4-items.json.version\ndd  *rk5-items.json.version\nee  rk5-not-in-game.json\nff  rk5-items.json\n")
	err := updateSHA256SUMS(path, map[string]string{"rk5-items.json": "11", "rk5-items.json.version": "22", "rk5-items.json.gz": "33"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "aa  rk4-items.json\n11  rk5-items.json\ncc  rk4-items.json.version\n22  rk5-items.json.version\nee  rk5-not-in-game.json\n33  rk5-items.json.gz\n"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
