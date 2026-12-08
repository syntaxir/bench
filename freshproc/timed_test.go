package freshproc

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/syntaxir/bench/stats"
)

func TestTimedUnits(t *testing.T) {
	c, e := Case{ID: "c", Grammar: "json"}, Entrants[0]
	runs := []Run{
		{Case: c.ID, Entrant: e.ID, InputBytes: 512, Outcome: Completes, ParseNs: 4999},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Completes, ParseNs: 5000},
		{Case: c.ID, Entrant: e.ID, InputBytes: 2048, Outcome: Completes, ParseNs: TimedLimit.Nanoseconds()},
		{Case: c.ID, Entrant: e.ID, InputBytes: 4096, Outcome: Completes, ParseNs: TimedLimit.Nanoseconds() + 1},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: ControlledStop, ParseNs: 10},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: UnexpectedEnd, End: "syntax-error", ParseNs: 10},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Runaway},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Completes, ParseNs: 10, Arm: ArmHead, Round: 1},
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Completes, ParseNs: 10, CancelAfterNs: 1},
	}
	units, err := TimedUnits(runs, []Case{c}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 3 || units[0].InputBytes != 512 || units[1].InputBytes != 1024 || units[2].InputBytes != 2048 || units[0].Case.ID != c.ID || units[0].Entrant.ID != e.ID {
		t.Fatalf("units %+v", units)
	}
	// With a floor, a rung whose sweep parse took less stays its single run.
	units, err = TimedUnits(runs, []Case{c}, 5000*time.Nanosecond, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 2 || units[0].InputBytes != 1024 || units[1].InputBytes != 2048 {
		t.Fatalf("units above the floor %+v", units)
	}
	// With a peak limit, a rung whose sweep peak was above it stays its single run.
	peaks := []Run{
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Completes, ParseNs: 10, PeakBytes: 2 << 30},
		{Case: c.ID, Entrant: e.ID, InputBytes: 2048, Outcome: Completes, ParseNs: 10, PeakBytes: 2<<30 + 1},
	}
	if units, err = TimedUnits(peaks, []Case{c}, 0, 2<<30); err != nil || len(units) != 1 || units[0].InputBytes != 1024 {
		t.Fatalf("units within the peak limit %+v, %v", units, err)
	}
	if units, err = TimedUnits(peaks, []Case{c}, 0, 0); err != nil || len(units) != 2 {
		t.Fatalf("units without a peak limit %+v, %v", units, err)
	}
	if _, err := TimedUnits([]Run{{Case: "nope", Entrant: e.ID, Outcome: Completes}}, []Case{c}, 0, 0); err == nil {
		t.Error("an unknown case was accepted")
	}
	if _, err := TimedUnits([]Run{{Case: c.ID, Entrant: "nope", Outcome: Completes}}, []Case{c}, 0, 0); err == nil {
		t.Error("an unknown entrant was accepted")
	}
}

func TestSingleReason(t *testing.T) {
	floor, peak := 10*time.Millisecond, int64(2<<30)
	for _, tc := range []struct {
		r    Run
		want string
	}{
		{Run{Outcome: Completes, ParseNs: 20e6, PeakBytes: 1 << 30}, ""},
		{Run{Outcome: Completes, ParseNs: floor.Nanoseconds(), PeakBytes: peak}, ""},
		{Run{Outcome: Completes, ParseNs: TimedLimit.Nanoseconds()}, ""},
		{Run{Outcome: ControlledStop, ParseNs: 20e6}, SingleEnded},
		{Run{Outcome: UnexpectedEnd, ParseNs: 20e6}, SingleEnded},
		{Run{Outcome: Completes, ParseNs: TimedLimit.Nanoseconds() + 1}, SingleSlow},
		{Run{Outcome: Completes, ParseNs: floor.Nanoseconds() - 1}, SingleFast},
		{Run{Outcome: Completes, ParseNs: 20e6, PeakBytes: peak + 1}, SingleWarmPeak},
	} {
		if got := SingleReason(tc.r, floor, peak); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.r, got, tc.want)
		}
	}
	if got := SingleReason(Run{Outcome: Completes, ParseNs: 20e6, PeakBytes: 3 << 30}, 0, 0); got != "" {
		t.Errorf("no peak limit: %q", got)
	}
}

