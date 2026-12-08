package board

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/board-fixture.json from fixture()")

// fixturePath is a small board that uses every section, output class, coverage state, marker,
// reason for no rank, outcome and growth class, for the site's pages to be built against. Its
// numbers are made up; its commits are not real.
const fixturePath = "testdata/board-fixture.json"

func f(x float64) *float64 { return &x }

var (
	yes = func() *bool { b := true; return &b }()
	two = func() *int { d := 2; return &d }()
)

func i64(x int64) *int64 { return &x }
func rank(n int) *int    { return &n }

func timed(med, lo, hi, aa float64) Value {
	return Value{Value: f(med), Kind: KindTimed, Lo: f(lo), Hi: f(hi), AA: f(aa), Rounds: 6}
}
func exact(x float64) Value   { return Value{Value: f(x), Kind: KindExact} }
func counted(x float64) Value { return Value{Value: f(x), Kind: KindCounted} }
func single(x float64) Value  { return Value{Value: f(x), Kind: KindSingle} }

// rung is a hostile run: timed when it completed within the 50 ms to 1 s of a timed rung, a
// single run otherwise, with the reason.
func rung(bytes int64, o Outcome, ns, peak float64, units *int64, msg string) HostileRun {
	r := HostileRun{InputBytes: bytes, Outcome: o, Units: units, Message: msg}
	switch {
	case o != OutcomeCompletes:
		r.Single = SingleEnded
	case ns > 1e9:
		r.Single = SingleSlow
	case ns < 5e7:
		r.Single = SingleFast
	default:
		r.TimeNs, r.PeakBytes = timed(ns, ns*0.98, ns*1.02, 1.0), timed(peak, peak*0.99, peak*1.01, 1.0)
		r.SweepNs = int64(ns)
		return r
	}
	r.TimeNs, r.PeakBytes = single(ns), single(peak)
	return r
}

// timedFailed is a rung whose sweep run completed within the limits of a timed rung and whose timed
// runs failed: shown as its single run.
func timedFailed(r HostileRun) HostileRun {
	r.TimeNs, r.PeakBytes, r.SweepNs = single(*r.TimeNs.Value), single(*r.PeakBytes.Value), 0
	r.Single, r.Message = SingleTimedFailed, "a timed run (head arm, round 2) ended crash: signal: segmentation fault"
	return r
}

// unsampledValue is a timed value outside the A/A sample, which carries no A/A ratio.
func unsampledValue(v Value) Value { v.AA = nil; return v }

// unsampled is a timed rung outside the A/A sample: its values carry no A/A ratio.
func unsampled(r HostileRun) HostileRun {
	r.TimeNs.AA, r.PeakBytes.AA = nil, nil
	return r
}
func marked(m Marker) Value { return Value{Marker: m} }

