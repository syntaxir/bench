package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormats(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{fmtSig(160.4, 2), "160"},
		{fmtSig(1.84, 2), "1.8"},
		{fmtSig(0.0012345, 3), "0.00123"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// TestFiguresFileRoundTrips checks that figures.json holds every figure and reads back as written,
// and that a file with an unknown field or without figures is refused.
func TestFiguresFileRoundTrips(t *testing.T) {
	values := map[string]string{"run-commit": "01234567", "tree-vs-std": "0.44–0.61×", "ms-json-parse": "5.67 ms"}
	data, err := encodeFigures(values)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeFigures(data)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, values) {
		t.Errorf("read back %v, wrote %v", got, values)
	}
	if _, err := decodeFigures([]byte(`{"figures": {"a": "1"}, "extra": 1}`)); err == nil {
		t.Error("a figures file with an unknown field was read")
	}
	if _, err := decodeFigures([]byte(`{"figures": {}}`)); err == nil {
		t.Error("a figures file without figures was read")
	}
}

// TestChangedFiguresMakeQuotesStale checks that a document quoting a figure is stale once the
// figure's value changes: with boardgen's TestFiguresFollowTheBoard, the negative control of the
// pinned figures.
func TestChangedFiguresMakeQuotesStale(t *testing.T) {
	const name = "generated-vs-closure-codepoints"
	before, after := map[string]string{name: "0.44–0.61×"}, map[string]string{name: "0.04–0.61×"}
	dir := t.TempDir()
	quote := fmt.Sprintf("<!-- fig:%s -->%s<!-- /fig -->\n", name, before[name])
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(quote), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if stale, err := applyFigures(dir, before, false); err != nil || len(stale) != 0 {
		t.Errorf("unchanged figures: stale %v, %v", stale, err)
	}
	stale, err := applyFigures(dir, after, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 {
		t.Errorf("stale = %v: a document quoting the figure is not reported stale for a changed figure", stale)
	}
}

// TestApplyFigures checks the rewrite of the markers in a scratch tree: a stale text is replaced
// and reported, an up-to-date one is left alone, the text around the marker is kept, and a marker
// that names no figure is an error that names it.
func TestApplyFigures(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs", "guide"), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("README.md", "It takes <!-- fig:a -->1.00×<!-- /fig --> and <!-- fig:b -->old<!-- /fig --> time.\n")
	// A temporary tree, not a repository path.
	guide := filepath.Join("docs", "guide", "g.md")
	put(guide, "Same <!-- fig:a -->1.00×<!-- /fig -->.\n")
	put("docs/plain.md", "No figures.\n")
	values := map[string]string{"a": "1.00×", "b": "0.5–0.7×"}
	stale, err := applyFigures(dir, values, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0] != "README.md" {
		t.Errorf("stale = %v, want [README.md]", stale)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if want := "It takes <!-- fig:a -->1.00×<!-- /fig --> and <!-- fig:b -->0.5–0.7×<!-- /fig --> time.\n"; string(got) != want {
		t.Errorf("README.md = %q, want %q", got, want)
	}
	if stale, err = applyFigures(dir, values, false); err != nil || len(stale) != 0 {
		t.Errorf("second pass: stale %v, err %v", stale, err)
	}
	put(guide, "Unknown <!-- fig:nope -->1<!-- /fig -->.\n")
	if _, err = applyFigures(dir, values, false); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown figure: err = %v, want one naming nope", err)
	}
}
