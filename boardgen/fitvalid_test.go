package boardgen

import (
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// minimalBoard is the smallest valid board: SyntaxIR alone on JSON, with the given scaling fits.
func minimalBoard(fits ...board.Fit) *board.Board {
	sha := strings.Repeat("0", 40)
	return &board.Board{
		Schema: board.SchemaVersion,
		Run: board.Run{SyntaxIR: board.Commit{Repository: "https://github.com/syntaxir/syntaxir", Commit: sha},
			Harness: board.Commit{Repository: "https://github.com/syntaxir/bench", Commit: sha}},
		Frameworks: []board.Framework{{ID: "syntaxir", Name: "SyntaxIR", Published: true}},
		Entrants:   []board.Entrant{{ID: "syntaxir/go/generated", Framework: "syntaxir", OutputClass: board.ClassTypedValues, Headline: true}},
		Grammars:   []board.Grammar{{ID: "json"}},
		Coverage:   []board.Coverage{{Grammar: "json", Framework: "syntaxir", State: board.CoverageEquivalent}},
		Scaling:    []board.ScalingCard{{Grammar: "json", Series: []board.ScalingSeries{{Entrant: "syntaxir/go/generated", Fits: fits}}}},
		Hostile:    board.Hostile{Caps: board.Caps{WallNs: 1, MemoryBytes: 4 << 30, InputBytes: 1}},
		Method:     Method(true),
	}
}

// TestFitsOfNonIncreasingLaddersValidate fits ladders whose cost does not grow, or grows once, and
// checks that each fit is undetermined, without a slope, and that a board carrying it validates.
func TestFitsOfNonIncreasingLaddersValidate(t *testing.T) {
	exact := func(xs ...float64) []point {
		var ps []point
		for i, x := range xs {
			ps = append(ps, point{n: 1024 << i, v: board.Value{Value: &x, Kind: board.KindExact}})
		}
		return ps
	}
	for name, ps := range map[string][]point{
		"flat":                    exact(10, 10, 10),
		"falling":                 exact(10, 9),
		"one positive increment":  exact(10, 9, 12),
		"one positive, then flat": exact(10, 12, 12),
	} {
		t.Run(name, func(t *testing.T) {
			f := fit(board.MeasurePeakMemory, ps)
			if f.Verdict != "undetermined" || f.Slope != nil || !f.SlopeNoisy {
				t.Fatalf("fit = verdict %s, slope %v, noisy %v; want undetermined, no slope, noisy", f.Verdict, f.Slope, f.SlopeNoisy)
			}
			if err := minimalBoard(f).Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
		})
	}
}
