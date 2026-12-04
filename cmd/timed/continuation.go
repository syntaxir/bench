package main

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/stats"
)

// rounds drives the rounds of a timed part over its units: a fixed number of rounds (-rounds), or,
// with -continuation, as many as the board's continuation rule asks for each unit. A unit is a
// process that measures one or more rows (a top-level Go benchmark, a TypeScript entry point and
// workload); it takes another round while any of its rows does.
type rounds struct {
	fixed int
	rule  *stats.Continuation
	// part is the part's name for board.PlaceRow, which gives a row's ranked neighbours.
	part string

	done   []bool
	taken  []int
	why    []string
	names  []string
	unitOf map[string]int                  // a row's unit, by the row's name without the GOMAXPROCS suffix
	ns     map[string]map[string][]float64 // ns/op by row and arm
}

func newRounds(c *timedConfig, part string, names []string) *rounds {
	return &rounds{fixed: c.rounds, rule: c.rule, part: part, names: names,
		done: make([]bool, len(names)), taken: make([]int, len(names)), why: make([]string, len(names)),
		unitOf: map[string]int{}, ns: map[string]map[string][]float64{}}
}

// max is the last round there can be.
func (r *rounds) max() int {
	if r.rule != nil {
		return r.rule.MaxRounds
	}
	return r.fixed
}

// runs reports whether unit i runs in the current round.
func (r *rounds) runs(i int) bool { return !r.done[i] }

// record notes the rows that a run of unit i in an arm printed, in benchfmt.
func (r *rounds) record(i int, arm string, lines []string) {
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		name := procsSuffix.ReplaceAllString(f[0], "")
		r.unitOf[name] = i
		for k := 2; k+1 < len(f); k += 2 {
			if f[k+1] != "ns/op" {
				continue
			}
			if v, err := strconv.ParseFloat(f[k], 64); err == nil {
				if r.ns[name] == nil {
					r.ns[name] = map[string][]float64{}
				}
				r.ns[name][arm] = append(r.ns[name][arm], v)
			}
		}
	}
}

// endRound closes a round: every unit that ran takes it, and, under the continuation rule, a unit
// whose rows all settle ends its rounds. It reports whether any unit takes another round.
func (r *rounds) endRound(round int) bool {
	for i := range r.done {
		if !r.done[i] {
			r.taken[i] = round
		}
	}
	if r.rule == nil {
		return round < r.fixed
	}
	overlap := r.overlaps()
	// The rule ends every value at its maximum; asked without one, it says whether a value would
	// still need rounds there, which the header records as why the unit stopped.
	unbounded := *r.rule
	unbounded.MaxRounds = math.MaxInt
	more := map[int]string{}
	// The first row of a unit, by name, that needs more rounds is the unit's reason.
	for _, name := range slices.Sorted(maps.Keys(r.ns)) {
		i := r.unitOf[name]
		if _, seen := more[i]; seen || r.done[i] {
			continue
		}
		arms := r.ns[name]
		if again, why := unbounded.Next(arms[armHead], arms[armControl], overlap[name]); again {
			more[i] = name + ": " + why
		}
	}
	any := false
	for i := range r.done {
		if r.done[i] {
			continue
		}
		why, again := more[i]
		if round < r.rule.MinRounds {
			again = true
		}
		switch {
		case again && round < r.rule.MaxRounds:
			any = true
		case again:
			r.done[i], r.why[i] = true, "maximum reached; "+why
		default:
			r.done[i], r.why[i] = true, "settled"
		}
	}
	return any
}

// overlaps returns the rows of ranked contests whose interval overlaps a ranked neighbour's where the
// A/A rule does not make the two a tie: the difference of their medians is larger than the A/A
// spread of either.
func (r *rounds) overlaps() map[string]bool {
	type row struct {
		name   string
		median float64
	}
	contests := map[board.ContestKey][]row{}
	for name, arms := range r.ns {
		p, ok := board.PlaceRow(r.part, name)
		if !ok || !p.Ranked() || len(arms[armHead]) == 0 {
			continue
		}
		contests[p.Contest] = append(contests[p.Contest], row{name, stats.Median(arms[armHead])})
	}
	out := map[string]bool{}
	spread := func(name string) float64 {
		h, c := r.ns[name][armHead], r.ns[name][armControl]
		if len(c) == 0 {
			return 0
		}
		return math.Abs(stats.Median(c)/stats.Median(h) - 1)
	}
	for _, rows := range contests {
		slices.SortFunc(rows, func(a, b row) int {
			switch {
			case a.median < b.median:
				return -1
			case a.median > b.median:
				return 1
			}
			return strings.Compare(a.name, b.name)
		})
		for k := 1; k < len(rows); k++ {
			a, b := rows[k-1], rows[k]
			tie := b.median/a.median-1 <= max(spread(a.name), spread(b.name))
			if !tie && stats.Overlap(r.ns[a.name][armHead], r.ns[b.name][armHead]) {
				out[a.name], out[b.name] = true, true
			}
		}
	}
	return out
}

// annotate records the rounds in the header of a part: under the continuation rule, the rule in
// place of a fixed number, and the rounds that each unit took with why it stopped.
func (r *rounds) annotate(p *provenance) {
	if r.rule == nil {
		return
	}
	p.rounds = 0
	p.extra = append(p.extra, r.rule.String())
	for i, n := range r.names {
		p.extra = append(p.extra, fmt.Sprintf("rounds-taken: %s %d (%s)", n, r.taken[i], r.why[i]))
	}
}
