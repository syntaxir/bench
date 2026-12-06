package boardgen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// rounds writes six rounds of head and control rows: each row's ns/op with the round added.
func rounds(rows map[string]int) string {
	var b strings.Builder
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			fmt.Fprintf(&b, "arm: %s\nround: %d\n", arm, round)
			for name, ns := range rows {
				fmt.Fprintf(&b, "%s-18 100 %d ns/op %d p50-ns/op %d p99-ns/op\n", name, ns+round, ns/2+round, ns*2+round)
			}
		}
	}
	return b.String()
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
	size, err := os.ReadFile(filepath.Join("..", "results", "results-size.txt"))
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.Fields(strings.Split(string(size), "\n")[1])[2]
	goPart := rawHeader(commit, "# input: JSON 262000 sha256:aa", "# input: CSV 140000 sha256:cc", "# input: document/CSV 4200000 sha256:ee", "# document-lines: 100000") + rounds(map[string]int{
		"BenchmarkParse/JSON/generated/codepoints": 900000, "BenchmarkParse/JSON/generated_ast": 1000000,
		"BenchmarkParse/JSON/closure/codepoints": 2000000, "BenchmarkParse/JSON/encoding_json": 3000000,
		"BenchmarkRecognize/JSON/json_Valid": 400000, "BenchmarkRecognize/JSON/generated": 500000,
		"BenchmarkParse/CSV/encoding_csv": 700000, "BenchmarkParse/CSV/generated_ast": 600000,
		"BenchmarkDocumentEdit/CSV/same-length/generated-typed": 3000,
	})
	tsPart := rawHeader(commit, "# input: JSON 262000 sha256:aa") + rounds(map[string]int{"BenchmarkTS/ParseValue/JSON": 4000000})
	wedgePart := rawHeader(commit, "# input: wedge/json/short 999 sha256:dd") + rounds(map[string]int{
		"BenchmarkWedge/json/short/sxir": 5000, "BenchmarkWedge/json/short/pigeon": 50000, "BenchmarkWedge/json/short/sxir_nolimits": 4800})

	// The hostile part: one case swept up three rungs by SyntaxIR's closure and encoding/json, the
	// smallest timed, the last stopped; and the cancellation runs.
	deep, _ := hostile.CaseByID("json-deep-arrays")
	var hsweep, htimed []freshproc.Run
	for i, rung := range []int{1024, 2048, 4096} {
		out, msg := freshproc.Completes, ""
		if i == 2 {
			out, msg = freshproc.ControlledStop, "nesting limit"
		}
		u := uint64(rung * 3)
		hsweep = append(hsweep,
			freshproc.Run{Case: deep.ID, Entrant: "syntaxir/go/closure", InputBytes: rung, Outcome: out, ParseNs: int64(rung) * 50, WallNs: 1e7, PeakBytes: int64(rung) * 100, Units: &u, Message: msg},
			freshproc.Run{Case: deep.ID, Entrant: "go-stdlib/encoding-json", InputBytes: rung, Outcome: freshproc.Completes, ParseNs: int64(rung) * 20, WallNs: 1e7, PeakBytes: int64(rung) * 80})
	}
	ns := int64(300000)
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
			htimed = append(htimed,
				freshproc.Run{Case: deep.ID, Entrant: "syntaxir/go/closure", InputBytes: 1024, Arm: arm, Round: round, Outcome: freshproc.Completes, ParseNs: 51200 + int64(round), PeakBytes: 102400},
				freshproc.Run{Case: hostile.DefaultCancellation.Case.ID, Entrant: "syntaxir/go/closure", Arm: arm, Round: round, Outcome: freshproc.Completes,
					End: "canceled", CancelAfterNs: 1e8, CancelNs: &ns})
		}
	}
	// The scaling part: the JSON case on the closure, two rungs, both timed warm.
	records, _ := scaling.CaseByID("json-records")
	var ssweep, stimed []freshproc.Run
	for _, rung := range []int{1 << 14, 1 << 15} {
		n := int64(len(records.Make(rung)))
		u := uint64(n * 4)
		ssweep = append(ssweep, freshproc.Run{Case: records.ID, Entrant: "syntaxir/go/closure", InputBytes: rung, Outcome: freshproc.Completes, ParseNs: n * 10, WallNs: 1e7, PeakBytes: n * 50, Units: &u})
		for round := 1; round <= 6; round++ {
			for _, arm := range []string{freshproc.ArmHead, freshproc.ArmControl} {
				stimed = append(stimed, freshproc.Run{Case: records.ID, Entrant: "syntaxir/go/closure", InputBytes: rung, Arm: arm, Round: round,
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
			"hostile": freshFile(rawHeader(commit), htimed), "scaling": freshFile(rawHeader(commit), stimed)},
		HostileSweep: freshFile("# corpus: hostile\n", hsweep), ScalingSweep: freshFile("# corpus: scaling\n", ssweep),
		Size: size, Promise: promise, Classes: classes, Conformance: conf, Parsing: []byte(parsingSpec), Proof: []byte(proofSpec),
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
		t.Errorf("hostile: %+v, stops %+v", cell, b.Hostile.Stops)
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

	bad := c
	bad.Timed = map[string][]byte{"go": c.Timed["go"]}
	if _, err := Build(bad); err == nil {
		t.Error("a capture without its other parts was built")
	}
}

// TestMethodPinsTheRule pins the published numbers of the timed method to their literal values,
// so that a change of the bench's constants shows here, and checks that the rule's text states them.
func TestMethodPinsTheRule(t *testing.T) {
	m := Method()
	if m.MinRounds != 6 || m.MaxRounds != 20 || m.MaxWidth != 0.01 || m.FutileWidth != 0.03 || m.AALimit != 0.015 || m.AASample != 0.25 ||
		m.Confidence != 0.95 || m.SingleAboveNs != 1e9 || m.SingleBelowNs != 1e7 {
		t.Errorf("method: %+v", m)
	}
	for _, s := range []string{"at least 6 rounds and at most 20", "wider than 1% of the median", "more than 1.5% from 1", "95% interval",
		"wider than 3% of its median after 6 rounds stops there", "for 25% of the other values", "a value without the control has no A/A ratio"} {
		if !strings.Contains(m.Rounds, s) {
			t.Errorf("the rounds text does not state %q: %s", s, m.Rounds)
		}
	}
}
