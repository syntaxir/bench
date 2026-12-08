package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/stats"
)

// TestProcsResume kills a part after some of its processes and runs it again from its journal:
// the journaled processes are replayed with their lines and not run, the torn line that the kill
// left is dropped, and the rest run.
func TestProcsResume(t *testing.T) {
	cfg := &timedConfig{dir: t.TempDir(), lock: "w1"}
	path := cfg.journalPath("go")
	ran := map[string]int{}
	proc := func(key string) func() ([]string, []string, error) {
		return func() ([]string, []string, error) {
			ran[key]++
			return []string{key + " 100 ns/op"}, []string{"goos: darwin"}, nil
		}
	}
	keys := []string{"1 unit head A", "1 unit control A", "2 unit head A", "2 unit control A"}
	j, atoms, err := cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := newProcs(j, atoms, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys[:2] {
		if _, err := ps.run(k, proc(k)); err != nil {
			t.Fatal(err)
		}
	}
	j.Close()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"key":"2 unit he`)
	f.Close()

	j, atoms, err = cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if len(atoms) != 2 {
		t.Fatalf("the journal holds %q", atoms)
	}
	ps, err = newProcs(j, atoms, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		rec, err := ps.run(k, proc(k))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(rec.Lines, []string{k + " 100 ns/op"}) || !slices.Equal(rec.Config, []string{"goos: darwin"}) || rec.Failed != "" {
			t.Errorf("%s: %+v", k, rec)
		}
	}
	for _, k := range keys {
		if ran[k] != 1 {
			t.Errorf("%s ran %d times, want once over the killed and the resumed part", k, ran[k])
		}
	}
}

// TestProcsToleratesFailures injects failing processes: one that fails once is retried and
// counts; one that fails twice is a failed atom, journaled, which a resumed part replays without
// running it; a part that does not tolerate failures fails; and MaxFailures failed processes in a
// row fail the part.
func TestProcsToleratesFailures(t *testing.T) {
	dir := t.TempDir()
	open := func(name string, tolerate bool) (*procs, *partJournal) {
		j, atoms, err := (&timedConfig{dir: dir}).openJournal(name, "m")
		if err != nil {
			t.Fatal(err)
		}
		ps, err := newProcs(j, atoms, tolerate, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ps, j
	}
	calls := map[string]int{}
	failing := func(key string, fails int) func() ([]string, []string, error) {
		return func() ([]string, []string, error) {
			if calls[key]++; calls[key] <= fails {
				return nil, nil, fmt.Errorf("exit status 2\npanic: boom")
			}
			return []string{"line"}, nil, nil
		}
	}
	ps, j := open("a.jsonl", true)
	if rec, err := ps.run("once", failing("once", 1)); err != nil || rec.Failed != "" || calls["once"] != 2 {
		t.Errorf("a process that failed once: %+v, %v, %d tries", rec, err, calls["once"])
	}
	if rec, err := ps.run("twice", failing("twice", 2)); err != nil || rec.Failed != "exit status 2" || rec.Lines != nil || calls["twice"] != 2 {
		t.Errorf("a process that failed twice: %+v, %v, %d tries", rec, err, calls["twice"])
	}
	if rec, err := ps.run("after", failing("after", 0)); err != nil || rec.Failed != "" {
		t.Errorf("a process after a failed one: %+v, %v", rec, err)
	}
	if rec, err := ps.run("last", failing("last", 2)); err != nil || rec.Failed == "" {
		t.Errorf("a process that failed twice at the end: %+v, %v", rec, err)
	}
	j.Close()
	// Resumed: the failed process before a completed one replays; the failed one at the end, which
	// may have stopped the part, runs again.
	ps, j = open("a.jsonl", true)
	if rec, err := ps.run("twice", failing("twice", 0)); err != nil || rec.Failed != "exit status 2" || calls["twice"] != 2 {
		t.Errorf("a resumed failed process: %+v, %v, %d tries", rec, err, calls["twice"])
	}
	if rec, err := ps.run("last", failing("last", 0)); err != nil || rec.Failed != "" || calls["last"] != 3 {
		t.Errorf("a resumed failed process at the end: %+v, %v, %d tries", rec, err, calls["last"])
	}
	j.Close()

	ps, j = open("b.jsonl", false)
	if _, err := ps.run("strict", failing("strict", 2)); err == nil || !strings.Contains(err.Error(), "exit status 2") {
		t.Errorf("a part that does not tolerate failures: %v", err)
	}
	j.Close()

	ps, j = open("c.jsonl", true)
	defer j.Close()
	var err error
	for i := range freshproc.MaxFailures {
		k := fmt.Sprint("bad", i)
		if _, err = ps.run(k, failing(k, 2)); i < freshproc.MaxFailures-1 && err != nil {
			t.Errorf("failed process %d: %v", i+1, err)
		}
		if i == 1 {
			// A process that completes resets the count.
			if _, err := ps.run("good", failing("good", 0)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err != nil {
		t.Errorf("%d failed processes, not in a row: %v", freshproc.MaxFailures, err)
	}
	if _, err := ps.run("good again", failing("good again", 0)); err != nil {
		t.Fatal(err)
	}
	for i := range freshproc.MaxFailures {
		k := fmt.Sprint("worse", i)
		if _, err = ps.run(k, failing(k, 2)); i < freshproc.MaxFailures-1 && err != nil {
			t.Errorf("failed process %d in a row: %v", i+1, err)
		}
	}
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d processes in a row failed", freshproc.MaxFailures)) {
		t.Errorf("%d failed processes in a row: %v", freshproc.MaxFailures, err)
	}
}

// TestRoundsFail checks a row whose process failed in a round: it ends its rounds there without
// a value, the header says why, and the other rows take their rounds.
func TestRoundsFail(t *testing.T) {
	rule := stats.Continuation{MinRounds: 6, MaxRounds: 8, MaxWidth: 0.01, AALimit: 0.015}
	const (
		a = "BenchmarkParse/CSV/closure/codepoints"
		b = "BenchmarkParse/XML/closure/codepoints"
	)
	r := newRounds(&timedConfig{rule: &rule}, "go", []string{"u1", "u2"})
	if err := r.setRows(0, []string{a}); err != nil {
		t.Fatal(err)
	}
	if err := r.setRows(1, []string{b}); err != nil {
		t.Fatal(err)
	}
	if err := r.plan(); err != nil {
		t.Fatal(err)
	}
	for round := 1; ; round++ {
		for i := range 2 {
			for _, arm := range []string{armHead, armControl} {
				if !r.runs(i, arm) {
					continue
				}
				if i == 0 && round == 2 && arm == armHead {
					if err := r.fail(0, arm, a, "signal: killed"); err != nil {
						t.Fatal(err)
					}
					continue
				}
				var lines []string
				for _, row := range r.open(i, arm) {
					lines = append(lines, fmt.Sprintf("%s-8 \t 100\t 1000 ns/op\t 10 B/op\t 1 allocs/op", row))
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
			break
		}
	}
	if n, why := taken(r, a); n != 2 || why != "failed" {
		t.Errorf("the failed row: %d rounds (%s)", n, why)
	}
	if n, why := taken(r, b); n != 6 || why != stats.StopSettled {
		t.Errorf("the other row: %d rounds (%s)", n, why)
	}
	p := &provenance{}
	r.annotate(p)
	if !slices.Contains(p.extra, "failed: "+a+" round 2, head arm: signal: killed") {
		t.Errorf("header lines %q", p.extra)
	}
	// Without the rule a unit runs whole, and a failed process fails the part.
	fixed := newRounds(&timedConfig{rounds: 3}, "go", []string{"u"})
	if err := fixed.fail(0, armHead, a, "signal: killed"); err == nil {
		t.Error("a failure without the rule was tolerated")
	}
}

// TestProcsCheckEveryProcess checks the wiring of the capture's check (the lock, the window, the
// power and the pins) into the go, ts and wedge parts: it runs before every process that is not
// replayed, and its error stops the part before the process runs.
func TestProcsCheckEveryProcess(t *testing.T) {
	cfg := &timedConfig{dir: t.TempDir(), lock: "w1"}
	j, atoms, err := cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	ran, checks := 0, 0
	lost := fmt.Errorf("the window is lost")
	check := func() error {
		if checks++; checks == 3 {
			return lost
		}
		return nil
	}
	proc := func() ([]string, []string, error) { ran++; return []string{"x"}, nil, nil }
	ps, err := newProcs(j, atoms, true, check)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err = ps.run(fmt.Sprint(i), proc); err != nil {
			break
		}
	}
	j.Close()
	if err != lost || ran != 2 || checks != 3 {
		t.Fatalf("stopped with %v after %d processes and %d checks", err, ran, checks)
	}
	j, atoms, err = cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if ps, err = newProcs(j, atoms, true, check); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := ps.run(fmt.Sprint(i), proc); err != nil {
			t.Fatal(err)
		}
	}
	if ran != 3 || checks != 4 {
		t.Errorf("resumed: %d processes and %d checks, want the third with one check", ran, checks)
	}
}

// TestProcsRetryTheFailuresThatStoppedIt stops a part at MaxFailures failed processes in a row
// and resumes it: the failures are run again rather than replayed, and the part goes on.
func TestProcsRetryTheFailuresThatStoppedIt(t *testing.T) {
	cfg := &timedConfig{dir: t.TempDir()}
	broken := true
	proc := func() ([]string, []string, error) {
		if broken {
			return nil, nil, fmt.Errorf("signal: killed")
		}
		return []string{"x"}, nil, nil
	}
	j, atoms, err := cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := newProcs(j, atoms, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.run("ok", func() ([]string, []string, error) { return []string{"x"}, nil, nil }); err != nil {
		t.Fatal(err)
	}
	for i := range freshproc.MaxFailures {
		_, err = ps.run(fmt.Sprint(i), proc)
	}
	j.Close()
	if err == nil {
		t.Fatal("the part did not stop")
	}
	broken = false
	j, atoms, err = cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if ps, err = newProcs(j, atoms, true, nil); err != nil {
		t.Fatal(err)
	}
	if len(ps.done) != 1 {
		t.Errorf("replayed %d atoms, want only the completed one", len(ps.done))
	}
	// The resumed part is stopped after two retries, and resumed again: the retried processes
	// replace their failed records and replay, and the three failures after them run again.
	for i := range 2 {
		if rec, err := ps.run(fmt.Sprint(i), proc); err != nil || rec.Failed != "" {
			t.Errorf("resumed %d: %+v, %v", i, rec, err)
		}
	}
	j.Close()
	j, atoms, err = cfg.openJournal("go", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if ps, err = newProcs(j, atoms, true, nil); err != nil {
		t.Fatal(err)
	}
	if len(ps.done) != 3 {
		t.Errorf("replayed %d atoms, want the completed one and the 2 retried", len(ps.done))
	}
	ran := 0
	for i := range freshproc.MaxFailures {
		if rec, err := ps.run(fmt.Sprint(i), func() ([]string, []string, error) { ran++; return proc() }); err != nil || rec.Failed != "" {
			t.Errorf("resumed again %d: %+v, %v", i, rec, err)
		}
	}
	if ran != 3 {
		t.Errorf("resumed again: %d processes ran, want the 3 failures not yet retried", ran)
	}
}

// TestJournalNotesWindowsAndStart checks the header that a part's journal gives it: the start of
// its first window, a window note only before a window's first new atom, so a rerun that only
// replays adds none, and every window listed when there was more than one.
func TestJournalNotesWindowsAndStart(t *testing.T) {
	dir := t.TempDir()
	open := func(lock string) *partJournal {
		j, _, err := (&timedConfig{dir: dir, lock: lock}).openJournal("go", "m")
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	j := open("w1")
	j.Append("a")
	j.Append("b")
	j.Close()
	path := (&timedConfig{dir: dir}).journalPath("go")
	first, _ := os.ReadFile(path)
	open("w2").Close() // replays only
	if again, _ := os.ReadFile(path); string(again) != string(first) {
		t.Errorf("a rerun that only replays changed the journal:\n%s", again)
	}
	p := &provenance{}
	if err := journalWindows(path, p); err != nil || len(p.extra) != 0 || p.started.IsZero() {
		t.Errorf("one window: %q, started %v, %v", p.extra, p.started, err)
	}
	started := p.started
	j = open("w2")
	j.Append("c")
	j.Close()
	p = &provenance{}
	if err := journalWindows(path, p); err != nil || !slices.Equal(p.extra, []string{"window: w1", "window: w2"}) || !p.started.Equal(started) {
		t.Errorf("two windows: %q, started %v (want %v), %v", p.extra, p.started, started, err)
	}
}

// TestAllocJournal kills the alloc part after some rows and resumes it: the measured rows replay,
// a failed row at the end runs again, and the rest run once.
func TestAllocJournal(t *testing.T) {
	cfg := &timedConfig{dir: t.TempDir()}
	calls := map[string]int{}
	failB := true
	run := func(row string) (allocCount, error) {
		calls[row]++
		if row == "BenchmarkX/b" && failB {
			return allocCount{}, fmt.Errorf("the collector ran")
		}
		return allocCount{100, 1}, nil
	}
	rows := []string{"BenchmarkX/a", "BenchmarkX/b", "BenchmarkX/c"}
	j, atoms, err := cfg.openJournal("alloc", "m")
	if err != nil {
		t.Fatal(err)
	}
	// The part is killed after its second row, which failed.
	if _, err := measureAllocsLogged("none", rows[:2], run, newAllocLog(j, atoms, nil)); err != nil {
		t.Fatal(err)
	}
	j.Close()
	failB = false
	j, atoms, err = cfg.openJournal("alloc", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	got, err := measureAllocsLogged("none", rows, run, newAllocLog(j, atoms, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := "BenchmarkX/a 20 100 B/op 1 allocs/op\nBenchmarkX/b 20 100 B/op 1 allocs/op\nBenchmarkX/c 20 100 B/op 1 allocs/op\n"
	if string(got) != want {
		t.Errorf("resumed:\n%s", got)
	}
	if calls["BenchmarkX/a"] != 1 || calls["BenchmarkX/b"] != 3 || calls["BenchmarkX/c"] != 1 {
		t.Errorf("runs %v: want a once, b twice failing and once more, c once", calls)
	}
}

// TestManifestNamesTheMachine checks that a part's manifest names the machine, so that a part does
// not resume on another.
func TestManifestNamesTheMachine(t *testing.T) {
	if m := (&timedConfig{}).captureManifest("go"); !strings.Contains(m, freshproc.MachineID()) {
		t.Errorf("the manifest %q does not name the machine", m)
	}
}

// TestAllocJournalResumesTwice stops the alloc part at MaxFailures failed rows in a row, resumes it
// once the rows pass, stops it after two retried rows, and resumes it again: the retried rows
// replace their failed atoms and replay, the failures after them are measured again, and the pins
// are checked before every row measured, not before a replayed one.
func TestAllocJournalResumesTwice(t *testing.T) {
	cfg := &timedConfig{dir: t.TempDir()}
	calls := map[string]int{}
	broken := true
	run := func(row string) (allocCount, error) {
		calls[row]++
		if broken && row != "BenchmarkX/a" {
			return allocCount{}, fmt.Errorf("the collector ran")
		}
		return allocCount{100, 1}, nil
	}
	rows := []string{"BenchmarkX/a"}
	for i := range freshproc.MaxFailures {
		rows = append(rows, fmt.Sprintf("BenchmarkX/%d", i))
	}
	checks := 0
	check := func() error { checks++; return nil }
	window := func(rows []string) ([]byte, error) {
		j, atoms, err := cfg.openJournal("alloc", "m")
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		return measureAllocsLogged("none", rows, run, newAllocLog(j, atoms, check))
	}
	if _, err := window(rows); err == nil {
		t.Fatal("the part did not stop")
	}
	if checks != len(rows) {
		t.Errorf("%d checks for %d rows measured", checks, len(rows))
	}
	broken = false
	if _, err := window(rows[:3]); err != nil {
		t.Fatal(err)
	}
	clear(calls)
	checks = 0
	got, err := window(rows)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "failed") {
		t.Errorf("resumed again:\n%s", got)
	}
	if n := strings.Count(string(got), "\n"); n != len(rows) {
		t.Errorf("resumed again: %d lines for %d rows:\n%s", n, len(rows), got)
	}
	if len(calls) != 3 || calls["BenchmarkX/2"] != 1 || calls["BenchmarkX/4"] != 1 || checks != 3 {
		t.Errorf("resumed again: rows run %v, %d checks; want the 3 failures not yet retried, each checked once", calls, checks)
	}
	// A failed check stops the part before the row is measured.
	pinned := fmt.Errorf("the checkout moved")
	cfg.fresh = true
	clear(calls)
	j, atoms, err := cfg.openJournal("alloc", "m")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, err := measureAllocsLogged("none", rows, run, newAllocLog(j, atoms, func() error { return pinned })); err != pinned || len(calls) != 0 {
		t.Errorf("a failed check: %v, rows run %v", err, calls)
	}
}
