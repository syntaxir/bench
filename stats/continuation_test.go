package stats

import (
	"slices"
	"strings"
	"testing"
)

// tight returns n samples within ±0.1% of 100, and loose n samples spread ±5%.
func tight(n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = 100 + float64(i%3-1)*0.1
	}
	return s
}

func loose(n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = 100 + float64(i%5-2)*2.5
	}
	return s
}

func scaled(xs []float64, f float64) []float64 {
	s := make([]float64, len(xs))
	for i, x := range xs {
		s[i] = x * f
	}
	return s
}

// spread returns n samples spread ±f around 100 in turn: -f, 0, +f, -f, …
func spread(n int, f float64) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = 100 + float64(i%3-1)*100*f
	}
	return s
}

func TestBoardContinuation(t *testing.T) {
	c := BoardContinuation
	cases := []struct {
		name          string
		head, control []float64
		overlap       bool
		want          Step
	}{
		{"five rounds", tight(5), tight(5), false, Step{true, ReasonFewRounds}},
		{"six tight rounds", tight(6), tight(6), false, Step{false, StopSettled}},
		{"six loose rounds", loose(6), loose(6), false, Step{false, StopFutile}},
		{"six rounds 2% wide", spread(6, 0.01), spread(6, 0.01), false, Step{true, ReasonWide}},
		{"seven loose rounds", loose(7), loose(7), false, Step{true, ReasonWide}},
		{"A/A 2% off", tight(6), scaled(tight(6), 1.02), false, Step{true, ReasonAA}},
		{"A/A 1% off", tight(6), scaled(tight(6), 1.01), false, Step{false, StopSettled}},
		{"untied overlap", tight(6), tight(6), true, Step{true, ReasonOverlap}},
		{"twenty loose rounds", loose(20), loose(20), true, Step{false, StopMaximum + "; " + ReasonWide}},
		{"twenty tight rounds", tight(20), tight(20), false, Step{false, StopSettled}},
		{"no control", tight(8), nil, false, Step{false, StopSettled}},
		{"no control, wide", spread(8, 0.01), nil, false, Step{true, ReasonWide}},
	}
	for _, tc := range cases {
		if got := c.Next(tc.head, tc.control, tc.overlap); got != tc.want {
			t.Errorf("%s: Next = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if s := c.String(); !strings.Contains(s, "6 to 20") || !strings.Contains(s, "0.01") || !strings.Contains(s, "0.015") ||
		!strings.Contains(s, "stop at round 6 when interval > 0.03") || !strings.Contains(s, "0.25 of the unranked") {
		t.Errorf("String() = %q", s)
	}
	plain := Continuation{MinRounds: 6, MaxRounds: 20, MaxWidth: 0.01, AALimit: 0.015}
	if got := plain.Next(loose(6), loose(6), false); got != (Step{true, ReasonWide}) {
		t.Errorf("a rule without a futility limit: Next = %+v", got)
	}
	if s := plain.String(); strings.Contains(s, "stop at") || strings.Contains(s, "unranked") {
		t.Errorf("a rule without futility or sampling states them: %q", s)
	}
}

func TestControlled(t *testing.T) {
	c := BoardContinuation
	var taken []int
	for k := range 10 {
		if !c.Controlled(true, k) {
			t.Errorf("ranked value %d without the control", k)
		}
		if c.Controlled(false, k) {
			taken = append(taken, k)
		}
	}
	if want := []int{0, 4, 8}; !slices.Equal(taken, want) {
		t.Errorf("unranked values with the control %v, want %v", taken, want)
	}
	for _, all := range []Continuation{{}, {AASample: 1}} {
		for k := range 5 {
			if !all.Controlled(false, k) {
				t.Errorf("AASample %g: value %d without the control", all.AASample, k)
			}
		}
	}
}

func TestOverlap(t *testing.T) {
	if !Overlap(tight(6), tight(6)) {
		t.Error("equal samples do not overlap")
	}
	if Overlap(tight(6), scaled(tight(6), 1.1)) {
		t.Error("samples 10% apart overlap")
	}
	if !Overlap(tight(5), scaled(tight(6), 2)) {
		t.Error("a sample too small for an interval counts as overlapping")
	}
}
