package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// procsSuffix is the GOMAXPROCS suffix of a benchmark name.
var procsSuffix = regexp.MustCompile(`-\d+$`)

// savedLabel maps a benchmark name of an earlier revision, which a base arm built from it prints, to
// its current name: the unchanged arithmetic workload under its current construct name, and the
// compiled-grammar extension under its current name (the sub-benchmark name is the extension, now
// "sxirc").
func savedLabel(name string) string {
	name = strings.ReplaceAll(name, "/Arith_Pratt/", "/Arith_OperatorsRule/")
	return strings.ReplaceAll(name, "/pegoc/", "/sxirc/") // keep-old-name: earlier revisions print the old name
}

func rangeOf(lo, hi string) string {
	if lo == hi {
		return lo
	}
	return lo + "–" + hi
}

// fmtSig formats x with n significant digits, without an exponent.
func fmtSig(x float64, n int) string {
	if x == 0 {
		return "0"
	}
	d := n - 1 - int(math.Floor(math.Log10(math.Abs(x))))
	if d < 0 {
		p := math.Pow(10, float64(-d))
		return strconv.FormatFloat(math.Round(x/p)*p, 'f', 0, 64)
	}
	return strconv.FormatFloat(x, 'f', d, 64)
}

// fmtTime formats nanoseconds with three significant digits: "14.3 ms", "730 µs".
func fmtTime(ns float64) string {
	switch {
	case ns >= 1e9:
		return fmtSig(ns/1e9, 3) + " s"
	case ns >= 1e6:
		return fmtSig(ns/1e6, 3) + " ms"
	case ns >= 1e3:
		return fmtSig(ns/1e3, 3) + " µs"
	}
	return fmtSig(ns, 3) + " ns"
}

// fmtFactor formats a ratio: two decimals.
func fmtFactor(x float64) string { return strconv.FormatFloat(x, 'f', 2, 64) }
