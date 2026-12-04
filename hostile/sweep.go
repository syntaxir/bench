package hostile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Sweep is the outcome sweep of the hostile part: one run per rung of each case's ladder for each
// entrant that parses the case's grammar.
type Sweep struct {
	// Bin is the runner that Prepare built; Root the SyntaxIR checkout of the grammars.
	Bin, Root string
	Caps      Caps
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
		grammarFile, ok := Grammars[c.Grammar]
		if !ok {
			return fmt.Errorf("%s: unknown grammar %q", c.ID, c.Grammar)
		}
		grammarPath := filepath.Join(s.Root, filepath.FromSlash(grammarFile))
		var active []Entrant
		for _, e := range entrants {
			if e.Parses(c.Grammar) {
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
				r, err := RunOnce(s.Bin, s.Caps, c, e, grammarPath, path, len(in))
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
