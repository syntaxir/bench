package boardgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// TestEditLatencies reads the percentiles of the Document edit rows into the latency section.
func TestEditLatencies(t *testing.T) {
	var b strings.Builder
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			fmt.Fprintf(&b, "arm: %s\nround: %d\n", arm, round)
			fmt.Fprintf(&b, "BenchmarkDocumentEdit/CSV/same-length/generated-typed-18 100 %d ns/op %d p50-ns/op %d p99-ns/op 10 B/op 1 allocs/op\n", 2000+round, 1500+round, 9000+round)
			fmt.Fprintf(&b, "BenchmarkParse/JSON/closure/codepoints-18 100 5 ns/op\n")
		}
	}
	rows := ReadBenchfmt([]byte(b.String()))
	ls, err := EditLatencies(rows, 100000)
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 {
		t.Fatalf("latencies: %+v", ls)
	}
	l := ls[0]
	if l.Kind != "edit" || l.Grammar != "csv" || l.EditKind != "same-length" || l.Entrant != "syntaxir/go/generated" || l.DocumentLines != 100000 {
		t.Errorf("row: %+v", l)
	}
	if l.MedianNs.Kind != board.KindTimed || *l.MedianNs.Value < 1501 || *l.MedianNs.Value > 1506 || *l.P99Ns.Value < 9001 || l.MedianNs.Rounds != 6 {
		t.Errorf("values: %+v %+v", l.MedianNs, l.P99Ns)
	}
	rows["BenchmarkDocumentEdit/JSON/same-length/closure"] = rows["BenchmarkDocumentEdit/CSV/same-length/generated-typed"]
	if _, err := EditLatencies(rows, 100000); err == nil {
		t.Error("an unknown grammar was placed")
	}
}
