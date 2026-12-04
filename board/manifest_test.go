package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	commitA = "0123456789abcdef0123456789abcdef01234567"
	commitB = "89abcdef0123456789abcdef0123456789abcdef"
)

// writeCommit writes the files of a board commit into a temporary directory.
func writeCommit(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, s := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestNewManifest(t *testing.T) {
	dir := writeCommit(t, map[string]string{
		"board.json": "{}", "RESULTS.md": "# R\n", "figures.json": "{}",
		"results/results.txt": "x", ManifestName: "ignored",
	})
	m, err := NewManifest(dir, Commit{"https://github.com/syntaxir/syntaxir", commitA}, Commit{PinRepository, commitB})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range m.Files {
		paths = append(paths, f.Path)
	}
	if got := strings.Join(paths, " "); got != "RESULTS.md board.json figures.json results/results.txt" {
		t.Fatalf("paths %q", got)
	}
	data, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := back.Check("results/results.txt", []byte("x")); err != nil {
		t.Error(err)
	}
	for p, content := range map[string]string{"results/results.txt": "y", "board.json": "{} ", "other": "{}"} {
		if err := back.Check(p, []byte(content)); err == nil {
			t.Errorf("Check(%q, %q) accepted", p, content)
		}
	}

	if _, err := NewManifest(writeCommit(t, map[string]string{"board.json": "{}", "RESULTS.md": ""}), m.SyntaxIR, m.Harness); err == nil || !strings.Contains(err.Error(), "missing figures.json") {
		t.Errorf("a commit without figures.json: %v", err)
	}
	if err := os.Symlink("board.json", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewManifest(dir, m.SyntaxIR, m.Harness); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a symbolic link: %v", err)
	}
}

func TestManifestRejects(t *testing.T) {
	sum := strings.Repeat("a", 64)
	base := func() *Manifest {
		return &Manifest{Schema: SchemaVersion,
			SyntaxIR: Commit{"https://github.com/syntaxir/syntaxir", commitA}, Harness: Commit{PinRepository, commitB},
			Files: []File{{"RESULTS.md", sum, 1}, {"board.json", sum, 1}, {"figures.json", sum, 1}}}
	}
	if err := base().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		edit func(m *Manifest)
		want string
	}{
		{"absolute", func(m *Manifest) { m.Files = append(m.Files, File{"/etc/passwd", sum, 1}) }, "absolute path"},
		{"dotdot", func(m *Manifest) { m.Files = append(m.Files, File{"results/../../x", sum, 1}) }, `element ".."`},
		{"dot", func(m *Manifest) { m.Files = append(m.Files, File{"results/./x", sum, 1}) }, `element "."`},
		{"empty element", func(m *Manifest) { m.Files = append(m.Files, File{"results//x", sum, 1}) }, `element ""`},
		{"trailing slash", func(m *Manifest) { m.Files = append(m.Files, File{"results/", sum, 1}) }, `element ""`},
		{"empty", func(m *Manifest) { m.Files = append([]File{{"", sum, 1}}, m.Files...) }, "empty path"},
		{"backslash", func(m *Manifest) { m.Files = append(m.Files, File{`results\x`, sum, 1}) }, "backslash"},
		{"duplicate", func(m *Manifest) { m.Files = append(m.Files, m.Files[2]) }, "duplicate path"},
		{"itself", func(m *Manifest) { m.Files = append(m.Files, File{ManifestName, sum, 1}) }, "lists itself"},
		{"unsorted", func(m *Manifest) { m.Files[0], m.Files[1] = m.Files[1], m.Files[0] }, "not sorted"},
		{"missing", func(m *Manifest) { m.Files = m.Files[1:] }, "missing RESULTS.md"},
		{"bad digest", func(m *Manifest) { m.Files[0].SHA256 = "ABC" }, "not 64 lowercase"},
		{"short commit", func(m *Manifest) { m.Harness.Commit = "89abcdef" }, "full SHA-1"},
		{"schema", func(m *Manifest) { m.Schema = 9 }, "schema 9"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := base()
			c.edit(m)
			if err := m.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate = %v, want %q", err, c.want)
			}
		})
	}
	if _, err := DecodeManifest([]byte(`{"schema":1,"extra":1}`)); err == nil {
		t.Error("DecodeManifest accepted an unknown field")
	}
}

func TestPin(t *testing.T) {
	good := `{"repository": "https://github.com/syntaxir/bench", "commit": "` + commitA + `", "manifestSHA256": "` + strings.Repeat("0", 64) + `"}`
	if _, err := DecodePin([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(good, "syntaxir/bench", "someone/bench", 1),
		strings.Replace(good, commitA, "0123456", 1),
		strings.Replace(good, strings.Repeat("0", 64), "00", 1),
		strings.Replace(good, `"commit"`, `"tag": "x", "commit"`, 1),
	} {
		if _, err := DecodePin([]byte(bad)); err == nil {
			t.Errorf("DecodePin accepted %s", bad)
		}
	}
}
