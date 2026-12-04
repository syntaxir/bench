package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/syntaxir/bench/freshproc"
)

// TestCorpora checks the corpora: JSONTestSuite's 318 parsing files by their prefixes, and the CSV
// edge set, each with unique names, a known expectation and its source.
func TestCorpora(t *testing.T) {
	corpora, err := Corpora("abc1234")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]int{"json": {Accept: 95, Reject: 188, Either: 35}, "csv": {Accept: 14, Reject: 9, Either: 18}}
	for _, c := range corpora {
		if c.Source == "" || c.Revision == "" || c.Licence == "" || len(Compared[c.Grammar]) == 0 {
			t.Errorf("%s: %+v", c.Grammar, c)
		}
		seen, counts := map[string]bool{}, map[string]int{}
		for _, in := range c.Cases {
			if seen[in.Name] {
				t.Errorf("%s: %s twice", c.Grammar, in.Name)
			}
			seen[in.Name] = true
			counts[in.Expect]++
		}
		for k, n := range want[c.Grammar] {
			if counts[k] != n {
				t.Errorf("%s: %d cases expect %s, want %d", c.Grammar, counts[k], k, n)
			}
		}
	}
	if len(corpora) != len(want) {
		t.Errorf("%d corpora", len(corpora))
	}
}

// TestVerdict checks that an error, the grammar's or a limit's, rejects, and that a run that did not
// return is neither.
func TestVerdict(t *testing.T) {
	for _, c := range []struct {
		r    freshproc.Run
		want string
	}{
		{freshproc.Run{Outcome: freshproc.Completes, End: "ok"}, Accept},
		{freshproc.Run{Outcome: freshproc.Completes, End: "syntax-error"}, Reject},
		{freshproc.Run{Outcome: freshproc.ControlledStop, End: "limit"}, Reject},
		{freshproc.Run{Outcome: freshproc.Runaway}, Runaway},
		{freshproc.Run{Outcome: freshproc.Crash}, Crash},
	} {
		if got := Verdict(c.r); got != c.want {
			t.Errorf("%+v: %s, want %s", c.r, got, c.want)
		}
	}
}

// TestRun runs the corpora against the SyntaxIR checkout that SXIR_MAIN names, and checks that the
// standard library agrees with SyntaxIR on every case that the corpus decides (accept or reject),
// which is what the board publishes as the evidence of equivalence.
func TestRun(t *testing.T) {
	root := os.Getenv("SXIR_MAIN")
	if root == "" {
		t.Skip("generates, builds and runs parsers of the SyntaxIR checkout that SXIR_MAIN names")
	}
	harness, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	rn, err := freshproc.Prepare(harness, root, work, "node")
	if err != nil {
		t.Fatal(err)
	}
	corpora, err := Corpora("abc1234")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(rn, corpora, func(g string) string { return freshproc.Grammars[g].Path(root, harness) }, filepath.Join(work, "inputs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Checks {
		t.Logf("%s %s: %d of %d agree", c.Grammar, c.Entrant, c.Agree, c.Cases)
		for _, d := range c.Differences {
			t.Logf("  %s (%s): %s %s, %s %s", d.Case, d.Expect, c.Entrant, d.Entrant, c.Against, d.Against)
			if d.Expect != Either {
				t.Errorf("%s %s: %s disagrees on a case the corpus decides", c.Grammar, c.Entrant, d.Case)
			}
		}
		if c.Agree+len(c.Differences) != c.Cases {
			t.Errorf("%s %s: counts %+v", c.Grammar, c.Entrant, c)
		}
	}
}
