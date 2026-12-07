package freshproc_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
	"github.com/syntaxir/bench/scaling"
)

// TestCountsAgree checks, on the real runners, that the allocation counts of a parse with the
// collector off are reproducible: every Go entrant counts each case of both corpora at small rungs
// twice, in two fresh processes, and both runs must return the same way, with no collection, and
// with counts that agree (freshproc.CountsAgree). A parse that stops at the entrant's own limit
// counts like one that completes. It builds the runners against the SyntaxIR checkout that SXIR_BENCH_MAIN names, and is
// skipped without one.
func TestCountsAgree(t *testing.T) {
	root := os.Getenv("SXIR_BENCH_MAIN")
	if root == "" {
		t.Skip("SXIR_BENCH_MAIN names no SyntaxIR checkout")
	}
	harness, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rn, err := freshproc.Prepare(harness, root, t.TempDir(), "node")
	if err != nil {
		t.Fatal(err)
	}
	caps := freshproc.Caps{Wall: 30 * time.Second, MemoryBytes: 4 << 30}
	dir := t.TempDir()
	counted, differ := 0, 0
	defer func() { t.Logf("%d parses counted twice, %d with counts that differ", counted, differ) }()
	for _, c := range append(append([]freshproc.Case{}, scaling.Cases...), hostile.Cases...) {
		g := freshproc.Grammars[c.Grammar]
		for _, size := range []int{1 << 10, 4 << 10} {
			in := c.Make(size)
			path := filepath.Join(dir, "input")
			if err := os.WriteFile(path, in, 0o644); err != nil {
				t.Fatal(err)
			}
			for _, e := range freshproc.Entrants {
				if e.TS || !e.Runs(c) {
					continue
				}
				var counts []freshproc.Count
				var ends []string
				for range 2 {
					r, err := freshproc.RunCount(rn, caps, c, e, g.Path(root, harness), path, in)
					if err != nil {
						t.Fatal(err)
					}
					if r.Outcome == freshproc.Runaway || r.Outcome == freshproc.Crash || r.Count.Collections != 0 {
						t.Fatalf("%s %s %d: a count run that did not return without a collection: %+v", c.ID, e.ID, len(in), *r.Count)
					}
					counts, ends = append(counts, *r.Count), append(ends, r.End)
				}
				counted++
				if ends[0] != ends[1] {
					t.Errorf("%s %s %d: ended %s, then %s", c.ID, e.ID, len(in), ends[0], ends[1])
				}
				if counts[0].Bytes != counts[1].Bytes || counts[0].Allocs != counts[1].Allocs {
					differ++
				}
				if !freshproc.CountsAgree(counts[0].Bytes, counts[0].Allocs, counts[1].Bytes, counts[1].Allocs) {
					t.Errorf("%s %s %d: %d B in %d allocations, then %d B in %d", c.ID, e.ID, len(in),
						counts[0].Bytes, counts[0].Allocs, counts[1].Bytes, counts[1].Allocs)
				}
			}
		}
	}
}
