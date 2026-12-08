package boardgen

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// TestGrowth checks the growth classes: linear, polynomial with its degree, exponential when the
// doubling ratio itself grows, and undetermined with too few increments.
func TestGrowth(t *testing.T) {
	ladder := func(f func(n float64) float64, k int) []point {
		var xs []float64
		for i := range k {
			xs = append(xs, f(float64(int64(1024)<<i)))
		}
		return vals(board.KindSingle, xs...)
	}
	if g := growth(board.MeasureTime, ladder(func(n float64) float64 { return 100 + 5*n }, 6)); g.Class != "linear" || g.Degree != nil || !g.FromSingleRuns {
		t.Errorf("linear: %+v", g)
	}
	g := growth(board.MeasureTime, ladder(func(n float64) float64 { return 100 + n*n }, 6))
	if g.Class != "polynomial" || g.Degree == nil || *g.Degree != 2 {
		t.Errorf("quadratic: %+v", g)
	}
	// A cost whose doubling ratio grows: c(n) = 2^(n/1024).
	g = growth(board.MeasureTime, vals(board.KindSingle, 2, 4, 16, 256, 65536, 4294967296))
	if g.Class != "exponential" {
		t.Errorf("exponential: %+v", g)
	}
	if g := growth(board.MeasureUnits, vals(board.KindExact, 5, 6)); g.Class != "undetermined" || g.Slope != nil || g.FromSingleRuns {
		t.Errorf("one increment: %+v", g)
	}
}

