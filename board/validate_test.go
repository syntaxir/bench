package board

import (
	"strings"
	"testing"
)

// TestValidateRejects breaks one invariant of the fixture at a time and checks that Validate names
// it.
func TestValidateRejects(t *testing.T) {
	for _, c := range []struct {
		name   string
		break_ func(b *Board)
		want   string
	}{
		{"schema", func(b *Board) { b.Schema = 2 }, "schema 2"},
		{"short commit", func(b *Board) { b.Run.SyntaxIR.Commit = "0123456" }, "not a full SHA-1"},
		{"duplicate entrant", func(b *Board) { b.Entrants = append(b.Entrants, b.Entrants[0]) }, "duplicate id"},
		{"unknown entrant", func(b *Board) { b.Leaderboard[0].Rows[0].Entrant = "nobody" }, `unknown entrant "nobody"`},
		{"value and marker", func(b *Board) { b.Leaderboard[0].Rows[0].Allocs.Marker = MarkerNotMeasured }, "both a value and a marker"},
		{"no value", func(b *Board) { b.Leaderboard[0].Rows[0].Allocs = Value{} }, "neither a value nor a marker"},
		{"outside interval", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs.Value = f(1) }, "outside its interval"},
		{"ranked without A/A", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs.AA = nil }, "a ranked row without its A/A ratio"},
		{"noisy without A/A", func(b *Board) { b.Leaderboard[0].Rows[3].BytesPerSecond.AA = nil }, "noisy without an A/A ratio"},
		{"timed without rounds", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs.Rounds = 0 }, "a timed value without its interval and rounds"},
		{"exact with rounds", func(b *Board) { b.Sizes[0].ProgramBytes.Rounds = 6 }, "noise flag or rounds"},
		{"single with interval", func(b *Board) { b.Hostile.Stops[0].TimeNs.Lo = f(1) }, "kind single with an interval"},
		{"unknown kind", func(b *Board) { b.Sizes[0].ProgramBytes.Kind = "guess" }, `unknown value kind "guess"`},
		{"fit hides single runs", func(b *Board) { b.Scaling[0].Series[1].Fits[0].FromSingleRuns = false }, "fromSingleRuns false"},
		{"growth hides single runs", func(b *Board) { b.Hostile.Cells[4].TimeGrowth.FromSingleRuns = false }, "fromSingleRuns of the growth"},
		{"ranked single run", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs = single(1) }, "not a measured headline entrant"},
		{"ranked variant", func(b *Board) {
			r := &b.Leaderboard[0].Rows[2]
			r.Rank, r.Unranked = rank(2), ""
		}, "not a measured headline entrant"},
		{"ranked row without its comparison", func(b *Board) { b.Leaderboard[0].Rows[1].VersusFastest = "" }, "a ranked row without its comparison with the fastest"},
		{"variant without its comparison", func(b *Board) { b.Leaderboard[0].Rows[2].VersusFastest = "" }, "a variant without its comparison with the fastest"},
		{"comparison without a ranked row", func(b *Board) {
			// Every ranked row of the contest turns noisy: the variant keeps a comparison with a fastest
			// that the contest no longer has.
			for i := range b.Leaderboard[0].Rows {
				r := &b.Leaderboard[0].Rows[i]
				if r.Rank != nil {
					r.Rank, r.Tie, r.VersusFastest, r.Unranked = nil, false, "", UnrankedNoisy
					r.TimeNs.Noisy = true
				}
			}
		}, "a comparison with the fastest in a contest without a ranked row"},
		{"rank and reason", func(b *Board) { b.Leaderboard[0].Rows[0].Unranked = UnrankedNoisy }, "exactly one of a rank"},
		{"ranks decrease", func(b *Board) { b.Leaderboard[1].Rows[1].Rank = rank(0) }, "rank 0"},
		{"wrong class", func(b *Board) { b.Leaderboard[1].Rows[0].Entrant = "syntaxir/go/generated" }, "in a matching contest"},
		{"missing coverage", func(b *Board) { b.Coverage = b.Coverage[1:] }, "missing cell"},
		{"undetermined with a slope", func(b *Board) { b.Scaling[0].Series[1].Fits[1].Slope = f(1.3) }, "a fit is undetermined exactly when it has no slope"},
		{"proportional without a slope", func(b *Board) { b.Scaling[0].Series[0].Fits[2].Slope = nil }, "a fit is undetermined exactly when it has no slope"},
		{"latency without a size", func(b *Board) { b.Latency[2].InputBytes = 0 }, "no input size"},
		{"equivalent with a decided difference", func(b *Board) { b.Coverage[1].Checks[0].Differences[0].Expect = ConformanceReject }, "which the corpus decides"},
		{"equivalent without evidence", func(b *Board) { b.Coverage[1].Checks = nil }, "without evidence or a check"},
		{"check counts", func(b *Board) { b.Coverage[1].Checks[0].Agree = 3 }, "3 agree and 1 differences"},
		{"check of another framework", func(b *Board) { b.Coverage[1].Checks[0].Entrant = "pigeon/go" }, "not the cell's framework"},
		{"check without a source", func(b *Board) { b.Coverage[1].Checks[0].Licence = "" }, "source, revision and licence"},
		{"difference that agrees", func(b *Board) {
			d := &b.Coverage[1].Checks[0].Differences[0]
			d.Against = d.Entrant
		}, "difference \"i_number_huge_exp\""},
		{"run after a stop", func(b *Board) {
			c := &b.Hostile.Cells[0]
			c.Runs = append(c.Runs, HostileRun{InputBytes: 4096, Outcome: OutcomeCompletes})
		}, "runs after the first"},
		{"cell outcome", func(b *Board) { b.Hostile.Cells[2].Outcome = OutcomeCrash }, `the runs say "completes"`},
		{"missing cell", func(b *Board) { b.Hostile.Cells = b.Hostile.Cells[:len(b.Hostile.Cells)-1] }, "missing"},
		{"framework without a cell", func(b *Board) {
			var cells []Cell
			for _, c := range b.Hostile.Cells {
				if c.Entrant != "tree-sitter/c" {
					cells = append(cells, c)
				}
			}
			b.Hostile.Cells = cells
		}, "no cell of the framework tree-sitter"},
		{"summary count", func(b *Board) { b.Hostile.Summary[0].ByOutcome[0].Cases = 7 }, "the cells say 1"},
		{"degree without polynomial", func(b *Board) { b.Hostile.Cells[0].TimeGrowth.Degree = f(1) }, "a degree exactly"},
		{"stop that completes", func(b *Board) { b.Hostile.Stops[0].Outcome = OutcomeCompletes }, "is not a stop"},
		{"promise count", func(b *Board) { b.Promise.Held = 1 }, "held 1 of 2"},
		{"peak memory unstated", func(b *Board) { b.Method.PeakMemory = "" }, "no statement of what peak memory covers"},
		{"holds undefined", func(b *Board) { b.Method.PromiseHolds = "" }, "no definition of a control that holds"},
		{"holds without a bound", func(b *Board) { b.Promise.Controls[2].Holds = b.Promise.Controls[0].Holds }, "a holds exactly for a predicted bound"},
		{"no holds with a bound", func(b *Board) { b.Promise.Controls[0].Holds = nil }, "a holds exactly for a predicted bound"},
		{"predicted degree", func(b *Board) { b.Promise.Controls[1].PredictedDegree = nil }, "a predicted degree exactly"},
		{"promise class count", func(b *Board) { b.Promise.ByClass[1].Held = 0 }, "promise class Polynomial of degree k: held 0 of 1"},
		{"estimate as promise", func(b *Board) { b.Promise.ByClass[1].Promise = true }, "(promise true)"},
		{"promise class missing", func(b *Board) { b.Promise.ByClass = b.Promise.ByClass[:1] }, "no row for the class Polynomial of degree k"},
		{"unknown marker", func(b *Board) { b.Sizes[0].GzipBytes.Marker = "gone" }, `unknown marker "gone"`},
		{"ranked other tool", func(b *Board) {
			r := &b.Leaderboard[0].Rows[4]
			r.Rank, r.Unranked, r.VersusFastest = rank(2), "", "10.3× the fastest's time"
		}, "the framework pigeon, which the board does not rank"},
		{"equivalent on a corpus grammar by evidence alone", func(b *Board) {
			c := &b.Coverage[1]
			c.Checks, c.Evidence = nil, "The language's standard implementation."
		}, "no check over it"},
		{"rounds above the rule", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs.Rounds = 21 }, "21 rounds, outside the continuation rule's 6 to 20"},
		{"rounds below the rule", func(b *Board) { b.Leaderboard[0].Rows[0].TimeNs.Rounds = 5 }, "5 rounds, outside the continuation rule's 6 to 20"},
		{"method rounds", func(b *Board) { b.Method.MinRounds = 0 }, "method: rounds 0 to 20"},
		{"timed rung over the limit", func(b *Board) { b.Hostile.Cells[0].Runs[0].SweepNs = 2e9 }, "a timed rung whose sweep parse took 2000000000 ns"},
		{"timed point without its sweep", func(b *Board) { b.Scaling[0].Series[0].Fits[0].Points[0].SweepNs = 0 }, "a timed rung whose sweep parse took 0 ns"},
		{"sweep time on a single run", func(b *Board) { b.Hostile.Cells[4].Runs[0].SweepNs = 2e9 }, "a sweep time on a rung that was not timed"},
		{"published other tool", func(b *Board) { b.Frameworks[2].Published = true }, "framework pigeon: published, but the board ranks only"},
		{"withheld row with a time", func(b *Board) { b.Leaderboard[0].Rows[4].TimeNs = timed(40.1e6, 39.8e6, 40.5e6, 0.997) }, "leaderboard json pigeon/go: a value of an unpublished framework"},
		{"withheld row with a tie", func(b *Board) { b.Leaderboard[0].Rows[4].Tie = true }, "a rank, tie or comparison on a row of an unpublished framework"},
		{"withheld row with a comparison", func(b *Board) { b.Leaderboard[0].Rows[4].VersusFastest = "10.3× the fastest's time" }, "a rank, tie or comparison on a row of an unpublished framework"},
		{"comparison with a withheld tool", func(b *Board) { b.Leaderboard[0].Rows[2].VersusFastest = "0.10× pigeon's time" }, "a comparison with an unpublished framework"},
		{"withheld series", func(b *Board) {
			b.Scaling[0].Series[2] = b.Scaling[0].Series[1]
			b.Scaling[0].Series[2].Entrant = "pigeon/go"
		}, "a series of an unpublished framework"},
		{"withheld size", func(b *Board) { b.Sizes[3].GeneratedSourceBytes = marked(MarkerGeneratesNothing) }, "size calc pigeon/go: a value of an unpublished framework"},
		{"timed stopped run", func(b *Board) {
			r := &b.Hostile.Cells[0].Runs[1] // a controlled stop
			r.TimeNs, r.PeakBytes, r.SweepNs, r.Single = timed(2e7, 1.9e7, 2.1e7, 1.0), timed(8e6, 7.9e6, 8.1e6, 1.0), 2e7, ""
		}, "a timed value on a rung that ended controlled-stop"},
		{"timed hostile rung under the floor", func(b *Board) {
			r := &b.Hostile.Cells[0].Runs[0]
			r.TimeNs, r.SweepNs = timed(9e6, 8.9e6, 9.1e6, 1.0), 9e6
		}, "not within the 50000000 to 1000000000 ns of a timed rung"},
		{"timed rung with a reason", func(b *Board) { b.Hostile.Cells[0].Runs[0].Single = SingleSlow }, `a timed rung with the reason "slow"`},
		{"single rung without a reason", func(b *Board) { b.Hostile.Cells[2].Runs[1].Single = "" }, `unknown reason "" for a single run`},
		{"ended single rung that completed", func(b *Board) { b.Hostile.Cells[2].Runs[1].Single = SingleEnded }, "a single run that ended completes"},
		{"single rung that did not end, but stopped", func(b *Board) { b.Hostile.Cells[0].Runs[1].Single = SingleFast }, "a single run that ended controlled-stop"},
		{"fast rung over the floor", func(b *Board) { b.Hostile.Cells[2].Runs[1].TimeNs = single(6e7) }, "fast, but its parse took 6e+07 ns"},
		{"slow rung within a second", func(b *Board) { b.Hostile.Cells[4].Runs[0].TimeNs = single(9e8) }, "slow, but its parse took 9e+08 ns"},
		{"allocated bytes of a single run", func(b *Board) { b.Scaling[0].Series[0].Fits[2].Points[1].Value = single(20480) }, "kind single, outcome completes; want a counted value of a completed parse"},
		{"failed count before the last point", func(b *Board) {
			p := &b.Scaling[0].Series[0].Fits[2].Points[0]
			p.Value, p.Message = marked(MarkerFailed), "the allocation count failed after its retry"
		}, "only a series' last allocation count fails"},
		{"failed count without why", func(b *Board) { b.Scaling[0].Series[0].Fits[2].Points[2].Message = "" }, "only a series' last allocation count fails"},
		{"failed time point", func(b *Board) {
			p := &b.Scaling[0].Series[0].Fits[0].Points[0]
			p.Value, p.Message = marked(MarkerFailed), "why"
		}, "only a series' last allocation count fails"},
		{"exact allocated bytes", func(b *Board) { b.Scaling[0].Series[0].Fits[2].Points[1].Value = exact(20480) }, "kind exact, outcome completes; want a counted value"},
		{"exact allocations on a row", func(b *Board) { b.Leaderboard[0].Rows[0].Allocs = exact(53340) }, "allocs: kind exact; allocations are counted"},
		{"allocated bytes of a stopped run", func(b *Board) {
			p := &b.Scaling[0].Series[0].Fits[2].Points[1]
			p.Outcome, p.Message = OutcomeRunaway, "killed at the memory cap"
		}, "kind counted, outcome runaway; want a counted value"},
		{"fast scaling rung", func(b *Board) { b.Scaling[0].Series[0].Fits[1].Points[3].Single = SingleFast }, "fast on a scaling rung"},
		{"warm-peak hostile rung", func(b *Board) { b.Hostile.Cells[2].Runs[1].Single = SingleWarmPeak }, "warm-peak on a hostile rung"},
		{"warm-peak rung within half the cap", func(b *Board) { b.Scaling[0].Series[0].Fits[1].Points[3].Value = single(1.9e9) }, "warm-peak, but its peak of 1.9e+09 bytes"},
		{"reason on a timed point", func(b *Board) { b.Scaling[0].Series[0].Fits[1].Points[0].Single = SingleWarmPeak }, `a timed rung with the reason "warm-peak"`},
		{"sweep time on a single rung", func(b *Board) { b.Hostile.Cells[2].Runs[1].SweepNs = 18000 }, "a sweep time on a rung that was not timed"},
		{"timed capped point", func(b *Board) {
			p := &b.Scaling[0].Series[1].Fits[0].Points[1] // a runaway at the cap
			p.Value, p.SweepNs = timed(9e9, 8.9e9, 9.1e9, 1.0), 9e8
		}, "a timed value on a rung that ended runaway"},
		{"looser interval than the rule", func(b *Board) { b.Method.MaxWidth = 0.02 }, "width 0.02"},
		{"looser A/A than the rule", func(b *Board) { b.Method.AALimit = 0.03 }, "A/A 0.03"},
		{"longer timed rungs than the rule", func(b *Board) { b.Method.SingleAboveNs = 2e9 }, "timed rungs 50000000 to 2000000000 ns"},
		{"shorter timed rungs than the rule", func(b *Board) { b.Method.SingleBelowNs = 0 }, "timed rungs 0 to 1000000000 ns"},
		{"another warm peak limit", func(b *Board) { b.Method.WarmPeakBytes = 4e9 }, "a warm rung's peak limit of 4000000000 bytes, not half"},
		{"no text on the runs", func(b *Board) { b.Method.Runs = "" }, "no statement of what a run times"},
		{"no futility limit", func(b *Board) { b.Method.FutileWidth = 0 }, "futile width 0,"},
		{"another A/A sample", func(b *Board) { b.Method.AASample = 1 }, "A/A sample 1,"},
		{"fewer rounds than the rule", func(b *Board) { b.Method.MinRounds = 3 }, "rounds 3 to 20, width"},
		{"check against an unknown entrant", func(b *Board) { b.Coverage[1].Checks[0].Against = "syntaxir/go/nobody" }, `unknown entrant "syntaxir/go/nobody"`},
		{"reference row on an equivalent cell", func(b *Board) { b.Coverage[5].State = CoverageEquivalent; b.Coverage[5].Evidence = "x" }, "a reference row on a equivalent cell"},
		{"reference row without what it leaves out", func(b *Board) { b.Leaderboard[3].Rows[1].LeavesOut = "" }, "a reference row says what it leaves out, and only it"},
		{"ranked row that says what it leaves out", func(b *Board) { b.Leaderboard[1].Rows[0].LeavesOut = "x" }, "a reference row says what it leaves out, and only it"},
		{"reference cell without a reference row", func(b *Board) {
			r := &b.Leaderboard[3].Rows[1] // go/parser on calc
			r.Unranked, r.LeavesOut, r.VersusFastest = UnrankedVariant, "", "1.75× the fastest's time"
		}, "coverage calc/go-stdlib: in the reference state, but none of its rows is a reference row"},
		{"decided entrant left ranked", func(b *Board) {
			// encoding/json differs on a case that the corpus decides, so the cell turns reference;
			// encoding/json stays ranked, which only its own reference row would allow.
			b.Coverage[1].State = CoverageReference
			b.Coverage[1].Checks[0].Differences[0].Expect = ConformanceAccept
		}, "leaderboard[0] json go-stdlib/encoding-json: its conformance check decides a case otherwise, but it is not a reference row"},
		{"no limit of a timed rung", func(b *Board) { b.Method.SingleAboveNs = 0 }, "method: no limit of a timed rung"},
		{"timed unexpected end", func(b *Board) {
			r := &unexpectedCell(b).Runs[1]
			r.TimeNs, r.PeakBytes, r.SweepNs = timed(4000, 3900, 4100, 1.0), timed(5e6, 4.9e6, 5.1e6, 1.0), 4000
		}, "a timed value on a rung that ended unexpected-end"},
		{"sweep time on an unexpected end", func(b *Board) { unexpectedCell(b).Runs[1].SweepNs = 4000 }, "a sweep time on a rung that was not timed"},
		{"unexpected end before more runs", func(b *Board) {
			c := unexpectedCell(b)
			c.Runs = append(c.Runs, rung(4096, OutcomeUnexpectedEnd, 4100, 5e6, nil, "rejected a valid input"))
		}, "runs after the first that did not complete"},
		{"unexpected end as a stop", func(b *Board) {
			b.Hostile.Stops = append(b.Hostile.Stops, Stop{Case: "json-deep", InputBytes: 2048, Entrant: "go-stdlib/json-valid",
				Outcome: OutcomeUnexpectedEnd, TimeNs: single(4000), PeakBytes: single(5e6)})
		}, `outcome "unexpected-end" is not a stop`},
		{"timed unexpected end on a scaling point", func(b *Board) {
			ps := b.Scaling[0].Series[0].Fits[0].Points
			p := &ps[len(ps)-1]
			p.Outcome, p.Message = OutcomeUnexpectedEnd, "rejected a valid input"
			p.Value, p.SweepNs = timed(*p.Value.Value, *p.Value.Value*0.99, *p.Value.Value*1.01, 1.0), 1000
		}, "a timed value on a rung that ended unexpected-end"},
		{"scaling point after an unexpected end", func(b *Board) {
			p := &b.Scaling[0].Series[0].Fits[0].Points[0]
			p.Outcome, p.Message, p.Value, p.SweepNs = OutcomeUnexpectedEnd, "rejected a valid input", single(*p.Value.Value), 0
		}, "points after the first that did not complete"},
		{"unlabelled unexpected end on a scaling point", func(b *Board) {
			ps := b.Scaling[0].Series[0].Fits[0].Points
			p := &ps[len(ps)-1]
			p.Outcome, p.Value, p.SweepNs = OutcomeUnexpectedEnd, single(*p.Value.Value), 0
		}, "an unexpected end without what it did"},
		{"message on a completed scaling point", func(b *Board) { b.Scaling[0].Series[0].Fits[0].Points[0].Message = "x" }, "a message on a completed point"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := fixture()
			c.break_(b)
			err := b.Validate()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// unexpectedCell returns the fixture's hostile cell that ends at an unexpected end.
func unexpectedCell(b *Board) *Cell {
	for i := range b.Hostile.Cells {
		if c := &b.Hostile.Cells[i]; c.Outcome == OutcomeUnexpectedEnd {
			return c
		}
	}
	panic("the fixture has no unexpected end")
}

// TestReferencePerEntrant checks that a reference is a property of an entrant on a grammar: on a
// cell with two entrants, the one whose own check decides a case otherwise becomes a reference row
// and turns the cell reference, while the other, whose check is absent, stays ranked.
func TestReferencePerEntrant(t *testing.T) {
	b := fixture()
	b.Coverage[1].State = CoverageReference // json/go-stdlib: encoding/json and json.Valid
	b.Coverage[1].Checks[0].Differences[0].Expect = ConformanceAccept
	r := &b.Leaderboard[0].Rows[0] // encoding/json, ranked first
	r.Rank, r.VersusFastest, r.Unranked, r.LeavesOut = nil, "", UnrankedReference, "huge exponents: it rejects a number that the corpus accepts"
	b.Leaderboard[0].Rows[1].VersusFastest = "fastest"
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if v := b.Leaderboard[1].Rows[0]; v.Entrant != "go-stdlib/json-valid" || v.Rank == nil || v.Unranked != "" {
		t.Fatalf("json.Valid on the same cell: %+v, want it ranked", v)
	}
}

// TestVariantWithoutFastest checks that a contest whose ranked rows all turn noisy has no fastest,
// and that its variant then carries no comparison with one.
func TestVariantWithoutFastest(t *testing.T) {
	b := fixture()
	for i := range b.Leaderboard[0].Rows {
		r := &b.Leaderboard[0].Rows[i]
		if r.Rank != nil {
			r.Rank, r.Tie, r.VersusFastest, r.Unranked = nil, false, "", UnrankedNoisy
			r.TimeNs.Noisy = true
		}
	}
	v := &b.Leaderboard[0].Rows[2]
	if v.Unranked != UnrankedVariant {
		t.Fatalf("row 2 is %+v, want the fixture's variant", v)
	}
	v.VersusFastest = ""
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestDecodeStrict checks that Decode refuses unknown fields and trailing data.
func TestDecodeStrict(t *testing.T) {
	data, err := encode(fixture())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data); err != nil {
		t.Fatalf("Decode(fixture): %v", err)
	}
	unknown := strings.Replace(string(data), `"schema": 1,`, `"schema": 1, "extra": true,`, 1)
	if _, err := Decode([]byte(unknown)); err == nil {
		t.Error("Decode accepted an unknown field")
	}
	if _, err := Decode(append(data, "{}"...)); err == nil {
		t.Error("Decode accepted trailing data")
	}
}
