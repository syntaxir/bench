package main

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/stats"
)

// rounds drives the rounds of a timed part over its units: a fixed number of rounds (-rounds), or,
// with -continuation, as many as the board's continuation rule asks for each row. A unit is a
// process that measures one or more rows (a top-level Go benchmark, a TypeScript entry point and
// workload). Under the rule a row is a timed value of its own: it takes rounds until the rule ends
// them, and a unit runs, in each round, only its rows that still take one. Only the rows that the
// rule gives the A/A control (stats.Continuation.Controlled) run in the control arm, and in both
// arms apart from the rows without it (batches).
type rounds struct {
	fixed int
	rule  *stats.Continuation
	// part is the part's name for board.PlaceRow, which gives a row's ranked neighbours.
	part  string
	names []string // the units' names
	round int      // the round being run, from 1

	// Under the rule: the rows of each unit, declared before the first round, and each row's state.
	rowsOf  [][]string
	row     map[string]*rowState
	ns      map[string]map[string][]float64 // ns/op by row and arm
	planned bool
}

// rowState is the state of one row under the continuation rule.
type rowState struct {
	unit    int
	control bool // the row runs in the control arm
	done    bool
	taken   int
	why     string
	// failed says why the row ends without a value: its process failed on a try and on its retry.
	failed string
}

func newRounds(c *timedConfig, part string, names []string) *rounds {
	return &rounds{fixed: c.rounds, rule: c.rule, part: part, names: names, round: 1,
		rowsOf: make([][]string, len(names)), row: map[string]*rowState{}, ns: map[string]map[string][]float64{}}
}

// continuation reports whether the rule decides the rounds; the units' rows must then be declared
// with setRows and the control arm planned with plan before the first round.
func (r *rounds) continuation() bool { return r.rule != nil }

// setRows declares the rows of unit i, by their names without the GOMAXPROCS suffix.
func (r *rounds) setRows(i int, rows []string) error {
	if r.planned {
		return fmt.Errorf("the rows of %s are declared after the plan", r.names[i])
	}
	for _, name := range rows {
		if s, ok := r.row[name]; ok {
			return fmt.Errorf("row %s in both %s and %s", name, r.names[s.unit], r.names[i])
		}
		r.row[name] = &rowState{unit: i}
	}
	r.rowsOf[i] = slices.Clone(rows)
	return nil
}

// plan chooses the rows with the control arm once every unit's rows are declared: every ranked row,
// and the rule's share of the unranked rows of each stratum (the rows of one top-level benchmark),
// spread over the order of their names.
func (r *rounds) plan() error {
	r.planned = true
	if r.rule == nil {
		return nil
	}
	for i, rows := range r.rowsOf {
		if len(rows) == 0 {
			return fmt.Errorf("%s: no rows declared", r.names[i])
		}
	}
	strata := map[string][]string{}
	for name, s := range r.row {
		if p, ok := board.PlaceRow(r.part, name); ok && p.Ranked() {
			s.control = true
			continue
		}
		top, _, _ := strings.Cut(name, "/")
		strata[top] = append(strata[top], name)
	}
	for _, names := range strata {
		slices.Sort(names)
		for k, name := range names {
			r.row[name].control = r.rule.Controlled(false, k)
		}
	}
	return nil
}

// max is the last round there can be.
func (r *rounds) max() int {
	if r.rule != nil {
		return r.rule.MaxRounds
	}
	return r.fixed
}

// open returns the rows of unit i that run in the arm this round under the rule; nil without it,
// where a unit runs whole in every arm.
func (r *rounds) open(i int, arm string) []string {
	if r.rule == nil {
		return nil
	}
	var rows []string
	for _, name := range r.rowsOf[i] {
		if s := r.row[name]; !s.done && (arm != armControl || s.control) {
			rows = append(rows, name)
		}
	}
	return rows
}

