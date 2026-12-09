package boardgen

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// HostileCells builds a cell per case and entrant of the ladder, in the order of the cases, then
// the entrants: the marker no-equivalent-grammar where the entrant does not run the case, and
// not-yet-measured where it has no runs; otherwise its runs up the ladder until the first that did
// not complete, with the outcome and the growth classes in time, peak memory and, for an entrant
// that counts them, compute units. A run's time is the parse's for a run that returned (a timed
// median where the timed part measured its rung) and the wall time of the process for a runaway
// or a crash, which never returned.
func HostileCells(l Ladder) ([]board.Cell, error) {
	sweep, timed, err := indexRuns(l)
	if err != nil {
		return nil, err
	}
	var cells []board.Cell
	for _, c := range l.Cases {
		for _, e := range l.Entrants {
			cell := board.Cell{Case: c.ID, Entrant: e.ID}
			rungs := rungsOf(sweep, c.ID, e.ID)
			switch {
			case !e.Runs(c):
				cell.Marker = board.MarkerNoEquivalent
			case len(rungs) == 0:
				cell.Marker = board.MarkerNotYetMeasured
			default:
				if err := fillCell(&cell, c, e, rungs, sweep, timed, l); err != nil {
					return nil, err
				}
			}
			cells = append(cells, cell)
		}
	}
	return cells, nil
}

// indexRuns indexes the sweep's runs and the timed runs by case, entrant and rung, and refuses
// runs that are out of place.
func indexRuns(l Ladder) (map[ladderKey]freshproc.Run, map[ladderKey]map[string][]freshproc.Run, error) {
	sweep := map[ladderKey]freshproc.Run{}
	for _, r := range l.Sweep {
		if r.Arm != "" || r.CancelAfterNs != 0 {
			return nil, nil, fmt.Errorf("%s %s %d: a timed or cancellation run among the sweep's", r.Case, r.Entrant, r.InputBytes)
		}
		k := ladderKey{r.Case, r.Entrant, r.InputBytes}
		if _, dup := sweep[k]; dup {
			return nil, nil, fmt.Errorf("%s %s %d: the sweep has the rung twice", r.Case, r.Entrant, r.InputBytes)
		}
		sweep[k] = r
	}
	timed := map[ladderKey]map[string][]freshproc.Run{}
	for _, r := range l.Timed {
		if r.Arm != "head" && r.Arm != "control" {
			return nil, nil, fmt.Errorf("%s %s %d: a timed run of arm %q", r.Case, r.Entrant, r.InputBytes, r.Arm)
		}
		k := ladderKey{r.Case, r.Entrant, r.InputBytes}
		if _, ok := sweep[k]; !ok {
			return nil, nil, fmt.Errorf("%s %s %d: timed runs of a rung that the sweep did not run", k.cas, k.entrant, k.rung)
		}
		if timed[k] == nil {
			timed[k] = map[string][]freshproc.Run{}
		}
		timed[k][r.Arm] = append(timed[k][r.Arm], r)
	}
	// A timed run that did not complete failed on its try and its retry, and the timed part ended
	// its rung there: it is the rung's one such run, and no run of a later round follows it.
	for k, arms := range timed {
		f := timedFailure(arms)
		if f == nil {
			continue
		}
		failed := 0
		for _, runs := range arms {
			for _, r := range runs {
				if r.Outcome != freshproc.Completes {
					failed++
				}
				if failed > 1 || r.Round > f.Round {
					return nil, nil, fmt.Errorf("%s %s %d: a timed run that did not complete (%s) before the rung's last round", k.cas, k.entrant, k.rung, f.Outcome)
				}
			}
		}
	}
	return sweep, timed, nil
}

// rungsOf returns the rungs of the sweep of one case on one entrant in increasing order.
func rungsOf(sweep map[ladderKey]freshproc.Run, cas, entrant string) []int {
	var rungs []int
	for k := range sweep {
		if k.cas == cas && k.entrant == entrant {
			rungs = append(rungs, k.rung)
		}
	}
	slices.Sort(rungs)
	return rungs
}

// rung is one rung of a ladder as the board shows it.
type rung struct {
	n       int64
	outcome board.Outcome
	time    board.Value
	peak    board.Value
	units   *uint64
	// count is the allocation count of a completed run of a Go entrant (freshproc.Count).
	count   *freshproc.Count
	message string
	// sweepNs is the parse time of the sweep's run of a timed rung, which admitted it; 0 otherwise.
	sweepNs int64
	// single says why a rung is its sweep's single run; empty for a timed rung.
	single board.SingleReason
}

