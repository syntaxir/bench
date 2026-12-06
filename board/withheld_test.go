package board

import (
	"strings"
	"testing"
)

// TestDropWithheld checks that only lines that mention a withheld framework as a word of its own
// leave a raw file, and that the file then says how many left.
func TestDropWithheld(t *testing.T) {
	in := "# commit: abc\nBenchmarkWedge/json/short/pigeon-18 1 5 ns/op\n{\"entrant\":\"participle/go\"}\nBenchmarkWedge/json/short/sxir-18 1 4 ns/op\n# a pigeonhole and xpigeon stay\n"
	out, n := DropWithheld([]byte(in), []string{"pigeon", "participle"})
	want := "# withheld: 2 lines of the frameworks that this board does not publish\n# commit: abc\nBenchmarkWedge/json/short/sxir-18 1 4 ns/op\n# a pigeonhole and xpigeon stay\n"
	if n != 2 || string(out) != want {
		t.Errorf("DropWithheld = %d,\n%s", n, out)
	}
	if out, n := DropWithheld([]byte(in), nil); n != 0 || string(out) != in {
		t.Errorf("nothing withheld: %d lines dropped", n)
	}
}

// TestCheckWithheld checks that every file but board.json that names a withheld framework is
// reported.
func TestCheckWithheld(t *testing.T) {
	files := map[string][]byte{"board.json": []byte(`"pigeon"`), "figures.json": []byte(`{"pigeon": "1×"}`), "results/a.txt": []byte("participle/go"), "results/b.txt": []byte("pigeonhole")}
	err := CheckWithheld(files, []string{"pigeon", "participle"})
	if err == nil || !strings.Contains(err.Error(), "figures.json mentions pigeon") || !strings.Contains(err.Error(), "results/a.txt mentions participle") ||
		strings.Contains(err.Error(), "board.json") || strings.Contains(err.Error(), "b.txt") {
		t.Errorf("CheckWithheld = %v", err)
	}
	if err := CheckWithheld(files, nil); err != nil {
		t.Errorf("nothing withheld: %v", err)
	}
}
