package workloads

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// manifest writes a manifest and the inputs a, b and c into a temporary directory.
func manifest(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"ts/a.txt", "matrix/x/b.txt", "matrix/x/c.txt"} {
		path := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("input"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const valid = `{
  "version": 1,
  "documentLines": 100000,
  "go": [{"name": "A", "grammar": "g/a.sxir", "input": "ts/a.txt"}, {"name": "R", "grammar": "g/a.sxir", "input": "matrix/x/b.txt", "partial": true}],
  "ts": [{"name": "A", "grammar": "g/a.sxir", "input": "ts/a.txt"}],
  "matrix": [
    {"name": "x", "grammar": "g/x.sxir", "gen": ["-types"], "program": "parse", "inputs": ["matrix/x/b.txt"]},
    {"name": "x-stream", "grammar": "g/x.sxir", "gen": ["-types"], "extra": ["-stream"], "program": "stream", "inputs": ["matrix/x/c.txt"]}
  ],
  "settings": [
    {"profile": "speed", "flag": "guards", "value": 0, "state": "adopted", "args": ["-optimize", "speed", "-no-opt", "guards"], "go": true},
    {"profile": "size", "flag": "guards", "value": 0, "state": "adopted", "args": ["-optimize", "size", "-no-opt", "guards"], "go": true},
    {"profile": "speed", "flag": "class-tables", "value": 5, "state": "adopted", "args": ["-optimize", "speed", "-opt", "class-tables=5"], "go": true}
  ]
}`

func TestLoad(t *testing.T) {
	dir := manifest(t, valid)
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.TS) != 1 || m.TS[0].Name != "A" || m.Path(m.TS[0].Input) != filepath.Join(dir, "ts", "a.txt") {
		t.Errorf("TS = %+v", m.TS)
	}
	if m.DocumentLines != 100000 {
		t.Errorf("document lines %d", m.DocumentLines)
	}
	if len(m.Go) != 2 || m.Go[0].Partial || !m.Go[1].Partial || m.Path(m.Go[1].Input) != filepath.Join(dir, "matrix", "x", "b.txt") {
		t.Errorf("Go = %+v", m.Go)
	}
	if got := strings.Join(m.RowNames(), " "); got != "x x-stream" {
		t.Errorf("rows = %s", got)
	}
	if r, ok := m.Row("x-stream"); !ok || r.Program != "stream" || strings.Join(r.Extra, " ") != "-stream" {
		t.Errorf("row x-stream = %+v, %v", r, ok)
	}
	if _, ok := m.Row("y"); ok {
		t.Error("an unknown row was found")
	}
	if got := strings.Join(m.Profiles(), " "); got != "speed size" || len(m.Settings) != 3 || m.Settings[2].Value != 5 {
		t.Errorf("profiles %s, settings %+v", got, m.Settings)
	}
}

// TestLoadRefuses checks that a manifest of another version, with an unknown program, a missing
// input, a row without inputs, a row or a setting named twice, or a setting whose options do not
// start with its profile is refused.
func TestLoadRefuses(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"version":       {`"version": 1`, `"version": 2`, "version 2"},
		"program":       {`"program": "stream"`, `"program": "edit"`, "unknown program"},
		"input":         {`"matrix/x/c.txt"`, `"matrix/x/d.txt"`, "missing input"},
		"no inputs":     {`"inputs": ["matrix/x/c.txt"]`, `"inputs": []`, "no inputs"},
		"twice":         {`"name": "x-stream"`, `"name": "x"`, "twice"},
		"go twice":      {`"name": "R"`, `"name": "A"`, "Go workload A twice"},
		"go input":      {`"input": "matrix/x/b.txt", "partial"`, `"input": "go/r.txt", "partial"`, "missing input"},
		"setting twice": {`"profile": "size", "flag": "guards"`, `"profile": "speed", "flag": "guards"`, "twice"},
		"setting args":  {`"args": ["-optimize", "size",`, `"args": ["-optimize", "speed",`, "do not start with -optimize size"},
	} {
		_, err := Load(manifest(t, strings.Replace(valid, c.old, c.new, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one containing %q", name, err, c.want)
		}
	}
}

// TestDescribe checks the size and SHA-256 of an input and that its header form reads back.
func TestDescribe(t *testing.T) {
	m, err := Load(manifest(t, valid))
	if err != nil {
		t.Fatal(err)
	}
	in, err := m.Describe("A", m.Go[0].Input)
	if err != nil {
		t.Fatal(err)
	}
	// The SHA-256 of "input".
	want := "A 5 sha256:c96c6d5be8d08a12e7b5cdc1b207fa6b2430974c86803d8891675e76fd992c20"
	if in.String() != want {
		t.Errorf("input = %s, want %s", in, want)
	}
	back, err := ParseInput(in.String())
	if err != nil || back != in {
		t.Errorf("ParseInput(%s) = %+v, %v", in, back, err)
	}
	for _, bad := range []string{"A 5", "A x sha256:" + strings.Repeat("0", 64), "A 5 sha256:abc", "A 5 md5:" + strings.Repeat("0", 64), "A 5 sha256:" + strings.Repeat("G", 64)} {
		if _, err := ParseInput(bad); err == nil {
			t.Errorf("ParseInput(%q) accepted", bad)
		}
	}
}
