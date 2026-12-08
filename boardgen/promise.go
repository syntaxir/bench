package boardgen

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// PromiseExport is promise.json, the measured part of the promise section that SyntaxIR's
// TestExportPromise (bench/promise_export_test.go) writes: the complexity controls on every backend
// and the slope gate over random grammars.
type PromiseExport struct {
	Schema   int             `json:"schema"`
	Controls []PromiseSeries `json:"controls"`
	Random   PromiseRandom   `json:"randomGrammars"`
}

// PromiseSeries is one complexity control of the export.
type PromiseSeries struct {
	Name   string `json:"name"`
	Family string `json:"family"`
	// Class is the classifier's class (the String of complexity.ComplexityClass), Degree its
	// degree when polynomial.
	Class    string `json:"class"`
	Degree   int    `json:"degree"`
	Expected string `json:"expected"`
	Cap      uint64 `json:"cap"`
	// InputBytes are the lengths of the inputs of the sizes.
	InputBytes []int64          `json:"inputBytes"`
	Backends   []PromiseBackend `json:"backends"`
}

// PromiseBackend is a control's series on one backend.
type PromiseBackend struct {
	Backend  string    `json:"backend"`
	Sizes    []int     `json:"sizes"`
	Units    []uint64  `json:"units"`
	Capped   []bool    `json:"capped"`
	Slopes   []float64 `json:"slopes"`
	Measured string    `json:"measured"`
}

// PromiseRandom is the slope gate over random grammars.
type PromiseRandom struct {
	Seeds        int      `json:"seeds"`
	Generated    uint64   `json:"generated"`
	Linear       int      `json:"linear"`
	LinearPassed int      `json:"linearPassed"`
	Findings     []string `json:"findings"`
}

// PromiseSources are the texts of the specification at the pinned commit that the section quotes,
// with the links to them.
type PromiseSources struct {
	Parsing, Proof         []byte // spec/runtime/parsing.md, spec/proofs/linear-cost.md
	ParsingLink, ProofLink string // the files at the commit
}

// PeakMemory is the board's statement of what a peak-memory value covers, the text of
// Method.PeakMemory.
const PeakMemory = "Peak memory is the peak resident set (maximum RSS) of the process that ran the parse, which " +
	"starts fresh for every run. For a hostile run and for a sweep run, which parse once, it covers that parse. For " +
	"a timed scaling rung, whose process repeats the parse warm after the first, it covers the first parse and all " +
	"its repeats; it is the median of that peak over the rounds."

