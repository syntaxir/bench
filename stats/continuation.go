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
	// AALimit is the A/A limit: a value whose ratio median(control)/median(head) is further from
	// 1 needs more rounds.
	AALimit float64
}

// BoardContinuation is the continuation rule of the performance board: at least 6 interleaved
// rounds with the A/A control arm, and more, up to 20, while the interval is wider than 1% of the
// median, the A/A ratio is more than 1.5% from 1, or, in a ranked contest, the interval overlaps a
// neighbour's that the A/A rule does not already tie.
var BoardContinuation = Continuation{MinRounds: 6, MaxRounds: 20, MaxWidth: 0.01, AALimit: 0.015}

// BoardSingleAbove is the performance board's limit of a timed rung: a rung of a size ladder whose
// sweep parse took longer is shown as that single run and never measured in rounds.
const BoardSingleAbove = time.Second

// String is the rule as the provenance records it.
func (c Continuation) String() string {
	return fmt.Sprintf("continuation: rounds %d to %d; continue while interval > %g of median, |A/A - 1| > %g, or an untied overlap with a ranked neighbour",
		c.MinRounds, c.MaxRounds, c.MaxWidth, c.AALimit)
}

// Reasons why a value needs another round.
const (
	ReasonFewRounds = "fewer than the minimum rounds"
	ReasonWide      = "interval wider than the limit"
	ReasonAA        = "A/A ratio beyond the limit"
	ReasonOverlap   = "interval overlaps a ranked neighbour's without a tie"
)

// Next reports whether a value needs another round after the rounds so far, which gave head and
// control, one sample each per round, and why. overlap is set by the caller for a value of a ranked
// contest whose interval overlaps a neighbour's where the A/A rule does not tie the two. At
// MaxRounds it reports false whatever holds: the value is then shown as measured.
func (c Continuation) Next(head, control []float64, overlap bool) (bool, string) {
	n := len(head)
	if n >= c.MaxRounds {
		return false, ""
	}
	if n < c.MinRounds {
		return true, ReasonFewRounds
	}
	m := Median(head)
	lo, hi, ok := MedianCI(head, Confidence)
	if !ok || m <= 0 || (hi-lo)/m > c.MaxWidth {
		return true, ReasonWide
	}
	if len(control) > 0 && math.Abs(Median(control)/m-1) > c.AALimit {
		return true, ReasonAA
	}
	if overlap {
		return true, ReasonOverlap
	}
	return false, ""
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
