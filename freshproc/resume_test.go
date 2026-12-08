package freshproc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/stats"
)

var errKilled = errors.New("killed")

// journaled runs part through a journal at path as Main does: the journal's runs are Done, and every
// run that ends is appended. With killAfter above 0, the part is killed as the run after killAfter
// new runs ends, before it is written, and a torn line is left at the end of the journal, as a kill
// in the middle of a write leaves it. It returns the runs that the part wrote.
func journaled(t *testing.T, path string, killAfter int, part func(Sweep) error, s Sweep) ([]Run, error) {
	t.Helper()
	j, atoms, _, err := journal.Open(path, "manifest", false)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	done, err := ReadRuns([]byte(strings.Join(atoms, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	s.Done = map[string]Run{}
	for _, r := range done {
		s.Done[RunKey(r)] = r
	}
	var wrote []Run
	s.Emit = func(r Run) error {
		if killAfter > 0 && len(wrote) == killAfter {
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			if err != nil {
				return err
			}
			f.WriteString(`{"case":"c","entrant":"tal`)
			f.Close()
			return errKilled
		}
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		wrote = append(wrote, r)
		return j.Append(string(line))
	}
	return wrote, part(s)
}

// tally returns how many times the fake runner ran the tally entrant, and resets the count.
func tally(t *testing.T, bin string) int {
	t.Helper()
	data, err := os.ReadFile(bin + ".tally")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	os.Remove(bin + ".tally")
	return bytes.Count(data, []byte("x"))
}

// runKeys returns the keys of runs, sorted.
func runKeys(runs []Run) []string {
	var keys []string
	for _, r := range runs {
		keys = append(keys, RunKey(r))
	}
	slices.Sort(keys)
	return keys
}

// TestTimedResumes kills a timed part in the middle of its rounds and runs it again from its
// journal: the second run replays the journaled runs without running them, drops the torn line,
// and runs only the rest, so that the two together run what one uninterrupted part runs, each
// once, and decide the same rounds.
func TestTimedResumes(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return bytes.Repeat([]byte("1"), n) }}
	units := []Unit{{c, Entrant{ID: "tally"}, 1024}, {c, Entrant{ID: "tally"}, 2048}, {c, Entrant{ID: "limit"}, 1024}}
	rule := stats.Continuation{MinRounds: 6, MaxRounds: 8, MaxWidth: 0.01, AALimit: 0.015}
	part := func(s Sweep) error { return s.Timed(Runner{Bin: bin}, rule, units, 0) }
	sweep := func() Sweep {
		return Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir()}
	}

	whole, err := journaled(t, filepath.Join(t.TempDir(), "whole.jsonl"), 0, part, sweep())
	if err != nil {
		t.Fatal(err)
	}
	wholeRuns := tally(t, bin)

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	first, err := journaled(t, path, 9, part, sweep())
	if !errors.Is(err, errKilled) || len(first) != 9 {
		t.Fatalf("the killed part: %d runs, %v", len(first), err)
	}
	firstRuns := tally(t, bin)
	second, err := journaled(t, path, 0, part, sweep())
	if err != nil {
		t.Fatal(err)
	}
	secondRuns := tally(t, bin)

	if got, want := runKeys(append(first, second...)), runKeys(whole); !slices.Equal(got, want) {
		t.Errorf("the killed and the resumed part ran\n%q\nwant\n%q", got, want)
	}
	// The run that the kill cut off ran in the killed part and runs again; no other runs twice.
	if firstRuns+secondRuns != wholeRuns+1 {
		t.Errorf("the tally entrant ran %d + %d times, want %d + 1", firstRuns, secondRuns, wholeRuns)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), `"entrant":"tal`+"\n") || !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("the journal keeps the torn line: %v\n%s", err, data)
	}
	j, atoms, _, err := journal.Open(path, "manifest", false)
	if err != nil {
		t.Fatal(err)
	}
	j.Close()
	if len(atoms) != len(whole) {
		t.Errorf("the journal holds %d runs, want %d", len(atoms), len(whole))
	}
}

// TestSweepResumes kills a sweep in the middle of its ladders and runs it again from its journal:
// the two together run every rung once, but for the one the kill cut off.
func TestSweepResumes(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return bytes.Repeat([]byte("1"), n) }}
	caps := Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30, InputBytes: 16 << 10}
	part := func(s Sweep) error { return s.Run([]Case{c}, []Entrant{{ID: "tally"}}) }
	sweep := func() Sweep { return Sweep{Runner: Runner{Bin: bin}, Caps: caps, Dir: t.TempDir()} }

	whole, err := journaled(t, filepath.Join(t.TempDir(), "whole.jsonl"), 0, part, sweep())
	if err != nil {
		t.Fatal(err)
	}
	wholeRuns := tally(t, bin)
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	first, err := journaled(t, path, 3, part, sweep())
	if !errors.Is(err, errKilled) {
		t.Fatalf("the killed sweep: %v", err)
	}
	firstRuns := tally(t, bin)
	second, err := journaled(t, path, 0, part, sweep())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := runKeys(append(first, second...)), runKeys(whole); !slices.Equal(got, want) {
		t.Errorf("the killed and the resumed sweep ran\n%q\nwant\n%q", got, want)
	}
	if got := firstRuns + tally(t, bin); got != wholeRuns+1 {
		t.Errorf("the tally entrant ran %d times, want %d + 1", got, wholeRuns)
	}
}

