package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syntaxir/bench/stats"
)

func TestRoundsFixed(t *testing.T) {
	r := newRounds(&timedConfig{rounds: 3}, "go", []string{"a", "b"})
	for round := 1; round <= 3; round++ {
		if !r.runs(0) || !r.runs(1) {
			t.Fatalf("round %d: a unit does not run", round)
		}
		if more := r.endRound(round); more != (round < 3) {
			t.Fatalf("round %d: more %v", round, more)
		}
	}
	if r.max() != 3 {
		t.Errorf("max %d", r.max())
	}
	p := &provenance{rounds: 3}
	r.annotate(p)
	if p.rounds != 3 || len(p.extra) != 0 {
		t.Errorf("a fixed capture's header changed: %+v", p)
	}
}

// run drives the rounds with per-row samples: sample(row, arm, round) gives a row's ns/op, and
// units maps each unit to its rows.
func runRounds(t *testing.T, r *rounds, units [][]string, sample func(row, arm string, round int) float64) {
	t.Helper()
	for round := 1; round <= 100; round++ {
		for i, rows := range units {
			if !r.runs(i) {
				continue
			}
			for _, arm := range []string{armHead, armControl} {
				var lines []string
				for _, row := range rows {
					lines = append(lines, fmt.Sprintf("%s-8 \t 100\t %.1f ns/op\t 10 B/op\t 1 allocs/op", row, sample(row, arm, round)))
				}
				r.record(i, arm, lines)
			}
		}
		if !r.endRound(round) {
			return
		}
	}
	t.Fatal("the rounds did not end")
}

func TestRoundsContinuation(t *testing.T) {
	rule := stats.Continuation{MinRounds: 6, MaxRounds: 8, MaxWidth: 0.01, AALimit: 0.015}
	const (
		steady  = "BenchmarkParse/CSV/closure/codepoints"
		jittery = "BenchmarkParse/XML/closure/codepoints"
		// a and b rank in one contest with intervals that overlap and no A/A spread to tie them.
		a = "BenchmarkParse/JSON/closure/codepoints"
		b = "BenchmarkParse/JSON/generated_ast"
		// v is a labelled variant in that contest, which is not ranked and so never overlaps.
		v = "BenchmarkParse/JSON/closure/bytes"
	)
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"steady", "jittery", "a", "b", "v"})
	runRounds(t, r, [][]string{{steady}, {jittery}, {a}, {b}, {v}}, func(row, arm string, round int) float64 {
		switch row {
		case jittery:
			return 1000 + float64(round%2)*100
		case a:
			return 1000 + float64(round%3)
		case b:
			return 1001 + float64(round%3)
		case v:
			return 1001 + float64(round%3)
		}
		return 1000
	})
	want := map[string]struct {
		taken int
		why   string
	}{
		"steady":  {6, "settled"},
		"jittery": {8, "maximum reached; " + jittery + ": " + stats.ReasonWide},
		"a":       {8, "maximum reached; " + a + ": " + stats.ReasonOverlap},
		"b":       {8, "maximum reached; " + b + ": " + stats.ReasonOverlap},
		"v":       {6, "settled"},
	}
	for i, n := range r.names {
		if w := want[n]; r.taken[i] != w.taken || r.why[i] != w.why {
			t.Errorf("%s: %d rounds (%s), want %d (%s)", n, r.taken[i], r.why[i], w.taken, w.why)
		}
	}
	p := &provenance{rounds: 10}
	r.annotate(p)
	if p.rounds != 0 || p.extra[0] != rule.String() || len(p.extra) != 1+len(r.names) || !strings.HasPrefix(p.extra[1], "rounds-taken: steady 6 (settled)") {
		t.Errorf("header lines %q, rounds %d", p.extra, p.rounds)
	}
}

func TestRoundsTieByAA(t *testing.T) {
	rule := stats.Continuation{MinRounds: 6, MaxRounds: 8, MaxWidth: 0.01, AALimit: 0.015}
	const (
		a = "BenchmarkParse/JSON/closure/codepoints"
		b = "BenchmarkParse/JSON/generated_ast"
	)
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"a", "b"})
	// The control of a is 0.5% off its head: the two medians differ by less, a tie, so their
	// overlapping intervals need no more rounds.
	runRounds(t, r, [][]string{{a}, {b}}, func(row, arm string, round int) float64 {
		base := 1000.0
		if row == b {
			base = 1002
		}
		if row == a && arm == armControl {
			base *= 1.005
		}
		return base + float64(round%3)
	})
	for i, n := range r.names {
		if r.taken[i] != 6 || r.why[i] != "settled" {
			t.Errorf("%s: %d rounds (%s), want 6 (settled)", n, r.taken[i], r.why[i])
		}
	}
}
