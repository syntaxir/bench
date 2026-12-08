package main

import (
	"strings"
	"testing"

	"github.com/syntaxir/bench/freshproc"
)

// A sweep belongs to a capture only with its corpus and the capture's clean commits.
func TestSweepMatches(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	sweep := "# corpus: hostile\n# part: sweep\n# commit-sha: " + a + "\n# harness-sha: " + b + "\n# started: x\n{}\n# ended: y\n"
	if err := sweepMatches([]byte(sweep), "hostile", a, b); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ data, corpus, commit string }{
		"corpus":   {sweep, "scaling", a},
		"commit":   {sweep, "hostile", b},
		"dirty":    {strings.Replace(sweep, a, a+" (with uncommitted changes)", 1), "hostile", a},
		"unended":  {strings.Replace(sweep, "# ended: y\n", "", 1), "hostile", a},
		"cancel":   {strings.Replace(sweep, "part: sweep", "part: cancel", 1), "hostile", a},
		"headless": {"{}\n", "hostile", a},
	} {
		if err := sweepMatches([]byte(c.data), c.corpus, c.commit, b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The A/A analysis of a fresh-process part has a row per rung and per cancellation.
func TestAnalyzeFresh(t *testing.T) {
	var runs []freshproc.Run
	ns := int64(5000)
	for round := 1; round <= 7; round++ {
		for _, arm := range []string{armHead, armControl} {
			runs = append(runs,
				freshproc.Run{Case: "c", Entrant: "e", InputBytes: 1024, Arm: arm, Round: round, ParseNs: 1000 + int64(round), Outcome: freshproc.Completes},
				freshproc.Run{Case: "c", Entrant: "e", Arm: arm, Round: round, CancelAfterNs: 1e8, CancelNs: &ns},
				freshproc.Run{Case: "c", Entrant: "n", Arm: arm, Round: round, CancelAfterNs: 1e8})
		}
	}
	// A rung whose timed run failed has no row: its sweep's single run stands.
	runs = append(runs, freshproc.Run{Case: "c", Entrant: "f", InputBytes: 1024, Arm: armHead, Round: 1, Outcome: freshproc.Crash})
	a, most, err := analyzeFresh(runs)
	if err != nil {
		t.Fatal(err)
	}
	if most != 7 || len(a.rows) != 2 || a.rejected {
		t.Errorf("most %d, rows %d, rejected %v", most, len(a.rows), a.rejected)
	}
	if _, _, err := analyzeFresh(runs[:0]); err == nil {
		t.Error("no runs accepted")
	}
}

// The fresh-process parts run only as board parts, each with its sweep.
func TestFreshPartsRefused(t *testing.T) {
	for name, o := range map[string]options{
		"no sweep":        {parts: "hostile", rounds: 10, continuation: true, sweeps: map[string]string{}},
		"sweep alone":     {parts: "go", rounds: 10, continuation: true, sweeps: map[string]string{"scaling": "s.jsonl"}},
		"no continuation": {parts: "scaling", rounds: 10, sweeps: map[string]string{"scaling": "s.jsonl"}},
		"base":            {parts: "hostile", rounds: 10, continuation: true, base: "v1", sweeps: map[string]string{"hostile": "h.jsonl"}},
	} {
		err := capture(t.TempDir(), t.TempDir(), o)
		if err == nil || !strings.Contains(err.Error(), "part") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