// ladderRungs returns the rungs of one case on one entrant up to and including the first that did
// not complete (an unexpected end, a controlled stop, a runaway or a crash). Only a completed rung
// may be timed; any other is its sweep's single run.
func ladderRungs(c freshproc.Case, e freshproc.Entrant, rungs []int, sweep map[ladderKey]freshproc.Run,
	timed map[ladderKey]map[string][]freshproc.Run, l Ladder) ([]rung, error) {
	var out []rung
	prev := 0
	for i, r := range rungs {
		step, err := l.Step(c, r)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", c.ID, e.ID, err)
		}
		if i > 0 && step != 2*prev {
			return nil, fmt.Errorf("%s %s: rung %d (ladder size %d) after ladder size %d is not the next doubling", c.ID, e.ID, r, step, prev)
		}
		prev = step
		k := ladderKey{c.ID, e.ID, r}
		run := sweep[k]
		g := rung{n: int64(r), outcome: board.Outcome(run.Outcome), units: run.Units, count: run.Count, message: run.Message}
		if run.Outcome == freshproc.UnexpectedEnd {
			g.message = unexpectedMessage(run)
		}
		single := func(x int64) board.Value { v := float64(x); return board.Value{Value: &v, Kind: board.KindSingle} }
		switch {
		case run.Outcome == freshproc.Runaway || run.Outcome == freshproc.Crash:
			g.time, g.peak, g.single = single(run.WallNs), single(run.PeakBytes), board.SingleEnded
		case timed[k] != nil && run.Outcome != freshproc.Completes:
			return nil, fmt.Errorf("%s %s %d: timed runs of a rung that ended %s in the sweep", c.ID, e.ID, r, run.Outcome)
		case timedFailure(timed[k]) != nil:
			// A timed run failed on its try and its retry: the sweep's single run stands, with why.
			if why := freshproc.SingleReason(run, l.Floor, l.PeakLimit); why != "" {
				return nil, fmt.Errorf("%s %s %d: timed runs of a rung that the sweep makes a single run (%s)", c.ID, e.ID, r, why)
			}
			f := timedFailure(timed[k])
			g.time, g.peak, g.single = single(run.ParseNs), single(run.PeakBytes), board.SingleTimedFailed
			g.message = fmt.Sprintf("a timed run (%s arm, round %d) ended %s", f.Arm, f.Round, f.Outcome)
			if f.Message != "" {
				g.message += ": " + f.Message
			}
		case timed[k] != nil:
			if why := freshproc.SingleReason(run, l.Floor, l.PeakLimit); why != "" {
				return nil, fmt.Errorf("%s %s %d: timed runs of a rung that the sweep makes a single run (%s)", c.ID, e.ID, r, why)
			}
			var hn, cn, hp, cp []float64
			for _, t := range timed[k]["head"] {
				hn, hp = append(hn, float64(t.ParseNs)), append(hp, float64(t.PeakBytes))
			}
			for _, t := range timed[k]["control"] {
				cn, cp = append(cn, float64(t.ParseNs)), append(cp, float64(t.PeakBytes))
			}
			g.time, g.peak, g.sweepNs = Timed(hn, cn), Timed(hp, cp), run.ParseNs
			if g.time.Value == nil {
				return nil, fmt.Errorf("%s %s %d: %d timed rounds, too few for an interval", c.ID, e.ID, r, len(hn))
			}
		default:
			why := freshproc.SingleReason(run, l.Floor, l.PeakLimit)
			if why == "" {
				return nil, fmt.Errorf("%s %s %d: no timed runs of a rung that the timed part measures", c.ID, e.ID, r)
			}
			g.time, g.peak, g.single = single(run.ParseNs), single(run.PeakBytes), board.SingleReason(why)
		}
		out = append(out, g)
		if run.Outcome != freshproc.Completes {
			break
		}
	}
	return out, nil
}

// timedFailure returns the timed run of a rung that did not complete, if any: the last run of its
// rounds, which the timed part ended there.
func timedFailure(arms map[string][]freshproc.Run) *freshproc.Run {
	for _, runs := range arms {
		for i := range runs {
			if runs[i].Outcome != freshproc.Completes {
				return &runs[i]
			}
		}
	}
	return nil
}

// unexpectedMessage labels an unexpected end by what the parse did with its input: accepted an
// invalid one, or rejected a valid one with its error.
func unexpectedMessage(run freshproc.Run) string {
	if run.End == "ok" {
		return "accepted an invalid input"
	}
	if run.Message == "" {
		return "rejected a valid input"
	}
	return "rejected a valid input: " + run.Message
}

