package boardgen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
)

// editGrammars are the grammars of SyntaxIR's BenchmarkDocumentEdit by the names of its rows.
var editGrammars = map[string]string{"CSV": "csv", "Minilang": "minilang"}

// editTargets are the entrants of BenchmarkDocumentEdit's targets: the engine on each backend, and
// the generated Documents of node values and of typed values.
var editTargets = map[string]string{
	"closure":         "syntaxir/go/closure",
	"bytecode":        "syntaxir/go/vm-recursive",
	"iterative":       "syntaxir/go/vm-iterative",
	"generated":       "syntaxir/go/generated/node",
	"generated-typed": "syntaxir/go/generated",
}

// EditLatencies builds the edit rows of the latency section from the go part's rows of
// BenchmarkDocumentEdit/GRAMMAR/KIND/TARGET, on documents of documentLines lines: per row the
// timed median over the rounds of the run's median edit (p50-ns/op) and of its 99th percentile
// (p99-ns/op), head against control. Rows of an unknown grammar, kind or target fail, so that a new
// row is placed on purpose.
func EditLatencies(rows map[string]map[string]*Series, documentLines int) ([]board.Latency, error) {
	var out []board.Latency
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		rest, ok := strings.CutPrefix(name, "BenchmarkDocumentEdit/")
		if !ok {
			continue
		}
		f := strings.Split(rest, "/")
		if len(f) != 3 {
			return nil, fmt.Errorf("%s: want GRAMMAR/KIND/TARGET", name)
		}
		grammar, ok := editGrammars[f[0]]
		if !ok {
			return nil, fmt.Errorf("%s: unknown grammar %s", name, f[0])
		}
		if f[1] != "same-length" && f[1] != "length-changing" {
			return nil, fmt.Errorf("%s: unknown edit kind %s", name, f[1])
		}
		entrant, ok := editTargets[f[2]]
		if !ok {
			return nil, fmt.Errorf("%s: unknown target %s", name, f[2])
		}
		head, control := rows[name]["head"], rows[name]["control"]
		if head == nil || control == nil || len(head.P50Ns) == 0 || len(head.P99Ns) == 0 {
			return nil, fmt.Errorf("%s: no percentiles in the head and control arms", name)
		}
		l := board.Latency{Kind: "edit", Grammar: grammar, EditKind: f[1], DocumentLines: documentLines, Entrant: entrant,
			MedianNs: Timed(head.P50Ns, control.P50Ns), P99Ns: Timed(head.P99Ns, control.P99Ns)}
		out = append(out, l)
	}
	return out, nil
}