// TestCorpusUnits checks that a corpus's timed part leaves out the rungs below its floor and, for
// warm runs, the rungs whose sweep peak is above half the memory cap.
func TestCorpusUnits(t *testing.T) {
	c, e := Case{ID: "c", Grammar: "json"}, Entrants[0]
	sweep := []Run{
		{Case: c.ID, Entrant: e.ID, InputBytes: 1024, Outcome: Completes, ParseNs: 1e6, PeakBytes: 1 << 20},
		{Case: c.ID, Entrant: e.ID, InputBytes: 2048, Outcome: Completes, ParseNs: 2e7, PeakBytes: 1 << 20},
		{Case: c.ID, Entrant: e.ID, InputBytes: 4096, Outcome: Completes, ParseNs: 5e8, PeakBytes: DefaultCaps.MemoryBytes/2 + 1},
	}
	sizes := func(us []Unit) []int {
		var out []int
		for _, u := range us {
			out = append(out, u.InputBytes)
		}
		return out
	}
	floored := Corpus{Cases: []Case{c}, SingleBelow: 10 * time.Millisecond}
	if us, err := CorpusUnits(floored, sweep, DefaultCaps, 0); err != nil || !slices.Equal(sizes(us), []int{2048, 4096}) {
		t.Errorf("single runs above the floor: %v, %v", sizes(us), err)
	}
	warm := Corpus{Cases: []Case{c}, Warm: time.Second}
	if us, err := CorpusUnits(warm, sweep, DefaultCaps, time.Second); err != nil || !slices.Equal(sizes(us), []int{1024, 2048}) {
		t.Errorf("warm runs within the peak limit: %v, %v", sizes(us), err)
	}
}

// TestCaptureAdmitsByTheWarmPeak checks that a capture times warm only the rungs within the warm
// peak limit: a rung over it, which the sweep completed within the timed limits, is not run.
func TestCaptureAdmitsByTheWarmPeak(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	e := Entrants[0]
	sweep := []Run{
		{Case: c.ID, Entrant: e.ID, InputBytes: 16, Outcome: Completes, ParseNs: 2e7, PeakBytes: 1 << 20},
		{Case: c.ID, Entrant: e.ID, InputBytes: 32, Outcome: Completes, ParseNs: 4e7, PeakBytes: DefaultCaps.MemoryBytes/2 + 1},
	}
	var runs []Run
	prepare := func() (Sweep, Runner, error) {
		return Sweep{Runner: Runner{Bin: bin}, Caps: DefaultCaps, Dir: t.TempDir(), Emit: func(r Run) error { runs = append(runs, r); return nil }}, Runner{Bin: bin}, nil
	}
	if err := capture(Corpus{Cases: []Case{c}, Rule: stats.BoardContinuation, Warm: time.Second}, sweep, time.Second, prepare); err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatal("no timed runs")
	}
	for _, r := range runs {
		if r.InputBytes != 16 || r.WarmNs != time.Second.Nanoseconds() {
			t.Errorf("run %+v, want only the rung within the warm peak limit, warm", r)
		}
	}
	// A single parse has no peak limit: both rungs run.
	runs = nil
	if err := capture(Corpus{Cases: []Case{c}, Rule: stats.BoardContinuation}, sweep, 0, prepare); err != nil {
		t.Fatal(err)
	}
	sizes := map[int]bool{}
	for _, r := range runs {
		sizes[r.InputBytes] = true
	}
	if !sizes[16] || !sizes[32] {
		t.Errorf("single-parse capture ran the rungs %v, want 16 and 32", sizes)
	}
}

func TestWarmPeakLimit(t *testing.T) {
	if got := WarmPeakLimit(DefaultCaps, 0); got != 0 {
		t.Errorf("single runs: %d, want no limit", got)
	}
	if got := WarmPeakLimit(DefaultCaps, time.Second); got != DefaultCaps.MemoryBytes/2 {
		t.Errorf("warm runs: %d, want half the memory cap", got)
	}
}

func TestControlCopiesTheRunners(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "parserun.bin")
	if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	ts := filepath.Join(dir, "ts")
	if err := os.MkdirAll(filepath.Join(ts, "json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ts, "json", "parser.ts"), []byte("parser"), 0o644); err != nil {
		t.Fatal(err)
	}
	head := Runner{Bin: bin, Node: "node", TSScript: "script", TSDir: ts}
	c, err := Control(head, dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Bin == head.Bin || c.TSDir == head.TSDir || c.Node != head.Node || c.TSScript != head.TSScript {
		t.Fatalf("control %+v of %+v", c, head)
	}
	for from, to := range map[string]string{bin: c.Bin, filepath.Join(ts, "json", "parser.ts"): filepath.Join(c.TSDir, "json", "parser.ts")} {
		a, _ := os.ReadFile(from)
		b, err := os.ReadFile(to)
		if err != nil || !bytes.Equal(a, b) {
			t.Errorf("%s is no copy of %s: %v", to, from, err)
		}
	}
	if fi, err := os.Stat(c.Bin); err != nil || fi.Mode()&0o100 == 0 {
		t.Errorf("the control runner is not executable: %v", err)
	}
}

func TestTimedContinues(t *testing.T) {
	bin := fakeRunner(t)
	var runs []Run
	s := Sweep{
		Runner: Runner{Bin: bin},
		Caps:   Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30},
		Dir:    t.TempDir(),
		Emit:   func(r Run) error { runs = append(runs, r); return nil },
	}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return bytes.Repeat([]byte("1"), n) }}
	units := []Unit{{c, Entrant{ID: "ok"}, 1024}, {c, Entrant{ID: "jitter"}, 2048}}
	rule := stats.Continuation{MinRounds: 6, MaxRounds: 8, MaxWidth: 0.01, AALimit: 0.015}
	if err := s.Timed(Runner{Bin: bin}, rule, units, 0); err != nil {
		t.Fatal(err)
	}
	count := map[string]map[string]int{}
	rounds := map[string]int{}
	for _, r := range runs {
		if count[r.Entrant] == nil {
			count[r.Entrant] = map[string]int{}
		}
		count[r.Entrant][r.Arm]++
		rounds[r.Entrant] = max(rounds[r.Entrant], r.Round)
		if r.Outcome != Completes || r.Round < 1 {
			t.Errorf("run %+v", r)
		}
	}
	// The steady unit has a zero-width interval and stops at the least rounds; the jittery one is
	// wider than 1% of its median and runs to the most.
	if count["ok"][ArmHead] != 6 || count["ok"][ArmControl] != 6 || rounds["ok"] != 6 {
		t.Errorf("steady unit: %v arms, %d rounds", count["ok"], rounds["ok"])
	}
	if count["jitter"][ArmHead] != 8 || count["jitter"][ArmControl] != 8 || rounds["jitter"] != 8 {
		t.Errorf("jittery unit: %v arms, %d rounds", count["jitter"], rounds["jitter"])
	}
}

