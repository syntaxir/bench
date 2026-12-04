package boardgen

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// ReadRuns reads the JSON lines of fresh-process runs that package freshproc writes.
func ReadRuns(data []byte) ([]freshproc.Run, error) {
	var runs []freshproc.Run
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
	for line := 1; sc.Scan(); line++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var r freshproc.Run
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		runs = append(runs, r)
	}
	return runs, sc.Err()
}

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
	// Size returns the size of a case's input at a rung, which is at most the rung and at least
	// half of it (the corpus generators' contract): the throughput and the slopes use it.
	Size func(c freshproc.Case, rung int) int64
}

type ladderKey struct {
	cas, entrant string
	rung         int
}

// ScalingCards builds a card per case of the ladder (one per grammar), with a series per entrant
// in the ladder's order: a marker where the entrant does not parse the grammar or has no runs, and
// otherwise its fits. The throughput fit plots bytes per second and carries the slope and verdict
// of the time; the peak-memory fit the peak resident memory of the process; the units fit, for an
// entrant that counts them, the exact compute units of the parse. A rung's time and peak memory are
// timed values where the timed part measured it, and the sweep's single run otherwise; a series
// ends at its first rung that did not complete, whose point carries the outcome, with the wall time
// to the end of the run.
func ScalingCards(l Ladder) ([]board.ScalingCard, error) {
	sweep := map[ladderKey]freshproc.Run{}
	for _, r := range l.Sweep {
		if r.Arm != "" || r.CancelAfterNs != 0 {
			return nil, fmt.Errorf("%s %s %d: a timed or cancellation run among the sweep's", r.Case, r.Entrant, r.InputBytes)
		}
		k := ladderKey{r.Case, r.Entrant, r.InputBytes}
		if _, dup := sweep[k]; dup {
			return nil, fmt.Errorf("%s %s %d: the sweep has the rung twice", r.Case, r.Entrant, r.InputBytes)
		}
		sweep[k] = r
	}
	timed := map[ladderKey]map[string][]freshproc.Run{}
	for _, r := range l.Timed {
		if r.Arm != "head" && r.Arm != "control" {
			return nil, fmt.Errorf("%s %s %d: a timed run of arm %q", r.Case, r.Entrant, r.InputBytes, r.Arm)
		}
		if r.Outcome != freshproc.Completes {
			return nil, fmt.Errorf("%s %s %d: a timed run that did not complete (%s)", r.Case, r.Entrant, r.InputBytes, r.Outcome)
		}
		k := ladderKey{r.Case, r.Entrant, r.InputBytes}
		if timed[k] == nil {
			timed[k] = map[string][]freshproc.Run{}
		}
		timed[k][r.Arm] = append(timed[k][r.Arm], r)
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
			var rungs []int
			for k := range sweep {
				if k.cas == c.ID && k.entrant == e.ID {
					rungs = append(rungs, k.rung)
				}
			}
			if len(rungs) == 0 {
				s.Marker = board.MarkerNotYetMeasured
				card.Series = append(card.Series, s)
				continue
			}
			slices.Sort(rungs)
			fits, err := seriesFits(c, e, rungs, sweep, timed, l.Size)
			if err != nil {
				return nil, err
			}
			s.Fits = fits
			card.Series = append(card.Series, s)
		}
		cards = append(cards, card)
	}
	for k := range timed {
		if !grammars[caseGrammar(l.Cases, k.cas)] {
			return nil, fmt.Errorf("the timed runs name case %s, which the ladder does not have", k.cas)
		}
		if _, ok := sweep[k]; !ok {
			return nil, fmt.Errorf("%s %s %d: timed runs of a rung that the sweep did not run", k.cas, k.entrant, k.rung)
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

// seriesFits builds the fits of one entrant on one case from its rungs, in increasing order.
func seriesFits(c freshproc.Case, e freshproc.Entrant, rungs []int, sweep map[ladderKey]freshproc.Run,
	timed map[ladderKey]map[string][]freshproc.Run, size func(freshproc.Case, int) int64) ([]board.Fit, error) {
	var times, peaks, units []point
	for i, rung := range rungs {
		if i > 0 && rung != 2*rungs[i-1] {
			return nil, fmt.Errorf("%s %s: rung %d after %d is not a doubling", c.ID, e.ID, rung, rungs[i-1])
		}
		k := ladderKey{c.ID, e.ID, rung}
		r := sweep[k]
		n := size(c, rung)
		if r.Unexpected {
			return nil, fmt.Errorf("%s %s %d: the parse ended %s, which the input does not call for", c.ID, e.ID, rung, r.End)
		}
		if r.Outcome != freshproc.Completes {
			ns, peak := float64(r.WallNs), float64(r.PeakBytes)
			o := board.Outcome(r.Outcome)
			times = append(times, point{n: n, v: board.Value{Value: &ns, Kind: board.KindSingle}, outcome: o})
			peaks = append(peaks, point{n: n, v: board.Value{Value: &peak, Kind: board.KindSingle}, outcome: o})
			break
		}
		if arms, ok := timed[k]; ok {
			var hn, cn, hp, cp []float64
			for _, t := range arms["head"] {
				hn, hp = append(hn, float64(t.ParseNs)), append(hp, float64(t.PeakBytes))
			}
			for _, t := range arms["control"] {
				cn, cp = append(cn, float64(t.ParseNs)), append(cp, float64(t.PeakBytes))
			}
			tv, pv := Timed(hn, cn), Timed(hp, cp)
			if tv.Value == nil {
				return nil, fmt.Errorf("%s %s %d: %d timed rounds, too few for an interval", c.ID, e.ID, rung, len(hn))
			}
			times = append(times, point{n: n, v: tv})
			peaks = append(peaks, point{n: n, v: pv})
		} else {
			ns, peak := float64(r.ParseNs), float64(r.PeakBytes)
			times = append(times, point{n: n, v: board.Value{Value: &ns, Kind: board.KindSingle}})
			peaks = append(peaks, point{n: n, v: board.Value{Value: &peak, Kind: board.KindSingle}})
		}
		if e.Units {
			if r.Units == nil {
				return nil, fmt.Errorf("%s %s %d: no compute units from an entrant that counts them", c.ID, e.ID, rung)
			}
			u := float64(*r.Units)
			units = append(units, point{n: n, v: board.Value{Value: &u, Kind: board.KindExact}})
		}
	}
	thr := fit(board.MeasureThroughput, times)
	for i, p := range times {
		thr.Points[i].Value = throughput(p.v, p.n)
	}
	fits := []board.Fit{thr, fit(board.MeasurePeakMemory, peaks)}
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
// is the largest ratio of consecutive increments.
func fit(m board.Measure, ps []point) board.Fit {
	f := board.Fit{Measure: m, Bound: Bounds[m]}
	for _, p := range ps {
		f.Points = append(f.Points, board.Point{InputBytes: p.n, Value: p.v, Outcome: p.outcome})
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
