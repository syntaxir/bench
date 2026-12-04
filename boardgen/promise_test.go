package boardgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

const parsingSpec = `## Cost

Text.

### Classification

Prose before the table.

| Class | Promise |
|:--|:--|
| Linear | Every parse from the start rule has a cost of at most c · (n + 1) |
| Linear given an environment bound | Every parse has a cost of at most c · K · (L + 1) · (n + 1) |
| Polynomial of degree k | None; an estimate of a bound |
| Unknown | None; the classifier cannot bound the cost |
| Exponential | None; an estimate |

Prose after the table.

### Next
`

const proofSpec = `# Linear Cost

Arata Furukawa · Last revised 2026-12-03

This proof shows the bound.

Lemma 4 is an outline.

## Setting

Not quoted.
`

func series(name, family, class string, degree int, measured string, units ...uint64) PromiseSeries {
	b := func(backend string) PromiseBackend {
		return PromiseBackend{Backend: backend, Sizes: []int{100, 200, 400}, Units: units, Capped: []bool{false, false, false},
			Slopes: []float64{1.004, 1.0}, Measured: measured}
	}
	return PromiseSeries{Name: name, Family: family, Class: class, Degree: degree, InputBytes: []int64{120, 240, 480},
		Backends: []PromiseBackend{b("closure"), b("vm-recursive")}}
}

// TestPromise checks the section: the quoted table and introduction, bound semantics per predicted
// class, Unknown left out of the counts, the worst slopes and the random grammars.
func TestPromise(t *testing.T) {
	x := PromiseExport{Schema: 1, Controls: []PromiseSeries{
		series("list", "E0", "linear", 0, "Linear", 400, 800, 1600),
		series("restart", "E1", "polynomial", 2, "Linear", 400, 800, 1600),
		series("cubic", "E1", "polynomial", 2, "Poly(3)", 1e3, 8e3, 64e3),
		series("open", "E2", "unknown", 0, "Poly(2)", 1e3, 4e3, 16e3),
		series("env", "E3", "linear given an environment bound", 0, "Poly(2)", 1e3, 4e3, 16e3),
		series("blowup", "E4", "exponential", 0, "Exp", 10, 1e3, 1e7),
	}, Random: PromiseRandom{Seeds: 152, Generated: 150, Linear: 90, LinearPassed: 90}}
	x.Controls[5].Backends[0].Capped[2], x.Controls[5].Backends[1].Capped[2] = true, true
	x.Controls[2].Backends[0].Slopes, x.Controls[2].Backends[1].Slopes = []float64{3, 3.004}, []float64{3, 3.004}
	data, _ := json.Marshal(x)
	p, err := Promise(data, PromiseSources{Parsing: []byte(parsingSpec), Proof: []byte(proofSpec), ParsingLink: "P", ProofLink: "Q"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Classes) != 5 || p.Classes[2].Class != board.ClassPolynomial || p.Source != "P#classification" {
		t.Errorf("classes: %+v %s", p.Classes, p.Source)
	}
	if p.ProofStatus != "This proof shows the bound.\n\nLemma 4 is an outline." {
		t.Errorf("proof status: %q", p.ProofStatus)
	}
	want := []string{"true", "true", "false", "", "false", "true"}
	for i, c := range p.Controls {
		got := ""
		if c.Holds != nil {
			got = map[bool]string{true: "true", false: "false"}[*c.Holds]
		}
		if got != want[i] {
			t.Errorf("%s: holds %s, want %s", c.Grammar, got, want[i])
		}
	}
	if p.Held != 3 || p.Total != 5 || len(p.ByClass) != 4 || p.ByClass[0] != (board.PromiseCount{Class: board.ClassLinear, Promise: true, Held: 1, Total: 1}) ||
		p.ByClass[2] != (board.PromiseCount{Class: board.ClassPolynomial, Held: 1, Total: 2}) {
		t.Errorf("counts: %d of %d %+v", p.Held, p.Total, p.ByClass)
	}
	if c := p.Controls[2]; *c.PredictedDegree != 2 || *c.Measured.Degree != 3 || *c.Measured.Slope != 3 || c.Points[1].InputBytes != 240 {
		t.Errorf("cubic: %+v", c)
	}
	if c := p.Controls[5]; c.Points[2].Outcome != board.OutcomeControlledStop || c.Points[1].Outcome != "" {
		t.Errorf("capped: %+v", c.Points)
	}
	if len(p.WorstSlopes) != 5 || p.WorstSlopes[1] != (board.WorstSlope{Set: "E1", Measure: board.MeasureUnits, Slope: 3, Case: "cubic"}) {
		t.Errorf("worst slopes: %+v", p.WorstSlopes)
	}
	if r := p.RandomGrammars; r.Grammars != 152 || r.Held != 90 || r.Seed != "0 to 149 and 2 seeds that once found a false class" {
		t.Errorf("random: %+v", r)
	}

	x.Controls[0].Backends[1].Units = []uint64{400, 800, 1601}
	data, _ = json.Marshal(x)
	if _, err := Promise(data, PromiseSources{Parsing: []byte(parsingSpec), Proof: []byte(proofSpec)}); err == nil || !strings.Contains(err.Error(), "control list") {
		t.Errorf("backends that disagree: %v", err)
	}
	if _, err := Promise([]byte(`{"schema":1}`), PromiseSources{Parsing: []byte(strings.Replace(parsingSpec, "| Unknown |", "| Open |", 1)), Proof: []byte(proofSpec)}); err == nil {
		t.Error("a table without the class Unknown was accepted")
	}
}
