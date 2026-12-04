package boardgen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
)

// Sizes builds the size section from the size part (results-size.txt, SyntaxIR's deterministic
// metrics of the sizes): per grammar, the generated Go parser's source and the program that links
// it, and the generated TypeScript parser's source and its gzipped size; a Go parser is not gzipped
// and a TypeScript parser not linked into a program, so those values are marked not measured. It
// returns the commit that the metrics name, which must be the board's, and refuses metrics of a
// checkout with uncommitted changes.
func Sizes(data []byte) (sizes []board.Size, commit string, err error) {
	vals := map[string]map[string]float64{}
	var order []string
	for i, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 4 && f[0] == "#" && f[1] == "commit":
			if f[3] != "clean" {
				return nil, "", fmt.Errorf("the sizes are of %s, which is not clean", f[2])
			}
			commit = f[2]
		case len(f) >= 4 && f[0] == "size" && f[1] == "runtime":
			// The runtime library alone, which no grammar's row of the section shows.
		case len(f) >= 4 && f[0] == "size":
			v, err := strconv.ParseFloat(f[3], 64)
			if err != nil {
				return nil, "", fmt.Errorf("line %d: %q", i+1, line)
			}
			if vals[f[1]] == nil {
				vals[f[1]] = map[string]float64{}
				order = append(order, f[1])
			}
			vals[f[1]][f[2]] = v
		}
	}
	if commit == "" {
		return nil, "", fmt.Errorf("the sizes name no commit")
	}
	exact := func(g, k string) (board.Value, error) {
		v, ok := vals[g][k]
		if !ok {
			return board.Value{}, fmt.Errorf("%s: no %s", g, k)
		}
		return board.Value{Value: &v, Kind: board.KindExact}, nil
	}
	notMeasured := board.Value{Marker: board.MarkerNotMeasured}
	for _, g := range order {
		src, err1 := exact(g, "go-source")
		bin, err2 := exact(g, "go-binary")
		tsSrc, err3 := exact(g, "ts-raw")
		tsGz, err4 := exact(g, "ts-gzip")
		for _, err := range []error{err1, err2, err3, err4} {
			if err != nil {
				return nil, "", err
			}
		}
		sizes = append(sizes,
			board.Size{Grammar: g, Entrant: "syntaxir/go/generated", GeneratedSourceBytes: src, ProgramBytes: bin, GzipBytes: notMeasured},
			board.Size{Grammar: g, Entrant: "syntaxir/ts/generated", GeneratedSourceBytes: tsSrc, ProgramBytes: notMeasured, GzipBytes: tsGz})
	}
	return sizes, commit, nil
}
