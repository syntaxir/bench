package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// boardCommit serves the files of a board version at /COMMIT/PATH, with a manifest over files, which
// edit may change after the manifest is made. It returns the server and the commit.
func boardCommit(t *testing.T, files map[string][]byte, edit func(map[string][]byte)) (*httptest.Server, string) {
	t.Helper()
	fixture, err := os.ReadFile("../../board/testdata/board-fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := board.Decode(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if files["board.json"] == nil {
		files["board.json"] = fixture
	}
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := board.NewManifest(dir, b.Run.SyntaxIR, b.Run.Harness)
	if err != nil {
		t.Fatal(err)
	}
	if files[board.ManifestName], err = board.Encode(m); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(files)
	}
	commit := strings.Repeat("c", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/"+commit+"/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv, commit
}

// syntaxirTree returns a scratch SyntaxIR checkout with site/ and a document quoting figure a.
func syntaxirTree(t *testing.T) string {
	t.Helper()
	main := t.TempDir()
	for _, d := range []string{"site", "docs"} {
		if err := os.Mkdir(filepath.Join(main, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(main, "README.md"), []byte("It takes <!-- fig:a -->old<!-- /fig -->.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return main
}

// TestPin pins a board version: the pin names the commit and the digest of its manifest, the copy of
// the figures is the commit's figures.json, and the quoted figure takes its value.
func TestPin(t *testing.T) {
	figures := []byte(`{"figures": {"a": "0.50×"}}` + "\n")
	files := map[string][]byte{"figures.json": figures}
	srv, commit := boardCommit(t, files, nil)
	main := syntaxirTree(t)
	if err := pinCmd([]string{"-main", main, "-commit", commit, "-raw", srv.URL}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(main, filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	p, err := board.DecodePin(data)
	if err != nil || p.Commit != commit || p.ManifestSHA256 != board.Digest(files[board.ManifestName]) || p.Repository != board.PinRepository {
		t.Errorf("pin %s: %v", data, err)
	}
	if got, _ := os.ReadFile(filepath.Join(main, filepath.FromSlash(figuresCopy))); string(got) != string(figures) {
		t.Errorf("site/figures.json = %s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(main, "README.md")); string(got) != "It takes <!-- fig:a -->0.50×<!-- /fig -->.\n" {
		t.Errorf("README.md = %s", got)
	}
}

// TestPinRefuses refuses a board version whose files differ from its manifest, or whose board names
// other commits than the manifest, before it writes anything into the checkout.
func TestPinRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(map[string][]byte)
		want string
	}{
		{"figures changed", func(f map[string][]byte) { f["figures.json"] = []byte(`{"figures": {"a": "9.99×"}}` + "\n") }, "figures.json"},
		{"board changed", func(f map[string][]byte) { f["board.json"] = append(f["board.json"], ' ') }, "board.json"},
		{"other commits", func(f map[string][]byte) {
			m, err := board.DecodeManifest(f[board.ManifestName])
			if err != nil {
				t.Fatal(err)
			}
			m.SyntaxIR.Commit = strings.Repeat("f", 40)
			if f[board.ManifestName], err = board.Encode(m); err != nil {
				t.Fatal(err)
			}
		}, "different commits"},
		{"no manifest", func(f map[string][]byte) { f[board.ManifestName] = []byte("{}") }, "manifest"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, commit := boardCommit(t, map[string][]byte{"figures.json": []byte(`{"figures": {"a": "0.50×"}}` + "\n")}, c.edit)
			main := syntaxirTree(t)
			err := pinCmd([]string{"-main", main, "-commit", commit, "-raw", srv.URL})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("pin: %v, want an error naming %q", err, c.want)
			}
			if _, err := os.Stat(filepath.Join(main, filepath.FromSlash(pinFile))); !os.IsNotExist(err) {
				t.Errorf("the pin was written: %v", err)
			}
		})
	}
	if err := pinCmd([]string{"-main", t.TempDir(), "-commit", "abc"}); err == nil || !strings.Contains(err.Error(), "full commit") {
		t.Errorf("a short commit: %v", err)
	}
}

// TestPinRefusesAMissingFigure refuses a board version without a figure that the checkout quotes,
// and leaves the checkout untouched: no pin, no copy of the figures, the quote as it was.
func TestPinRefusesAMissingFigure(t *testing.T) {
	srv, commit := boardCommit(t, map[string][]byte{"figures.json": []byte(`{"figures": {"b": "0.50×"}}` + "\n")}, nil)
	main := syntaxirTree(t)
	if err := pinCmd([]string{"-main", main, "-commit", commit, "-raw", srv.URL}); err == nil || !strings.Contains(err.Error(), "quotes figures that the results do not give: a") {
		t.Errorf("pin: %v, want an error naming figure a", err)
	}
	for _, path := range []string{pinFile, figuresCopy} {
		if _, err := os.Stat(filepath.Join(main, filepath.FromSlash(path))); !os.IsNotExist(err) {
			t.Errorf("%s was written: %v", path, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(main, "README.md")); string(got) != "It takes <!-- fig:a -->old<!-- /fig -->.\n" {
		t.Errorf("README.md = %s", got)
	}
}
