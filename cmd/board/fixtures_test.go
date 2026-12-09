package main

// The synthetic capture files below are copies of cmd/timed's test fixtures, kept apart from the
// measuring package on purpose, like the helpers in main.go.

import (
	"fmt"
	"strings"
)

// tsTableWorkloads are the workloads of the TypeScript part.
var tsTableWorkloads = []string{"JSON", "CSV", "XML", "Arith_OperatorsRule", "Arith_LeftRec", "Minilang", "Outline"}

// tsModes are the entry points of the TypeScript part, by benchmark name.
var tsModes = []struct{ name string }{{"Parse"}, {"ParseValue"}, {"Recognize"}}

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