// batches returns the rows of unit i that run in the arm this round, in the groups that run in
// processes of their own: nil without the rule, where a unit runs whole in every arm. Under the
// rule, head runs its open rows with the control arm apart from its open rows without it, and
// control runs the first group alone, so that a row with the control shares its processes with the
// same rows in both arms: a process's other rows (their heap, their warm caches, their code) would
// otherwise bias head against control.
func (r *rounds) batches(i int, arm string) [][]string {
	if r.rule == nil {
		return nil
	}
	var controlled, alone []string
	for _, name := range r.open(i, arm) {
		if r.row[name].control {
			controlled = append(controlled, name)
		} else {
			alone = append(alone, name)
		}
	}
	var out [][]string
	for _, g := range [][]string{controlled, alone} {
		if len(g) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// runs reports whether unit i runs in the arm this round.
func (r *rounds) runs(i int, arm string) bool {
	if r.rule == nil {
		return r.round <= r.fixed
	}
	return len(r.open(i, arm)) > 0
}

// record notes the rows that a run of unit i in an arm printed, in benchfmt. Under the rule a row
// that the unit does not run in the arm this round is an error: the run selected a row that it
// should not have.
func (r *rounds) record(i int, arm string, lines []string) error {
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		name := procsSuffix.ReplaceAllString(f[0], "")
		if r.rule != nil {
			s, ok := r.row[name]
			if !ok || s.unit != i || s.done || arm == armControl && !s.control {
				return fmt.Errorf("%s: a row that %s does not run in the %s arm in round %d", name, r.names[i], arm, r.round)
			}
		}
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
	return nil
}

// fail ends the rows of unit i that a process of the arm this round ran (the open rows that
// pattern selects) without a value: the process failed on its try and its retry, for why.
func (r *rounds) fail(i int, arm, pattern, why string) error {
	if r.rule == nil {
		return fmt.Errorf("%s in %s, round %d: %s", r.names[i], arm, r.round, why)
	}
	for _, name := range r.open(i, arm) {
		if ok, err := matchLevels(pattern, name); err != nil {
			return err
		} else if ok {
			s := r.row[name]
			s.done, s.failed, s.taken, s.why = true, fmt.Sprintf("round %d, %s arm: %s", r.round, arm, why), r.round, "failed"
		}
	}
	return nil
}

// endRound closes a round: under the continuation rule every row that ran takes it, and a row that
// the rule stops ends its rounds. It reports whether another round follows, and fails when a row
// that ran has no sample of the round in an arm it runs in.
func (r *rounds) endRound() (bool, error) {
	round := r.round
	r.round++
	if r.rule == nil {
		return round < r.fixed, nil
	}
	var open []string
	for _, name := range slices.Sorted(maps.Keys(r.row)) {
		if !r.row[name].done {
			open = append(open, name)
		}
	}
	for _, name := range open {
		if n := len(r.ns[name][armHead]); n != round {
			return false, fmt.Errorf("%s: %d samples of head in %d rounds", name, n, round)
		}
		if n := len(r.ns[name][armControl]); r.row[name].control && n != round {
			return false, fmt.Errorf("%s: %d samples of control in %d rounds", name, n, round)
		}
	}
	overlap := r.overlaps()
	more := false
	for _, name := range open {
		s := r.row[name]
		step := r.rule.Next(r.ns[name][armHead], r.ns[name][armControl], overlap[name])
		s.taken, s.why, s.done = round, step.Why, !step.More
		more = more || step.More
	}
	return more, nil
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
// place of a fixed number, and per row the rounds it took, why it stopped, and its arms.
func (r *rounds) annotate(p *provenance) {
	if r.rule == nil {
		return
	}
	p.rounds = 0
	p.extra = append(p.extra, r.rule.String())
	for _, rows := range r.rowsOf {
		for _, name := range rows {
			s := r.row[name]
			arms := "head and control"
			if !s.control {
				arms = "head only"
			}
			p.extra = append(p.extra, fmt.Sprintf("rounds-taken: %s %d (%s; %s)", name, s.taken, s.why, arms))
			if s.failed != "" {
				p.extra = append(p.extra, fmt.Sprintf("failed: %s %s", name, s.failed))
			}
		}
	}
}

// coverPatterns returns -test.bench patterns that together select exactly the rows, which are full
// benchmark names without the GOMAXPROCS suffix. go test matches each level of a name against its
// own part of the pattern, so one pattern selects the product of one set of names per level; the
// rows are covered greedily by products that hold no other name. The rows are leaves, so a pattern
// as deep as a row selects no deeper row.
func coverPatterns(rows []string) []string {
	left := map[string]bool{}
	for _, r := range rows {
		left[r] = true
	}
	var patterns []string
	for _, first := range slices.Sorted(slices.Values(rows)) {
		if !left[first] {
			continue
		}
		levels := strings.Split(first, "/")
		sets := make([][]string, len(levels))
		for l, v := range levels {
			sets[l] = []string{v}
		}
		// Widen each level, from the deepest, by every name whose product stays among the rows
		// left.
		for l := len(levels) - 1; l >= 0; l-- {
			var candidates []string
			for name := range left {
				f := strings.Split(name, "/")
				if len(f) == len(levels) && !slices.Contains(sets[l], f[l]) && !slices.Contains(candidates, f[l]) {
					candidates = append(candidates, f[l])
				}
			}
			slices.Sort(candidates)
			for _, v := range candidates {
				trial := slices.Clone(sets)
				trial[l] = append(slices.Clone(sets[l]), v)
				if allIn(product(trial), left) {
					sets = trial
				}
			}
		}
		for _, name := range product(sets) {
			delete(left, name)
		}
		parts := make([]string, len(sets))
		for l, set := range sets {
			quoted := make([]string, len(set))
			for k, v := range set {
				quoted[k] = regexp.QuoteMeta(v)
			}
			slices.Sort(quoted)
			parts[l] = "^(" + strings.Join(quoted, "|") + ")$"
		}
		patterns = append(patterns, strings.Join(parts, "/"))
	}
	return patterns
}

func allIn(names []string, set map[string]bool) bool {
	for _, n := range names {
		if !set[n] {
			return false
		}
	}
	return true
}

// product returns the names of the product of one set of names per level.
func product(sets [][]string) []string {
	names := []string{""}
	for l, set := range sets {
		var next []string
		for _, prefix := range names {
			for _, v := range set {
				if l == 0 {
					next = append(next, v)
				} else {
					next = append(next, prefix+"/"+v)
				}
			}
		}
		names = next
	}
	return names
}