func fillCell(cell *board.Cell, c freshproc.Case, e freshproc.Entrant, rungs []int, sweep map[ladderKey]freshproc.Run,
	timed map[ladderKey]map[string][]freshproc.Run, l Ladder) error {
	rs, err := ladderRungs(c, e, rungs, sweep, timed, l)
	if err != nil {
		return err
	}
	cell.Outcome = board.OutcomeCompletes
	var times, peaks, units []point
	for _, r := range rs {
		hr := board.HostileRun{InputBytes: r.n, Outcome: r.outcome, TimeNs: r.time, PeakBytes: r.peak, Message: r.message, SweepNs: r.sweepNs, Single: r.single}
		if r.units != nil {
			u := int64(*r.units)
			hr.Units = &u
		}
		cell.Runs = append(cell.Runs, hr)
		if r.outcome != board.OutcomeCompletes {
			cell.Outcome = r.outcome
			continue
		}
		times = append(times, point{n: r.n, v: r.time})
		peaks = append(peaks, point{n: r.n, v: r.peak})
		if e.Units && r.units != nil {
			u := float64(*r.units)
			units = append(units, point{n: r.n, v: board.Value{Value: &u, Kind: board.KindExact}})
		}
	}
	cell.TimeGrowth = growth(board.MeasureTime, times)
	cell.MemoryGrowth = growth(board.MeasurePeakMemory, peaks)
	if e.Units {
		g := growth(board.MeasureUnits, units)
		cell.UnitsGrowth = &g
	}
	return nil
}

// growth classifies the growth of a cost over the completed rungs of a ladder (record 089, "Growth
// classes"): exponential when the doubling ratio of the increments itself grows (the logarithm of
// each of the last two ratios of consecutive increments at least 1.5 times its predecessor's, both
// beyond the measure's bound), linear when the growth slope is within the bound, and polynomial
// with the slope as its degree, rounded to one decimal, otherwise. With fewer than two positive
// increments the class is undetermined.
func growth(m board.Measure, ps []point) board.GrowthClass {
	var g board.GrowthClass
	for _, p := range ps {
		g.FromSingleRuns = g.FromSingleRuns || p.v.Kind == board.KindSingle
	}
	var ns, ds []float64
	for i := 1; i < len(ps); i++ {
		if d := *ps[i].v.Value - *ps[i-1].v.Value; d > 0 {
			ns, ds = append(ns, float64(ps[i-1].n)), append(ds, d)
		}
	}
	if len(ds) < 2 {
		g.Class = "undetermined"
		return g
	}
	var xs, ys []float64
	for i := range ds {
		xs, ys = append(xs, math.Log(ns[i])), append(ys, math.Log(ds[i]))
	}
	slope := round2(leastSquares(xs, ys))
	g.Slope = &slope
	bound := math.Log(math.Pow(2, Bounds[m]))
	if k := len(ds); k >= 4 {
		r1, r2, r3 := math.Log(ds[k-3]/ds[k-4]), math.Log(ds[k-2]/ds[k-3]), math.Log(ds[k-1]/ds[k-2])
		if r1 > bound && r2 >= 1.5*r1 && r3 >= 1.5*r2 {
			g.Class = "exponential"
			return g
		}
	}
	if slope <= Bounds[m] {
		g.Class = "linear"
		return g
	}
	g.Class = "polynomial"
	d := math.Round(slope*10) / 10
	g.Degree = &d
	return g
}

// Summaries counts, per entrant in the order given, the cells that it has runs in by their growth
// class in time (a polynomial class per degree) and by their outcome, the outcomes always all five.
func Summaries(cells []board.Cell, entrants []string) []board.ToolSummary {
	var out []board.ToolSummary
	for _, e := range entrants {
		s := board.ToolSummary{Entrant: e}
		byOutcome := map[board.Outcome]int{}
		type gk struct {
			class  string
			degree float64
		}
		byGrowth := map[gk]int{}
		var order []gk
		for _, c := range cells {
			if c.Entrant != e || c.Marker != "" {
				continue
			}
			byOutcome[c.Outcome]++
			k := gk{class: c.TimeGrowth.Class}
			if c.TimeGrowth.Degree != nil {
				k.degree = *c.TimeGrowth.Degree
			}
			if byGrowth[k] == 0 {
				order = append(order, k)
			}
			byGrowth[k]++
		}
		rank := map[string]int{"linear": 0, "polynomial": 1, "exponential": 2, "undetermined": 3}
		slices.SortFunc(order, func(a, b gk) int {
			if rank[a.class] != rank[b.class] {
				return rank[a.class] - rank[b.class]
			}
			return cmp.Compare(a.degree, b.degree)
		})
		for _, k := range order {
			cc := board.ClassCount{Class: k.class, Cases: byGrowth[k]}
			if k.class == "polynomial" {
				d := k.degree
				cc.Degree = &d
			}
			s.ByGrowth = append(s.ByGrowth, cc)
		}
		for _, o := range []board.Outcome{board.OutcomeCompletes, board.OutcomeUnexpectedEnd, board.OutcomeControlledStop, board.OutcomeRunaway, board.OutcomeCrash} {
			s.ByOutcome = append(s.ByOutcome, board.ClassCount{Class: string(o), Cases: byOutcome[o]})
		}
		out = append(out, s)
	}
	return out
}

