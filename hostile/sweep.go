package hostile

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Sweep is the outcome sweep of the hostile part: one run per rung of each case's ladder for each
// entrant that parses the case's grammar.
type Sweep struct {
	Runner Runner
	// Root is the SyntaxIR checkout and Harness the harness, whose grammars the cases name.
	Root, Harness string
	Caps          Caps
	// Dir holds the input of the current rung.
	Dir string
	// Emit receives every run as it ends.
	Emit func(Run) error
}

// Run sweeps the cases with the entrants. The ladder of a case runs from 1 KB in doublings up to
// the input cap; an entrant's ladder ends at its first runaway or crash, since a larger input of
// the same shape only takes it further past the cap.
func (s Sweep) Run(cases []Case, entrants []Entrant) error {
	for _, c := range cases {
		g, ok := Grammars[c.Grammar]
		if !ok {
			return fmt.Errorf("%s: unknown grammar %q", c.ID, c.Grammar)
		}
		grammarPath := g.Path(s.Root, s.Harness)
		var active []Entrant
		for _, e := range entrants {
			if e.Runs(c) {
				active = append(active, e)
			}
		}
		stopped := map[string]bool{}
		for _, size := range Ladder(s.Caps.InputBytes) {
			if len(stopped) == len(active) {
				break
			}
			in := c.Make(size)
			path := filepath.Join(s.Dir, "input")
			if err := os.WriteFile(path, in, 0o644); err != nil {
				return err
			}
			for _, e := range active {
				if stopped[e.ID] {
					continue
				}
				r, err := RunOnce(s.Runner, s.Caps, c, e, grammarPath, path, in)
				if err != nil {
					return err
				}
				if r.Outcome == Runaway || r.Outcome == Crash {
					stopped[e.ID] = true
				}
				if err := s.Emit(r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Cancellation is the cancellation part of the hostile page: runs of their own on one long parse,
// each canceled a fixed time after the parse starts.
type Cancellation struct {
	// Case and InputBytes are the parse: one that runs well past After on every entrant.
	Case       string
	InputBytes int
	After      time.Duration
	// Runs is the number of runs per entrant.
	Runs int
}

// DefaultCancellation cancels a Go selector chain of 1 MB, which takes some hundreds of
// milliseconds on every SyntaxIR backend, 100 ms after it starts, 20 times per entrant.
var DefaultCancellation = Cancellation{Case: "go-selector-chain", InputBytes: 1 << 20, After: 100 * time.Millisecond, Runs: 20}

// Cancel runs the cancellation runs of every entrant that takes a context; the others have no
// cancellation runs, and the board marks them not honoured.
func (s Sweep) Cancel(cc Cancellation, entrants []Entrant) error {
	c, ok := CaseByID(cc.Case)
	if !ok {
		return fmt.Errorf("unknown case %q", cc.Case)
	}
	in := c.Make(cc.InputBytes)
	path := filepath.Join(s.Dir, "input")
	if err := os.WriteFile(path, in, 0o644); err != nil {
		return err
	}
	grammarPath := Grammars[c.Grammar].Path(s.Root, s.Harness)
	for i := range cc.Runs {
		for k := range entrants {
			// Rotate the order every round, so that drift of the machine falls on every entrant
			// alike.
			e := entrants[(i+k)%len(entrants)]
			if e.NoContext || !e.Runs(c) {
				continue
			}
			r, err := RunCancel(s.Runner, s.Caps, c, e, grammarPath, path, in, cc.After)
			if err != nil {
				return err
			}
			if err := s.Emit(r); err != nil {
				return err
			}
		}
	}
	return nil
}