// TestHostileCells checks the cells of a small corpus: a cell that completes, one that ends at a
// runaway, one at a controlled stop that the sweep ran past, and the markers; then the summaries and
// the stops.
func TestHostileCells(t *testing.T) {
	deep := freshproc.Case{ID: "json-deep", Family: "nesting", Grammar: "json"}
	golang := freshproc.Case{ID: "go-chain", Family: "nesting", Grammar: "golang"}
	sxir, _ := freshproc.EntrantByID("syntaxir/go/closure")
	std, _ := freshproc.EntrantByID("go-stdlib/encoding-json")
	var sweep, timed []freshproc.Run
	add := func(c freshproc.Case, e string, rung int, out string, ns, wall int64, u *uint64, msg string) {
		sweep = append(sweep, freshproc.Run{Case: c.ID, Entrant: e, InputBytes: rung, Outcome: out, ParseNs: ns, WallNs: wall,
			PeakBytes: int64(rung) * 10, Units: u, Message: msg})
	}
	for i, rung := range []int{1024, 2048, 4096, 8192} {
		n := int64(rung)
		out, msg := freshproc.Completes, ""
		if i == 2 {
			out, msg = freshproc.ControlledStop, "nesting limit at 4000"
		}
		// SyntaxIR's first rung is timed, its second slow; the stdlib's rungs are under the floor.
		ns := map[int]int64{1024: 2e7, 2048: 2e9}[rung]
		if ns == 0 {
			ns = 3 * n
		}
		add(deep, sxir.ID, rung, out, ns, ns+1e6, units(uint64(2*n)), msg)
		if i < 2 {
			add(deep, std.ID, rung, freshproc.Completes, n*n, n*n+1e6, nil, "")
		}
	}
	add(deep, std.ID, 4096, freshproc.Runaway, 0, 10e9, nil, "killed at the wall cap")
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			timed = append(timed, freshproc.Run{Case: deep.ID, Entrant: sxir.ID, InputBytes: 1024, Arm: arm, Round: round,
				Outcome: freshproc.Completes, ParseNs: 2e7 + int64(round), PeakBytes: 10240})
		}
	}
	cells, err := HostileCells(Ladder{Cases: []freshproc.Case{deep, golang}, Entrants: []freshproc.Entrant{sxir, std},
		Sweep: sweep, Timed: timed, Floor: 10 * time.Millisecond, Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 4 {
		t.Fatalf("cells: %+v", cells)
	}
	s, st, gs, gt := cells[0], cells[1], cells[2], cells[3]
	if s.Outcome != board.OutcomeControlledStop || len(s.Runs) != 3 || s.Runs[2].Message != "nesting limit at 4000" || *s.Runs[2].TimeNs.Value != 3*4096 {
		t.Errorf("SyntaxIR cell: %+v", s)
	}
	if s.Runs[0].TimeNs.Kind != board.KindTimed || s.Runs[1].TimeNs.Kind != board.KindSingle || *s.Runs[1].Units != 4096 ||
		s.Runs[0].SweepNs <= 0 || s.Runs[1].SweepNs != 0 || s.Runs[0].Single != "" || s.Runs[1].Single != board.SingleSlow || s.Runs[2].Single != board.SingleEnded {
		t.Errorf("SyntaxIR runs: %+v", s.Runs)
	}
	if s.UnitsGrowth == nil || s.UnitsGrowth.Class != "undetermined" || s.TimeGrowth.Class != "undetermined" || !s.TimeGrowth.FromSingleRuns {
		t.Errorf("SyntaxIR growth: %+v %+v", s.TimeGrowth, s.UnitsGrowth)
	}
	if st.Outcome != board.OutcomeRunaway || len(st.Runs) != 3 || *st.Runs[2].TimeNs.Value != 10e9 || st.UnitsGrowth != nil ||
		st.Runs[0].Single != board.SingleFast || st.Runs[2].Single != board.SingleEnded {
		t.Errorf("stdlib cell: %+v", st)
	}
	if gs.Marker != board.MarkerNotYetMeasured || gt.Marker != board.MarkerNoEquivalent {
		t.Errorf("markers: %+v %+v", gs, gt)
	}

	sums := Summaries(cells, []string{sxir.ID, std.ID})
	if len(sums) != 2 || len(sums[0].ByOutcome) != 5 || sums[0].ByOutcome[2].Cases != 1 || sums[1].ByOutcome[3].Cases != 1 ||
		len(sums[0].ByGrowth) != 1 || sums[0].ByGrowth[0].Class != "undetermined" || sums[0].ByGrowth[0].Cases != 1 {
		t.Errorf("summaries: %+v", sums)
	}

	stops := Stops(cells, deep.ID, 4096)
	if len(stops) != 2 || stops[0].Entrant != sxir.ID || stops[0].Outcome != board.OutcomeControlledStop || stops[1].Outcome != board.OutcomeRunaway {
		t.Errorf("stops: %+v", stops)
	}
	if got := Stops(cells, deep.ID, 2048); len(got) != 0 {
		t.Errorf("stops below the stopping rung: %+v", got)
	}
}

// TestHostileCellsUnexpectedEnd checks a ladder that ends at an unexpected end: the rung is the
// sweep's single run with its label, even where its parse was short enough to time; the cell takes
// the outcome, which the summary counts, and has no stop; and timed runs of such a rung fail the
// build.
func TestHostileCellsUnexpectedEnd(t *testing.T) {
	deep := freshproc.Case{ID: "json-deep", Family: "nesting", Grammar: "json", Valid: true}
	std, _ := freshproc.EntrantByID("go-stdlib/encoding-json")
	sweep := []freshproc.Run{
		{Case: deep.ID, Entrant: std.ID, InputBytes: 1024, Outcome: freshproc.Completes, End: "ok", ParseNs: 3000, WallNs: 1e6, PeakBytes: 5e6},
		{Case: deep.ID, Entrant: std.ID, InputBytes: 2048, Outcome: freshproc.UnexpectedEnd, End: "syntax-error", ParseNs: 4000, WallNs: 1e6, PeakBytes: 5e6,
			Message: "exceeded max nesting depth"},
		{Case: deep.ID, Entrant: std.ID, InputBytes: 4096, Outcome: freshproc.UnexpectedEnd, End: "syntax-error", ParseNs: 4100, WallNs: 1e6, PeakBytes: 5e6},
	}
	l := Ladder{Cases: []freshproc.Case{deep}, Entrants: []freshproc.Entrant{std}, Sweep: sweep, Floor: 10 * time.Millisecond,
		Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }}
	cells, err := HostileCells(l)
	if err != nil {
		t.Fatal(err)
	}
	c := cells[0]
	if c.Outcome != board.OutcomeUnexpectedEnd || len(c.Runs) != 2 {
		t.Fatalf("cell: %+v", c)
	}
	if c.Runs[0].Single != board.SingleFast || c.Runs[1].Single != board.SingleEnded {
		t.Errorf("reasons: %q %q", c.Runs[0].Single, c.Runs[1].Single)
	}
	last := c.Runs[1]
	if last.Outcome != board.OutcomeUnexpectedEnd || last.TimeNs.Kind != board.KindSingle || *last.TimeNs.Value != 4000 ||
		last.SweepNs != 0 || last.Message != "rejected a valid input: exceeded max nesting depth" {
		t.Errorf("the unexpected end: %+v", last)
	}
	if m := unexpectedMessage(freshproc.Run{End: "ok"}); m != "accepted an invalid input" {
		t.Errorf("an accepted invalid input: %q", m)
	}
	if s := Summaries(cells, []string{std.ID}); s[0].ByOutcome[1].Class != string(board.OutcomeUnexpectedEnd) || s[0].ByOutcome[1].Cases != 1 {
		t.Errorf("summary: %+v", s)
	}
	if got := Stops(cells, deep.ID, 2048); len(got) != 0 {
		t.Errorf("an unexpected end as a stop: %+v", got)
	}

	// Timed runs of the rung that ended unexpectedly, as if the timed part had measured it.
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
			l.Timed = append(l.Timed, freshproc.Run{Case: deep.ID, Entrant: std.ID, InputBytes: 2048, Arm: arm, Round: round,
				Outcome: freshproc.Completes, ParseNs: 4000, PeakBytes: 5e6})
		}
	}
	if _, err := HostileCells(l); err == nil {
		t.Error("timed runs of a rung that ended unexpectedly were accepted")
	}
	// A timed run that itself ended unexpectedly, on a rung that the sweep makes a single run, and
	// one that more rounds follow.
	l.Timed = []freshproc.Run{{Case: deep.ID, Entrant: std.ID, InputBytes: 1024, Arm: freshproc.ArmHead, Round: 1, Outcome: freshproc.UnexpectedEnd}}
	if _, err := HostileCells(l); err == nil || !strings.Contains(err.Error(), "the sweep makes a single run (fast)") {
		t.Errorf("a timed run that ended unexpectedly: %v", err)
	}
	l.Timed = append(l.Timed, freshproc.Run{Case: deep.ID, Entrant: std.ID, InputBytes: 1024, Arm: freshproc.ArmHead, Round: 2, Outcome: freshproc.Completes, ParseNs: 3000})
	if _, err := HostileCells(l); err == nil || !strings.Contains(err.Error(), "did not complete") {
		t.Errorf("a timed run that ended unexpectedly: %v", err)
	}
	// Timed runs of a rung whose sweep parse was under the floor.
	l.Timed = nil
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
			l.Timed = append(l.Timed, freshproc.Run{Case: deep.ID, Entrant: std.ID, InputBytes: 1024, Arm: arm, Round: round,
				Outcome: freshproc.Completes, ParseNs: 3000, PeakBytes: 5e6})
		}
	}
	if _, err := HostileCells(l); err == nil || !strings.Contains(err.Error(), "makes a single run (fast)") {
		t.Errorf("timed runs of a rung under the floor: %v", err)
	}
}

