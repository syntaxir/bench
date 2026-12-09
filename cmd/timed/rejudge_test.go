package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syntaxir/bench/freshproc"
)

// noisyCancellation returns the runs of a part whose parse times agree between the arms and whose
// one cancellation latency is ten times slower in the control arm, with the parse of rung "slow"
// off by controlOff in the control arm.
func noisyCancellation(controlOff float64) []freshproc.Run {
	var runs []freshproc.Run
	fast, slow := int64(150_000), int64(1_500_000)
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{armHead, armControl} {
			cancel := &fast
			off := 1.0
			if arm == armControl {
				cancel, off = &slow, controlOff
			}
			runs = append(runs,
				freshproc.Run{Case: "c", Entrant: "e", InputBytes: 1024, Arm: arm, Round: round, ParseNs: 1_000_000 + int64(round), Outcome: freshproc.Completes},
				freshproc.Run{Case: "c", Entrant: "e", InputBytes: 2048, Arm: arm, Round: round, ParseNs: int64(2_000_000 * off), Outcome: freshproc.Completes},
				freshproc.Run{Case: "c", Entrant: "e", Arm: arm, Round: round, CancelAfterNs: 1e8, CancelNs: cancel, Outcome: freshproc.ControlledStop})
		}
	}
	return runs
}

// A cancellation latency is judged alone: noisy by its own A/A ratio, outside the part's geomean.
func TestAnalyzeFreshJudgesCancellationsAlone(t *testing.T) {
	a, _, err := analyzeFresh(noisyCancellation(1))
	if err != nil {
		t.Fatal(err)
	}
	if a.rejected || a.geomean != 1 {
		t.Errorf("geomean %v, rejected %v; want the parse times' 1, accepted", a.geomean, a.rejected)
	}
	var cancel row
	for _, r := range a.rows {
		if strings.HasPrefix(r.name, "cancel/") {
			cancel = r
		} else if r.alone {
			t.Errorf("%s: a parse time judged alone", r.name)
		}
	}
	if !cancel.alone || !cancel.noisy || cancel.aa != 10 {
		t.Errorf("the cancellation row: %+v; want alone, noisy, A/A 10", cancel)
	}
	if s := strings.Join(a.summary(), "\n"); !strings.Contains(s, "aa-alone: 1 of the rows with the control judged alone, outside the geomean (cancellation latencies), 1 of them noisy") {
		t.Errorf("summary:\n%s", s)
	}
	// The parse times still reject the part.
	if a, _, err := analyzeFresh(noisyCancellation(1.2)); err != nil || !a.rejected {
		t.Errorf("parse times 10%% apart in geomean: rejected %v, %v", a != nil && a.rejected, err)
	}
}

// rejudge judges a rejected part again: an accepted part becomes the results file, its runs and its
// pins as they were, with the new judgment and the judging harness; a rejected one stays rejected.
func TestRejudge(t *testing.T) {
	for _, c := range []struct {
		name       string
		controlOff float64
		accepted   bool
	}{{"accepted", 1, true}, {"rejected", 1.2, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			var body strings.Builder
			for _, r := range noisyCancellation(c.controlOff) {
				line, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				body.WriteString(string(line) + "\n")
			}
			head := "# commit-sha: aaa\n# harness-sha: measured\n# capture-manifest: part=hostile harness-sha=measured\n" +
				"# aa-geomean: 1.5000 (+50.00%, limit ±1.5%, rejected)\n# aa-noisy: 1 of 3 rows with the control (3 rows)\n" +
				"# rounds-taken: runs 6 (the most rounds of a rung or a cancellation)\n"
			if err := os.WriteFile(filepath.Join(dir, "results-hostile.rejected.jsonl"), []byte(head+body.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			accepted, err := rejudge(dir, "results-hostile.jsonl", "judge")
			if err != nil || accepted != c.accepted {
				t.Fatalf("rejudge = %v, %v; want %v", accepted, err, c.accepted)
			}
			name, gone := "results-hostile.jsonl", "results-hostile.rejected.jsonl"
			if !c.accepted {
				name, gone = gone, name
			}
			if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
				t.Errorf("%s is left", gone)
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			got := string(data)
			for _, want := range []string{"# harness-sha: measured\n", "# capture-manifest: part=hostile harness-sha=measured\n",
				"# rounds-taken: runs 6", "# judged-by: judge\n", "# aa-alone: 1 of", body.String()} {
				if !strings.Contains(got, want) {
					t.Errorf("%s lacks %q:\n%s", name, want, got)
				}
			}
			if strings.Count(got, "# aa-geomean: ") != 1 || strings.Contains(got, "1.5000") {
				t.Errorf("%s keeps the old judgment:\n%s", name, got[:strings.Index(got, "{")])
			}
			// Judging again replaces the judgment, never stacks it.
			if _, err := rejudge(dir, "results-hostile.jsonl", "judge2"); err != nil {
				t.Fatal(err)
			}
			data, _ = os.ReadFile(filepath.Join(dir, name))
			if got := string(data); strings.Count(got, "# judged-by: ") != 1 || !strings.Contains(got, "# judged-by: judge2\n") {
				t.Errorf("judged twice:\n%s", got[:strings.Index(got, "{")])
			}
		})
	}
}

// rejudge refuses a part that is being measured: its journal is there.
func TestRejudgeRefusesAPartBeingMeasured(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"results-hostile.rejected.jsonl", "journal-hostile.jsonl"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("# manifest: m\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rejudge(dir, "results-hostile.jsonl", "judge"); err == nil || !strings.Contains(err.Error(), "being measured") {
		t.Errorf("rejudge = %v, want a refusal", err)
	}
}