// Runs is the board's statement of what a run times, the text of Method.Runs.
var Runs = "A fresh-process run of one parse (a sweep run, a hostile run, a single scaling rung) first parses the " +
	"empty input with the case's options, untimed, so that its time is that of the process's second parse: a SyntaxIR " +
	"parser builds the program of its backend on its first parse, and the run records the time of that build as " +
	"prepareNs in the capture's raw files. A timed scaling run parses once and then repeats the parse warm; its time is " +
	"the mean of the repeats, and its first parse, the first of the process, build included, is the first-parse latency. " +
	"A rung is timed when its sweep run completed with a parse of at most 1 s, for a hostile rung of at least 50 ms, and " +
	"for a scaling rung with a sweep peak of at most half the memory cap: a warm run holds the previous parse's garbage " +
	"while the next parse builds its own, and can reach twice the sweep's peak. Any other rung is its sweep's single " +
	"run, and says why: it ended without completing, its parse was too slow or too fast, or its peak too large for a " +
	"warm run. Allocated bytes and allocations are counted once with the collector off (GOGC=off), untimed, in a " +
	"process of their own. A leaderboard row's come from the alloc part: each Go row runs for 20 operations after the " +
	"first, and its counts are go test's B/op and allocs/op over them (the deltas of the runtime's TotalAlloc and " +
	"Mallocs, divided by the operations and rounded down); the part refuses a collection that the heap triggered. A " +
	"rung's come from a count run: when a Go entrant's sweep run of a rung completes, a second fresh process parses " +
	"the same input with GOMEMLIMIT at the memory cap and counts the deltas over the parse call. A count is clean when " +
	"no collection ran during the parse; a scaling series' allocated bytes end before its first rung without a clean " +
	"count, and the counts of the hostile rungs are recorded in the sweep's raw results but not shown. Counts do not " +
	"depend on the machine, but they are counted, not exact: about one parse in a hundred counts otherwise than " +
	"another process of the same build and input, typically by 1 to 3 allocations and tens to hundreds of bytes, as a " +
	"library fills a cache in one process and not in another or a map grows differently under its per-process random " +
	"seed; the largest difference observed was 6 allocations and 43 KB (0.6%). This spread does not move the " +
	"verdicts, whose bound on the slope of allocated bytes is 1.05. A tenth of the rows and rungs, chosen by a hash, " +
	"count twice, and two counts agree when their allocations are within " + freshproc.CountAllocBound() +
	" and their bytes within " + freshproc.CountByteBound() + ", " + freshproc.CountPercentOf() + ". A count that does not " +
	"agree, or whose run fails, is taken once more; after its retry, a failed outcome: a row shows its allocations as " +
	"failed and says why, and a scaling series' allocated bytes end with a failed point that says why. A count during " +
	"which a collection ran is not clean, and is not taken again: near the memory cap one count of a rung can collect " +
	"and the other not. Compute units and sizes are exact. A run that fails (a crash, a cap, an end other than its " +
	"sweep run's) is run once more; a timed rung whose timed run fails twice is shown as its sweep's single run, " +
	"timed-failed, and a leaderboard row whose process fails twice shows its time as failed, unranked, with why. The " +
	"capture goes on past a failure, and stops after " + strconv.Itoa(freshproc.MaxFailures) + " failures in a row."

// PromiseHolds is the board's definition of a control that holds its predicted class, the text of
// Method.PromiseHolds.
const PromiseHolds = "A control holds its predicted class when its growth in compute units stays within the bound " +
	"that the class predicts. For Linear and Linear given an environment bound, the promise, the growth must be linear. " +
	"For Polynomial of degree k, an estimated bound, it must be linear or polynomial of degree at most k. " +
	"Exponential, an estimated bound, holds any growth. Unknown predicts no bound: its controls are shown " +
	"but not counted. The growth is read from the units at n, 2n and 4n by the bands of the complexity tests, " +
	"which are the same on every backend."

// exportClasses maps the classifier's class names to the classes of the specification's table.
var exportClasses = map[string]string{
	"linear":                            board.ClassLinear,
	"linear given an environment bound": board.ClassLinearEnv,
	"polynomial":                        board.ClassPolynomial,
	"unknown":                           board.ClassUnknown,
	"exponential":                       board.ClassExponential,
}