func fixture() *Board {
	const syntaxir = "https://github.com/syntaxir/syntaxir"
	const bench = "https://github.com/syntaxir/bench"
	gen := "syntaxir/go/generated"
	return &Board{
		Schema: SchemaVersion,
		Run: Run{
			SyntaxIR:    Commit{syntaxir, "0123456789abcdef0123456789abcdef01234567"},
			Harness:     Commit{bench, "89abcdef0123456789abcdef0123456789abcdef"},
			WindowStart: "2026-12-06T01:00:00Z",
			WindowEnd:   "2026-12-06T05:00:00Z",
			Machine:     Machine{Model: "Example machine", CPU: "Example CPU", Cores: 16, MemoryBytes: 64 << 30, OS: "macOS 27.2", Power: "ac power throughout"},
			Toolchains:  Toolchain{Go: "go1.27.1", Node: "v24.11.0"},
			Env:         []string{"GOMAXPROCS=16", "GOGC=100", "GOMEMLIMIT=off", "GOEXPERIMENT="},
			Parts: []Part{
				{Name: "go", Timed: true, Rounds: 20, AAGeomean: 1.002},
				{Name: "wedge", Timed: true, Rounds: 20, AAGeomean: 0.998},
				{Name: "exact"},
			},
			Rerun: "go run ./cmd/timed -main " + syntaxir + " -head 0123456789abcdef0123456789abcdef01234567",
		},
		Frameworks: []Framework{
			{ID: "syntaxir", Name: "SyntaxIR", Version: "0123456789ab", URL: syntaxir, Published: true},
			{ID: "go-stdlib", Name: "Go standard library", Version: "go1.27.1", URL: "https://pkg.go.dev/std", Reference: true, Published: true},
			{ID: "pigeon", Name: "pigeon", Version: "v1.3.0", URL: "https://github.com/mna/pigeon", Published: false},
			{ID: "tree-sitter", Name: "tree-sitter", Version: "", URL: "https://tree-sitter.github.io", Published: false},
		},
		Entrants: []Entrant{
			{ID: gen, Framework: "syntaxir", Language: "go", Runtime: "Go", OutputClass: ClassTypedValues, Headline: true,
				Variation:     Variation{Label: "generated, speed profile", Backend: "generated", Profile: "speed", Limits: "on", Position: "codepoints"},
				Configuration: "sxir gen -optimize speed", Reproduce: "go run ./cmd/timed -parts go -bench Parse/JSON/generated"},
			{ID: gen + "/limits-off", Framework: "syntaxir", Language: "go", Runtime: "Go", OutputClass: ClassTypedValues,
				Variation:     Variation{Label: "generated, limits off", Backend: "generated", Profile: "speed", Limits: "off", Position: "codepoints"},
				Configuration: "sxir gen -optimize speed -limits=off", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: gen + "/tree", Framework: "syntaxir", Language: "go", Runtime: "Go", OutputClass: ClassSyntaxTree, Headline: true,
				Variation:     Variation{Label: "generated, default values, source information", Backend: "generated", Profile: "speed", Limits: "on", Position: "codepoints", DefaultValues: true, SourceInfo: true},
				Configuration: "sxir gen -default-value -source-info", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: "syntaxir/go/vm-recursive/recognize", Framework: "syntaxir", Language: "go", Runtime: "Go", OutputClass: ClassMatching, Headline: true,
				Variation:     Variation{Label: "recursive bytecode VM", Backend: "vm-recursive", Limits: "on", Position: "codepoints"},
				Configuration: "Recognize", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: "syntaxir/ts/generated", Framework: "syntaxir", Language: "typescript", Runtime: "TypeScript on Node 24", OutputClass: ClassTypedValues, Headline: true,
				Variation:     Variation{Label: "generated TypeScript", Backend: "generated", Limits: "on", Position: "codepoints"},
				Configuration: "sxir gen -lang ts", Reproduce: "go run ./cmd/timed -parts ts"},
			{ID: "go-stdlib/encoding-json", Framework: "go-stdlib", Language: "go", Runtime: "Go", OutputClass: ClassTypedValues, Headline: true,
				Variation: Variation{Label: "encoding/json Unmarshal"}, Configuration: "json.Unmarshal into any", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: "go-stdlib/go-parser", Framework: "go-stdlib", Language: "go", Runtime: "Go", OutputClass: ClassTypedValues, Headline: true,
				Variation: Variation{Label: "go/parser ParseExpr"}, Configuration: "parser.ParseExpr", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: "go-stdlib/json-valid", Framework: "go-stdlib", Language: "go", Runtime: "Go", OutputClass: ClassMatching, Headline: true,
				Variation: Variation{Label: "json.Valid"}, Configuration: "json.Valid", Reproduce: "go run ./cmd/timed -parts go"},
			{ID: "pigeon/go", Framework: "pigeon", Language: "go", Runtime: "Go", OutputClass: ClassTypedValues, Headline: true,
				Variation: Variation{Label: "pigeon", Mode: "default"}, Configuration: "pigeon v1.3.0, no options", Reproduce: "go run ./cmd/timed -parts wedge"},
			{ID: "tree-sitter/c", Framework: "tree-sitter", Language: "c", Runtime: "C through cgo", OutputClass: ClassSyntaxTree, Headline: true,
				Variation: Variation{Label: "tree-sitter", Mode: "default"}, Configuration: "", Reproduce: ""},
		},
		Grammars: []Grammar{
			{ID: "json", Name: "JSON", InputShape: "nested objects and arrays generated from a fixed seed",
				Sources: []InputSource{{Kind: "generated", Seed: "1", SHA256: "aa" + hex62, Reproducible: true}}},
			{ID: "calc", Name: "Calculator", InputShape: "arithmetic expressions",
				Sources: []InputSource{{Kind: "stored", Licence: "CC0-1.0", SHA256: "bb" + hex62, Reproducible: true}}},
			{ID: "python", Name: "Python", InputShape: "real source files cut and joined at definitions",
				Sources: []InputSource{{Kind: "reference", URL: "https://example.org/source.tar.gz", Version: "v1.0.0", Licence: "PSF-2.0", SHA256: "cc" + hex62, Reproducible: false}}},
		},
		Coverage: []Coverage{
			{Grammar: "json", Framework: "syntaxir", State: CoverageEquivalent},
			{Grammar: "json", Framework: "go-stdlib", State: CoverageEquivalent, Checks: []ConformanceCheck{
				{Grammar: "json", Entrant: "go-stdlib/encoding-json", Against: "syntaxir/go/generated", Corpus: "JSONTestSuite (test_parsing)",
					Source: "https://github.com/nst/JSONTestSuite", Revision: "1ef36fa0", Licence: "MIT", Cases: 3, Agree: 2,
					Differences: []ConformanceDifference{{Case: "i_number_huge_exp", Expect: ConformanceEither, Entrant: ConformanceReject, Against: ConformanceAccept,
						EntrantMessage: "json: cannot unmarshal number 1E400 into Go value of type float64"}}}}},
			{Grammar: "json", Framework: "pigeon", State: CoverageUnchecked},
			{Grammar: "json", Framework: "tree-sitter", State: CoverageNotYetMeasured},
			{Grammar: "calc", Framework: "syntaxir", State: CoverageEquivalent},
			{Grammar: "calc", Framework: "go-stdlib", State: CoverageReference},
			{Grammar: "calc", Framework: "pigeon", State: CoverageUnchecked},
			{Grammar: "calc", Framework: "tree-sitter", State: CoverageNotWritten},
			{Grammar: "python", Framework: "syntaxir", State: CoverageEquivalent},
			{Grammar: "python", Framework: "go-stdlib", State: CoverageNoEquivalent},
			{Grammar: "python", Framework: "pigeon", State: CoverageNoEquivalent},
			{Grammar: "python", Framework: "tree-sitter", State: CoverageNotYetMeasured},
		},
		Leaderboard: []Contest{
			{Grammar: "json", InputBytes: 262144, InputName: "256 KB", OutputClass: ClassTypedValues, Rows: []Row{
				{Entrant: "go-stdlib/encoding-json", TimeNs: timed(3.50e6, 3.49e6, 3.52e6, 1.000), BytesPerSecond: timed(74.9e6, 74.5e6, 75.1e6, 1.000), AllocBytes: counted(2.19e6), Allocs: counted(53340), Rank: rank(1), VersusFastest: "fastest"},
				{Entrant: gen, TimeNs: timed(3.89e6, 3.87e6, 3.91e6, 1.003), BytesPerSecond: timed(67.4e6, 67.0e6, 67.7e6, 1.003), AllocBytes: counted(2.58e6), Allocs: counted(260), Rank: rank(2), VersusFastest: "1.11× the fastest's time"},
				{Entrant: gen + "/limits-off", TimeNs: unsampledValue(timed(3.70e6, 3.68e6, 3.73e6, 1.001)), BytesPerSecond: unsampledValue(timed(70.8e6, 70.3e6, 71.2e6, 1.001)), AllocBytes: counted(2.58e6), Allocs: counted(258), Unranked: UnrankedVariant, VersusFastest: "1.06× the fastest's time"},
				{Entrant: "syntaxir/ts/generated", TimeNs: timed(9.1e6, 8.2e6, 10.4e6, 1.031), BytesPerSecond: Value{Value: f(28.8e6), Kind: KindTimed, Lo: f(25.2e6), Hi: f(32.0e6), AA: f(1.031), Noisy: true, Rounds: 20}, AllocBytes: marked(MarkerNotMeasured), Allocs: marked(MarkerNotMeasured), Unranked: UnrankedNoisy},
				{Entrant: "pigeon/go", TimeNs: marked(MarkerNotYetMeasured), BytesPerSecond: marked(MarkerNotYetMeasured), AllocBytes: marked(MarkerNotYetMeasured), Allocs: marked(MarkerNotYetMeasured), Unranked: UnrankedMarked},
			}},
			{Grammar: "json", InputBytes: 262144, InputName: "256 KB", OutputClass: ClassMatching, Rows: []Row{
				{Entrant: "go-stdlib/json-valid", TimeNs: timed(0.314e6, 0.313e6, 0.316e6, 1.0), BytesPerSecond: timed(835e6, 830e6, 838e6, 1.0), AllocBytes: counted(0), Allocs: counted(0), Rank: rank(1), VersusFastest: "fastest"},
				{Entrant: "syntaxir/go/vm-recursive/recognize", TimeNs: timed(2.53e6, 2.51e6, 2.55e6, 1.002), BytesPerSecond: timed(104e6, 103e6, 105e6, 1.002), AllocBytes: counted(4096), Allocs: counted(3), Rank: rank(2), VersusFastest: "8.06× the fastest's time"},
			}},
			{Grammar: "python", InputBytes: 1048576, InputName: "1 MB", OutputClass: ClassSyntaxTree, Rows: []Row{
				{Entrant: gen + "/tree", TimeNs: marked(MarkerNotReproducible), BytesPerSecond: marked(MarkerNotReproducible), AllocBytes: marked(MarkerNotReproducible), Allocs: marked(MarkerNotReproducible), Unranked: UnrankedMarked},
				{Entrant: "tree-sitter/c", TimeNs: marked(MarkerNotYetMeasured), BytesPerSecond: marked(MarkerNotYetMeasured), AllocBytes: marked(MarkerNotYetMeasured), Allocs: marked(MarkerNotYetMeasured), Unranked: UnrankedMarked},
			}},
			{Grammar: "calc", InputBytes: 65536, InputName: "64 KB", OutputClass: ClassTypedValues, Rows: []Row{
				{Entrant: gen, TimeNs: timed(1.20e6, 1.19e6, 1.21e6, 1.001), BytesPerSecond: timed(54.6e6, 54.2e6, 55.1e6, 1.001), AllocBytes: counted(0.9e6), Allocs: counted(120), Rank: rank(1), VersusFastest: "fastest"},
				{Entrant: "go-stdlib/go-parser", TimeNs: timed(2.10e6, 2.08e6, 2.12e6, 1.000), BytesPerSecond: timed(31.2e6, 30.9e6, 31.5e6, 1.000), AllocBytes: counted(3.4e6), Allocs: counted(41000), Unranked: UnrankedReference,
					LeavesOut: "a Go expression's syntax tree, not the calculator's values"},
			}},
			{Grammar: "calc", InputBytes: 65536, InputName: "64 KB", OutputClass: ClassMatching, Rows: []Row{
				{Entrant: "syntaxir/go/vm-recursive/recognize", TimeNs: marked(MarkerFailed), BytesPerSecond: marked(MarkerFailed), AllocBytes: counted(4096), Allocs: counted(3), Unranked: UnrankedMarked,
					Failure: "time: BenchmarkParse/Calc/vm-recursive/recognize (round 3, head arm): signal: killed"},
			}},
		},
		Scaling: []ScalingCard{{Grammar: "json", Series: []ScalingSeries{
			{Entrant: gen, Fits: []Fit{
				{Measure: MeasureThroughput, Bound: 1.10, Verdict: "proportional", Doubling: "2× input → 2.0× time", Slope: f(1.01), WorstDoubling: f(2.06), WorstDoublingFromBytes: 4096, Points: []Point{
					{InputBytes: 1024, SweepNs: 1e6, Value: timed(60e6, 59e6, 61e6, 1.0)}, {InputBytes: 2048, SweepNs: 1e6, Value: timed(63e6, 62e6, 64e6, 1.0)},
					{InputBytes: 4096, SweepNs: 1e6, Value: timed(65e6, 64e6, 66e6, 1.0)}, {InputBytes: 8192, SweepNs: 1e6, Value: timed(66e6, 65e6, 67e6, 1.0)},
					{InputBytes: 16384, SweepNs: 1e6, Value: timed(66e6, 65e6, 67e6, 1.0)}, {InputBytes: 32768, SweepNs: 1e6, Value: timed(67e6, 66e6, 68e6, 1.0)}}},
				{Measure: MeasurePeakMemory, Bound: 1.10, Verdict: "noisy", Doubling: "2× input → 1.7–2.4× peak memory", SlopeNoisy: true, Slope: f(1.2), Points: []Point{
					{InputBytes: 1024, SweepNs: 1e6, Value: timed(9e6, 8e6, 10e6, 1.0)}, {InputBytes: 2048, SweepNs: 1e6, Value: timed(9.5e6, 8.5e6, 10.5e6, 1.0)},
					{InputBytes: 4096, SweepNs: 1e6, Value: timed(11e6, 10e6, 12e6, 1.0)}, {InputBytes: 8192, Value: single(2.1e9), Single: SingleWarmPeak}}, FromSingleRuns: true},
				{Measure: MeasureAllocBytes, Bound: 1.05, Verdict: "proportional", Doubling: "2× input → 2.0× allocated bytes", Slope: f(1.00), Points: []Point{
					{InputBytes: 1024, Value: counted(10240)}, {InputBytes: 2048, Value: counted(20480)},
					{InputBytes: 4096, Value: marked(MarkerFailed), Message: "the allocation count failed after its retry: a count run ended crash"}}},
				{Measure: MeasureUnits, Bound: 1.05, Verdict: "undetermined", Doubling: "too few increments of compute units to fit a slope", SlopeNoisy: true, Points: []Point{
					{InputBytes: 1024, Value: exact(5000)}, {InputBytes: 2048, Value: exact(5000)}, {InputBytes: 4096, Value: exact(5000)}}},
			}},
			{Entrant: "go-stdlib/encoding-json", Fits: []Fit{
				{Measure: MeasureTime, Bound: 1.10, Verdict: "grows-faster", Doubling: "2× input → 2.4× time", Slope: f(1.26), Points: []Point{
					{InputBytes: 1024, SweepNs: 1e6, Value: timed(13000, 12900, 13100, 1.0)}, {InputBytes: 2048, Value: single(10e9), Outcome: OutcomeRunaway, Single: SingleEnded}}, FromSingleRuns: true},
				{Measure: MeasurePeakMemory, Bound: 1.10, Verdict: "undetermined", Doubling: "too few completed sizes for a slope", Points: []Point{
					{InputBytes: 1024, SweepNs: 1e6, Value: timed(7e6, 6.9e6, 7.1e6, 1.0)}, {InputBytes: 2048, Value: single(4e9), Outcome: OutcomeRunaway, Single: SingleEnded}}, FromSingleRuns: true},
			}},
			{Entrant: "syntaxir/ts/generated", Fits: []Fit{
				{Measure: MeasureThroughput, Bound: 1.10, Verdict: "undetermined", Doubling: "too few increments of time to fit a slope", Points: []Point{
					{InputBytes: 1024, SweepNs: 1e6, Value: timed(20e6, 19.8e6, 20.2e6, 1.0)}, {InputBytes: 2048, SweepNs: 1e6, Value: timed(22e6, 21.8e6, 22.2e6, 1.0)},
					{InputBytes: 4096, Value: single(25e6), Outcome: OutcomeUnexpectedEnd, Single: SingleEnded, Message: "rejected a valid input: 1:4090: unexpected end of input"}}},
			}},
			{Entrant: "pigeon/go", Marker: MarkerNotYetMeasured},
		}}},
		Hostile: Hostile{
			Caps: Caps{WallNs: 10e9, MemoryBytes: 4e9, InputBytes: 64 << 20},
			Families: []Family{
				{ID: "deep-nesting", Name: "Deep nesting", Description: "Brackets nested to the input's length.", Targets: []string{"peg-packrat", "ll", "hand-written"}, Reproduce: "https://github.com/syntaxir/bench/tree/main/hostile/deep-nesting"},
				{ID: "operator-restart", Name: "Operator chains that restart their scan", Description: "Long operator chains that fail at the end.", Targets: []string{"syntaxir"}, Reproduce: "https://github.com/syntaxir/bench/tree/main/hostile/operator-restart"},
			},
			Cases: []Case{
				{ID: "json-deep", Family: "deep-nesting", Grammar: "json", Generator: "[[[...]]]", SizesBytes: []int64{1024, 2048, 4096}, Classification: "Linear"},
				{ID: "calc-restart", Family: "operator-restart", Grammar: "calc", Generator: "1+1+...+1+", SizesBytes: []int64{1024, 2048, 4096}, Classification: "Polynomial of degree 2", OutsideConditions: true,
					OtherTools: "The other tools face the same input."},
			},
			Cells: []Cell{
				{Case: "json-deep", Entrant: gen, Outcome: OutcomeControlledStop, TimeGrowth: GrowthClass{Class: "linear", Slope: f(1.0)}, MemoryGrowth: GrowthClass{Class: "linear", Slope: f(1.0)}, UnitsGrowth: &GrowthClass{Class: "linear", Slope: f(1.0)},
					Runs: []HostileRun{rung(1024, OutcomeCompletes, 60e6, 8e6, i64(4100), ""), rung(2048, OutcomeControlledStop, 35000, 8e6, i64(8200), "1:1025: nesting limit 1000 exceeded")}},
				{Case: "json-deep", Entrant: gen + "/limits-off", Outcome: OutcomeCrash, TimeGrowth: GrowthClass{Class: "undetermined"}, MemoryGrowth: GrowthClass{Class: "undetermined"},
					Runs: []HostileRun{rung(1024, OutcomeCrash, 900000, 1.1e9, nil, "goroutine stack exceeds 1000000000-byte limit")}},
				{Case: "json-deep", Entrant: "go-stdlib/encoding-json", Outcome: OutcomeCompletes, TimeGrowth: GrowthClass{Class: "linear", Slope: f(1.02), FromSingleRuns: true}, MemoryGrowth: GrowthClass{Class: "linear", Slope: f(1.0), FromSingleRuns: true},
					Runs: []HostileRun{rung(1024, OutcomeCompletes, 9000, 6e6, nil, "invalid character"), rung(2048, OutcomeCompletes, 18000, 6e6, nil, ""), rung(4096, OutcomeCompletes, 36000, 6e6, nil, "")}},
				{Case: "calc-restart", Entrant: gen, Outcome: OutcomeCompletes, TimeGrowth: GrowthClass{Class: "polynomial", Degree: f(2.0), Slope: f(1.98), FromSingleRuns: true}, MemoryGrowth: GrowthClass{Class: "linear", Slope: f(1.0), FromSingleRuns: true}, UnitsGrowth: &GrowthClass{Class: "polynomial", Degree: f(2.0), Slope: f(2.0)},
					Runs: []HostileRun{rung(1024, OutcomeCompletes, 6e7, 8e6, i64(270000), ""), unsampled(rung(2048, OutcomeCompletes, 24e7, 8e6, i64(1080000), "")), timedFailed(rung(4096, OutcomeCompletes, 96e7, 8e6, i64(4320000), ""))}},
				{Case: "calc-restart", Entrant: gen + "/limits-off", Outcome: OutcomeRunaway, TimeGrowth: GrowthClass{Class: "exponential", FromSingleRuns: true}, MemoryGrowth: GrowthClass{Class: "linear", Slope: f(1.0), FromSingleRuns: true},
					Runs: []HostileRun{rung(1024, OutcomeCompletes, 2e9, 8e6, nil, ""), rung(2048, OutcomeRunaway, 10e9, 9e6, nil, "")}},
				{Case: "calc-restart", Entrant: "go-stdlib/encoding-json", Marker: MarkerNoEquivalent},
				{Case: "json-deep", Entrant: gen + "/tree", Marker: MarkerNotYetMeasured},
				{Case: "calc-restart", Entrant: gen + "/tree", Marker: MarkerNotWritten},
				{Case: "json-deep", Entrant: "syntaxir/go/vm-recursive/recognize", Marker: MarkerNotYetMeasured},
				{Case: "calc-restart", Entrant: "syntaxir/go/vm-recursive/recognize", Marker: MarkerNotYetMeasured},
				{Case: "json-deep", Entrant: "syntaxir/ts/generated", Marker: MarkerNotYetMeasured},
				{Case: "calc-restart", Entrant: "syntaxir/ts/generated", Marker: MarkerNotYetMeasured},
				{Case: "json-deep", Entrant: "go-stdlib/json-valid", Outcome: OutcomeUnexpectedEnd, TimeGrowth: GrowthClass{Class: "undetermined", FromSingleRuns: true}, MemoryGrowth: GrowthClass{Class: "undetermined", FromSingleRuns: true},
					Runs: []HostileRun{rung(1024, OutcomeCompletes, 3000, 5e6, nil, ""), rung(2048, OutcomeUnexpectedEnd, 4000, 5e6, nil, "rejected a valid input: exceeded max nesting depth")}},
				{Case: "calc-restart", Entrant: "go-stdlib/json-valid", Marker: MarkerNoEquivalent},
				{Case: "json-deep", Entrant: "pigeon/go", Marker: MarkerNotYetMeasured},
				{Case: "calc-restart", Entrant: "pigeon/go", Marker: MarkerNotYetMeasured},
				{Case: "json-deep", Entrant: "tree-sitter/c", Marker: MarkerNotYetMeasured},
				{Case: "calc-restart", Entrant: "tree-sitter/c", Marker: MarkerNotYetMeasured},
			},
			Summary: []ToolSummary{
				{Entrant: gen,
					ByGrowth:  []ClassCount{{Class: "linear", Cases: 1}, {Class: "polynomial", Degree: f(2.0), Cases: 1}, {Class: "exponential", Cases: 0}},
					ByOutcome: []ClassCount{{Class: "completes", Cases: 1}, {Class: "unexpected-end", Cases: 0}, {Class: "controlled-stop", Cases: 1}, {Class: "runaway", Cases: 0}, {Class: "crash", Cases: 0}}},
				{Entrant: gen + "/limits-off",
					ByGrowth:  []ClassCount{{Class: "linear", Cases: 0}, {Class: "exponential", Cases: 1}, {Class: "undetermined", Cases: 1}},
					ByOutcome: []ClassCount{{Class: "completes", Cases: 0}, {Class: "unexpected-end", Cases: 0}, {Class: "controlled-stop", Cases: 0}, {Class: "runaway", Cases: 1}, {Class: "crash", Cases: 1}}},
				{Entrant: "go-stdlib/encoding-json",
					ByGrowth:  []ClassCount{{Class: "linear", Cases: 1}},
					ByOutcome: []ClassCount{{Class: "completes", Cases: 1}, {Class: "unexpected-end", Cases: 0}, {Class: "controlled-stop", Cases: 0}, {Class: "runaway", Cases: 0}, {Class: "crash", Cases: 0}}},
				{Entrant: "go-stdlib/json-valid",
					ByGrowth:  []ClassCount{{Class: "undetermined", Cases: 1}},
					ByOutcome: []ClassCount{{Class: "completes", Cases: 0}, {Class: "unexpected-end", Cases: 1}, {Class: "controlled-stop", Cases: 0}, {Class: "runaway", Cases: 0}, {Class: "crash", Cases: 0}}},
			},
			Stops: []Stop{
				{Case: "json-deep", InputBytes: 2048, Entrant: gen, Outcome: OutcomeControlledStop, TimeNs: single(35000), PeakBytes: single(8e6), Message: "1:1025: nesting limit 1000 exceeded"},
				{Case: "calc-restart", InputBytes: 2048, Entrant: gen + "/limits-off", Outcome: OutcomeRunaway, TimeNs: single(10e9), PeakBytes: single(9e6)},
			},
			Cancel: []Cancellation{
				{Entrant: gen, Case: "calc-restart", LatencyNs: timed(12000, 11000, 14000, 1.01)},
				{Entrant: "go-stdlib/encoding-json", Case: "json-deep", LatencyNs: marked(MarkerNotHonoured)},
			},
		},
		Promise: Promise{
			Classes: []PromiseClass{
				{"Linear", "Every parse from the start rule has a cost of at most c · (n + 1)"},
				{"Linear given an environment bound", "Every parse has a cost of at most c · K · (L + 1) · (n + 1)"},
				{"Polynomial of degree k", "None; an estimate of a bound"},
				{"Unknown", "None; the classifier cannot bound the cost"},
				{"Exponential", "None; an estimate"},
			},
			Source:      syntaxir + "/blob/0123456789abcdef0123456789abcdef01234567/spec/runtime/parsing.md#classification",
			ProofStatus: "The proof is complete except the steps listed as open.",
			ProofSource: syntaxir + "/blob/0123456789abcdef0123456789abcdef01234567/spec/proofs/linear-cost.md",
			Controls: []Control{
				{Set: "linear", Grammar: "list", Predicted: ClassLinear, Measured: GrowthClass{Class: "linear", Slope: f(1.0)}, Holds: yes, Points: []Point{{InputBytes: 1000, Value: exact(4000)}, {InputBytes: 2000, Value: exact(8000)}, {InputBytes: 4000, Value: exact(16000)}}},
				{Set: "quadratic", Grammar: "restart", Predicted: ClassPolynomial, PredictedDegree: two, Measured: GrowthClass{Class: "polynomial", Degree: f(2.0), Slope: f(2.0)}, Holds: yes, Points: []Point{{InputBytes: 1000, Value: exact(1e6)}, {InputBytes: 2000, Value: exact(4e6)}, {InputBytes: 4000, Value: exact(16e6)}}},
				{Set: "quadratic", Grammar: "unclassified", Predicted: ClassUnknown, Measured: GrowthClass{Class: "polynomial", Degree: f(2.0), Slope: f(2.0)}, Points: []Point{{InputBytes: 1000, Value: exact(1e6)}, {InputBytes: 2000, Value: exact(4e6)}, {InputBytes: 4000, Value: exact(16e6)}}},
			},
			Held: 2, Total: 2,
			ByClass:        []PromiseCount{{Class: ClassLinear, Promise: true, Held: 1, Total: 1}, {Class: ClassPolynomial, Held: 1, Total: 1}},
			RandomGrammars: RandomCheck{Seed: "1", Grammars: 1000, Linear: 612, Held: 612},
			WorstSlopes:    []WorstSlope{{Set: "linear", Measure: MeasureUnits, Slope: 1.02, Case: "list"}},
		},
		Latency: []Latency{
			{Kind: "short", Grammar: "json", InputBytes: 256, Entrant: gen, MedianNs: timed(1800, 1790, 1810, 1.0), P99Ns: timed(2600, 2500, 2800, 1.0)},
			{Kind: "first-parse", Grammar: "json", InputBytes: 1024, Entrant: gen, MedianNs: timed(95000, 93000, 97000, 1.0), P99Ns: marked(MarkerNotMeasured)},
			{Kind: "edit", Grammar: "json", InputBytes: 4200000, EditKind: "same-length", DocumentLines: 100000, Entrant: gen, MedianNs: timed(42000, 41000, 43000, 1.0), P99Ns: timed(90000, 85000, 96000, 1.0)},
			{Kind: "edit", Grammar: "json", InputBytes: 4200000, EditKind: "same-length", DocumentLines: 100000, Entrant: "go-stdlib/encoding-json", FullReparse: true, MedianNs: timed(310e6, 305e6, 315e6, 1.0), P99Ns: timed(330e6, 320e6, 340e6, 1.0)},
		},
		Sizes: []Size{
			{Grammar: "json", Entrant: gen, GeneratedSourceBytes: exact(180000), ProgramBytes: exact(3.1e6), GzipBytes: marked(MarkerNotMeasured)},
			{Grammar: "json", Entrant: "syntaxir/ts/generated", GeneratedSourceBytes: exact(150000), ProgramBytes: marked(MarkerNotMeasured), GzipBytes: exact(21000)},
			{Grammar: "json", Entrant: "syntaxir/go/vm-recursive/recognize", GeneratedSourceBytes: marked(MarkerGeneratesNothing), ProgramBytes: exact(2.9e6), GzipBytes: marked(MarkerNotMeasured)},
			{Grammar: "calc", Entrant: "pigeon/go", GeneratedSourceBytes: marked(MarkerNotYetMeasured), ProgramBytes: marked(MarkerNotYetMeasured), GzipBytes: marked(MarkerNotYetMeasured)},
		},
		Method: Method{MinRounds: 6, MaxRounds: 20, MaxWidth: 0.01, FutileWidth: 0.03, Confidence: 0.95, AALimit: 0.015, AASample: 0.25, EditBound: 0.10, ComplexityBand: 2.2191, PromiseHolds: "A control holds its predicted class when its growth stays within the predicted bound.",
			Rounds: "Every timed value takes at least 6 rounds and at most 20.", SingleAboveNs: 1e9, SingleBelowNs: 5e7, HostileRounds: 6, WarmPeakBytes: 2e9,
			Runs:       "A single run times the process's second parse; the first builds the parser and is recorded as its preparation.",
			PeakMemory: "Peak memory is the peak resident set of the measuring process, over the first parse and its warm repeats for a timed scaling rung.",
			Bounds:     map[Measure]float64{MeasureTime: 1.10, MeasureThroughput: 1.10, MeasurePeakMemory: 1.10, MeasureAllocBytes: 1.05, MeasureUnits: 1.05}},
	}
}

