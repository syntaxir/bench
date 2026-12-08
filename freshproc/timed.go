package freshproc

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// Why a rung of a sweep stays its sweep's single run instead of being timed (SingleReason).
const (
	// SingleEnded: the sweep run did not complete (an unexpected end, a stop, a runaway or a crash).
	SingleEnded = "ended"
	// SingleSlow: the sweep parse took longer than TimedLimit.
	SingleSlow = "slow"
	// SingleFast: the sweep parse took less than the corpus's floor.
	SingleFast = "fast"
	// SingleWarmPeak: the sweep's peak was above the peak limit of a warm run (WarmPeakLimit).
	SingleWarmPeak = "warm-peak"
)

// SingleReason returns why the timed part leaves the rung of a sweep run as that single run, or ""
// for a rung that it times: a rung that completed with a parse of at most TimedLimit and at least
// floor, and, with peakLimit above 0, a peak of at most peakLimit.
func SingleReason(r Run, floor time.Duration, peakLimit int64) string {
	switch {
	case r.Outcome != Completes:
		return SingleEnded
	case r.ParseNs > TimedLimit.Nanoseconds():
		return SingleSlow
	case r.ParseNs < floor.Nanoseconds():
		return SingleFast
	case peakLimit > 0 && r.PeakBytes > peakLimit:
		return SingleWarmPeak
	}
	return ""
}

// TimedUnits returns the units of the timed part from the runs of a sweep of the cases: every rung
// that SingleReason times, in the order of the sweep. Any other rung stays the sweep's single run.
func TimedUnits(runs []Run, cases []Case, floor time.Duration, peakLimit int64) ([]Unit, error) {
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	var units []Unit
	for _, r := range runs {
		if r.Arm != "" || r.CancelAfterNs != 0 || SingleReason(r, floor, peakLimit) != "" {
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

// CorpusUnits returns the units of a corpus's timed part from its sweep, for runs that repeat the
// parse warm for warm: TimedUnits with the corpus's floor and the warm peak limit of the caps.
func CorpusUnits(corpus Corpus, sweep []Run, caps Caps, warm time.Duration) ([]Unit, error) {
	return TimedUnits(sweep, corpus.Cases, corpus.SingleBelow, WarmPeakLimit(caps, warm))
}

// WarmPeakLimit returns the peakLimit of TimedUnits for timed runs that repeat the parse warm for
// warm: none for a single parse, which the sweep ran as it is, and half the memory cap for a warm
// run. A warm run holds the previous parse's garbage while the next parse builds its own, and the
// collector, at its default goal, lets the heap grow to about twice what it kept live at its last
// cycle, so a warm run can reach twice the peak of the sweep's single parse. In the first capture a
// rung of 2.4 GB in the sweep reached the 4 GB cap warm.
func WarmPeakLimit(caps Caps, warm time.Duration) int64 {
	if warm <= 0 {
		return 0
	}
	return caps.MemoryBytes / 2
}

// controlled returns which units run the A/A control arm under the rule: no unit is ranked, so the
// rule's share of each stratum, the units of one entrant, spread over the order of their cases and
// sizes.
func controlled(rule stats.Continuation, units []Unit) []bool {
	strata := map[string][]int{}
	for i, u := range units {
		strata[u.Entrant.ID] = append(strata[u.Entrant.ID], i)
	}
	out := make([]bool, len(units))
	for _, idx := range strata {
		slices.SortFunc(idx, func(a, b int) int {
			if c := strings.Compare(units[a].Case.ID, units[b].Case.ID); c != 0 {
				return c
			}
			return units[a].InputBytes - units[b].InputBytes
		})
		for k, i := range idx {
			out[i] = rule.Controlled(false, k)
		}
	}
	return out
}

// MaxFailures is the number of atoms in a row, timed runs or processes, that may fail even on
// their retry before a capture stops: failures of one case or rung are outcomes, but that many in
// a row point at the machine or the build, not at the cases.
const MaxFailures = 5

// Timed measures the units by the timed method: rounds in which every unit still measured runs
// once in the head arm and, if the rule gives it the A/A control (controlled), once in the control
// arm, the units and the arms in an order that rotates every round, until the continuation rule ends
// each unit's rounds. The time of a run is that of its one parse in a fresh process, or with warm
// above 0, the mean of the parse repeated warm for that long after the first.
//
// A run that does not complete, which the sweep's run did (a stop, a cap, a crash, or an end that
// its input does not call for), is run once more; when the retry does not complete either, it is
// emitted as the unit's last run, and the unit takes no more rounds: the board shows the rung as
// its sweep's single run, with that run's outcome as the reason. MaxFailures such units in a row
// stop the part; on resuming, DropTrailingFailures tries them again. The runs that Done holds are not run again: a resumed part replays them, so
// that its rounds go on as they would have.
func (s Sweep) Timed(control Runner, rule stats.Continuation, units []Unit, warm time.Duration) error {
	type state struct {
		head, control []float64
		withControl   bool
		done          bool
	}
	st := make([]state, len(units))
	for i, c := range controlled(rule, units) {
		st[i].withControl = c
	}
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
	failures := 0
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
			grammarPath := Grammars[u.Case.Grammar].Path(s.Root, s.Harness)
			for a := range arms {
				arm := arms[(round+i+a)%2]
				if arm.name == ArmControl && !st[i].withControl {
					continue
				}
				r, ok := s.done(Run{Case: u.Case.ID, Entrant: u.Entrant.ID, InputBytes: u.InputBytes, Arm: arm.name, Round: round})
				if !ok {
					// The lock, the window, the power and the pins are checked before each run.
					if s.Check != nil {
						if err := s.Check(); err != nil {
							return err
						}
					}
					in, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					for try := 0; try < 2 && (try == 0 || r.Outcome != Completes); try++ {
						if warm > 0 {
							r, err = RunWarm(arm.rn, s.Caps, u.Case, u.Entrant, grammarPath, path, in, warm)
						} else {
							r, err = RunOnce(arm.rn, s.Caps, u.Case, u.Entrant, grammarPath, path, in)
						}
						if err != nil {
							return err
						}
					}
					r.Arm, r.Round = arm.name, round
					if err := s.Emit(r); err != nil {
						return err
					}
				}
				if r.Outcome != Completes {
					st[i].done = true
					if failures++; failures >= MaxFailures {
						return fmt.Errorf("%d timed rungs in a row failed, the last %s on %s at %d bytes, %s arm, round %d: %s (%s)",
							failures, u.Entrant.ID, u.Case.ID, u.InputBytes, arm.name, round, r.Outcome, r.Message)
					}
					break
				}
				failures = 0
				if arm.name == ArmHead {
					st[i].head = append(st[i].head, float64(r.ParseNs))
				} else {
					st[i].control = append(st[i].control, float64(r.ParseNs))
				}
			}
		}
		if active == 0 {
			break
		}
		for i := range st {
			if !st[i].done {
				st[i].done = !rule.Next(st[i].head, st[i].control, false).More
			}
		}
	}
	return nil
}

// DropTrailingFailures returns the runs of a stopped timed part without the failed runs at its end
// (runs that did not complete, in the order they ran): a part that MaxFailures failures in a row
// stopped, or that stopped after some, tries them again when it resumes instead of replaying them.
func DropTrailingFailures(runs []Run) []Run {
	n := len(runs)
	for n > 0 && runs[n-1].Outcome != Completes {
		n--
	}
	return runs[:n]
}
