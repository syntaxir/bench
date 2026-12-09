package boardgen

import (
	"fmt"
	"math"
	"time"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// Bounds are the slope bounds of the verdicts by measure (record 089, Decision 7). Throughput
// takes the bound of time, whose slope its fit carries.
var Bounds = map[board.Measure]float64{
	board.MeasureTime:       1.10,
	board.MeasureThroughput: 1.10,
	board.MeasurePeakMemory: 1.10,
	board.MeasureAllocBytes: 1.05,
	board.MeasureUnits:      1.05,
}

// Ladder is the runs of one corpus run up its size ladders: the sweep's single runs and the timed
// part's runs of the rungs that completed, in their head and control arms.
type Ladder struct {
	Cases    []freshproc.Case
	Entrants []freshproc.Entrant
	Sweep    []freshproc.Run
	Timed    []freshproc.Run
	// Step returns the ladder size whose input of a case has inputBytes bytes: a run records the
	// bytes it parsed (freshproc.Run.InputBytes), which a case's generator makes from a ladder size
	// (freshproc.Ladder) and which are at most that size and at least half of it. Consecutive rungs
	// are consecutive doublings of the ladder size, not of the bytes.
	Step func(c freshproc.Case, inputBytes int) (int, error)
	// Floor and PeakLimit are the admission of the corpus's timed part (freshproc.SingleReason):
	// its floor, and the peak limit of its warm runs, 0 for none.
	Floor     time.Duration
	PeakLimit int64
}

type ladderKey struct {
	cas, entrant string
	rung         int
}

// ScalingCards builds a card per case of the ladder (one per grammar), with a series per entrant
// in the ladder's order: a marker where the entrant does not parse the grammar or has no runs, and
// otherwise its fits. The throughput fit plots bytes per second and carries the slope and verdict
// of the time; the peak-memory fit the peak resident memory of the process; the allocated-bytes fit,
// for a Go entrant, the counted allocated bytes of the parse (freshproc.Count), up to its last rung
// with a clean count; the units fit, for an entrant that counts them, the exact compute units of
// the parse. A rung's time and peak memory are
// timed values where the timed part measured it, and the sweep's single run otherwise; a series
// ends at its first rung that did not complete, whose point carries the outcome, with the time of
// the parse to a controlled stop, or the wall time of the process to a runaway's cap or a crash.
func ScalingCards(l Ladder) ([]board.ScalingCard, error) {
	sweep, timed, err := indexRuns(l)
	if err != nil {
		return nil, err
	}
	var cards []board.ScalingCard
	grammars := map[string]bool{}
	for _, c := range l.Cases {
		if grammars[c.Grammar] {
			return nil, fmt.Errorf("%s: a second case of grammar %s; a scaling card has one", c.ID, c.Grammar)
		}
		grammars[c.Grammar] = true
		card := board.ScalingCard{Grammar: c.Grammar}
		for _, e := range l.Entrants {
			s := board.ScalingSeries{Entrant: e.ID}
			if !e.Runs(c) {
				s.Marker = board.MarkerNoEquivalent
				card.Series = append(card.Series, s)
				continue
			}
			rungs := rungsOf(sweep, c.ID, e.ID)
			if len(rungs) == 0 {
				s.Marker = board.MarkerNotYetMeasured
				card.Series = append(card.Series, s)
				continue
			}
			fits, err := seriesFits(c, e, rungs, sweep, timed, l)
			if err != nil {
				return nil, err
			}
			s.Fits = fits
			card.Series = append(card.Series, s)
		}
		cards = append(cards, card)
	}
	for k := range timed {
		if caseGrammar(l.Cases, k.cas) == "" {
			return nil, fmt.Errorf("the timed runs name case %s, which the ladder does not have", k.cas)
		}
	}
	return cards, nil
}

func caseGrammar(cases []freshproc.Case, id string) string {
	for _, c := range cases {
		if c.ID == id {
			return c.Grammar
		}
	}
	return ""
}

// seriesFits builds the fits of one entrant on one case from its rungs, in increasing order, up to
// the first that did not complete, which is the labelled last point. A rung that ended
// unexpectedly, an ordinary input rejected or accepted against its validity, is shown as its single
// run, and the fits use only the completed points before it.
func seriesFits(c freshproc.Case, e freshproc.Entrant, rungs []int, sweep map[ladderKey]freshproc.Run,
	timed map[ladderKey]map[string][]freshproc.Run, l Ladder) ([]board.Fit, error) {
	rs, err := ladderRungs(c, e, rungs, sweep, timed, l)
	if err != nil {
		return nil, err
	}
	var times, peaks, units, allocs []point
	// A Go entrant's allocated bytes are counted until a rung whose count is not clean: the collector
	// ran during its parse, near the memory cap, and the fit ends there; or the count failed after its
	// retry (a fault), and the fit ends there with a point that shows it failed and why.
	counting := !e.TS
	for _, r := range rs {
		o, msg := r.outcome, r.message
		if o == board.OutcomeCompletes {
			o, msg = "", ""
		}
		times = append(times, point{n: r.n, v: r.time, outcome: o, message: msg, sweepNs: r.sweepNs, single: r.single})
		peaks = append(peaks, point{n: r.n, v: r.peak, outcome: o, message: msg, sweepNs: r.sweepNs, single: r.single})
		if e.Units && r.outcome == board.OutcomeCompletes {
			if r.units == nil {
				return nil, fmt.Errorf("%s %s %d: no compute units from an entrant that counts them", c.ID, e.ID, r.n)
			}
			u := float64(*r.units)
			units = append(units, point{n: r.n, v: board.Value{Value: &u, Kind: board.KindExact}})
		}
		if counting && r.outcome == board.OutcomeCompletes {
			switch {
			case r.count == nil:
				return nil, fmt.Errorf("%s %s %d: no allocation count of a completed run of a Go entrant", c.ID, e.ID, r.n)
			case r.count.Clean():
				b := float64(r.count.Bytes)
				allocs = append(allocs, point{n: r.n, v: board.Value{Value: &b, Kind: board.KindCounted}})
			case r.count.Fault:
				allocs = append(allocs, point{n: r.n, v: board.Value{Marker: board.MarkerFailed}, message: "the allocation count failed after its retry: " + r.count.Unclean})
				counting = false
			default:
				counting = false
			}
		}
	}
	thr := fit(board.MeasureThroughput, times)
	for i, p := range times {
		thr.Points[i].Value = throughput(p.v, p.n)
	}
	fits := []board.Fit{thr, fit(board.MeasurePeakMemory, peaks)}
	if !e.TS {
		fits = append(fits, fit(board.MeasureAllocBytes, allocs))
	}
	if e.Units {
		fits = append(fits, fit(board.MeasureUnits, units))
	}
	return fits, nil
}

// point is one rung of a measure before its fit: the input's size and the value.
type point struct {
	n       int64
	v       board.Value
	outcome board.Outcome
	message string // of a point with an outcome
	sweepNs int64  // of a timed rung, as rung.sweepNs
	single  board.SingleReason
}

// nouns are the words of a measure's cost in a fit's doubling sentence.
var nouns = map[board.Measure]string{
	board.MeasureTime:       "time",
	board.MeasureThroughput: "time", // the throughput fit carries the slope of the time
	board.MeasurePeakMemory: "peak memory",
	board.MeasureAllocBytes: "allocated bytes",
	board.MeasureUnits:      "compute units",
}

// fit fits the growth slope of a measure to its points (record 089, "Growth slope" and
// "Verdict"): the least-squares slope of log(c(n') − c(n)) against log n over consecutive points
// n < n', which cancels any cost that does not depend on the input. An increment that is not
// positive, or that lies within the noise of its two points (their intervals overlap, or a point is
// noisy), makes the slope noisy. The verdict is noisy, proportional (slope within the measure's
// bound), grows-faster, or undetermined with fewer than two positive increments. The worst doubling
// is the largest ratio of consecutive increments. A point that ended unexpectedly is shown but not
// fitted: its time is not that of the parse its input calls for.
func fit(m board.Measure, all []point) board.Fit {
	f := board.Fit{Measure: m, Bound: Bounds[m]}
	var ps []point
	for _, p := range all {
		f.Points = append(f.Points, board.Point{InputBytes: p.n, Value: p.v, Outcome: p.outcome, Message: p.message, SweepNs: p.sweepNs, Single: p.single})
		if p.outcome == board.OutcomeUnexpectedEnd || p.v.Marker != "" {
			continue
		}
		ps = append(ps, p)
		f.FromSingleRuns = f.FromSingleRuns || p.v.Kind == board.KindSingle
	}
	type inc struct {
		n int64
		d float64
	}
	var incs []inc
	noisy := false
	for i := 1; i < len(ps); i++ {
		a, b := ps[i-1].v, ps[i].v
		d := *b.Value - *a.Value
		if a.Noisy || b.Noisy || (a.Hi != nil && b.Lo != nil && *b.Lo <= *a.Hi) {
			noisy = true
		}
		if d <= 0 {
			noisy = true
			continue
		}
		incs = append(incs, inc{ps[i-1].n, d})
	}
	f.SlopeNoisy = noisy
	noun := nouns[m]
	if len(incs) < 2 {
		f.Verdict = "undetermined"
		f.Doubling = "too few increments of " + noun + " to fit a slope"
		return f
	}
	var xs, ys []float64
	for _, x := range incs {
		xs, ys = append(xs, math.Log(float64(x.n))), append(ys, math.Log(x.d))
	}
	slope := round2(leastSquares(xs, ys))
	f.Slope = &slope
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := 1; i < len(incs); i++ {
		r := incs[i].d / incs[i-1].d
		lo, hi = min(lo, r), max(hi, r)
		if f.WorstDoubling == nil || r > *f.WorstDoubling {
			w := round2(r)
			f.WorstDoubling, f.WorstDoublingFromBytes = &w, incs[i].n
		}
	}
	switch {
	case noisy:
		f.Verdict = "noisy"
		f.Doubling = fmt.Sprintf("2× input → %.1f–%.1f× %s", lo, hi, noun)
	case slope <= f.Bound:
		f.Verdict = "proportional"
	default:
		f.Verdict = "grows-faster"
	}
	if !noisy {
		f.Doubling = fmt.Sprintf("2× input → %.1f× %s", math.Pow(2, slope), noun)
	}
	return f
}

// leastSquares returns the slope of the least-squares line through the points (xs[i], ys[i]).
func leastSquares(xs, ys []float64) float64 {
	var mx, my float64
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= float64(len(xs))
	my /= float64(len(ys))
	var sxy, sxx float64
	for i := range xs {
		sxy += (xs[i] - mx) * (ys[i] - my)
		sxx += (xs[i] - mx) * (xs[i] - mx)
	}
	return sxy / sxx
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
