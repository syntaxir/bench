package boardgen

import (
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// TestInputSizes checks the sizes of the contests' inputs from the input lines of the go, ts and
// wedge parts, and that two parts may not name different bytes for one contest's input.
func TestInputSizes(t *testing.T) {
	h := func(lines ...string) Header {
		return ReadHeader([]byte("# input: " + strings.Join(lines, "\n# input: ") + "\n"))
	}
	parts := []PartHeader{
		{"go", h("JSON 262000 sha256:aa", "Recovery 90000 sha256:bb", "Unused 5 sha256:cc")},
		{"ts", h("JSON 262000 sha256:aa")},
		{"wedge", h("wedge/json/short 999 sha256:dd")},
	}
	size, err := InputSizes(parts)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		k    board.ContestKey
		want int64
	}{
		{board.ContestKey{Grammar: "json", InputName: "JSON document, 256 KB", OutputClass: board.ClassMatching}, 262000},
		{board.ContestKey{Grammar: "minilang", InputName: "program, 300 functions, with errors"}, 90000},
		{board.ContestKey{Grammar: "json", InputName: "wedge input, at most 1 KB"}, 999},
	} {
		if n, err := size(c.k); err != nil || n != c.want {
			t.Errorf("%+v: %d %v, want %d", c.k, n, err, c.want)
		}
	}
	if _, err := size(board.ContestKey{Grammar: "csv", InputName: "CSV, 5000 records"}); err == nil {
		t.Error("a contest without an input line has a size")
	}
	parts[1].Header = h("JSON 262000 sha256:ee")
	if _, err := InputSizes(parts); err == nil {
		t.Error("two parts measured different bytes for one input")
	}
	parts[1].Header = h("JSON 262000")
	if _, err := InputSizes(parts); err == nil {
		t.Error("an input line without a digest was accepted")
	}
}
