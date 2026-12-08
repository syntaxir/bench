package boardgen

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

func vals(kind board.ValueKind, xs ...float64) []point {
	var ps []point
	for i, x := range xs {
		x := x
		ps = append(ps, point{n: 1024 << i, v: board.Value{Value: &x, Kind: kind}})
	}
	return ps
}

// TestFitSlopes checks the slope of the increments: a fixed cost cancels, a linear cost has slope
// 1, a quadratic one slope 2, and the verdicts and sentences follow the bound.
func TestFitSlopes(t *testing.T) {
	lin := func(n float64) float64 { return 5000 + 3*n }
	quad := func(n float64) float64 { return 5000 + n*n/100 }
	ladder := func(f func(float64) float64) []point {
		var xs []float64
		for i := range 6 {
			xs = append(xs, f(float64(int64(1024)<<i)))
		}
		return vals(board.KindExact, xs...)
	}
	f := fit(board.MeasureUnits, ladder(lin))
	if f.Slope == nil || *f.Slope != 1 || f.Verdict != "proportional" || f.Doubling != "2× input → 2.0× compute units" || f.SlopeNoisy || f.FromSingleRuns {
		t.Errorf("linear: %+v", f)
	}
	if f.WorstDoubling == nil || *f.WorstDoubling != 2 || f.Bound != 1.05 {
		t.Errorf("linear worst doubling: %+v", f)
	}
	f = fit(board.MeasureUnits, ladder(quad))
	if f.Slope == nil || *f.Slope != 2 || f.Verdict != "grows-faster" || f.Doubling != "2× input → 4.0× compute units" {
		t.Errorf("quadratic: %+v", f)
	}
	// One step that grows faster shows as the worst doubling, at the doubling it ends.
	ps := ladder(lin)
	*ps[5].v.Value += 3 * 16384 // the last increment doubles
	f = fit(board.MeasureUnits, ps)
	if f.WorstDoubling == nil || *f.WorstDoubling != 4 || f.WorstDoublingFromBytes != 16384 {
		t.Errorf("worst doubling: %v from %d", f.WorstDoubling, f.WorstDoublingFromBytes)
	}
	// Too few increments: undetermined, with no slope.
	f = fit(board.MeasureUnits, vals(board.KindExact, 1, 2))
	if f.Slope != nil || f.Verdict != "undetermined" {
		t.Errorf("two points: %+v", f)
	}
}

// TestFitNoise checks that an increment within the noise of its points, or not positive, makes the
// slope noisy and the sentence a range.
func TestFitNoise(t *testing.T) {
	timed := func(m, half float64) point {
		lo, hi, aa := m-half, m+half, 1.0
		return point{v: board.Value{Value: &m, Kind: board.KindTimed, Lo: &lo, Hi: &hi, AA: &aa}}
	}
	ps := []point{timed(100, 1), timed(200, 1), timed(400, 1), timed(800, 1)}
	for i := range ps {
		ps[i].n = 1024 << i
	}
	if f := fit(board.MeasurePeakMemory, ps); f.SlopeNoisy || f.Verdict != "proportional" {
		t.Errorf("clear increments: %+v", f)
	}
	ps[1] = timed(200, 150) // overlaps its neighbours
	ps[1].n = 2048
	f := fit(board.MeasurePeakMemory, ps)
	if !f.SlopeNoisy || f.Verdict != "noisy" || !strings.Contains(f.Doubling, "–") || !strings.HasSuffix(f.Doubling, "× peak memory") {
		t.Errorf("overlapping increments: %+v", f)
	}
	f = fit(board.MeasureThroughput, vals(board.KindSingle, 10, 30, 20, 40, 80))
	if !f.SlopeNoisy || f.Verdict != "noisy" || !f.FromSingleRuns || !strings.HasSuffix(f.Doubling, "× time") {
		t.Errorf("a falling cost: %+v", f)
	}
}

func units(u uint64) *uint64 { return &u }

