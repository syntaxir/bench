package boardgen

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/conformance"
	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
	"github.com/syntaxir/bench/scaling"
)

// rawHeader is the header of a timed part's file, as cmd/timed writes it, at commit.
func rawHeader(commit string, extra ...string) string {
	lines := []string{"# commit: " + commit[:9], "# harness: def5678",
		"# commit-sha: " + commit, "# harness-sha: " + strings.Repeat("b", 40),
		"# go: go1.27.1", "# cores: 18", "# memory: 137438953472", "# os: macOS 27.2", "# hw: Apple M5 Max",
		"# gomaxprocs: 18 (default)", "# gogc: 100 (default)", "# gomemlimit: off (default)", "# goexperiment: none",
		"# power-check: ok", "# started: 2026-12-05T10:00:00+09:00", "# ended: 2026-12-05T11:00:00+09:00",
		"# rounds-taken: ns/op 6 (settled)", "# aa-geomean: 1.0010 (+0.10%, limit ±1.5%, accepted)", "# node: v24.3.0"}
	return strings.Join(append(lines, extra...), "\n") + "\n"
}

// rounds writes six rounds of head and control rows: each row's ns/op with the round added, and,
// with allocs, 1 B/op in 1 allocs/op, go test's counts with the collector on, which the board does
// not read. The rows of headOnly have no control runs, as the values outside the A/A sample.
func rounds(rows map[string]int, allocs bool, headOnly ...string) string {
	var b strings.Builder
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			fmt.Fprintf(&b, "arm: %s\nround: %d\n", arm, round)
			for name, ns := range rows {
				if arm == "control" && slices.Contains(headOnly, name) {
					continue
				}
				fmt.Fprintf(&b, "%s-18 100 %d ns/op %d p50-ns/op %d p99-ns/op", name, ns+round, ns/2+round, ns*2+round)
				if allocs {
					b.WriteString(" 1 B/op 1 allocs/op")
				}
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

// allocFile writes the alloc part's file for the rows of each part: 2 B per ns/op of the row in 3
// allocations.
func allocFile(header string, parts ...struct {
	name string
	rows map[string]int
}) []byte {
	var b strings.Builder
	b.WriteString(header)
	for _, p := range parts {
		fmt.Fprintf(&b, "part: %s\n", p.name)
		for _, name := range slices.Sorted(maps.Keys(p.rows)) {
			fmt.Fprintf(&b, "%s 20 %d B/op 3 allocs/op\n", name, 2*p.rows[name])
		}
	}
	return []byte(b.String())
}

// goRows are the rows of the Go part that the figures read, every row of the eight workloads,
// with their ns/op: each backend and position unit, ParseValue, Recognize and the standard
// library's. The "bytes" variants are outside the A/A sample.
func goRows() (rows map[string]int, unsampled []string) {
	rows = map[string]int{"BenchmarkRecognize/JSON/json_Valid": 400000, "BenchmarkDocumentEdit/CSV/same-length/generated-typed": 3000}
	for i, w := range allWorkloads {
		base := 1000000 + 100000*i
		for j, backend := range []string{"generated", "closure", "bytecode", "iterative"} {
			rows["BenchmarkParse/"+w+"/"+backend+"/codepoints"] = base * (j + 1)
			rows["BenchmarkParse/"+w+"/"+backend+"/bytes"] = base*(j+1) - 50000
			unsampled = append(unsampled, "BenchmarkParse/"+w+"/"+backend+"/bytes")
		}
		rows["BenchmarkParse/"+w+"/generated_ast"] = base * 11 / 10
		rows["BenchmarkRecognize/"+w+"/closure"] = base / 2
		rows["BenchmarkRecognize/"+w+"/generated"] = base / 4
	}
	for _, s := range stdBaselines {
		rows["Benchmark"+s.bench] = 3000000
	}
	return rows, unsampled
}

// freshFile writes a fresh-process part's runs as JSON lines after a header.
func freshFile(header string, runs []freshproc.Run) []byte {
	var b strings.Builder
	b.WriteString(header)
	enc := json.NewEncoder(&b)
	for _, r := range runs {
		enc.Encode(r)
	}
	return []byte(b.String())
}

// TestBuild builds a board from a small capture of every part and validates it.
func TestBuild(t *testing.T) {
	size, err := os.ReadFile(filepath.Join("testdata", "results-size.txt"))
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.Fields(strings.Split(string(size), "\n")[1])[2]
	var inputs []string
	for i, w := range allWorkloads {
		inputs = append(inputs, fmt.Sprintf("# input: %s %d sha256:%02x", w, 262000+i, i))
	}
	goBench, unsampled := goRows()
	goPart := rawHeader(commit, append(inputs, "# input: document/CSV 4200000 sha256:ee", "# document-lines: 100000")...) + rounds(goBench, true, unsampled...)
	tsRows := map[string]int{"BenchmarkTS/ParseValue/JSON": 4000000}
	for _, w := range allWorkloads {
		if w != "Recovery" {
			tsRows["BenchmarkTS/Parse/"+w] = 3500000
		}
	}
	tsPart := rawHeader(commit, inputs...) + rounds(tsRows, false)
	wedgeBench := map[string]int{"BenchmarkWedge/json/short/sxir": 5000, "BenchmarkWedge/json/short/pigeon": 50000, "BenchmarkWedge/json/short/sxir_nolimits": 4800}
	wedgePart := rawHeader(commit, "# input: wedge/json/short 999 sha256:dd") + rounds(wedgeBench, true)
	type allocPart = struct {
		name string
		rows map[string]int
	}
	alloc := allocFile(rawHeader(commit), allocPart{"go", goBench}, allocPart{"wedge", wedgeBench})

	// The hostile part: one case swept up three rungs by SyntaxIR's closure and encoding/json, the
	// closure's smallest timed, its next slow and its last stopped, encoding/json's under the floor;
	// and the cancellation runs.
	deep, _ := hostile.CaseByID("json-deep-arrays")
	var hsweep, htimed []freshproc.Run
	input := func(c freshproc.Case, n int) string { return "# input: " + freshproc.InputLine(c.ID, c.Make(n)) }
	var hsweepInputs []string
	for i, rung := range []int{1024, 2048, 4096} {
		hsweepInputs = append(hsweepInputs, input(deep, rung))
		out, msg := freshproc.Completes, ""
		if i == 2 {
			out, msg = freshproc.ControlledStop, "nesting limit"
		}
		u := uint64(rung * 3)
		hsweep = append(hsweep,
			freshproc.Run{Case: deep.ID, Entrant: "syntaxir/go/closure", InputBytes: len(deep.Make(rung)), Outcome: out, ParseNs: []int64{6e7, 2e9, 3e9}[i], WallNs: 4e9, PeakBytes: int64(rung) * 100, Units: &u, Message: msg},
			freshproc.Run{Case: deep.ID, Entrant: "go-stdlib/encoding-json", InputBytes: len(deep.Make(rung)), Outcome: freshproc.Completes, ParseNs: int64(rung) * 20, WallNs: 1e7, PeakBytes: int64(rung) * 80})
	}
	ns := int64(300000)
	cancel := hostile.DefaultCancellation
	htimedInputs := []string{input(deep, 1024), input(cancel.Case, cancel.InputBytes)}
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
			htimed = append(htimed,
				freshproc.Run{Case: deep.ID, Entrant: "syntaxir/go/closure", InputBytes: len(deep.Make(1024)), Arm: arm, Round: round, Outcome: freshproc.Completes, ParseNs: 6e7 + int64(round), PeakBytes: 102400},
				freshproc.Run{Case: cancel.Case.ID, Entrant: "syntaxir/go/closure", InputBytes: len(cancel.Case.Make(cancel.InputBytes)), Arm: arm, Round: round, Outcome: freshproc.Completes,
					End: "canceled", CancelAfterNs: 1e8, CancelNs: &ns})
		}
	}
	// The scaling part: the JSON case on the closure, two rungs, both timed warm.
	records, _ := scaling.CaseByID("json-records")
	var ssweep, stimed []freshproc.Run
	var sinputs []string
	for _, rung := range []int{1 << 14, 1 << 15} {
		n := int64(len(records.Make(rung)))
		sinputs = append(sinputs, "# input: "+freshproc.InputLine(records.ID, records.Make(rung)))
		u := uint64(n * 4)
		ssweep = append(ssweep, freshproc.Run{Case: records.ID, Entrant: "syntaxir/go/closure", InputBytes: int(n), Outcome: freshproc.Completes, ParseNs: n * 10, WallNs: 1e7, PeakBytes: n * 50, Units: &u,
			Count: &freshproc.Count{Outcome: freshproc.Completes, Bytes: uint64(n * 40), Allocs: uint64(n)}})
		for round := 1; round <= 6; round++ {
			for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
				stimed = append(stimed, freshproc.Run{Case: records.ID, Entrant: "syntaxir/go/closure", InputBytes: int(n), Arm: arm, Round: round,
					Outcome: freshproc.Completes, ParseNs: n*10 + int64(round), PeakBytes: n * 50, FirstNs: n * 30, P50Ns: n*10 + int64(round), P99Ns: n * 12})
			}
		}
	}
	promise, _ := json.Marshal(PromiseExport{Schema: 1, Controls: []PromiseSeries{series("list", "E0", "linear", 0, "Linear", 400, 800, 1600)},
		Random: PromiseRandom{Seeds: 10, Generated: 10, Linear: 4, LinearPassed: 4}})
	classes, _ := json.Marshal(map[string]Classification{"json": {Class: "linear"}, "csv": {Class: "polynomial", Degree: 3},
		"xml": {Class: "unknown"}, "golang": {Class: "unknown"}, "json-recover": {Class: "unknown"}})
	conf, _ := json.Marshal(conformance.Result{Schema: conformance.Schema, Checks: []board.ConformanceCheck{
		{Grammar: "json", Entrant: "go-stdlib/encoding-json", Against: "syntaxir/go/generated", Corpus: "JSONTestSuite (test_parsing)",
			Source: "https://github.com/nst/JSONTestSuite", Revision: conformance.JSONRevision, Licence: "MIT", Cases: 2, Agree: 1,
			Differences: []board.ConformanceDifference{{Case: "i_number_huge_exp", Expect: board.ConformanceEither, Entrant: board.ConformanceReject, Against: board.ConformanceAccept}}},
		{Grammar: "csv", Entrant: "go-stdlib/encoding-csv", Against: "syntaxir/go/generated", Corpus: "RFC 4180 edge set",
			Source: "https://github.com/syntaxir/bench/blob/abc/conformance/csv.go", Revision: "abc", Licence: "Apache-2.0", Cases: 2, Agree: 2, Differences: []board.ConformanceDifference{}},
	}})
	c := Capture{
		Timed: map[string][]byte{"go": []byte(goPart), "ts": []byte(tsPart), "wedge": []byte(wedgePart),
			"hostile": freshFile(rawHeader(commit, htimedInputs...), htimed), "scaling": freshFile(rawHeader(commit, sinputs...), stimed)},
		HostileSweep: freshFile("# corpus: hostile\n"+strings.Join(hsweepInputs, "\n")+"\n", hsweep), ScalingSweep: freshFile("# corpus: scaling\n"+strings.Join(sinputs, "\n")+"\n", ssweep),
		Size: size, Alloc: alloc, Promise: promise, Classes: classes, Conformance: conf, Parsing: []byte(parsingSpec), Proof: []byte(proofSpec),
		WedgeGoMod: []byte("require (\n\tgithub.com/alecthomas/participle/v2 v2.1.4\n\tgithub.com/mna/pigeon v1.3.0\n)\n"),
		Repos:      Repositories{SyntaxIR: "https://github.com/syntaxir/syntaxir", Harness: "https://github.com/syntaxir/bench"},
		Rerun:      "go run ./cmd/timed -main SYNTAXIR -continuation -parts go,ts,wedge,hostile,scaling",
	}
	b, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	// The method states a function order per round only when every Go part of the capture ran one.
	const ordered = "in an order of their own"
	laidOut := func(part string) []byte {
		return append([]byte("# layouts: a function order per arm and round\n"), c.Timed[part]...)
	}
	for _, tc := range []struct {
		parts []string
		want  bool
	}{{nil, false}, {[]string{"go"}, false}, {[]string{"go", "wedge"}, true}} {
		of := c
		of.Timed = maps.Clone(c.Timed)
		for _, part := range tc.parts {
			of.Timed[part] = laidOut(part)
		}
		lb, err := Build(of)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(lb.Method.Rounds, ordered); got != tc.want {
			t.Errorf("layouts in the parts %q: the method states them: %v, want %v", tc.parts, got, tc.want)
		}
	}
	if len(b.Frameworks) != 4 || b.Frameworks[2].ID != "pigeon" || b.Frameworks[0].Version != commit[:12] {
		t.Errorf("frameworks: %+v", b.Frameworks)
	}
	var cell *board.Cell
	for i := range b.Hostile.Cells {
		if b.Hostile.Cells[i].Case == deep.ID && b.Hostile.Cells[i].Entrant == "syntaxir/go/closure" {
			cell = &b.Hostile.Cells[i]
		}
	}
	if cell == nil || cell.Outcome != board.OutcomeControlledStop || len(b.Hostile.Stops) != 1 || b.Hostile.Stops[0].Entrant != "syntaxir/go/closure" {
		t.Fatalf("hostile: %+v, stops %+v", cell, b.Hostile.Stops)
	}
	if cell.Runs[0].Single != "" || cell.Runs[1].Single != board.SingleSlow || cell.Runs[2].Single != board.SingleEnded {
		t.Errorf("hostile reasons: %q %q %q", cell.Runs[0].Single, cell.Runs[1].Single, cell.Runs[2].Single)
	}

	// The leaderboard carries the alloc part's counts, which the TS part does not have; a row
	// outside the A/A sample has no A/A ratio and validates.
	byEntrant := map[string]board.Row{}
	for _, ct := range b.Leaderboard {
		if ct.Grammar == "json" && ct.OutputClass == board.ClassTypedValues && ct.InputName == "JSON document, 256 KB" {
			for _, r := range ct.Rows {
				byEntrant[r.Entrant] = r
			}
		}
	}
	if r := byEntrant["syntaxir/go/generated"]; r.AllocBytes.Kind != board.KindCounted || *r.AllocBytes.Value != 2*1000000*11/10 || *r.Allocs.Value != 3 || r.TimeNs.AA == nil {
		t.Errorf("ParseValue's row: %v B, %v allocs, %+v", *r.AllocBytes.Value, *r.Allocs.Value, r)
	}
	if r := byEntrant["syntaxir/go/closure/bytes"]; r.TimeNs.Kind != board.KindTimed || r.TimeNs.AA != nil || r.Rank != nil {
		t.Errorf("an unsampled row: %+v", r)
	}
	if r := byEntrant["syntaxir/ts/generated"]; r.AllocBytes.Marker != board.MarkerNotYetMeasured {
		t.Errorf("a TS row: %+v", r)
	}
	// Every figure computes from the board alone.
	figs, err := Figures(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := figs["json-typed-memory"]; got != "2.0 → 2.2 MB" {
		t.Errorf("json-typed-memory = %q", got)
	}
	if got := figs["json-typed-time"]; got != "1.0 → 1.1 ms" {
		t.Errorf("json-typed-time = %q", got)
	}
	var deepCase board.Case
	for _, cs := range b.Hostile.Cases {
		if cs.ID == deep.ID {
			deepCase = cs
		}
	}
	if deepCase.Classification != board.ClassLinear || deepCase.OutsideConditions || len(deepCase.SizesBytes) != 3 {
		t.Errorf("case: %+v", deepCase)
	}
	kinds := map[string]int{}
	for _, l := range b.Latency {
		kinds[l.Kind]++
	}
	if kinds["short"] != 1 || kinds["first-parse"] != 1 || kinds["edit"] != 1 {
		t.Errorf("latency kinds: %v", kinds)
	}
	if !strings.Contains(b.Method.Rounds, "at least 6 rounds and at most 20") || !strings.Contains(b.Method.Rounds, "wider than 1% of the median") ||
		!strings.Contains(b.Method.Rounds, "more than 1.5% from 1") {
		t.Errorf("method rounds: %s", b.Method.Rounds)
	}
	if !strings.Contains(b.Method.PeakMemory, "timed scaling rung") || !strings.Contains(b.Method.PeakMemory, "first parse and all its repeats") {
		t.Errorf("method peak memory: %s", b.Method.PeakMemory)
	}
	if b.Promise.Total != 1 || b.Method.ComplexityBand != 2.2191 || b.Method.PromiseHolds == "" {
		t.Errorf("promise %d, method %+v", b.Promise.Total, b.Method)
	}

	var jsonStd *board.Coverage
	for i := range b.Coverage {
		if b.Coverage[i].Grammar == "json" && b.Coverage[i].Framework == "go-stdlib" {
			jsonStd = &b.Coverage[i]
		}
	}
	if jsonStd == nil || len(jsonStd.Checks) != 1 || len(jsonStd.Checks[0].Differences) != 1 {
		t.Errorf("json/go-stdlib: %+v", jsonStd)
	}

	// encoding/json deciding a case otherwise makes it, and only it, a reference row on json; the
	// generator and Validate agree on the board, and json.Valid on the same cell stays ranked.
	var res conformance.Result
	if err := json.Unmarshal(conf, &res); err != nil {
		t.Fatal(err)
	}
	res.Checks[0].Differences[0].Expect = board.ConformanceAccept
	differ := c
	if differ.Conformance, err = json.Marshal(res); err != nil {
		t.Fatal(err)
	}
	db, err := Build(differ)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Validate(); err != nil {
		t.Fatal(err)
	}
	rows := map[string]board.Row{}
	for _, ct := range db.Leaderboard {
		if ct.Grammar == "json" {
			for _, r := range ct.Rows {
				rows[r.Entrant] = r
			}
		}
	}
	if r := rows["go-stdlib/encoding-json"]; r.Unranked != board.UnrankedReference || r.LeavesOut == "" {
		t.Errorf("encoding/json with a decided difference: %+v", r)
	}
	if r := rows["go-stdlib/json-valid"]; r.Rank == nil || r.LeavesOut != "" {
		t.Errorf("json.Valid beside a reference row: %+v", r)
	}
	for _, cv := range db.Coverage {
		if cv.Grammar == "json" && cv.Framework == "go-stdlib" && cv.State != board.CoverageReference {
			t.Errorf("json/go-stdlib with a decided difference: %s", cv.State)
		}
	}

	// The alloc part of another commit, and one without the wedge part's counts.
	other := c
	other.Alloc = allocFile(rawHeader(strings.Repeat("e", 40)), allocPart{"go", goBench}, allocPart{"wedge", wedgeBench})
	if _, err := Build(other); err == nil || !strings.Contains(err.Error(), "the alloc part measured") {
		t.Errorf("an alloc part of another commit: %v", err)
	}
	other.Alloc = allocFile(rawHeader(commit), allocPart{"go", goBench})
	if _, err := Build(other); err == nil || !strings.Contains(err.Error(), "no counts of the wedge part") {
		t.Errorf("an alloc part without the wedge part: %v", err)
	}

	// An input line whose digest is not what the case makes at the run's ladder size.
	forged := c
	forged.Timed = maps.Clone(c.Timed)
	forged.Timed["scaling"] = freshFile(rawHeader(commit, sinputs[0], strings.Replace(sinputs[1], "sha256:", "sha256:0", 1)), stimed)
	if _, err := Build(forged); err == nil || !strings.Contains(err.Error(), "the case makes sha256:") {
		t.Errorf("a forged input line: %v", err)
	}

	// A timed run whose input no line names, and a sweep without input lines.
	unnamed := c
	unnamed.Timed = maps.Clone(c.Timed)
	unnamed.Timed["scaling"] = freshFile(rawHeader(commit, sinputs[0]), stimed)
	if _, err := Build(unnamed); err == nil || !strings.Contains(err.Error(), "which no input line names") {
		t.Errorf("a run without an input line: %v", err)
	}
	unnamed = c
	unnamed.HostileSweep = freshFile("# corpus: hostile\n", hsweep)
	if _, err := Build(unnamed); err == nil || !strings.Contains(err.Error(), "runs and no input lines") {
		t.Errorf("a sweep without input lines: %v", err)
	}

	bad := c
	bad.Timed = map[string][]byte{"go": c.Timed["go"]}
	if _, err := Build(bad); err == nil {
		t.Error("a capture without its other parts was built")
	}
}

