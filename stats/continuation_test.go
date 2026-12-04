package stats

import (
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

func TestBoardContinuation(t *testing.T) {
	c := BoardContinuation
	cases := []struct {
		name          string
		head, control []float64
		overlap       bool
		want          bool
		reason        string
	}{
		{"five rounds", tight(5), tight(5), false, true, ReasonFewRounds},
		{"six tight rounds", tight(6), tight(6), false, false, ""},
		{"six loose rounds", loose(6), loose(6), false, true, ReasonWide},
		{"A/A 2% off", tight(6), scaled(tight(6), 1.02), false, true, ReasonAA},
		{"A/A 1% off", tight(6), scaled(tight(6), 1.01), false, false, ""},
		{"untied overlap", tight(6), tight(6), true, true, ReasonOverlap},
		{"twenty loose rounds", loose(20), loose(20), true, false, ""},
		{"no control", tight(8), nil, false, false, ""},
	}
	for _, tc := range cases {
		got, reason := c.Next(tc.head, tc.control, tc.overlap)
		if got != tc.want || reason != tc.reason {
			t.Errorf("%s: Next = %v %q, want %v %q", tc.name, got, reason, tc.want, tc.reason)
		}
	}
	if s := c.String(); !strings.Contains(s, "6 to 20") || !strings.Contains(s, "0.01") || !strings.Contains(s, "0.015") {
		t.Errorf("String() = %q", s)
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