// TestTimedRetriesAFailure injects a failure into every first try of a unit's runs: each run is
// retried and completes, so the unit takes its rounds as if nothing failed, and the part goes on.
func TestTimedRetriesAFailure(t *testing.T) {
	bin := fakeRunner(t)
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, []Unit{{c, Entrant{ID: "flaky"}, 16}}, 0); err != nil {
		t.Fatal(err)
	}
	n := stats.BoardHostile.MaxRounds
	if len(runs) != 2*n {
		t.Errorf("%d runs, want %d", len(runs), 2*n)
	}
	for _, r := range runs {
		if r.Outcome != Completes {
			t.Errorf("run %+v", r)
		}
	}
	tries, _ := os.ReadFile(bin + ".flaky")
	if got := strings.TrimSpace(string(tries)); got != fmt.Sprint(4*n) {
		t.Errorf("the flaky entrant ran %s times, want %d: a failed try and its retry per run", got, 4*n)
	}
}

// TestTimedStopsAfterMaxFailures checks that a part goes on past failed units, also past
// MaxFailures of them that completed runs separate, and stops at MaxFailures failed units in a row,
// which say more than a bad rung.
func TestTimedStopsAfterMaxFailures(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	timed := func(failing int, ok bool) error {
		s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
			Emit: func(Run) error { return nil }}
		var units []Unit
		for k := range failing {
			units = append(units, Unit{c, Entrant{ID: "limit"}, 16 << k})
		}
		if ok {
			units = append(units, Unit{c, Entrant{ID: "ok"}, 16})
		}
		return s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0)
	}
	if err := timed(MaxFailures-1, false); err != nil {
		t.Errorf("%d failed units: %v", MaxFailures-1, err)
	}
	// Round 1 runs the units from the second: four fail, the completed unit resets the count, and
	// the first fails.
	if err := timed(MaxFailures, true); err != nil {
		t.Errorf("%d failed units, not in a row: %v", MaxFailures, err)
	}
	if err := timed(MaxFailures, false); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d timed rungs in a row failed", MaxFailures)) {
		t.Errorf("%d failed units: %v", MaxFailures, err)
	}
}

// TestTimedChecksEveryRun checks that a part checks the lock, the window, the power and the pins
// before every run that it does not replay, and stops at the run whose check fails, with the check's
// error; and that a resumed part's replayed runs need no check.
func TestTimedChecksEveryRun(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	var runs []Run
	checks := 0
	lost := errors.New("the window is lost")
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil },
		Check: func() error {
			if checks++; checks == 3 {
				return lost
			}
			return nil
		}}
	units := []Unit{{c, Entrant{ID: "ok"}, 16}}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0); !errors.Is(err, lost) {
		t.Fatalf("Timed = %v", err)
	}
	if len(runs) != 2 {
		t.Errorf("%d runs before the third check failed, want 2", len(runs))
	}
	// Resumed: the two runs replay without a check, and every other run checks once.
	s.Done, checks = map[string]Run{}, 100
	for _, r := range runs {
		s.Done[RunKey(r)] = r
	}
	runs = nil
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0); err != nil {
		t.Fatal(err)
	}
	if n := 2*stats.BoardHostile.MaxRounds - 2; len(runs) != n || checks != 100+n {
		t.Errorf("resumed: %d runs, %d checks; want %d of each", len(runs), checks-100, n)
	}
}

// TestTimedRetriesTheFailuresThatStoppedIt stops a timed part at MaxFailures failed runs in a row
// and resumes it: DropTrailingFailures leaves the failed runs out of the replay, so they run again.
func TestTimedRetriesTheFailuresThatStoppedIt(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	var units []Unit
	for k := range MaxFailures {
		units = append(units, Unit{c, Entrant{ID: "limit"}, 16 << k})
	}
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Dir: t.TempDir(),
		Emit: func(r Run) error { runs = append(runs, r); return nil }}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0); err == nil {
		t.Fatal("the part did not stop")
	}
	if len(runs) != MaxFailures {
		t.Fatalf("%d runs, want %d failed", len(runs), MaxFailures)
	}
	done := DropTrailingFailures(runs)
	if len(done) != 0 {
		t.Errorf("replayed after the stop: %+v", done)
	}
	ok := append([]Run{{Outcome: Completes}}, runs...)
	if got := DropTrailingFailures(append(ok, Run{Outcome: Completes})); len(got) != len(ok)+1 {
		t.Errorf("failures before a completed run were dropped: %d of %d", len(got), len(ok)+1)
	}
	// The resumed part runs the failed units again (and stops again, since they still fail).
	s.Done, runs = map[string]Run{}, nil
	for _, r := range done {
		s.Done[RunKey(r)] = r
	}
	if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0); err == nil || len(runs) != MaxFailures {
		t.Errorf("resumed: %d runs, %v; want the %d failed units run again", len(runs), err, MaxFailures)
	}
}