// counted returns the allocation count of a completed run: bytes in allocs objects, exact or not.
func counted(bytes uint64, exact bool) *freshproc.Count {
	c := &freshproc.Count{Outcome: freshproc.Completes, Bytes: bytes, Allocs: bytes / 64}
	if !exact {
		c.Collections = 1
	}
	return c
}

// TestScalingCards checks the cards of a small ladder: the timed rungs, the single rungs, the
// stop of a series at a runaway, the allocated bytes up to the last exact count, the units, and
// the markers of entrants without runs.
func TestScalingCards(t *testing.T) {
	c := freshproc.Case{ID: "json-records", Grammar: "json", Valid: true}
	x := freshproc.Case{ID: "xml-catalog", Grammar: "xml", Valid: true}
	sxir, _ := freshproc.EntrantByID("syntaxir/go/closure")
	std, _ := freshproc.EntrantByID("go-stdlib/encoding-json")
	csv, _ := freshproc.EntrantByID("go-stdlib/encoding-csv")
	var sweep, timed []freshproc.Run
	for i, rung := range []int{1024, 2048, 4096, 8192} {
		ns := int64(1000 + 100*rung)
		sweep = append(sweep, freshproc.Run{Case: c.ID, Entrant: sxir.ID, InputBytes: rung, Outcome: freshproc.Completes,
			End: "ok", ParseNs: ns, WallNs: ns * 10, PeakBytes: int64(8<<20 + 40*rung), Units: units(uint64(7 * rung)),
			Count: counted(uint64(5000+30*rung), rung < 8192)})
		if i < 3 {
			for round := 1; round <= 6; round++ {
				for _, arm := range []string{"head", "control"} {
					timed = append(timed, freshproc.Run{Case: c.ID, Entrant: sxir.ID, InputBytes: rung, Arm: arm, Round: round,
						Outcome: freshproc.Completes, End: "ok", ParseNs: ns + int64(round), PeakBytes: int64(8<<20 + 40*rung + round)})
				}
			}
		}
		out, wall := freshproc.Completes, ns
		if rung == 4096 {
			out, wall = freshproc.Runaway, 10e9
		}
		if rung <= 4096 {
			r := freshproc.Run{Case: c.ID, Entrant: std.ID, InputBytes: rung, Outcome: out,
				End: "ok", ParseNs: ns, WallNs: wall, PeakBytes: int64(9 << 20)}
			if out == freshproc.Completes {
				r.Count = counted(uint64(100*rung), true)
			}
			sweep = append(sweep, r)
		}
	}
	// The warm peak limit lies between SyntaxIR's peaks at 4096 and 8192 and under the stdlib's,
	// so those rungs are single runs.
	limit := int64(8<<20 + 40*6000)
	cards, err := ScalingCards(Ladder{Cases: []freshproc.Case{c, x}, Entrants: []freshproc.Entrant{sxir, std, csv},
		Sweep: sweep, Timed: timed, PeakLimit: limit, Size: func(_ freshproc.Case, rung int) int64 { return int64(rung - 10) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].Grammar != "json" || cards[1].Grammar != "xml" {
		t.Fatalf("cards: %+v", cards)
	}
	ss := cards[0].Series
	if len(ss) != 3 || ss[2].Marker != board.MarkerNoEquivalent || cards[1].Series[0].Marker != board.MarkerNotYetMeasured {
		t.Fatalf("series markers: %+v / %+v", ss, cards[1].Series)
	}
	if len(ss[0].Fits) != 4 || ss[0].Fits[0].Measure != board.MeasureThroughput || ss[0].Fits[1].Measure != board.MeasurePeakMemory ||
		ss[0].Fits[2].Measure != board.MeasureAllocBytes || ss[0].Fits[3].Measure != board.MeasureUnits {
		t.Fatalf("SyntaxIR fits: %+v", ss[0].Fits)
	}
	thr := ss[0].Fits[0]
	if len(thr.Points) != 4 || thr.Points[0].InputBytes != 1014 || thr.Points[0].Value.Kind != board.KindTimed || thr.Points[3].Value.Kind != board.KindSingle || !thr.FromSingleRuns ||
		thr.Points[2].Single != "" || thr.Points[3].Single != board.SingleWarmPeak {
		t.Errorf("throughput points: %+v", thr.Points)
	}
	if v := thr.Points[3].Value; math.Abs(*v.Value-float64(8182)/float64(1000+100*8192)*1e9) > 1e-6 {
		t.Errorf("throughput of a single run: %v", *v.Value)
	}
	if thr.Slope == nil || thr.Verdict != "proportional" {
		t.Errorf("throughput fit: %+v", thr)
	}
	if u := ss[0].Fits[3]; u.Points[1].Value.Kind != board.KindExact || *u.Points[1].Value.Value != 7*2048 {
		t.Errorf("units: %+v", u.Points)
	}
	// The allocated bytes end before the rung whose count is not exact.
	if a := ss[0].Fits[2]; len(a.Points) != 3 || a.Points[1].Value.Kind != board.KindCounted || *a.Points[1].Value.Value != 5000+30*2048 ||
		a.Points[2].InputBytes != 4086 || a.Bound != 1.05 || a.Slope == nil || a.Verdict != "proportional" {
		t.Errorf("allocated bytes: %+v", a)
	}
	// The stdlib's series ends at its runaway, whose throughput is its input over its wall time, and
	// has no units; its allocated bytes are those of the two completed rungs.
	st := ss[1].Fits
	if len(st) != 3 || len(st[0].Points) != 3 || st[2].Measure != board.MeasureAllocBytes || len(st[2].Points) != 2 {
		t.Fatalf("stdlib fits: %+v", st)
	}
	if p := st[0].Points[2]; p.Outcome != board.OutcomeRunaway || p.Value.Kind != board.KindSingle || math.Abs(*p.Value.Value-408.6) > 1e-9 || p.Single != board.SingleEnded {
		t.Errorf("stdlib runaway point: %+v (%v)", p, *p.Value.Value)
	}

	// The cards marshal with their verdicts.
	data, err := json.Marshal(cards)
	if err != nil || !strings.Contains(string(data), `"verdict"`) {
		t.Errorf("marshal: %v", err)
	}

	// A completed rung of a Go entrant without an allocation count is refused.
	uncounted := append([]freshproc.Run{}, sweep...)
	uncounted[0].Count = nil
	if _, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: uncounted, Timed: timed, PeakLimit: limit,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}); err == nil || !strings.Contains(err.Error(), "no allocation count") {
		t.Errorf("a completed rung without a count: %v", err)
	}

	// A rung in the timed runs that the sweep does not have, and a timed run that did not complete
	// before its rung's last round, are refused.
	bad := append([]freshproc.Run{}, timed...)
	bad[0].InputBytes = 65536
	if _, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: sweep, Timed: bad,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}); err == nil {
		t.Error("a timed rung outside the sweep was accepted")
	}
	bad = append([]freshproc.Run{}, timed...)
	bad[0].Outcome = freshproc.Crash
	if _, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: sweep, Timed: bad,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}); err == nil {
		t.Error("a timed run that crashed was accepted")
	}

	// A rung that rejects its valid input is the labelled last point of the series, the sweep's
	// single run, and the fits use only the completed points before it.
	unexpected := append([]freshproc.Run{}, sweep...)
	last := &unexpected[len(unexpected)-1] // SyntaxIR at 8192, after three timed rungs
	last.Outcome, last.End, last.Message = freshproc.UnexpectedEnd, "syntax-error", "1:5: unexpected token"
	cards, err = ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir, std}, Sweep: unexpected, Timed: timed, PeakLimit: limit,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range cards[0].Series[0].Fits {
		p := f.Points[len(f.Points)-1]
		if f.Measure == board.MeasureUnits || f.Measure == board.MeasureAllocBytes {
			if len(f.Points) != 3 || p.Outcome != "" {
				t.Errorf("units: %+v, want the three completed points", f.Points)
			}
			continue
		}
		if len(f.Points) != 4 || p.Outcome != board.OutcomeUnexpectedEnd || p.Message != "rejected a valid input: 1:5: unexpected token" ||
			p.Value.Kind != board.KindSingle || p.SweepNs != 0 {
			t.Errorf("%s: last point %+v", f.Measure, p)
		}
		// Three timed completed points: two increments, no single run in the slope.
		if f.FromSingleRuns || f.Slope == nil {
			t.Errorf("%s: fit %+v, want a slope over the timed completed points only", f.Measure, f)
		}
	}
	// A completed rung within the limits with no timed runs, and timed runs of a rung over the
	// limit, are refused.
	if _, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: sweep, Timed: timed,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}); err == nil || !strings.Contains(err.Error(), "no timed runs") {
		t.Errorf("an untimed rung within the limits: %v", err)
	}
	if _, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: sweep, Timed: timed, PeakLimit: 1,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}); err == nil || !strings.Contains(err.Error(), "makes a single run (warm-peak)") {
		t.Errorf("timed runs of a rung over the limit: %v", err)
	}
	// With one completed point before it, the fit is undetermined by the existing rule.
	short := []freshproc.Run{sweep[0], sweep[2]} // SyntaxIR at 1024 and 2048
	short[1].Outcome, short[1].End = freshproc.UnexpectedEnd, "syntax-error"
	// With no timed runs, a completed rung is a single run only for a reason: here every peak is
	// over the limit.
	cards, err = ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: short, PeakLimit: 1,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }})
	if err != nil {
		t.Fatal(err)
	}
	if f := cards[0].Series[0].Fits[0]; f.Verdict != "undetermined" || len(f.Points) != 2 || f.Points[1].Message != "rejected a valid input" {
		t.Errorf("one completed point: %+v", f)
	}
}

