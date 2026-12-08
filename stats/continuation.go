package stats

import (
	"fmt"
	"math"
	"time"
)

// Continuation is a rule that decides, after each round, whether a timed value needs another
// round. It is fixed before a run and recorded in its provenance with the rounds each value took.
type Continuation struct {
	// MinRounds and MaxRounds bound the rounds of every value.
	MinRounds, MaxRounds int
	// MaxWidth is the widest interval of the median, as a fraction of the median, that ends the
	// rounds.
	MaxWidth float64
	// FutileWidth, when above 0, ends the rounds of a value at MinRounds when its interval there is
	// wider than this fraction of its median: an interval that wide does not narrow to MaxWidth
	// within MaxRounds, and the value is shown as measured, with its interval, as at MaxRounds.
	FutileWidth float64
	// AALimit is the A/A limit: a value whose ratio median(control)/median(head) is further from
	// 1 needs more rounds.
	AALimit float64
	// AASample is the share of the unranked values of a stratum that run the A/A control arm, by
	// Controlled; a ranked value always does. 0 and 1 both mean every value.
	AASample float64
}

// BoardContinuation is the continuation rule of the performance board: at least 6 interleaved
// rounds, and more, up to 20, while the interval is wider than 1% of the median, the A/A ratio is
// more than 1.5% from 1, or, in a ranked contest, the interval overlaps a neighbour's that the A/A
// rule does not already tie; a value whose interval at 6 rounds is wider than 3% stops there. Every
// ranked value and a quarter of the unranked values of each stratum run the A/A control arm.
var BoardContinuation = Continuation{MinRounds: 6, MaxRounds: 20, MaxWidth: 0.01, FutileWidth: 0.03, AALimit: 0.015, AASample: 0.25}

// BoardHostile is the rule of the board's hostile part: every timed rung takes exactly 6
// interleaved rounds, and a quarter of each entrant's rungs run the A/A control arm. A hostile
// rung's time is shown, never ranked, and its verdicts rest on compute units, so its rounds do not
// go on to narrow the interval.
var BoardHostile = Continuation{MinRounds: 6, MaxRounds: 6, MaxWidth: 0.01, AALimit: 0.015, AASample: 0.25}

// BoardSingleAbove is the performance board's limit of a timed rung: a rung of a size ladder whose
// sweep parse took longer is shown as that single run and never measured in rounds.
const BoardSingleAbove = time.Second

// BoardSingleBelow is the performance board's floor of a timed hostile rung: a rung whose sweep
// parse took less is shown as that single run. One parse that short in a fresh process varies by
// several percent from run to run, and most of such a run's wall time is the process's start, so
// its rounds would cost much and say little more than the single run does.
const BoardSingleBelow = 50 * time.Millisecond

// String is the rule as the provenance records it.
func (c Continuation) String() string {
	s := fmt.Sprintf("continuation: rounds %d to %d; continue while interval > %g of median, |A/A - 1| > %g, or an untied overlap with a ranked neighbour",
		c.MinRounds, c.MaxRounds, c.MaxWidth, c.AALimit)
	if c.FutileWidth > 0 {
		s += fmt.Sprintf("; stop at round %d when interval > %g of median", c.MinRounds, c.FutileWidth)
	}
	if c.sample() < 1 {
		s += fmt.Sprintf("; A/A control on every ranked value and %g of the unranked values of each stratum", c.sample())
	}
	return s
}

// Reasons why a value needs another round.
const (
	ReasonFewRounds = "fewer than the minimum rounds"
	ReasonWide      = "interval wider than the limit"
	ReasonAA        = "A/A ratio beyond the limit"
	ReasonOverlap   = "interval overlaps a ranked neighbour's without a tie"
)

// Reasons why a value takes no more rounds.
const (
	StopSettled = "settled"
	StopFutile  = "interval wider than the futility limit at the minimum rounds"
	StopMaximum = "maximum reached"
)

// Step is the rule's decision after a round: whether the value takes another, and why. Why is one
// of the Reason constants when More is set; otherwise StopSettled, StopFutile, or StopMaximum
// followed by "; " and the reason that still held.
type Step struct {
	More bool
	Why  string
}

// Next decides whether a value needs another round after the rounds so far, which gave head and
// control, one sample each per round (control is empty for a value without the control arm).
// overlap is set by the caller for a value of a ranked contest whose interval overlaps a
// neighbour's where the A/A rule does not tie the two. At MaxRounds the value stops whatever holds:
// it is then shown as measured.
func (c Continuation) Next(head, control []float64, overlap bool) Step {
	n := len(head)
	why := c.reason(head, control, overlap)
	switch {
	case why == "":
		return Step{Why: StopSettled}
	case n >= c.MaxRounds:
		return Step{Why: StopMaximum + "; " + why}
	case n == c.MinRounds && c.FutileWidth > 0 && why == ReasonWide && c.width(head) > c.FutileWidth:
		return Step{Why: StopFutile}
	}
	return Step{More: true, Why: why}
}

// reason returns the first condition that calls for another round, or "" when none holds.
func (c Continuation) reason(head, control []float64, overlap bool) string {
	if len(head) < c.MinRounds {
		return ReasonFewRounds
	}
	m := Median(head)
	if c.width(head) > c.MaxWidth {
		return ReasonWide
	}
	if len(control) > 0 && math.Abs(Median(control)/m-1) > c.AALimit {
		return ReasonAA
	}
	if overlap {
		return ReasonOverlap
	}
	return ""
}

// width returns the width of the interval of the median as a fraction of it, +Inf without one.
func (c Continuation) width(head []float64) float64 {
	m := Median(head)
	lo, hi, ok := MedianCI(head, Confidence)
	if !ok || m <= 0 {
		return math.Inf(1)
	}
	return (hi - lo) / m
}

func (c Continuation) sample() float64 {
	if c.AASample <= 0 || c.AASample > 1 {
		return 1
	}
	return c.AASample
}

// Controlled reports whether a value runs the A/A control arm: a ranked value always; an unranked
// one when it is among the share AASample of its stratum, taken by its index k in a fixed order of
// the stratum's unranked values. The values taken are spread evenly over that order, the first
// always among them, so a stratum of n values has ceil(n·AASample) with the control.
func (c Continuation) Controlled(ranked bool, k int) bool {
	if ranked {
		return true
	}
	s := c.sample()
	return math.Ceil(float64(k)*s) < math.Ceil(float64(k+1)*s)
}

// Overlap reports whether the 95% intervals of the medians of a and b overlap.
func Overlap(a, b []float64) bool {
	alo, ahi, aok := MedianCI(a, Confidence)
	blo, bhi, bok := MedianCI(b, Confidence)
	if !aok || !bok {
		return true
	}
	return alo <= bhi && blo <= ahi
}