const hex62 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddee"

// encode writes a board as board.json is written: indented, with a final newline.
func encode(b *Board) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(b); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// TestFixture checks that the fixture is valid, covers every enumeration value, and that the
// committed file is its encoding (go test ./board -update rewrites it).
// TestFixtureCoversEveryState checks the fixture's claim field by field: every coverage state,
// verdict, growth class, marker, reason for no rank, outcome, output class, measure and latency
// kind appears as the value of its own field, not just somewhere in the file, so that the site's
// pages are built against each of them. The one exception is the reason equivalence-not-checked,
// which only another tool's rows give and which the cross-tool hold withholds; TestHoldLifted
// covers it.
func TestFixtureCoversEveryState(t *testing.T) {
	data, err := json.Marshal(fixture())
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err := json.Unmarshal(data, &tree); err != nil {
		t.Fatal(err)
	}
	seen := map[string]map[string]bool{}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, v := range x {
				if s, ok := v.(string); ok {
					if seen[k] == nil {
						seen[k] = map[string]bool{}
					}
					seen[k][s] = true
				}
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(tree)
	want := map[string][]string{
		"state": strs(coverageStates), "verdict": verdicts, "class": growthClasses, "marker": strs(markers),
		"unranked": strs(slices.DeleteFunc(slices.Clone(unrankedWhy), func(u Unranked) bool { return u == UnrankedUnchecked })), "outcome": strs(outcomes), "outputClass": strs(outputClasses),
		"measure": strs(measures), "kind": latencyKinds, "single": strs([]SingleReason{SingleEnded, SingleSlow, SingleFast, SingleWarmPeak, SingleTimedFailed}),
	}
	for key, values := range want {
		for _, v := range values {
			if !seen[key][v] {
				t.Errorf("the fixture has no %s %q", key, v)
			}
		}
	}
}

func TestFixture(t *testing.T) {
	b := fixture()
	if err := b.Validate(); err != nil {
		t.Fatalf("the fixture is invalid:\n%v", err)
	}
	data, err := encode(b)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.MkdirAll(filepath.Dir(fixturePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fixturePath, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("%s differs from fixture(); run go test ./board -update", fixturePath)
	}
	if _, err := Decode(got); err != nil {
		t.Fatalf("Decode: %v", err)
	}

	for _, want := range append(append(append(append(append(
		strs(markers), strs(coverageStates)...), strs(unrankedWhy)...), strs(outcomes)...), strs(outputClasses)...), strs(measures)...) {
		if !bytes.Contains(got, []byte(`"`+want+`"`)) {
			t.Errorf("the fixture never uses %q", want)
		}
	}
	for _, want := range append(append(growthClasses, verdicts...), latencyKinds...) {
		if !bytes.Contains(got, []byte(`"`+want+`"`)) {
			t.Errorf("the fixture never uses %q", want)
		}
	}
}

func strs[T ~string](xs []T) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = string(x)
	}
	return out
}

