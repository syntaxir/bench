package boardgen

import (
	"testing"

	"github.com/syntaxir/bench/board"
)

// TestWithhold checks that an unpublished framework's numbers leave every section: its leaderboard
// row is marked and moves after the measured rows, and its series, cells, summary, stops,
// cancellation, latency and sizes carry no number; a published framework's stay as they were.
func TestWithhold(t *testing.T) {
	v := 1.0
	num := board.Value{Value: &v, Kind: board.KindExact}
	b := &board.Board{
		Frameworks: []board.Framework{{ID: "syntaxir", Published: true}, {ID: "pigeon"}},
		Entrants:   []board.Entrant{{ID: "syntaxir/go", Framework: "syntaxir"}, {ID: "pigeon/go", Framework: "pigeon"}},
		Leaderboard: []board.Contest{{Rows: []board.Row{
			{Entrant: "pigeon/go", TimeNs: num, BytesPerSecond: num, AllocBytes: num, Allocs: num, Unranked: board.UnrankedUnchecked},
			{Entrant: "syntaxir/go", TimeNs: num, BytesPerSecond: num, AllocBytes: num, Allocs: num, Unranked: board.UnrankedVariant},
		}}},
		Scaling: []board.ScalingCard{{Series: []board.ScalingSeries{{Entrant: "pigeon/go", Fits: []board.Fit{{}}}, {Entrant: "syntaxir/go", Fits: []board.Fit{{}}}}}},
		Hostile: board.Hostile{
			Cells:   []board.Cell{{Case: "c", Entrant: "pigeon/go", Runs: []board.HostileRun{{}}}, {Case: "c", Entrant: "syntaxir/go", Runs: []board.HostileRun{{}}}},
			Summary: []board.ToolSummary{{Entrant: "pigeon/go"}, {Entrant: "syntaxir/go"}},
			Stops:   []board.Stop{{Entrant: "pigeon/go"}, {Entrant: "syntaxir/go"}},
			Cancel:  []board.Cancellation{{Entrant: "pigeon/go", LatencyNs: num}},
		},
		Latency: []board.Latency{{Entrant: "pigeon/go", MedianNs: num, P99Ns: num}},
		Sizes:   []board.Size{{Entrant: "pigeon/go", GeneratedSourceBytes: num, ProgramBytes: num, GzipBytes: num}},
	}
	withhold(b)
	none := board.Value{Marker: board.MarkerNotYetMeasured}
	rows := b.Leaderboard[0].Rows
	if rows[0].Entrant != "syntaxir/go" || rows[0].TimeNs.Value == nil || rows[1].Entrant != "pigeon/go" ||
		rows[1].TimeNs != none || rows[1].Allocs != none || rows[1].Unranked != board.UnrankedMarked {
		t.Errorf("leaderboard: %+v", rows)
	}
	if s := b.Scaling[0].Series; s[0].Marker != board.MarkerNotYetMeasured || s[0].Fits != nil || s[1].Fits == nil {
		t.Errorf("scaling: %+v", s)
	}
	h := b.Hostile
	if h.Cells[0].Marker != board.MarkerNotYetMeasured || h.Cells[0].Runs != nil || h.Cells[1].Runs == nil {
		t.Errorf("cells: %+v", h.Cells)
	}
	if len(h.Summary) != 1 || h.Summary[0].Entrant != "syntaxir/go" || len(h.Stops) != 1 || h.Stops[0].Entrant != "syntaxir/go" {
		t.Errorf("summary %+v, stops %+v", h.Summary, h.Stops)
	}
	if h.Cancel[0].LatencyNs != none || b.Latency[0].MedianNs != none || b.Latency[0].P99Ns != none ||
		b.Sizes[0].GeneratedSourceBytes != none || b.Sizes[0].ProgramBytes != none || b.Sizes[0].GzipBytes != none {
		t.Errorf("cancellation %+v, latency %+v, sizes %+v", h.Cancel, b.Latency, b.Sizes)
	}
}

// TestWithholdLastRanked checks that withholding a contest's only ranked row leaves it without a
// fastest: the variant that stays measured loses its comparison with the withheld row.
func TestWithholdLastRanked(t *testing.T) {
	v, rank := 1.0, 1
	num := board.Value{Value: &v, Kind: board.KindExact}
	b := &board.Board{
		Frameworks: []board.Framework{{ID: "syntaxir", Published: true}, {ID: "pigeon"}},
		Entrants:   []board.Entrant{{ID: "syntaxir/go/limits-off", Framework: "syntaxir"}, {ID: "pigeon/go", Framework: "pigeon"}},
		Leaderboard: []board.Contest{{Rows: []board.Row{
			{Entrant: "pigeon/go", TimeNs: num, Rank: &rank, VersusFastest: "fastest"},
			{Entrant: "syntaxir/go/limits-off", TimeNs: num, Unranked: board.UnrankedVariant, VersusFastest: "1.06× the fastest's time"},
		}}},
	}
	withhold(b)
	rows := b.Leaderboard[0].Rows
	if rows[0].Entrant != "syntaxir/go/limits-off" || rows[0].VersusFastest != "" || rows[1].Rank != nil || rows[1].VersusFastest != "" {
		t.Errorf("leaderboard: %+v", rows)
	}
}

// TestWithholdKeepsRanked checks that a contest that keeps a ranked row keeps its comparisons.
func TestWithholdKeepsRanked(t *testing.T) {
	v, rank := 1.0, 1
	num := board.Value{Value: &v, Kind: board.KindExact}
	b := &board.Board{
		Frameworks: []board.Framework{{ID: "syntaxir", Published: true}, {ID: "pigeon"}},
		Entrants: []board.Entrant{{ID: "syntaxir/go", Framework: "syntaxir"}, {ID: "syntaxir/go/limits-off", Framework: "syntaxir"},
			{ID: "pigeon/go", Framework: "pigeon"}},
		Leaderboard: []board.Contest{{Rows: []board.Row{
			{Entrant: "syntaxir/go", TimeNs: num, Rank: &rank, VersusFastest: "fastest"},
			{Entrant: "syntaxir/go/limits-off", TimeNs: num, Unranked: board.UnrankedVariant, VersusFastest: "1.06× the fastest's time"},
			{Entrant: "pigeon/go", TimeNs: num, Unranked: board.UnrankedUnchecked},
		}}},
	}
	withhold(b)
	rows := b.Leaderboard[0].Rows
	if rows[0].VersusFastest != "fastest" || rows[1].VersusFastest != "1.06× the fastest's time" {
		t.Errorf("leaderboard: %+v", rows)
	}
}