// TestCancellations checks the latency of an entrant that honours the cancel, and the markers.
func TestCancellations(t *testing.T) {
	cc := freshproc.Cancellation{Case: freshproc.Case{ID: "go-chain", Grammar: "golang"}, InputBytes: 1 << 20, Runs: 6}
	ids := []string{"syntaxir/go/closure", "syntaxir/go/vm-recursive", "syntaxir/go/generated/limits-off", "go-stdlib/go-parser", "go-stdlib/encoding-json", "syntaxir/go/vm-iterative"}
	var es []freshproc.Entrant
	for _, id := range ids {
		e, ok := freshproc.EntrantByID(id)
		if !ok {
			t.Fatal(id)
		}
		es = append(es, e)
	}
	var runs []freshproc.Run
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
			ns := int64(400000 + round)
			runs = append(runs, freshproc.Run{Case: cc.Case.ID, Entrant: ids[0], Arm: arm, Round: round, Outcome: freshproc.Completes,
				End: "canceled", CancelAfterNs: 1e8, CancelNs: &ns})
			r := freshproc.Run{Case: cc.Case.ID, Entrant: ids[1], Arm: arm, Round: round, Outcome: freshproc.Completes, CancelAfterNs: 1e8, CancelNs: &ns}
			if round == 3 {
				r.Outcome, r.CancelNs = freshproc.Runaway, nil
			}
			runs = append(runs, r)
		}
	}
	got, err := Cancellations(runs, cc, es)
	if err != nil {
		t.Fatal(err)
	}
	want := []board.Marker{"", board.MarkerNotHonoured, board.MarkerNotHonoured, board.MarkerNotHonoured, board.MarkerNoEquivalent, board.MarkerNotYetMeasured}
	for i, c := range got {
		if c.LatencyNs.Marker != want[i] {
			t.Errorf("%s: marker %q, want %q", c.Entrant, c.LatencyNs.Marker, want[i])
		}
	}
	if v := got[0].LatencyNs; v.Kind != board.KindTimed || v.AA == nil || *v.Value < 400001 || *v.Value > 400006 {
		t.Errorf("latency: %+v", v)
	}
	early := append([]freshproc.Run{}, runs...)
	early[0].CancelNs = nil
	if _, err := Cancellations(early, cc, es); err == nil {
		t.Error("a parse that returned before its cancel was accepted")
	}
}

