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
// BenchmarkDocumentEdit/GRAMMAR/KIND/TARGET, on documents of documentLines lines whose sizes in
// bytes documentBytes gives by GRAMMAR (the go part's input lines document/GRAMMAR): per row the
// timed median over the rounds of the run's median edit (p50-ns/op) and of its 99th percentile
// (p99-ns/op), head against control where the row ran the control arm. A row without its document's size fails. Rows of an unknown grammar, kind or target fail, so that a new
// row is placed on purpose.
func EditLatencies(rows map[string]map[string]*Series, documentLines int, documentBytes map[string]int64) ([]board.Latency, error) {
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
		// The control arm is the continuation rule's to give: a row without it has no A/A ratio.
		head, control := rows[name]["head"], rows[name]["control"]
		if head == nil || len(head.P50Ns) == 0 || len(head.P99Ns) == 0 {
			return nil, fmt.Errorf("%s: no percentiles in the head arm", name)
		}
		if control == nil {
			control = &Series{}
		}
		n, ok := documentBytes[f[0]]
		if !ok {
			return nil, fmt.Errorf("%s: no input line document/%s", name, f[0])
		}
		l := board.Latency{Kind: "edit", Grammar: grammar, InputBytes: n, EditKind: f[1], DocumentLines: documentLines, Entrant: entrant,
			MedianNs: Timed(head.P50Ns, control.P50Ns), P99Ns: Timed(head.P99Ns, control.P99Ns)}
		out = append(out, l)
	}
	return out, nil
}

// WarmLatencies builds the short and first-parse rows of the latency section from the scaling
// part's timed runs at the smallest rung of each case, the short input: per entrant, the first parse
// of each fresh process (first-parse: the timed median over the processes, with no 99th percentile,
// which so few processes cannot give) and the repeats after it (short: the timed medians of the
// repeats' median and 99th percentile), head against control.
func WarmLatencies(l Ladder) ([]board.Latency, error) {
	_, timed, err := indexRuns(l)
	if err != nil {
		return nil, err
	}
	var out []board.Latency
	for _, c := range l.Cases {
		for _, e := range l.Entrants {
			smallest := 0
			for k := range timed {
				if k.cas == c.ID && k.entrant == e.ID && (smallest == 0 || k.rung < smallest) {
					smallest = k.rung
				}
			}
			if smallest == 0 {
				continue
			}
			arms := timed[ladderKey{c.ID, e.ID, smallest}]
			var hf, cf, h50, c50, h99, c99 []float64
			for _, r := range arms["head"] {
				if r.FirstNs == 0 {
					return nil, fmt.Errorf("%s %s %d: a timed run that is not warm", c.ID, e.ID, smallest)
				}
				hf, h50, h99 = append(hf, float64(r.FirstNs)), append(h50, float64(r.P50Ns)), append(h99, float64(r.P99Ns))
			}
			for _, r := range arms["control"] {
				cf, c50, c99 = append(cf, float64(r.FirstNs)), append(c50, float64(r.P50Ns)), append(c99, float64(r.P99Ns))
			}
			n := l.Size(c, smallest)
			out = append(out,
				board.Latency{Kind: "short", Grammar: c.Grammar, InputBytes: n, Entrant: e.ID, MedianNs: Timed(h50, c50), P99Ns: Timed(h99, c99)},
				board.Latency{Kind: "first-parse", Grammar: c.Grammar, InputBytes: n, Entrant: e.ID, MedianNs: Timed(hf, cf),
					P99Ns: board.Value{Marker: board.MarkerNotMeasured}})
		}
	}
	return out, nil
}
