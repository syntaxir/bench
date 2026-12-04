package boardgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSizes reads the saved size part: two entrants per grammar, with their commit.
func TestSizes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "results", "results-size.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sizes, commit, err := Sizes(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit) != 40 || len(sizes) == 0 || len(sizes)%2 != 0 {
		t.Fatalf("commit %q, %d sizes", commit, len(sizes))
	}
	csv := sizes[2]
	if csv.Grammar != "csv" || csv.Entrant != "syntaxir/go/generated" || *csv.GeneratedSourceBytes.Value != 29793 || *csv.ProgramBytes.Value != 2426194 || csv.GzipBytes.Marker == "" {
		t.Errorf("csv go: %+v", csv)
	}
	if ts := sizes[3]; *ts.GzipBytes.Value != 7418 || ts.ProgramBytes.Marker == "" {
		t.Errorf("csv ts: %+v", ts)
	}
	if _, _, err := Sizes([]byte(strings.Replace(string(data), " clean", " dirty", 1))); err == nil {
		t.Error("sizes of a dirty checkout were accepted")
	}
	if _, _, err := Sizes([]byte(strings.Replace(string(data), "size csv ts-gzip", "size csv ts-gz", 1))); err == nil {
		t.Error("a missing size was accepted")
	}
}
