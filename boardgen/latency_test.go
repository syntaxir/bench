package boardgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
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
	docs := map[string]int64{"CSV": 4200000}
	if _, err := EditLatencies(rows, 100000, nil); err == nil || !strings.Contains(err.Error(), "no input line document/CSV") {
		t.Errorf("a row without its document's size: %v", err)
	}
	ls, err := EditLatencies(rows, 100000, docs)
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 {
		t.Fatalf("latencies: %+v", ls)
	}
	l := ls[0]
	if l.Kind != "edit" || l.Grammar != "csv" || l.EditKind != "same-length" || l.Entrant != "syntaxir/go/generated" || l.DocumentLines != 100000 || l.InputBytes != 4200000 {
		t.Errorf("row: %+v", l)
	}
	if l.MedianNs.Kind != board.KindTimed || *l.MedianNs.Value < 1501 || *l.MedianNs.Value > 1506 || *l.P99Ns.Value < 9001 || l.MedianNs.Rounds != 6 {
		t.Errorf("values: %+v %+v", l.MedianNs, l.P99Ns)
	}
	rows["BenchmarkDocumentEdit/JSON/same-length/closure"] = rows["BenchmarkDocumentEdit/CSV/same-length/generated-typed"]
	if _, err := EditLatencies(rows, 100000, docs); err == nil {
		t.Error("an unknown grammar was placed")
	}
}

// TestWarmLatencies takes the short and first-parse rows from the smallest timed rung.
func TestWarmLatencies(t *testing.T) {
	c := freshproc.Case{ID: "json-records", Grammar: "json", Valid: true}
	e, _ := freshproc.EntrantByID("syntaxir/go/closure")
	var sweep, timed []freshproc.Run
	// The runs record the bytes they parsed, which are not the ladder sizes.
	made := map[int]int{1024: 1023, 2048: 1979}
	for _, rung := range []int{1024, 2048} {
		sweep = append(sweep, freshproc.Run{Case: c.ID, Entrant: e.ID, InputBytes: made[rung], Outcome: freshproc.Completes, ParseNs: 10})
		for round := 1; round <= 6; round++ {
			for _, arm := range []string{"head", "control"} {
				x := int64(rung + round)
				timed = append(timed, freshproc.Run{Case: c.ID, Entrant: e.ID, InputBytes: made[rung], Arm: arm, Round: round, Outcome: freshproc.Completes,
					ParseNs: x, FirstNs: 50 * x, P50Ns: x, P99Ns: 3 * x})
			}
		}
	}
	ls, err := WarmLatencies(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{e}, Sweep: sweep, Timed: timed,
		Step: stepOf(made)})
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].Kind != "short" || ls[1].Kind != "first-parse" || ls[0].InputBytes != 1023 {
		t.Fatalf("rows: %+v", ls)
	}
	if v := *ls[0].P99Ns.Value; v < 3*1025 || v > 3*1030 {
		t.Errorf("short p99 %v", v)
	}
	if v := *ls[1].MedianNs.Value; v < 50*1025 || v > 50*1030 || ls[1].P99Ns.Marker != board.MarkerNotMeasured {
		t.Errorf("first parse: %+v", ls[1])
	}
	timed[0].FirstNs = 0
	if _, err := WarmLatencies(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{e}, Sweep: sweep, Timed: timed,
		Step: stepOf(made)}); err == nil {
		t.Error("a cold timed run was accepted")
	}
}