// TestTimedFutileAndSampled checks the board's rule in the timed part: a unit whose interval after
// the least rounds is wider than the futility limit stops there, and only a quarter of the units of
// each entrant, spread over its cases and sizes, run the control arm.
func TestTimedFutileAndSampled(t *testing.T) {
	bin := fakeRunner(t)
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return bytes.Repeat([]byte("1"), n) }}
	var units []Unit
	for k := range 8 {
		units = append(units, Unit{c, Entrant{ID: "ok"}, 1024 << k})
	}
	units = append(units, Unit{c, Entrant{ID: "wild"}, 1024})
	if err := s.Timed(Runner{Bin: bin}, stats.BoardContinuation, units, 0); err != nil {
		t.Fatal(err)
	}
	control := map[int]int{}
	rounds := map[string]int{}
	for _, r := range runs {
		if r.Arm == ArmControl && r.Entrant == "ok" {
			control[r.InputBytes]++
		}
		rounds[r.Entrant] = max(rounds[r.Entrant], r.Round)
	}
	if len(control) != 2 || control[1024] != 6 || control[1024<<4] != 6 {
		t.Errorf("the units of ok with the control arm, by size: %v", control)
	}
	if rounds["wild"] != stats.BoardContinuation.MinRounds {
		t.Errorf("a unit 10%% wide took %d rounds, want the least", rounds["wild"])
	}
}

// TestTimedRecordsAStop checks that a rung that completed in the sweep but stops in a timed round,
// on its try and its retry, ends its rounds with that run as an outcome, and the part goes on.
func TestTimedRecordsAStop(t *testing.T) {
	timedFails(t, "limit", ControlledStop)
}

// TestTimedRecordsAnUnexpectedEnd checks that a rung that ended as its input calls for in the
// sweep, but rejects its valid input in a timed round, ends its rounds with that run instead of
// being timed, and the part goes on.
func TestTimedRecordsAnUnexpectedEnd(t *testing.T) {
	timedFails(t, "syntax", UnexpectedEnd)
}

// timedFails times a unit of an entrant that fails beside one that completes, and checks that the
// failing unit's one emitted run has the outcome, while the other takes its rounds.
func timedFails(t *testing.T, entrant, outcome string) {
	t.Helper()
	bin := fakeRunner(t)
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, []Unit{{c, Entrant{ID: entrant}, 16}, {c, Entrant{ID: "ok"}, 16}}, 0); err != nil {
		t.Fatal(err)
	}
	byEntrant := map[string][]Run{}
	for _, r := range runs {
		byEntrant[r.Entrant] = append(byEntrant[r.Entrant], r)
	}
	if f := byEntrant[entrant]; len(f) != 1 || f[0].Outcome != outcome || f[0].Round != 1 || f[0].Arm == "" {
		t.Errorf("the failing unit's runs: %+v", f)
	}
	if n := len(byEntrant["ok"]); n < stats.BoardHostile.MinRounds {
		t.Errorf("the other unit took %d runs", n)
	}
}

func TestTimedWarm(t *testing.T) {
	bin := fakeRunner(t)
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardContinuation, []Unit{{c, Entrant{ID: "warm"}, 16}}, time.Second); err != nil {
		t.Fatal(err)
	}
	// The one unit of its entrant is the first of its stratum, which runs the control.
	if len(runs) != 2*stats.BoardContinuation.MinRounds {
		t.Fatalf("%d runs", len(runs))
	}
	for _, r := range runs {
		if r.WarmNs != time.Second.Nanoseconds() || r.Iterations != 1234 || r.ParseNs != 800 {
			t.Errorf("run %+v", r)
		}
	}
}
