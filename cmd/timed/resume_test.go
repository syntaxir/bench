package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/stats"
)

// TestProcsResume kills a part after some of its processes and runs it again from its journal:
// the journaled processes are replayed with their lines and not run, the torn line that the kill
// left is dropped, and the rest run.
func TestProcsResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal-go.jsonl")
	ran := map[string]int{}
	proc := func(key string) func() ([]string, []string, error) {
		return func() ([]string, []string, error) {
			ran[key]++
			return []string{key + " 100 ns/op"}, []string{"goos: darwin"}, nil
		}
	}
	keys := []string{"1 unit head A", "1 unit control A", "2 unit head A", "2 unit control A"}
	j, atoms, _, err := journal.Open(path, "m", false)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := newProcs(j, atoms, true)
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

	j, atoms, _, err = journal.Open(path, "m", false)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if len(atoms) != 2 {
		t.Fatalf("the journal holds %q", atoms)
	}
	ps, err = newProcs(j, atoms, true)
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
	open := func(name string, tolerate bool) (*procs, *journal.Journal) {
		j, atoms, _, err := journal.Open(filepath.Join(dir, name), "m", false)
		if err != nil {
			t.Fatal(err)
		}
		ps, err := newProcs(j, atoms, tolerate)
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
	j.Close()
	ps, j = open("a.jsonl", true)
	if rec, err := ps.run("twice", failing("twice", 0)); err != nil || rec.Failed != "exit status 2" || calls["twice"] != 2 {
		t.Errorf("a resumed failed process: %+v, %v, %d tries", rec, err, calls["twice"])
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
