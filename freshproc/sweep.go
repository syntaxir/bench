package freshproc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Sweep is an outcome sweep: one run per rung of each case's ladder for each entrant that runs the
// case.
type Sweep struct {
	Runner Runner
	// Root is the SyntaxIR checkout and Harness the harness, whose grammars the cases name.
	Root, Harness string
	Caps          Caps
	// Dir holds the input of the current rung.
	Dir string
	// Emit receives every run as it ends.
	Emit func(Run) error
	// RecordInput, when set, receives the InputLine of every input as it is written, before the
	// runs that parse it, so that a reader can check the bytes that a rung measured.
	RecordInput func(line string) error
}

// InputLine returns how a part's header records an input of a case: "CASE BYTES sha256:HEX", the
// form of the timed parts' input lines.
func InputLine(caseID string, data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%s %d sha256:%s", caseID, len(data), hex.EncodeToString(sum[:]))
}

// writeInput writes the input of a case to path and records its line.
func (s Sweep) writeInput(c Case, path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	if s.RecordInput == nil {
		return nil
	}
	return s.RecordInput(InputLine(c.ID, data))
}

// Run sweeps the cases with the entrants. The ladder of a case runs from 1 KB in doublings up to
// the input cap; an entrant's ladder ends at its first runaway or crash, since a larger input of
// the same shape only takes it further past the cap, and at its first unexpected end, past which
// the board shows no rung.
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
			if err := s.writeInput(c, path, in); err != nil {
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
				if r.Outcome == Completes && !e.TS {
					if r.Count, err = s.count(c, e, grammarPath, path, in, r.End); err != nil {
						return err
					}
				}
				if r.Outcome == Runaway || r.Outcome == Crash || r.Outcome == UnexpectedEnd {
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

// count counts the allocations of a completed run of a Go entrant (RunCount), which must end as
// the sweep's run did (end). A deterministic tenth of the rungs (Sampled) count twice, and two
// counts that do not agree refuse the sweep: one clean and the other not (Clean), or both clean
// with counts apart (CountsAgree). The count kept is the first.
func (s Sweep) count(c Case, e Entrant, grammarPath, path string, in []byte, end string) (*Count, error) {
	r, err := s.countOnce(c, e, grammarPath, path, in, end)
	if err != nil || !Sampled(c.ID, e.ID, len(in)) {
		return r, err
	}
	again, err := s.countOnce(c, e, grammarPath, path, in, end)
	if err != nil {
		return nil, err
	}
	if r.Clean() != again.Clean() {
		return nil, fmt.Errorf("%s %s %d: allocation counts that do not agree: %s, then %s",
			c.ID, e.ID, len(in), r.describe(), again.describe())
	}
	if r.Clean() && !CountsAgree(r.Bytes, r.Allocs, again.Bytes, again.Allocs) {
		return nil, fmt.Errorf("%s %s %d: allocation counts that do not agree: %d B in %d allocations, then %d B in %d",
			c.ID, e.ID, len(in), r.Bytes, r.Allocs, again.Bytes, again.Allocs)
	}
	r.Repeated = r.Clean()
	r.WallNs += again.WallNs
	return r, nil
}

func (s Sweep) countOnce(c Case, e Entrant, grammarPath, path string, in []byte, end string) (*Count, error) {
	r, err := RunCount(s.Runner, s.Caps, c, e, grammarPath, path, in)
	if err != nil {
		return nil, err
	}
	if r.Outcome != Runaway && r.Outcome != Crash && r.End != end {
		return nil, fmt.Errorf("%s %s %d: the count run ended %s, the sweep's run %s", c.ID, e.ID, len(in), r.End, end)
	}
	return r.Count, nil
}

// Sampled reports whether the sweep counts the allocations of a rung twice: for a deterministic
// tenth of the rungs, by a hash of the case, the entrant and the input's length (InSample).
func Sampled(caseID, entrant string, inputBytes int) bool {
	return InSample(fmt.Sprintf("%s\x00%s\x00%d", caseID, entrant, inputBytes))
}

// InSample reports whether a key is in the deterministic tenth of keys whose counts are checked
// twice: by the first four bytes of its SHA-256.
func InSample(key string) bool {
	sum := sha256.Sum256([]byte(key))
	return binary.BigEndian.Uint32(sum[:4])%10 == 0
}

// Cancellation is a set of cancellation runs: runs of their own on one long parse, each canceled a
// fixed time after the parse starts.
type Cancellation struct {
	// Case and InputBytes are the parse: one that runs well past After on every entrant.
	Case       Case
	InputBytes int
	After      time.Duration
	// Runs is the number of rounds: runs per entrant in each arm.
	Runs int
}

// Cancel runs the cancellation runs of every entrant that takes a context, in Runs rounds of the
// timed method: each round runs every entrant once in the head arm and once in the control arm,
// a byte-identical copy of the runners, the entrants and the arms in an order that rotates every
// round. The others have no cancellation runs, and the board marks them not honoured.
func (s Sweep) Cancel(control Runner, cc Cancellation, entrants []Entrant) error {
	c := cc.Case
	if _, ok := Grammars[c.Grammar]; !ok {
		return fmt.Errorf("%s: unknown grammar %q", c.ID, c.Grammar)
	}
	in := c.Make(cc.InputBytes)
	path := filepath.Join(s.Dir, "input")
	if err := s.writeInput(c, path, in); err != nil {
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
			arms := []struct {
				name string
				rn   Runner
			}{{ArmHead, s.Runner}, {ArmControl, control}}
			for a := range arms {
				arm := arms[(i+k+a)%2]
				r, err := RunCancel(arm.rn, s.Caps, c, e, grammarPath, path, in, cc.After)
				if err != nil {
					return err
				}
				r.Arm, r.Round = arm.name, i+1
				if err := s.Emit(r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
