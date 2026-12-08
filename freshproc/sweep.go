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
	// Done holds the runs that a resumed part already ran, by RunKey: they are not run again nor
	// emitted, and the part goes on from them.
	Done map[string]Run
	// Check, when set, is called before every timed and cancellation run that is not in Done, and
	// its error stops the part: the lock or the measurement window lost, bad power, drifted pins.
	Check func() error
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

// RunKey identifies a run within a part: its case, entrant and input, and for a timed or a
// cancellation run its arm, round and cancellation time. A resumed part skips the runs whose keys
// it already holds (Sweep.Done).
func RunKey(r Run) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%d\x00%d", r.Case, r.Entrant, r.InputBytes, r.Arm, r.Round, r.CancelAfterNs)
}

// done returns the run of the key that the part already holds (Done), if any.
func (s Sweep) done(key Run) (Run, bool) {
	r, ok := s.Done[RunKey(key)]
	return r, ok
}

// Run sweeps the cases with the entrants. The ladder of a case runs from 1 KB in doublings up to
// the input cap; an entrant's ladder ends at its first runaway or crash, since a larger input of
// the same shape only takes it further past the cap, and at its first unexpected end, past which
// the board shows no rung. A run that Done holds is not run again.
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
			written := false
			for _, e := range active {
				if stopped[e.ID] {
					continue
				}
				r, ok := s.done(Run{Case: c.ID, Entrant: e.ID, InputBytes: len(in)})
				if !ok {
					if !written {
						if err := s.writeInput(c, path, in); err != nil {
							return err
						}
						written = true
					}
					var err error
					if r, err = RunOnce(s.Runner, s.Caps, c, e, grammarPath, path, in); err != nil {
						return err
					}
					if r.Outcome == Completes && !e.TS {
						if r.Count, err = s.count(c, e, grammarPath, path, in, r.End); err != nil {
							return err
						}
					}
					if err := s.Emit(r); err != nil {
						return err
					}
				}
				if r.Outcome == Runaway || r.Outcome == Crash || r.Outcome == UnexpectedEnd {
					stopped[e.ID] = true
				}
			}
		}
	}
	return nil
}

// count counts the allocations of a completed run of a Go entrant (RunCount), which must end as
// the sweep's run did (end). A deterministic tenth of the rungs (Sampled) count twice. When one of
// the two ran a collection and the other did not, the rung is near the memory cap, where the
// collector runs in one process and not in another: the count kept is marked Unclean with both
// described, and the board shows no allocations from it. A fault of the measurement, a run that
// ended otherwise than the sweep's or two clean counts that do not agree (CountsAgree), is tried
// once more, and when it persists the count is kept with Unclean and Fault set. Either way the
// sweep goes on. The count kept is the first of its try.
func (s Sweep) count(c Case, e Entrant, grammarPath, path string, in []byte, end string) (*Count, error) {
	var r *Count
	for try := 0; try < 2; try++ {
		var fault bool
		var err error
		r, fault, err = s.countTry(c, e, grammarPath, path, in, end)
		if err != nil || !fault {
			return r, err
		}
	}
	r.Fault = true
	return r, nil
}

// countTry is one try of count: the count, and whether it is a fault.
func (s Sweep) countTry(c Case, e Entrant, grammarPath, path string, in []byte, end string) (*Count, bool, error) {
	r, err := s.countOnce(c, e, grammarPath, path, in, end)
	if err != nil || r.Unclean != "" || !Sampled(c.ID, e.ID, len(in)) {
		return r, r != nil && r.Unclean != "", err
	}
	again, err := s.countOnce(c, e, grammarPath, path, in, end)
	if err != nil {
		return nil, false, err
	}
	r.WallNs += again.WallNs
	both := fmt.Sprintf("%s, then %s", r.describe(), again.describe())
	switch {
	case again.Unclean != "":
		r.Unclean = "the second count: " + again.Unclean
		return r, true, nil
	case r.Outcome != again.Outcome:
		r.Unclean = "counts that ended otherwise: " + both
		return r, true, nil
	case r.Clean() != again.Clean():
		r.Unclean = "one count ran a collection: " + both
		return r, false, nil
	case r.Clean() && !CountsAgree(r.Bytes, r.Allocs, again.Bytes, again.Allocs):
		r.Unclean = "allocation counts that do not agree: " + both
		return r, true, nil
	}
	r.Repeated = r.Clean()
	return r, false, nil
}

// countOnce runs one count. A run that ended otherwise than the sweep's (end) leaves it Unclean.
func (s Sweep) countOnce(c Case, e Entrant, grammarPath, path string, in []byte, end string) (*Count, error) {
	r, err := RunCount(s.Runner, s.Caps, c, e, grammarPath, path, in)
	if err != nil {
		return nil, err
	}
	if r.Outcome != Runaway && r.Outcome != Crash && r.End != end {
		r.Count.Unclean = fmt.Sprintf("the count run ended %s, the sweep's run %s", r.End, end)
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
				if _, ok := s.done(Run{Case: c.ID, Entrant: e.ID, InputBytes: len(in), Arm: arm.name, Round: i + 1,
					CancelAfterNs: cc.After.Nanoseconds()}); ok {
					continue
				}
				if s.Check != nil {
					if err := s.Check(); err != nil {
						return err
					}
				}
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