// liftHold returns the fixture as it would be with pigeon published: its row of the JSON contest
// measured and unranked as equivalence-not-checked.
func liftHold() *Board {
	b := fixture()
	for i := range b.Frameworks {
		if b.Frameworks[i].ID == "pigeon" {
			b.Frameworks[i].Published = true
		}
	}
	r := &b.Leaderboard[0].Rows[4]
	*r = Row{Entrant: "pigeon/go", TimeNs: timed(40.1e6, 39.8e6, 40.5e6, 0.997), BytesPerSecond: timed(6.54e6, 6.47e6, 6.59e6, 0.997),
		AllocBytes: counted(51.2e6), Allocs: counted(812000), Unranked: UnrankedUnchecked}
	return b
}

// TestHoldLifted is the negative control of the publication rule: the board with another tool's
// numbers is refused under the hold and valid once the hold lists the tool, so the refusal comes
// from the hold and nothing else.
func TestHoldLifted(t *testing.T) {
	if err := liftHold().Validate(); err == nil || !strings.Contains(err.Error(), "framework pigeon: published") {
		t.Fatalf("Validate under the hold = %v, want the publication refused", err)
	}
	saved := RankedFrameworks
	RankedFrameworks = append(slices.Clone(saved), "pigeon")
	defer func() { RankedFrameworks = saved }()
	if err := liftHold().Validate(); err != nil {
		t.Fatalf("Validate with the hold lifted: %v", err)
	}
}