// Stops returns the cost to stop of every entrant whose ladder on the case stopped: its first run
// that did not complete, at the named rung or, where the ladder ended below it, at the rung where
// it ended. An entrant that completed the rung has no stop, and neither has one whose ladder ended
// at an unexpected end, which returned without stopping.
func Stops(cells []board.Cell, caseID string, inputBytes int64) []board.Stop {
	var out []board.Stop
	for _, c := range cells {
		if c.Case != caseID || c.Marker != "" || c.Outcome == board.OutcomeCompletes || c.Outcome == board.OutcomeUnexpectedEnd {
			continue
		}
		last := c.Runs[len(c.Runs)-1]
		if last.InputBytes > inputBytes {
			continue // it completed the named rung and stopped above it
		}
		out = append(out, board.Stop{Case: caseID, InputBytes: last.InputBytes, Entrant: c.Entrant, Outcome: last.Outcome,
			TimeNs: last.TimeNs, PeakBytes: last.PeakBytes, Message: last.Message})
	}
	return out
}

// Cancellations returns the cancellation latency of every entrant, in the order given, from the
// cancellation runs of cc: the timed median of the head arm's latencies against the control's. The
// marker is no-equivalent-grammar for an entrant that does not parse the case's grammar,
// not-honoured for one that takes no context or whose parse did not return before a cap after the
// cancel, and not-yet-measured for one without runs. A parse that returned before its cancel fails:
// the case is too short to measure a cancellation.
func Cancellations(runs []freshproc.Run, cc freshproc.Cancellation, entrants []freshproc.Entrant) ([]board.Cancellation, error) {
	byEntrant := map[string][]freshproc.Run{}
	for _, r := range runs {
		if r.CancelAfterNs == 0 || r.Case != cc.Case.ID {
			return nil, fmt.Errorf("%s %s: not a cancellation run of %s", r.Case, r.Entrant, cc.Case.ID)
		}
		byEntrant[r.Entrant] = append(byEntrant[r.Entrant], r)
	}
	var out []board.Cancellation
	for _, e := range entrants {
		c := board.Cancellation{Entrant: e.ID, Case: cc.Case.ID}
		rs := byEntrant[e.ID]
		var head, control []float64
		honoured := true
		for _, r := range rs {
			if r.CancelNs == nil {
				if r.Outcome == freshproc.Completes || r.Outcome == freshproc.ControlledStop {
					return nil, fmt.Errorf("%s on %s, %s arm, round %d: the parse returned before its cancel", e.ID, r.Case, r.Arm, r.Round)
				}
				honoured = false
				continue
			}
			switch r.Arm {
			case freshproc.ArmHead:
				head = append(head, float64(*r.CancelNs))
			case freshproc.ArmControl:
				control = append(control, float64(*r.CancelNs))
			default:
				return nil, fmt.Errorf("%s on %s: a cancellation run of arm %q", e.ID, r.Case, r.Arm)
			}
		}
		switch {
		case !e.Runs(cc.Case):
			c.LatencyNs = board.Value{Marker: board.MarkerNoEquivalent}
		case e.NoContext || !honoured:
			c.LatencyNs = board.Value{Marker: board.MarkerNotHonoured}
		case len(rs) == 0:
			c.LatencyNs = board.Value{Marker: board.MarkerNotYetMeasured}
		default:
			c.LatencyNs = Timed(head, control)
			if c.LatencyNs.Value == nil {
				return nil, fmt.Errorf("%s on %s: %d head runs, too few for an interval", e.ID, cc.Case.ID, len(head))
			}
		}
		out = append(out, c)
	}
	return out, nil
}
