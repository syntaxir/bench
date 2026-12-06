package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// tsTableWorkloads are the workloads of the TypeScript part.
var tsTableWorkloads = []string{"JSON", "CSV", "XML", "Arith_OperatorsRule", "Arith_LeftRec", "Minilang", "Outline"}

// syntheticTS returns TypeScript results for every workload and mode, with the given number of runs.
func syntheticTS(runs int) string {
	var b strings.Builder
	b.WriteString("# date: 2026-02-03\n# commit: abc\n# node: v24.0.0\n# v8: 13.0\n# cores: 8\n")
	for r := 0; r < runs; r++ {
		for _, w := range tsTableWorkloads {
			for _, m := range tsModes {
				fmt.Fprintf(&b, "BenchmarkTS/%s/%s 10 %d ns/op %d.50 MB/s\n", m.name, w, 1_000_000*(r+1), r+1)
			}
		}
	}
	return b.String()
}

// syntheticSizes returns a report of go run ./bench/metrics collect -parts sizes, its metrics sorted
// by key as the command writes them.
func syntheticSizes() string {
	var b strings.Builder
	b.WriteString("# sxir deterministic metrics (go run ./bench/metrics; docs/performance.md)\n" +
		"# commit 0123456789abcdef0123456789abcdef01234567 clean\n# go go1.27.1 darwin/arm64\n# parts sizes\n")
	for _, p := range []string{"cel", "duckdb", "json", "runtime"} {
		for _, m := range []string{"go-binary", "go-binary-embed", "go-lib", "go-source", "ts-gzip", "ts-lib-gzip", "ts-lib-raw", "ts-raw"} {
			if p == "runtime" && m != "go-lib" && m != "ts-lib-raw" && m != "ts-lib-gzip" {
				continue
			}
			fmt.Fprintf(&b, "size %s %s 12345 lower\n", p, m)
		}
	}
	return b.String()
}

// goResults returns results of the go part: three rounds of a row of each top-level benchmark.
func goResults() []byte {
	var b strings.Builder
	b.WriteString("# commit: abc\n# rounds: 3\n")
	for r := 1; r <= 3; r++ {
		for _, name := range []string{"Parse/JSON/closure/codepoints", "Recognize/JSON/generated", "DocumentEdit/json/generated"} {
			fmt.Fprintf(&b, "Benchmark%s-16 100 %d ns/op 1000 B/op 10 allocs/op\n", name, 1_000_000*r)
		}
	}
	return []byte(b.String())
}

// TestHeadersShareTheCommitDescription checks that a header names the commit it is given, so that
// the files of one capture agree even though the capture itself changes tracked files.
func TestHeadersShareTheCommitDescription(t *testing.T) {
	a := newProvenance("abc123", "", 1, "1s", nil, "").header()
	b := newProvenance("abc123", "", 2, "2s", nil, "").header()
	for _, h := range []string{string(a), string(b)} {
		if !strings.Contains(h, "# commit: abc123\n") {
			t.Errorf("header lacks the given commit:\n%s", h)
		}
	}
}

// TestDescribeCommitMarksUncommittedChanges checks that a checkout is named by its commit, with a
// note once a tracked file has changed.
func TestDescribeCommitMarksUncommittedChanges(t *testing.T) {
	repo := gitRepo(t)
	file := filepath.Join(repo, "f")
	if err := os.WriteFile(file, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "f"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "two"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	short := gitOutput(repo, "rev-parse", "--short", "HEAD")
	if got := describeCommit(repo); got != short || short == "unknown" {
		t.Errorf("describeCommit = %q, want %q", got, short)
	}
	if err := os.WriteFile(file, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := describeCommit(repo), short+" (with uncommitted changes)"; got != want {
		t.Errorf("describeCommit = %q, want %q", got, want)
	}
}

// syntheticWedge returns wedge results for every grammar, input and tool, with the given number of
// runs, in the head arm and a control arm that the document ignores.
func syntheticWedge(runs int) string {
	var b strings.Builder
	b.WriteString("# date: 2026-02-04\n# commit: def\n")
	for _, arm := range []string{"head", "control"} {
		fmt.Fprintf(&b, "arm: %s\n", arm)
		for r := 0; r < runs; r++ {
			for _, g := range []string{"calc", "filter", "json"} {
				for _, s := range []string{"short", "long"} {
					for i, tool := range []string{"sxir", "sxir_nolimits", "pigeon", "participle"} {
						fmt.Fprintf(&b, "BenchmarkWedge/%s/%s/%s-16 100 %d ns/op 1.00 MB/s %d B/op %d allocs/op\n", g, s, tool, 1000*(i+1), 64*(i+1), i+1)
					}
				}
			}
		}
	}
	return b.String()
}