// TestHostileCellsTimedFailed checks a rung whose timed run failed on its try and its retry: the
// timed part ended the rung there, and the cell shows the sweep's single run, timed-failed, with the
// failed run's outcome; the rungs before and after it are unchanged.
func TestHostileCellsTimedFailed(t *testing.T) {
	deep := freshproc.Case{ID: "json-deep", Family: "nesting", Grammar: "json"}
	sxir, _ := freshproc.EntrantByID("syntaxir/go/closure")
	var sweep, timed []freshproc.Run
	for _, rung := range []int{1024, 2048} {
		sweep = append(sweep, freshproc.Run{Case: deep.ID, Entrant: sxir.ID, InputBytes: rung, Outcome: freshproc.Completes,
			ParseNs: 6e7 * int64(rung/1024), WallNs: 1e8, PeakBytes: int64(rung) * 10})
	}
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			timed = append(timed, freshproc.Run{Case: deep.ID, Entrant: sxir.ID, InputBytes: 1024, Arm: arm, Round: round,
				Outcome: freshproc.Completes, ParseNs: 6e7 + int64(round), PeakBytes: 10240})
		}
	}
	for round := 1; round <= 2; round++ {
		r := freshproc.Run{Case: deep.ID, Entrant: sxir.ID, InputBytes: 2048, Arm: "head", Round: round, Outcome: freshproc.Completes, ParseNs: 12e7, PeakBytes: 20480}
		if round == 2 {
			r.Outcome, r.ParseNs, r.Message = freshproc.Crash, 0, "signal: segmentation fault"
		}
		timed = append(timed, r)
	}
	cells, err := HostileCells(Ladder{Cases: []freshproc.Case{deep}, Entrants: []freshproc.Entrant{sxir},
		Sweep: sweep, Timed: timed, Floor: 50 * time.Millisecond, Size: func(_ freshproc.Case, rung int) int64 { return int64(rung) }})
	if err != nil {
		t.Fatal(err)
	}
	runs := cells[0].Runs
	if len(runs) != 2 || runs[0].TimeNs.Kind != board.KindTimed || runs[0].Single != "" {
		t.Fatalf("runs: %+v", runs)
	}
	f := runs[1]
	if f.Single != board.SingleTimedFailed || f.TimeNs.Kind != board.KindSingle || *f.TimeNs.Value != 12e7 || f.SweepNs != 0 ||
		f.Message != "a timed run (head arm, round 2) ended crash: signal: segmentation fault" || f.Outcome != board.OutcomeCompletes {
		t.Errorf("the failed rung: %+v", f)
	}
}

// TestLadderRefusesTwoRunsOfAKey checks that the board refuses a timed part that holds two runs of
// one rung, arm and round, rather than count the rung's round twice.
func TestLadderRefusesTwoRunsOfAKey(t *testing.T) {
	sweep := []byte(`{"case":"c","entrant":"e","inputBytes":16,"outcome":"completes"}` + "\n")
	run := `{"case":"c","entrant":"e","inputBytes":16,"arm":"head","round":1,"outcome":"%s"}` + "\n"
	timed := []byte(fmt.Sprintf(run, "crash") + fmt.Sprintf(run, "completes"))
	if _, err := ladder(sweep, timed, freshproc.Corpus{}); err == nil || !strings.Contains(err.Error(), "two runs") {
		t.Errorf("ladder = %v, want two runs of a key refused", err)
	}
}