// Promise builds the promise section: the table of classes and the proof status quoted from the
// specification, and the controls and the random grammars of the export. Units are the same on
// every backend, so a control whose backends disagree is an error, not a choice.
func Promise(export []byte, src PromiseSources) (board.Promise, error) {
	var x PromiseExport
	if err := json.Unmarshal(export, &x); err != nil {
		return board.Promise{}, fmt.Errorf("promise.json: %w", err)
	}
	if x.Schema != 1 {
		return board.Promise{}, fmt.Errorf("promise.json: schema %d, want 1", x.Schema)
	}
	p := board.Promise{Source: src.ParsingLink + "#classification", ProofSource: src.ProofLink}
	var err error
	if p.Classes, err = classTable(src.Parsing); err != nil {
		return board.Promise{}, err
	}
	if p.ProofStatus, err = proofIntroduction(src.Proof); err != nil {
		return board.Promise{}, err
	}
	counts := map[string]*board.PromiseCount{}
	worst := map[string]board.WorstSlope{}
	var sets []string
	for _, s := range x.Controls {
		c, slope, err := control(s)
		if err != nil {
			return board.Promise{}, fmt.Errorf("control %s: %w", s.Name, err)
		}
		p.Controls = append(p.Controls, c)
		if c.Holds != nil {
			n := counts[c.Predicted]
			if n == nil {
				n = &board.PromiseCount{Class: c.Predicted, Promise: board.PromiseClasses[c.Predicted]}
				counts[c.Predicted] = n
			}
			n.Total++
			p.Total++
			if *c.Holds {
				n.Held++
				p.Held++
			}
		}
		if w, ok := worst[c.Set]; !ok || slope > w.Slope {
			if !ok {
				sets = append(sets, c.Set)
			}
			worst[c.Set] = board.WorstSlope{Set: c.Set, Measure: board.MeasureUnits, Slope: slope, Case: c.Grammar}
		}
	}
	for _, class := range []string{board.ClassLinear, board.ClassLinearEnv, board.ClassPolynomial, board.ClassExponential} {
		if n := counts[class]; n != nil {
			p.ByClass = append(p.ByClass, *n)
		}
	}
	for _, s := range sets {
		p.WorstSlopes = append(p.WorstSlopes, worst[s])
	}
	r := x.Random
	if r.Generated == 0 || uint64(r.Seeds) < r.Generated || r.LinearPassed > r.Linear || r.Linear > r.Seeds {
		return board.Promise{}, fmt.Errorf("random grammars: %d seeds of which %d from 0, %d of %d Linear held", r.Seeds, r.Generated, r.LinearPassed, r.Linear)
	}
	p.RandomGrammars = board.RandomCheck{
		Seed:     fmt.Sprintf("0 to %d and %d seeds that once found a false class", r.Generated-1, uint64(r.Seeds)-r.Generated),
		Grammars: r.Seeds, Linear: r.Linear, Held: r.LinearPassed, Failures: r.Findings,
	}
	return p, nil
}

// control builds one control and returns the slope of its last doubling, the worst of its series.
func control(s PromiseSeries) (board.Control, float64, error) {
	predicted, ok := exportClasses[s.Class]
	if !ok {
		return board.Control{}, 0, fmt.Errorf("unknown class %q", s.Class)
	}
	if len(s.Backends) == 0 {
		return board.Control{}, 0, fmt.Errorf("no backends")
	}
	first := s.Backends[0]
	for _, b := range s.Backends[1:] {
		if !slices.Equal(b.Sizes, first.Sizes) || !slices.Equal(b.Units, first.Units) || !slices.Equal(b.Capped, first.Capped) || b.Measured != first.Measured {
			return board.Control{}, 0, fmt.Errorf("%s measured %v units %v (%s), %s %v units %v (%s)",
				b.Backend, b.Sizes, b.Units, b.Measured, first.Backend, first.Sizes, first.Units, first.Measured)
		}
	}
	if len(s.InputBytes) != len(first.Units) || len(first.Capped) != len(first.Units) || len(first.Slopes) == 0 {
		return board.Control{}, 0, fmt.Errorf("%d input lengths, %d units, %d capped, %d slopes", len(s.InputBytes), len(first.Units), len(first.Capped), len(first.Slopes))
	}
	c := board.Control{Set: s.Family, Grammar: s.Name, Predicted: predicted}
	for i, u := range first.Units {
		v := float64(u)
		pt := board.Point{InputBytes: s.InputBytes[i], Value: board.Value{Value: &v, Kind: board.KindExact}}
		if first.Capped[i] {
			pt.Outcome = board.OutcomeControlledStop // stopped by the compute cap: a lower bound
		}
		c.Points = append(c.Points, pt)
	}
	slope := round2(first.Slopes[len(first.Slopes)-1])
	measured, degree, err := order(first.Measured)
	if err != nil {
		return board.Control{}, 0, err
	}
	c.Measured = board.GrowthClass{Class: measured, Slope: &slope}
	if measured == "polynomial" {
		d := float64(degree)
		c.Measured.Degree = &d
	}
	if predicted == board.ClassPolynomial {
		d := s.Degree
		if d <= 0 {
			return board.Control{}, 0, fmt.Errorf("polynomial class without a degree")
		}
		c.PredictedDegree = &d
	}
	if predicted != board.ClassUnknown {
		h := holds(predicted, s.Degree, measured, degree)
		c.Holds = &h
	}
	return c, slope, nil
}