// TestTimedResumesTwiceAfterAStop stops a timed part at MaxFailures failed runs in a row, resumes it
// once the runs pass, kills the resumed part after two retried runs, and resumes it again: the
// journal holds a failed run and its retry for two keys, and the part reads one outcome per key
// (ReadJournal), runs again the three failures still at its end, and its output holds exactly one
// run per key (Journal.Collapse), which ReadRuns, as a board reads it, accepts.
func TestTimedResumesTwiceAfterAStop(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	var units []Unit
	for k := range MaxFailures + 1 {
		units = append(units, Unit{c, Entrant{ID: "gate"}, 16 << k})
	}
	caps := Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}
	// window runs the part as Main does on its journal at path, killed (with a torn line) as the
	// run after killAfter new runs ends, when killAfter is above 0.
	window := func(path string, killAfter int) (replayed, wrote int, err error) {
		j, atoms, _, err := journal.Open(path, "manifest", false)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		done, err := ReadJournal(atoms)
		if err != nil {
			t.Fatal(err)
		}
		done = DropTrailingFailures(done)
		s := Sweep{Runner: Runner{Bin: bin}, Caps: caps, Dir: t.TempDir(), Done: map[string]Run{}}
		for _, r := range done {
			s.Done[RunKey(r)] = r
		}
		s.Emit = func(r Run) error {
			if killAfter > 0 && wrote == killAfter {
				f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
				if err != nil {
					return err
				}
				f.WriteString(`{"case":"c","entrant":"ga`)
				f.Close()
				return errKilled
			}
			line, err := json.Marshal(r)
			if err != nil {
				return err
			}
			wrote++
			return j.Append(string(line))
		}
		if err := s.Timed(Runner{Bin: bin}, stats.BoardHostile, units, 0); err != nil {
			return len(done), wrote, err
		}
		return len(done), wrote, j.Collapse(journalKey)
	}
	path := filepath.Join(t.TempDir(), "journal-timed.jsonl")
	if _, wrote, err := window(path, 0); err == nil || wrote != MaxFailures {
		t.Fatalf("first window: %d runs, %v; want the part stopped after %d failed runs", wrote, err, MaxFailures)
	}
	if err := os.WriteFile(bin+".pass", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if replayed, wrote, err := window(path, 2); !errors.Is(err, errKilled) || replayed != 0 || wrote != 2 {
		t.Fatalf("second window: %d replayed, %d runs, %v; want none replayed and a kill after 2 runs", replayed, wrote, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Without the torn line that the kill left.
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	if _, err := ReadRuns(data); err == nil || !strings.Contains(err.Error(), "two runs") {
		t.Errorf("ReadRuns accepted a journal with a failed run and its retry: %v", err)
	}
	replayed, _, err := window(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if replayed != 2 {
		t.Errorf("third window replayed %d runs, want the 2 retried runs (not the 3 failures after them)", replayed)
	}
	if data, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	runs, err := ReadRuns(data)
	if err != nil {
		t.Fatalf("the output: %v", err)
	}
	// A part that passed from the start writes the same keys, each once.
	_, want, err := window(filepath.Join(t.TempDir(), "journal-timed.jsonl"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != want {
		t.Errorf("the output holds %d runs, want %d, one per key", len(runs), want)
	}
	for _, r := range runs {
		if r.Outcome != Completes {
			t.Errorf("the output holds a failed run: %+v", r)
		}
	}
}

// TestReadRunsRefusesTwoRunsOfAKey checks that ReadRuns, as a board reads a part's runs, refuses a
// key twice, and that ReadJournal keeps the last run of a key in the place of the first.
func TestReadRunsRefusesTwoRunsOfAKey(t *testing.T) {
	lines := []string{
		`{"case":"c","entrant":"e","inputBytes":16,"arm":"head","round":1,"outcome":"crash"}`,
		`{"case":"c","entrant":"e","inputBytes":16,"arm":"control","round":1,"outcome":"completes"}`,
		`{"case":"c","entrant":"e","inputBytes":16,"arm":"head","round":1,"outcome":"completes"}`,
	}
	if _, err := ReadRuns([]byte(strings.Join(lines, "\n"))); err == nil || !strings.Contains(err.Error(), "two runs") {
		t.Errorf("ReadRuns = %v, want two runs of a key refused", err)
	}
	runs, err := ReadJournal(lines)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].Arm != ArmHead || runs[0].Outcome != Completes || runs[1].Arm != ArmControl {
		t.Errorf("ReadJournal = %+v", runs)
	}
}