// TestScalingCountFault checks a rung whose allocation count failed after its retry: the
// allocated bytes end there with a point that shows it failed and why, unlike a count that is not
// clean because the collector ran, which ends them silently; the board validates.
func TestScalingCountFault(t *testing.T) {
	c := freshproc.Case{ID: "json-records", Grammar: "json", Valid: true}
	sxir, _ := freshproc.EntrantByID("syntaxir/go/closure")
	var sweep []freshproc.Run
	for _, rung := range []int{1024, 2048, 4096} {
		r := freshproc.Run{Case: c.ID, Entrant: sxir.ID, InputBytes: rung, Outcome: freshproc.Completes, End: "ok",
			ParseNs: int64(2e9), WallNs: int64(3e9), PeakBytes: 8 << 20, Units: units(uint64(7 * rung)), Count: counted(uint64(100*rung), true)}
		if rung == 4096 {
			r.Count.Fault, r.Count.Unclean = true, "two clean counts of 409600 B in 6400 allocations and 512000 B in 8000 do not agree"
		}
		sweep = append(sweep, r)
	}
	cards, err := ScalingCards(Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{sxir}, Sweep: sweep,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }})
	if err != nil {
		t.Fatal(err)
	}
	a := cards[0].Series[0].Fits[2]
	if a.Measure != board.MeasureAllocBytes || len(a.Points) != 3 {
		t.Fatalf("allocated bytes: %+v", a)
	}
	p := a.Points[2]
	if p.Value.Marker != board.MarkerFailed || p.Outcome != "" ||
		p.Message != "the allocation count failed after its retry: two clean counts of 409600 B in 6400 allocations and 512000 B in 8000 do not agree" {
		t.Errorf("the failed count: %+v", p)
	}
	if a.Slope != nil || a.Verdict != "undetermined" {
		t.Errorf("the fit used the failed point: %+v", a)
	}
}