// order reads a growth order of the complexity tests ("Linear", "Poly(k)", "Exp", "Unknown") as a
// growth class with its degree.
func order(s string) (string, int, error) {
	switch s {
	case "Linear":
		return "linear", 0, nil
	case "Exp":
		return "exponential", 0, nil
	case "Unknown":
		return "undetermined", 0, nil
	}
	if k, ok := strings.CutPrefix(s, "Poly("); ok {
		if d, err := strconv.Atoi(strings.TrimSuffix(k, ")")); err == nil && strings.HasSuffix(k, ")") && d >= 2 {
			return "polynomial", d, nil
		}
	}
	return "", 0, fmt.Errorf("unknown growth order %q", s)
}

// holds says whether a measured growth stays within a predicted bound: linear for the two linear
// classes, linear or polynomial of at most the degree for a polynomial class, any growth for
// Exponential. A growth the bands could not order holds no bound but the exponential one.
func holds(predicted string, degree int, measured string, measuredDegree int) bool {
	switch predicted {
	case board.ClassLinear, board.ClassLinearEnv:
		return measured == "linear"
	case board.ClassPolynomial:
		return measured == "linear" || measured == "polynomial" && measuredDegree <= degree
	}
	return predicted == board.ClassExponential
}

// classTable reads the table of classes under the heading Classification: its rows of class and
// promise.
func classTable(parsing []byte) ([]board.PromiseClass, error) {
	var rows []board.PromiseClass
	in, header := false, false
	sc := bufio.NewScanner(bytes.NewReader(parsing))
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "#"):
			if in && len(rows) == 0 {
				return nil, fmt.Errorf("parsing.md: no table of classes under Classification")
			}
			in = strings.TrimLeft(l, "# ") == "Classification"
		case !in:
		case l == "| Class | Promise |":
			header = true
		case header && strings.HasPrefix(l, "|:"):
		case header && strings.HasPrefix(l, "|"):
			cells := strings.Split(strings.Trim(l, "|"), "|")
			if len(cells) != 2 {
				return nil, fmt.Errorf("parsing.md: class row %q", l)
			}
			rows = append(rows, board.PromiseClass{Class: strings.TrimSpace(cells[0]), Promise: strings.TrimSpace(cells[1])})
		case header:
			return checkClasses(rows)
		}
	}
	return checkClasses(rows)
}

// checkClasses checks that the table names the classes that the controls can predict, under the
// names of the table.
func checkClasses(rows []board.PromiseClass) ([]board.PromiseClass, error) {
	names := map[string]bool{}
	for _, r := range rows {
		names[r.Class] = true
	}
	for _, c := range exportClasses {
		if !names[c] {
			return nil, fmt.Errorf("parsing.md: the table of classes has no class %q", c)
		}
	}
	return rows, nil
}

// proofIntroduction returns the introduction of the proof: the text after its title and byline up
// to its first section.
func proofIntroduction(proof []byte) (string, error) {
	lines := strings.Split(string(proof), "\n")
	start := -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "# ") && start < 0:
			start = i + 1
		case strings.HasPrefix(l, "## ") && start >= 0:
			intro := strings.TrimSpace(strings.Join(lines[start:i], "\n"))
			// Drop the byline (author · last revised).
			if first, rest, ok := strings.Cut(intro, "\n\n"); ok && strings.Contains(first, "Last revised") {
				intro = strings.TrimSpace(rest)
			}
			if intro == "" {
				return "", fmt.Errorf("linear-cost.md: no introduction")
			}
			return intro, nil
		}
	}
	return "", fmt.Errorf("linear-cost.md: no title and section")
}
