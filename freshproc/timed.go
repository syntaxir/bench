package freshproc

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/syntaxir/bench/stats"
)

// TimedLimit is the longest parse in the sweep of a rung that the timed part measures: the rungs
// above it, and the runs that ended at a stop or a cap, stay single runs. It is the board's limit.
const TimedLimit = stats.BoardSingleAbove

// Arms of the timed part.
const (
	ArmHead    = "head"
	ArmControl = "control"
)

// Control returns the control arm of a runner: a byte-identical copy of its Go runner and of its
// TypeScript parsers in work, so that the differences between the arms are the noise of the
// machine.
func Control(rn Runner, work string) (Runner, error) {
	c := rn
	c.Bin = filepath.Join(work, "parserun-control.bin")
	data, err := os.ReadFile(rn.Bin)
	if err != nil {
		return c, err
	}
	if err := os.WriteFile(c.Bin, data, 0o755); err != nil {
		return c, err
	}
	c.TSDir = filepath.Join(work, "ts-control")
	if err := os.RemoveAll(c.TSDir); err != nil {
		return c, err
	}
	return c, copyTree(rn.TSDir, c.TSDir)
}

// Unit is one rung of one case on one entrant that the timed part measures.
type Unit struct {
	Case       Case
	Entrant    Entrant
	InputBytes int
}

// TimedUnits returns the units of the timed part from the runs of a sweep of the cases: every rung
// that completed with a parse of at most TimedLimit, in the order of the sweep. A rung that ended
// otherwise, an unexpected end included, stays the sweep's single run.
func TimedUnits(runs []Run, cases []Case) ([]Unit, error) {
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	var units []Unit
	for _, r := range runs {
		if r.Outcome != Completes || r.ParseNs > TimedLimit.Nanoseconds() || r.Arm != "" || r.CancelAfterNs != 0 {
			continue
		}
		c, ok := byID[r.Case]
		if !ok {
			return nil, fmt.Errorf("the sweep names an unknown case %q", r.Case)
		}
		e, ok := EntrantByID(r.Entrant)
		if !ok {
			return nil, fmt.Errorf("the sweep names an unknown entrant %q", r.Entrant)
		}
		units = append(units, Unit{Case: c, Entrant: e, InputBytes: r.InputBytes})
	}
	return units, nil
}

// Timed measures the units by the timed method: rounds in which every unit still measured runs
// once in the head arm and once in the control arm, the units and the arms in an order that
// rotates every round, until the continuation rule ends each unit's rounds. The time of a run is
// that of its one parse in a fresh process, or with warm above 0, the mean of the parse repeated
// warm for that long after the first. A run that does not complete, which the sweep did, fails the
// part: a stop, a cap, a crash, or an end that its input does not call for.
func (s Sweep) Timed(control Runner, rule stats.Continuation, units []Unit, warm time.Duration) error {
	type state struct {
		head, control []float64
		done          bool
	}
	st := make([]state, len(units))
	inputs := filepath.Join(s.Dir, "timed")
	if err := os.MkdirAll(inputs, 0o755); err != nil {
		return err
	}
	// Each unit's input is written once, by its index, and read by every round.
	for i, u := range units {
		if err := s.writeInput(u.Case, filepath.Join(inputs, fmt.Sprint(i)), u.Case.Make(u.InputBytes)); err != nil {
			return err
		}
	}
	arms := []struct {
		name string
		rn   Runner
	}{{ArmHead, s.Runner}, {ArmControl, control}}
	for round := 1; round <= rule.MaxRounds; round++ {
		active := 0
		for k := range units {
			i := (round + k) % len(units)
			if st[i].done {
				continue
			}
			active++
			u := units[i]
			path := filepath.Join(inputs, fmt.Sprint(i))
			in, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			grammarPath := Grammars[u.Case.Grammar].Path(s.Root, s.Harness)
			for a := range arms {
				arm := arms[(round+i+a)%2]
				var r Run
				if warm > 0 {
					r, err = RunWarm(arm.rn, s.Caps, u.Case, u.Entrant, grammarPath, path, in, warm)
				} else {
					r, err = RunOnce(arm.rn, s.Caps, u.Case, u.Entrant, grammarPath, path, in)
				}
				if err != nil {
					return err
				}
				r.Arm, r.Round = arm.name, round
				if r.Outcome != Completes {
					return fmt.Errorf("%s on %s at %d bytes, %s arm, round %d: %s (%s), which completed in the sweep",
						u.Entrant.ID, u.Case.ID, u.InputBytes, arm.name, round, r.Outcome, r.Message)
				}
				if arm.name == ArmHead {
					st[i].head = append(st[i].head, float64(r.ParseNs))
				} else {
					st[i].control = append(st[i].control, float64(r.ParseNs))
				}
				if err := s.Emit(r); err != nil {
					return err
				}
			}
		}
		if active == 0 {
			break
		}
		for i := range st {
			if !st[i].done {
				more, _ := rule.Next(st[i].head, st[i].control, false)
				st[i].done = !more
			}
		}
	}
	return nil
}
