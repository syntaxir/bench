package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/stats"
)

func TestRoundsFixed(t *testing.T) {
	r := newRounds(&timedConfig{rounds: 3}, "go", []string{"a", "b"})
	if err := r.plan(); err != nil {
		t.Fatal(err)
	}
	for round := 1; round <= 3; round++ {
		for _, arm := range []string{armHead, armControl} {
			if !r.runs(0, arm) || !r.runs(1, arm) || r.open(0, arm) != nil {
				t.Fatalf("round %d: a unit does not run whole in %s", round, arm)
			}
		}
		if more, err := r.endRound(); err != nil || more != (round < 3) {
			t.Fatalf("round %d: more %v, %v", round, more, err)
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

// runRounds drives the rounds with per-row samples: sample(row, arm, round) gives a row's ns/op, and
// units maps each unit to its rows. Each run prints the rows that the unit runs in the arm.
func runRounds(t *testing.T, r *rounds, units [][]string, sample func(row, arm string, round int) float64) {
	t.Helper()
	for i, rows := range units {
		if err := r.setRows(i, rows); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.plan(); err != nil {
		t.Fatal(err)
	}
	for round := 1; round <= 100; round++ {
		for i := range units {
			for _, arm := range []string{armHead, armControl} {
				if !r.runs(i, arm) {
					continue
				}
				var lines []string
				for _, row := range r.open(i, arm) {
					lines = append(lines, fmt.Sprintf("%s-8 \t 100\t %.1f ns/op\t 10 B/op\t 1 allocs/op", row, sample(row, arm, round)))
				}
				if err := r.record(i, arm, lines); err != nil {
					t.Fatal(err)
				}
			}
		}
		more, err := r.endRound()
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			return
		}
	}
	t.Fatal("the rounds did not end")
}

// taken returns the rounds a row took and why it stopped.
func taken(r *rounds, row string) (int, string) {
	s := r.row[row]
	return s.taken, s.why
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
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"unit1", "unit2"})
	// steady and jittery share a unit: each row takes its own rounds.
	runRounds(t, r, [][]string{{steady, jittery}, {a, b, v}}, func(row, arm string, round int) float64 {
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
		steady:  {6, stats.StopSettled},
		jittery: {8, stats.StopMaximum + "; " + stats.ReasonWide},
		a:       {8, stats.StopMaximum + "; " + stats.ReasonOverlap},
		b:       {8, stats.StopMaximum + "; " + stats.ReasonOverlap},
		v:       {6, stats.StopSettled},
	}
	for row, w := range want {
		if n, why := taken(r, row); n != w.taken || why != w.why {
			t.Errorf("%s: %d rounds (%s), want %d (%s)", row, n, why, w.taken, w.why)
		}
	}
	p := &provenance{rounds: 10}
	r.annotate(p)
	if p.rounds != 0 || p.extra[0] != rule.String() || len(p.extra) != 1+len(want) ||
		p.extra[1] != "rounds-taken: "+steady+" 6 (settled; head and control)" {
		t.Errorf("header lines %q, rounds %d", p.extra, p.rounds)
	}
}

// TestRoundsBoardRule checks the futility limit and the sampled control arm of the board's rule: a
// row 10% wide stops at the least rounds, and of the unranked rows of a top-level benchmark only
// every fourth by name runs the control arm, while every ranked row does.
func TestRoundsBoardRule(t *testing.T) {
	rule := stats.BoardContinuation
	ranked := []string{"BenchmarkParse/CSV/closure/codepoints", "BenchmarkParse/CSV/bytecode/codepoints"}
	var unranked []string
	for k := range 6 {
		unranked = append(unranked, fmt.Sprintf("BenchmarkShort/case%d", k))
	}
	const wide = "BenchmarkCold/once"
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"parse", "short", "cold"})
	ran := map[string]map[string]int{}
	runRounds(t, r, [][]string{ranked, unranked, {wide}}, func(row, arm string, round int) float64 {
		if ran[row] == nil {
			ran[row] = map[string]int{}
		}
		ran[row][arm]++
		if row == wide {
			return 1000 + float64(round%2)*100
		}
		if row == ranked[1] {
			return 2000
		}
		return 1000
	})
	for _, row := range ranked {
		if ran[row][armControl] != 6 {
			t.Errorf("ranked %s: %d control runs", row, ran[row][armControl])
		}
	}
	for k, row := range unranked {
		if want := map[bool]int{true: 6}[k%4 == 0]; ran[row][armControl] != want {
			t.Errorf("unranked %s: %d control runs, want %d", row, ran[row][armControl], want)
		}
	}
	if n, why := taken(r, wide); n != 6 || why != stats.StopFutile {
		t.Errorf("a row 10%% wide: %d rounds (%s)", n, why)
	}
}