// TestMethodPinsTheRule pins the published numbers of the timed method to their literal values,
// so that a change of the bench's constants shows here, and checks that the rule's text states them.
func TestMethodPinsTheRule(t *testing.T) {
	m := Method(true)
	if m.MinRounds != 6 || m.MaxRounds != 20 || m.MaxWidth != 0.01 || m.FutileWidth != 0.03 || m.AALimit != 0.015 || m.AASample != 0.25 ||
		m.Confidence != 0.95 || m.SingleAboveNs != 1e9 || m.SingleBelowNs != 5e7 || m.HostileRounds != 6 {
		t.Errorf("method: %+v", m)
	}
	for _, s := range []string{"at least 6 rounds and at most 20", "wider than 1% of the median", "more than 1.5% from 1", "95% interval",
		"wider than 3% of its median after 6 rounds stops there", "for 25% of the other values", "a value without the control has no A/A ratio",
		"A timed hostile rung, whose time is shown and never ranked, takes exactly 6 rounds instead"} {
		if !strings.Contains(m.Rounds, s) {
			t.Errorf("the rounds text does not state %q: %s", s, m.Rounds)
		}
	}
	if m.WarmPeakBytes != 2<<30 {
		t.Errorf("warm peak limit %d, want half of the 4 GiB memory cap", m.WarmPeakBytes)
	}
	for _, s := range []string{"empty input with the case's options, untimed", "the process's second parse", "prepareNs",
		"first-parse latency", "at most 1 s", "at least 50 ms", "at most half the memory cap", "ended without completing",
		"too slow or too fast", "too large for a warm run", "counted once with the collector off (GOGC=off)", "B/op and allocs/op",
		"GOMEMLIMIT at the memory cap", "first rung without a clean count", "recorded in the sweep's raw results but not shown",
		"counted, not exact", "about one parse in a hundred", "1 to 3 allocations", "6 allocations and 43 KB (0.6%)",
		"per-process random seed", "A tenth of the rows and rungs", "allocations are within max(16, 1%)", "bytes within max(64 KiB, 1%), 1% of the larger count",
		"is taken once more", "after its retry, a failed outcome", "end with a failed point that says why", "one count of a rung can collect and the other not",
		"timed-failed", "shows its time as failed, unranked", "stops after 5 failures in a row",
		"Compute units and sizes are exact"} {
		if !strings.Contains(m.Runs, s) {
			t.Errorf("the runs text does not state %q: %s", s, m.Runs)
		}
	}
}