// TestBatchesKeepTheControlledRowsTogether checks that head runs a unit's rows with the control
// arm in processes apart from its rows without it, by the same patterns as control runs them, so
// that both arms measure a controlled row beside the same rows; and that a row that stops leaves
// its batch.
func TestBatchesKeepTheControlledRowsTogether(t *testing.T) {
	rule := stats.BoardContinuation
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"parse"})
	rows := []string{"BenchmarkParse/CSV/closure/codepoints", "BenchmarkParse/CSV/closure/bytes", "BenchmarkParse/CSV/bytecode/bytes",
		"BenchmarkParse/CSV/bytecode/codepoints", "BenchmarkParse/CSV/iterative/bytes"}
	if err := r.setRows(0, rows); err != nil {
		t.Fatal(err)
	}
	if err := r.plan(); err != nil {
		t.Fatal(err)
	}
	// The codepoints rows are ranked, so controlled; of the three bytes variants, one stratum,
	// the first by name is controlled.
	controlled := []string{"BenchmarkParse/CSV/bytecode/bytes", "BenchmarkParse/CSV/bytecode/codepoints", "BenchmarkParse/CSV/closure/codepoints"}
	alone := []string{"BenchmarkParse/CSV/closure/bytes", "BenchmarkParse/CSV/iterative/bytes"}
	sorted := func(g [][]string) [][]string {
		for _, x := range g {
			slices.Sort(x)
		}
		return g
	}
	head, control := sorted(r.batches(0, armHead)), sorted(r.batches(0, armControl))
	if !reflect.DeepEqual(head, [][]string{controlled, alone}) || !reflect.DeepEqual(control, [][]string{controlled}) {
		t.Fatalf("batches: head %q, control %q", head, control)
	}
	if !slices.Equal(coverPatterns(head[0]), coverPatterns(control[0])) {
		t.Errorf("head runs the controlled rows by %q, control by %q", coverPatterns(head[0]), coverPatterns(control[0]))
	}
	// A pattern of head's batches never selects a row of the other batch.
	for _, p := range coverPatterns(head[0]) {
		for _, name := range alone {
			if ok, err := matchLevels(p, name); err != nil {
				t.Fatal(err)
			} else if ok {
				t.Errorf("pattern %s of the controlled rows selects %s", p, name)
			}
		}
	}
	// Without the rows without the control, head runs one batch.
	for _, name := range alone {
		r.row[name].done = true
	}
	if got := r.batches(0, armHead); len(got) != 1 {
		t.Errorf("batches without the unsampled rows: %q", got)
	}
	if got := newRounds(&timedConfig{rounds: 3}, "go", []string{"u"}).batches(0, armHead); got != nil {
		t.Errorf("batches without the rule: %q", got)
	}
}

func TestRoundsRefuseAnUndeclaredRow(t *testing.T) {
	rule := stats.BoardContinuation
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"u"})
	if err := r.setRows(0, []string{"BenchmarkShort/a", "BenchmarkShort/b"}); err != nil {
		t.Fatal(err)
	}
	if err := r.plan(); err != nil {
		t.Fatal(err)
	}
	// b is the second unranked row of its stratum, which runs no control.
	if err := r.record(0, armControl, []string{"BenchmarkShort/b-8 \t 100\t 1.0 ns/op"}); err == nil {
		t.Error("a control sample of a row without the control arm was accepted")
	}
	if err := r.record(0, armHead, []string{"BenchmarkShort/c-8 \t 100\t 1.0 ns/op"}); err == nil {
		t.Error("a sample of an undeclared row was accepted")
	}
	if err := r.record(0, armHead, []string{"BenchmarkShort/a-8 \t 100\t 1.0 ns/op"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.endRound(); err == nil {
		t.Error("a round in which a row printed nothing was accepted")
	}
}

func TestCoverPatterns(t *testing.T) {
	rows := []string{
		"BenchmarkParse/JSON/closure/codepoints", "BenchmarkParse/JSON/bytecode/codepoints",
		"BenchmarkParse/CSV/closure/codepoints", "BenchmarkParse/CSV/bytecode/codepoints",
		"BenchmarkParse/XML/closure/bytes",
		"BenchmarkParse/JSON/generated_ast",
		"BenchmarkParse/a.b/x(y)",
	}
	patterns := coverPatterns(rows)
	if len(patterns) != 4 {
		t.Errorf("%d patterns, want 4: %q", len(patterns), patterns)
	}
	// Every row is selected by exactly one pattern, and no pattern selects a name outside the rows,
	// over every name of the rows' levels.
	levels := map[int][]map[string]bool{}
	for _, row := range rows {
		f := strings.Split(row, "/")
		if levels[len(f)] == nil {
			levels[len(f)] = make([]map[string]bool, len(f))
			for l := range f {
				levels[len(f)][l] = map[string]bool{}
			}
		}
		for l, v := range f {
			levels[len(f)][l][v] = true
		}
	}
	in := map[string]bool{}
	for _, row := range rows {
		in[row] = true
	}
	for _, ls := range levels {
		sets := make([][]string, len(ls))
		for l, m := range ls {
			for v := range m {
				sets[l] = append(sets[l], v)
			}
		}
		for _, name := range product(sets) {
			n := 0
			for _, p := range patterns {
				if ok, err := matchLevels(p, name); err != nil {
					t.Fatal(err)
				} else if ok && len(splitPattern(p)) == strings.Count(name, "/")+1 {
					n++
				}
			}
			if want := map[bool]int{true: 1}[in[name]]; n != want {
				t.Errorf("%s: selected by %d patterns, want %d (%q)", name, n, want, patterns)
			}
		}
	}
}
