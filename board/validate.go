package board

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/syntaxir/bench/stats"
)

// Decode reads board.json strictly: unknown fields, trailing data and a schema version other than
// SchemaVersion are errors, and the board must pass Validate.
func Decode(data []byte) (*Board, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var b Board
	if err := dec.Decode(&b); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data after the board")
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return &b, nil
}

// Validate checks the invariants of the format that a reader relies on: the schema version, unique
// identifiers that every reference resolves to, the enumerations, a Value with exactly one of a
// number and a marker, a rank exactly where no reason for its absence is given, ladders that end at
// the first run that does not complete, and counts that agree with the cells. It reports every
// violation it finds.
func (b *Board) Validate() error {
	v := &validator{method: b.Method}
	v.board(b)
	return errors.Join(v.errs...)
}

type validator struct {
	method Method
	errs   []error
}

func (v *validator) fail(format string, args ...any) {
	v.errs = append(v.errs, fmt.Errorf(format, args...))
}

var sha1Hex = regexp.MustCompile(`^[0-9a-f]{40}$`)

var (
	outputClasses  = []OutputClass{ClassMatching, ClassSyntaxTree, ClassTypedValues}
	coverageStates = []CoverageState{CoverageEquivalent, CoverageUnchecked, CoverageReference, CoverageNotYetMeasured, CoverageNotWritten, CoverageNoEquivalent}
	markers        = []Marker{MarkerNotYetMeasured, MarkerNotMeasured, MarkerNoEquivalent, MarkerNotWritten, MarkerNotReproducible, MarkerNotHonoured, MarkerGeneratesNothing, MarkerFailed}
	unrankedWhy    = []Unranked{UnrankedVariant, UnrankedReference, UnrankedNoisy, UnrankedUnchecked, UnrankedMarked}
	measures       = []Measure{MeasureTime, MeasureThroughput, MeasurePeakMemory, MeasureAllocBytes, MeasureUnits}
	// countKinds are the kinds of the points of the measures that count rather than time.
	countKinds    = map[Measure]ValueKind{MeasureAllocBytes: KindCounted, MeasureUnits: KindExact}
	outcomes      = []Outcome{OutcomeCompletes, OutcomeUnexpectedEnd, OutcomeControlledStop, OutcomeRunaway, OutcomeCrash}
	growthClasses = []string{"linear", "polynomial", "exponential", "undetermined"}
	verdicts      = []string{"proportional", "grows-faster", "noisy", "undetermined"}
	latencyKinds  = []string{"short", "first-parse", "edit"}
	sourceKinds   = []string{"generated", "stored", "reference"}
)

// ids collects the identifiers of one kind and reports duplicates and empty ones.
func (v *validator) ids(kind string, list []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range list {
		switch {
		case id == "":
			v.fail("%s: empty id", kind)
		case set[id]:
			v.fail("%s %q: duplicate id", kind, id)
		}
		set[id] = true
	}
	return set
}

func ids[T any](list []T, id func(T) string) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = id(x)
	}
	return out
}

func (v *validator) ref(where, kind, id string, set map[string]bool) {
	if !set[id] {
		v.fail("%s: unknown %s %q", where, kind, id)
	}
}

func oneOf[T comparable](x T, list []T) bool { return slices.Contains(list, x) }

var (
	conformanceExpects  = []string{ConformanceAccept, ConformanceReject, ConformanceEither}
	conformanceVerdicts = []string{ConformanceAccept, ConformanceReject, ConformanceRunaway, ConformanceCrash}
)

// check validates a differential check of a coverage cell: an entrant of the cell's framework on
// the cell's grammar against a SyntaxIR entrant, its corpus named, and its counts adding up to the
// cases, each difference a real one.
func (v *validator) check(where string, c Coverage, ch ConformanceCheck, entrants map[string]bool) {
	where += " check " + ch.Entrant
	v.ref(where, "entrant", ch.Entrant, entrants)
	v.ref(where, "entrant", ch.Against, entrants)
	if !strings.HasPrefix(ch.Entrant, c.Framework+"/") || !strings.HasPrefix(ch.Against, "syntaxir/") || ch.Grammar != c.Grammar {
		v.fail("%s: not the cell's framework and grammar against SyntaxIR (%s on %s against %s)", where, ch.Entrant, ch.Grammar, ch.Against)
	}
	if ch.Corpus == "" || ch.Source == "" || ch.Revision == "" || ch.Licence == "" {
		v.fail("%s: the corpus, its source, revision and licence are required", where)
	}
	if ch.Cases <= 0 || ch.Agree < 0 || ch.Agree+len(ch.Differences) != ch.Cases {
		v.fail("%s: %d cases, %d agree and %d differences", where, ch.Cases, ch.Agree, len(ch.Differences))
	}
	for _, d := range ch.Differences {
		if !oneOf(d.Expect, conformanceExpects) || !oneOf(d.Entrant, conformanceVerdicts) || !oneOf(d.Against, conformanceVerdicts) || d.Entrant == d.Against {
			v.fail("%s: difference %q: expect %q, %q against %q", where, d.Case, d.Expect, d.Entrant, d.Against)
		}
	}
}

func (v *validator) value(where string, x Value) {
	switch {
	case x.Value == nil && x.Marker == "":
		v.fail("%s: neither a value nor a marker", where)
	case x.Value != nil && x.Marker != "":
		v.fail("%s: both a value and a marker", where)
	case x.Marker != "":
		if !oneOf(x.Marker, markers) {
			v.fail("%s: unknown marker %q", where, x.Marker)
		}
		if x.Kind != "" || x.Lo != nil || x.Hi != nil || x.AA != nil || x.Noisy || x.Rounds != 0 {
			v.fail("%s: a marker with measurement fields", where)
		}
	case x.Kind == KindTimed:
		// The A/A control runs for every ranked value and a sample of the others (Method.AASample),
		// so a timed value may lack an A/A ratio; rank requires it of a ranked row.
		if x.Lo == nil || x.Hi == nil || x.Rounds <= 0 {
			v.fail("%s: a timed value without its interval and rounds", where)
			return
		}
		if x.Noisy && x.AA == nil {
			v.fail("%s: noisy without an A/A ratio", where)
		}
		if !(*x.Lo <= *x.Value && *x.Value <= *x.Hi) {
			v.fail("%s: the value %g outside its interval [%g, %g]", where, *x.Value, *x.Lo, *x.Hi)
		}
		if x.Rounds < v.method.MinRounds || x.Rounds > v.method.MaxRounds {
			v.fail("%s: %d rounds, outside the continuation rule's %d to %d", where, x.Rounds, v.method.MinRounds, v.method.MaxRounds)
		}
	case x.Kind == KindExact || x.Kind == KindCounted || x.Kind == KindSingle:
		if x.Lo != nil || x.Hi != nil || x.AA != nil || x.Noisy || x.Rounds != 0 {
			v.fail("%s: a value of kind %s with an interval, A/A ratio, noise flag or rounds", where, x.Kind)
		}
	default:
		v.fail("%s: unknown value kind %q", where, x.Kind)
	}
}

// rung checks the timing of a rung's values. A rung is timed only when its sweep run completed with
// a parse of at most Method.SingleAboveNs, on the hostile corpus of at least Method.SingleBelowNs,
// and on the scaling ladders, whose timed runs are warm, with a sweep peak of at most
// Method.WarmPeakBytes; the sweep time is then given exactly. Any other rung is its sweep's single
// run, and single says why. Exact values (compute units) are neither.
func (v *validator) rung(where string, hostile bool, inputBytes int64, outcome Outcome, sweepNs int64, single SingleReason, values ...measured) {
	timed, isSingle := false, false
	for _, x := range values {
		timed = timed || x.v.Kind == KindTimed
		isSingle = isSingle || x.v.Kind == KindSingle
	}
	floor := int64(0)
	if hostile {
		floor = v.method.SingleBelowNs
	}
	switch {
	case timed && isSingle:
		v.fail("%s: timed and single values on one rung", where)
	case timed && outcome != OutcomeCompletes:
		v.fail("%s: a timed value on a rung that ended %s", where, outcome)
	case timed && (sweepNs < max(floor, 1) || sweepNs > v.method.SingleAboveNs):
		v.fail("%s: a timed rung whose sweep parse took %d ns, not within the %d to %d ns of a timed rung", where, sweepNs, floor, v.method.SingleAboveNs)
	case timed && single != "":
		v.fail("%s: a timed rung with the reason %q for a single run", where, single)
	case !timed && sweepNs != 0:
		v.fail("%s: a sweep time on a rung that was not timed", where)
	case !isSingle && single != "":
		v.fail("%s: the reason %q for a single run on a rung without one", where, single)
	case isSingle:
		v.single(where, hostile, inputBytes, outcome, single, values)
	}
}

// measured is a value of a rung with its measure: time, throughput or peak memory.
type measured struct {
	m Measure
	v Value
}

// single checks the reason of a single rung against its values.
func (v *validator) single(where string, hostile bool, inputBytes int64, outcome Outcome, single SingleReason, values []measured) {
	if (single == SingleEnded) != (outcome != OutcomeCompletes) {
		v.fail("%s: a single run that ended %s with the reason %q", where, outcome, single)
		return
	}
	timeNs := func() (float64, bool) {
		for _, x := range values {
			switch {
			case x.v.Value == nil:
			case x.m == MeasureTime:
				return *x.v.Value, true
			case x.m == MeasureThroughput && *x.v.Value > 0:
				return float64(inputBytes) / *x.v.Value * 1e9, true
			}
		}
		return 0, false
	}
	peak := func() (float64, bool) {
		for _, x := range values {
			if x.m == MeasurePeakMemory && x.v.Value != nil {
				return *x.v.Value, true
			}
		}
		return 0, false
	}
	// The time of a single run is in nanoseconds or derived from a throughput, so it is compared
	// within a part in a million.
	const eps = 1e-6
	switch single {
	case SingleEnded:
	case SingleSlow:
		if t, ok := timeNs(); ok && t <= float64(v.method.SingleAboveNs)*(1-eps) {
			v.fail("%s: slow, but its parse took %g ns, within the %d ns of a timed rung", where, t, v.method.SingleAboveNs)
		}
	case SingleFast:
		if !hostile {
			v.fail("%s: fast on a scaling rung, which has no floor", where)
		} else if t, ok := timeNs(); ok && t >= float64(v.method.SingleBelowNs)*(1+eps) {
			v.fail("%s: fast, but its parse took %g ns, not under the %d ns floor", where, t, v.method.SingleBelowNs)
		}
	case SingleTimedFailed:
		// The sweep's run completed within the limits of a timed rung; a timed run of it failed.
	case SingleWarmPeak:
		if hostile {
			v.fail("%s: warm-peak on a hostile rung, which is not timed warm", where)
		} else if p, ok := peak(); ok && p <= float64(v.method.WarmPeakBytes) {
			v.fail("%s: warm-peak, but its peak of %g bytes is within the %d bytes of a warm rung", where, p, v.method.WarmPeakBytes)
		}
	default:
		v.fail("%s: unknown reason %q for a single run", where, single)
	}
}

func (v *validator) growth(where string, g GrowthClass) {
	if !oneOf(g.Class, growthClasses) {
		v.fail("%s: unknown growth class %q", where, g.Class)
	}
	if (g.Class == "polynomial") != (g.Degree != nil) {
		v.fail("%s: a degree exactly for a polynomial class", where)
	}
}

func (v *validator) board(b *Board) {
	if b.Schema != SchemaVersion {
		v.fail("schema %d, want %d", b.Schema, SchemaVersion)
	}
	for _, c := range []struct {
		name string
		c    Commit
	}{{"run.syntaxir", b.Run.SyntaxIR}, {"run.harness", b.Run.Harness}} {
		if !sha1Hex.MatchString(c.c.Commit) {
			v.fail("%s: commit %q is not a full SHA-1", c.name, c.c.Commit)
		}
		if c.c.Repository == "" {
			v.fail("%s: no repository", c.name)
		}
	}

	frameworks := v.ids("framework", ids(b.Frameworks, func(f Framework) string { return f.ID }))
	entrants := v.ids("entrant", ids(b.Entrants, func(e Entrant) string { return e.ID }))
	grammars := v.ids("grammar", ids(b.Grammars, func(g Grammar) string { return g.ID }))
	families := v.ids("family", ids(b.Hostile.Families, func(f Family) string { return f.ID }))
	cases := v.ids("case", ids(b.Hostile.Cases, func(c Case) string { return c.ID }))

	entrant := map[string]Entrant{}
	for _, e := range b.Entrants {
		entrant[e.ID] = e
		v.ref("entrant "+e.ID, "framework", e.Framework, frameworks)
		if !oneOf(e.OutputClass, outputClasses) {
			v.fail("entrant %s: unknown output class %q", e.ID, e.OutputClass)
		}
	}
	for _, g := range b.Grammars {
		for _, s := range g.Sources {
			if !oneOf(s.Kind, sourceKinds) {
				v.fail("grammar %s: unknown source kind %q", g.ID, s.Kind)
			}
		}
	}
	seen := map[[2]string]bool{}
	state := map[[2]string]CoverageState{}
	decided := map[[2]string]bool{} // grammar and entrant of a check with a decided difference
	for _, c := range b.Coverage {
		state[[2]string{c.Grammar, c.Framework}] = c.State
		for _, ch := range c.Checks {
			for _, d := range ch.Differences {
				if d.Expect != ConformanceEither {
					decided[[2]string{c.Grammar, ch.Entrant}] = true
				}
			}
		}
		where := "coverage " + c.Grammar + "/" + c.Framework
		v.ref(where, "grammar", c.Grammar, grammars)
		v.ref(where, "framework", c.Framework, frameworks)
		if !oneOf(c.State, coverageStates) {
			v.fail("%s: unknown state %q", where, c.State)
		}
		if c.State == CoverageEquivalent && c.Framework != "syntaxir" && c.Evidence == "" && len(c.Checks) == 0 {
			v.fail("%s: an equivalent grammar without evidence or a check", where)
		}
		if c.State == CoverageEquivalent && c.Framework != "syntaxir" && slices.Contains(CheckedGrammars, c.Grammar) && len(c.Checks) == 0 {
			v.fail("%s: equivalent on a grammar with a differential corpus, but no check over it", where)
		}
		for _, ch := range c.Checks {
			v.check(where, c, ch, entrants)
			for _, d := range ch.Differences {
				if c.State == CoverageEquivalent && d.Expect != ConformanceEither {
					v.fail("%s: equivalent, but %s differs on %q, which the corpus decides (%s)", where, ch.Entrant, d.Case, d.Expect)
				}
			}
		}
		k := [2]string{c.Grammar, c.Framework}
		if seen[k] {
			v.fail("%s: duplicate cell", where)
		}
		seen[k] = true
	}
	for g := range grammars {
		for f := range frameworks {
			if !seen[[2]string{g, f}] {
				v.fail("coverage %s/%s: missing cell", g, f)
			}
		}
	}

	// A cell in the reference state has a reference row of its framework on its grammar, unless none
	// of the framework's rows there is measured.
	refRow, measuredRow := map[[2]string]bool{}, map[[2]string]bool{}
	for i, c := range b.Leaderboard {
		where := fmt.Sprintf("leaderboard[%d] %s", i, c.Grammar)
		v.ref(where, "grammar", c.Grammar, grammars)
		if !oneOf(c.OutputClass, outputClasses) {
			v.fail("%s: unknown output class %q", where, c.OutputClass)
		}
		last := 0
		// The fastest is the fastest ranked row: a contest whose rows are all unranked (its headline
		// entrants noisy, say) has none, and its variants have nothing to be compared with.
		hasFastest := slices.ContainsFunc(c.Rows, func(r Row) bool { return r.Rank != nil })
		for _, r := range c.Rows {
			w := where + " " + r.Entrant
			v.ref(w, "entrant", r.Entrant, entrants)
			e := entrant[r.Entrant]
			if e.ID != "" && e.OutputClass != c.OutputClass {
				v.fail("%s: entrant of class %s in a %s contest", w, e.OutputClass, c.OutputClass)
			}
			for name, x := range map[string]Value{"timeNs": r.TimeNs, "bytesPerSecond": r.BytesPerSecond, "allocBytes": r.AllocBytes, "allocs": r.Allocs} {
				v.value(w+" "+name, x)
			}
			for name, x := range map[string]Value{"allocBytes": r.AllocBytes, "allocs": r.Allocs} {
				if x.Value != nil && x.Kind != KindCounted {
					v.fail("%s %s: kind %s; allocations are counted", w, name, x.Kind)
				}
			}
			v.rank(w, r, e, hasFastest, &last)
			v.failure(w, r)
			// A reference row is an entrant that parses a related language or gives another output on
			// this grammar, or whose own check decides a case otherwise: it says what it leaves out,
			// and its cell is in the reference state.
			ref := r.Unranked == UnrankedReference
			if ref != (r.LeavesOut != "") {
				v.fail("%s: a reference row says what it leaves out, and only it", w)
			}
			cell := [2]string{c.Grammar, e.Framework}
			if s := state[cell]; ref && s != CoverageReference {
				v.fail("%s: a reference row on a %s cell", w, s)
			}
			if decided[[2]string{c.Grammar, r.Entrant}] && !ref && r.Unranked != UnrankedMarked {
				v.fail("%s: its conformance check decides a case otherwise, but it is not a reference row", w)
			}
			refRow[cell] = refRow[cell] || ref
			measuredRow[cell] = measuredRow[cell] || r.TimeNs.Marker == ""
		}
	}
	for _, c := range b.Coverage {
		if cell := [2]string{c.Grammar, c.Framework}; c.State == CoverageReference && measuredRow[cell] && !refRow[cell] {
			v.fail("coverage %s/%s: in the reference state, but none of its rows is a reference row", c.Grammar, c.Framework)
		}
	}

	for _, sc := range b.Scaling {
		v.ref("scaling", "grammar", sc.Grammar, grammars)
		for _, s := range sc.Series {
			w := "scaling " + sc.Grammar + " " + s.Entrant
			v.ref(w, "entrant", s.Entrant, entrants)
			if (s.Marker == "") == (len(s.Fits) == 0) {
				v.fail("%s: exactly one of a marker and fits", w)
			}
			for _, f := range s.Fits {
				if !oneOf(f.Measure, measures) {
					v.fail("%s: unknown measure %q", w, f.Measure)
				}
				if !oneOf(f.Verdict, verdicts) {
					v.fail("%s: unknown verdict %q", w, f.Verdict)
				}
				// A fit has a slope exactly when two increments are positive; skipped increments that
				// are not positive make it noisy, with or without a slope.
				if (f.Verdict == "undetermined") != (f.Slope == nil) {
					v.fail("%s %s: verdict %s with slope %v; a fit is undetermined exactly when it has no slope", w, f.Measure, f.Verdict, f.Slope != nil)
				}
				single := false
				for i, p := range f.Points {
					pw := fmt.Sprintf("%s %s at %d", w, f.Measure, p.InputBytes)
					v.value(pw, p.Value)
					o := p.Outcome
					if o == "" {
						o = OutcomeCompletes
					}
					// A count that failed after its retry is the series' last point, with why.
					if p.Value.Marker == MarkerFailed {
						if f.Measure != MeasureAllocBytes || o != OutcomeCompletes || i != len(f.Points)-1 || p.Message == "" {
							v.fail("%s: a failed %s point, outcome %s, message %q; only a series' last allocation count fails, with why", pw, f.Measure, o, p.Message)
						}
						continue
					}
					if o == OutcomeCompletes && p.Message != "" {
						v.fail("%s: a message on a completed point", pw)
					}
					if o != OutcomeCompletes && i != len(f.Points)-1 {
						v.fail("%s: points after the first that did not complete", pw)
					}
					// Allocated bytes are counted and compute units exact, both of completed parses.
					if want, ok := countKinds[f.Measure]; ok && (p.Value.Kind != want || o != OutcomeCompletes) {
						v.fail("%s: kind %s, outcome %s; want a %s value of a completed parse", pw, p.Value.Kind, o, want)
						continue
					}
					v.rung(pw, false, p.InputBytes, o, p.SweepNs, p.Single, measured{f.Measure, p.Value})
					// A point that ended unexpectedly is shown, labelled, but no slope uses it.
					if o == OutcomeUnexpectedEnd {
						if p.Message == "" {
							v.fail("%s: an unexpected end without what it did", pw)
						}
						continue
					}
					single = single || p.Value.Kind == KindSingle
				}
				if single != f.FromSingleRuns {
					v.fail("%s %s: fromSingleRuns %v, the points say %v", w, f.Measure, f.FromSingleRuns, single)
				}
			}
		}
	}

	v.hostile(b, entrants, cases, families, grammars)
	v.withheld(b)

	for _, c := range b.Promise.Controls {
		v.growth("promise control "+c.Grammar, c.Measured)
	}
	if b.Method.MinRounds < 1 || b.Method.MaxRounds < b.Method.MinRounds {
		v.fail("method: rounds %d to %d", b.Method.MinRounds, b.Method.MaxRounds)
	}
	if b.Method.SingleAboveNs <= 0 {
		v.fail("method: no limit of a timed rung")
	}
	// The numbers of the method are the bench's own: a board cannot publish looser bounds than the
	// rule its harness applies. Changing them changes the format, with SchemaVersion.
	r := stats.BoardContinuation
	if m := b.Method; m.MinRounds != r.MinRounds || m.MaxRounds != r.MaxRounds || m.MaxWidth != r.MaxWidth || m.FutileWidth != r.FutileWidth ||
		m.AALimit != r.AALimit || m.AASample != r.AASample || m.Confidence != stats.Confidence ||
		m.SingleAboveNs != stats.BoardSingleAbove.Nanoseconds() || m.SingleBelowNs != stats.BoardSingleBelow.Nanoseconds() ||
		m.HostileRounds != stats.BoardHostile.MaxRounds {
		v.fail("method: rounds %d to %d, width %g, futile width %g, A/A %g, A/A sample %g, confidence %g, timed rungs %d to %d ns, hostile rounds %d; "+
			"the board's rule is %d to %d, %g, %g, %g, %g, %g, %d to %d ns, %d",
			m.MinRounds, m.MaxRounds, m.MaxWidth, m.FutileWidth, m.AALimit, m.AASample, m.Confidence, m.SingleBelowNs, m.SingleAboveNs, m.HostileRounds,
			r.MinRounds, r.MaxRounds, r.MaxWidth, r.FutileWidth, r.AALimit, r.AASample, stats.Confidence,
			stats.BoardSingleBelow.Nanoseconds(), stats.BoardSingleAbove.Nanoseconds(), stats.BoardHostile.MaxRounds)
	}
	if b.Method.Rounds == "" {
		v.fail("method: no statement of the continuation rule")
	}
	if b.Method.WarmPeakBytes != b.Hostile.Caps.MemoryBytes/2 {
		v.fail("method: a warm rung's peak limit of %d bytes, not half the memory cap of %d", b.Method.WarmPeakBytes, b.Hostile.Caps.MemoryBytes)
	}
	if b.Method.Runs == "" {
		v.fail("method: no statement of what a run times")
	}
	if b.Method.PeakMemory == "" {
		v.fail("method: no statement of what peak memory covers")
	}
	if b.Method.PromiseHolds == "" {
		v.fail("method: no definition of a control that holds")
	}
	held, total := 0, 0
	byClass := map[string][2]int{}
	for _, c := range b.Promise.Controls {
		if (c.Predicted == ClassUnknown) != (c.Holds == nil) {
			v.fail("promise control %s: a holds exactly for a predicted bound", c.Grammar)
		}
		if (c.Predicted == ClassPolynomial) != (c.PredictedDegree != nil) {
			v.fail("promise control %s: a predicted degree exactly for %s", c.Grammar, ClassPolynomial)
		}
		if c.Holds == nil {
			continue
		}
		n := byClass[c.Predicted]
		total, n[1] = total+1, n[1]+1
		if *c.Holds {
			held, n[0] = held+1, n[0]+1
		}
		byClass[c.Predicted] = n
	}
	if held != b.Promise.Held || total != b.Promise.Total {
		v.fail("promise: held %d of %d, the controls say %d of %d", b.Promise.Held, b.Promise.Total, held, total)
	}
	for _, r := range b.Promise.ByClass {
		if n := byClass[r.Class]; n != [2]int{r.Held, r.Total} || r.Promise != PromiseClasses[r.Class] {
			v.fail("promise class %s: held %d of %d (promise %v), the controls say %d of %d", r.Class, r.Held, r.Total, r.Promise, n[0], n[1])
		}
		delete(byClass, r.Class)
	}
	for c := range byClass {
		v.fail("promise: no row for the class %s", c)
	}

	for _, l := range b.Latency {
		w := "latency " + l.Kind + " " + l.Grammar + " " + l.Entrant
		if !oneOf(l.Kind, latencyKinds) {
			v.fail("%s: unknown kind", w)
		}
		v.ref(w, "grammar", l.Grammar, grammars)
		v.ref(w, "entrant", l.Entrant, entrants)
		if l.InputBytes <= 0 {
			v.fail("%s: no input size", w)
		}
		v.value(w+" medianNs", l.MedianNs)
		v.value(w+" p99Ns", l.P99Ns)
	}
	for _, s := range b.Sizes {
		w := "size " + s.Grammar + " " + s.Entrant
		v.ref(w, "grammar", s.Grammar, grammars)
		v.ref(w, "entrant", s.Entrant, entrants)
		v.value(w+" generatedSourceBytes", s.GeneratedSourceBytes)
		v.value(w+" programBytes", s.ProgramBytes)
		v.value(w+" gzipBytes", s.GzipBytes)
	}
}

// rank checks a row's rank against its reason for having none, and that ranks do not decrease
// down the contest. hasFastest says whether the contest has a ranked row, the fastest that a
// variant is compared with.
func (v *validator) rank(w string, r Row, e Entrant, hasFastest bool, last *int) {
	if (r.Rank == nil) == (r.Unranked == "") {
		v.fail("%s: exactly one of a rank and a reason for none", w)
		return
	}
	if r.Rank != nil {
		if !e.Headline || r.TimeNs.Noisy || r.TimeNs.Kind != KindTimed {
			v.fail("%s: a rank for a row that is not a measured headline entrant", w)
		}
		if r.TimeNs.AA == nil {
			v.fail("%s: a ranked row without its A/A ratio; every ranked value runs the A/A control", w)
		}
		if e.ID != "" && !slices.Contains(RankedFrameworks, e.Framework) {
			v.fail("%s: a rank for the framework %s, which the board does not rank (only %s)", w, e.Framework, strings.Join(RankedFrameworks, ", "))
		}
		if *r.Rank < 1 || *r.Rank < *last {
			v.fail("%s: rank %d after rank %d", w, *r.Rank, *last)
		}
		*last = *r.Rank
		if r.VersusFastest == "" {
			v.fail("%s: a ranked row without its comparison with the fastest", w)
		}
		return
	}
	if !oneOf(r.Unranked, unrankedWhy) {
		v.fail("%s: unknown reason %q", w, r.Unranked)
	}
	switch {
	case r.Unranked == UnrankedVariant && hasFastest && r.VersusFastest == "":
		v.fail("%s: a variant without its comparison with the fastest", w)
	case !hasFastest && r.VersusFastest != "":
		v.fail("%s: a comparison with the fastest in a contest without a ranked row", w)
	}
	if r.Unranked == UnrankedMarked && r.TimeNs.Marker == "" {
		v.fail("%s: marked as unmeasured but has a time", w)
	}
}

// failure checks that a row says why exactly when a value of it failed.
func (v *validator) failure(w string, r Row) {
	failed := r.TimeNs.Marker == MarkerFailed || r.AllocBytes.Marker == MarkerFailed || r.Allocs.Marker == MarkerFailed
	if failed != (r.Failure != "") {
		v.fail("%s: failure %q with time marker %q and allocation markers %q, %q", w, r.Failure, r.TimeNs.Marker, r.AllocBytes.Marker, r.Allocs.Marker)
	}
}

func (v *validator) hostile(b *Board, entrants, cases, families, grammars map[string]bool) {
	h := &b.Hostile
	if h.Caps.WallNs <= 0 || h.Caps.MemoryBytes <= 0 || h.Caps.InputBytes <= 0 {
		v.fail("hostile: caps must be positive")
	}
	for _, c := range h.Cases {
		v.ref("case "+c.ID, "family", c.Family, families)
		v.ref("case "+c.ID, "grammar", c.Grammar, grammars)
		if !slices.IsSorted(c.SizesBytes) {
			v.fail("case %s: sizes not ascending", c.ID)
		}
	}
	type key struct{ entrant, class string }
	growth := map[key]int{}
	outcome := map[key]int{}
	seen := map[[2]string]bool{}
	for _, c := range h.Cells {
		w := "cell " + c.Case + "/" + c.Entrant
		v.ref(w, "case", c.Case, cases)
		v.ref(w, "entrant", c.Entrant, entrants)
		k := [2]string{c.Case, c.Entrant}
		if seen[k] {
			v.fail("%s: duplicate", w)
		}
		seen[k] = true
		if c.Marker != "" {
			if len(c.Runs) > 0 || c.Outcome != "" {
				v.fail("%s: a marker with runs", w)
			}
			continue
		}
		if len(c.Runs) == 0 {
			v.fail("%s: neither a marker nor runs", w)
			continue
		}
		want := OutcomeCompletes
		singleTime, singlePeak := false, false
		for i, r := range c.Runs {
			v.value(fmt.Sprintf("%s at %d timeNs", w, r.InputBytes), r.TimeNs)
			v.value(fmt.Sprintf("%s at %d peakBytes", w, r.InputBytes), r.PeakBytes)
			v.rung(fmt.Sprintf("%s at %d", w, r.InputBytes), true, r.InputBytes, r.Outcome, r.SweepNs, r.Single,
				measured{MeasureTime, r.TimeNs}, measured{MeasurePeakMemory, r.PeakBytes})
			if r.Outcome == OutcomeCompletes {
				singleTime = singleTime || r.TimeNs.Kind == KindSingle
				singlePeak = singlePeak || r.PeakBytes.Kind == KindSingle
			}
			if !oneOf(r.Outcome, outcomes) {
				v.fail("%s: unknown outcome %q", w, r.Outcome)
			}
			if r.Outcome != OutcomeCompletes {
				if i != len(c.Runs)-1 {
					v.fail("%s: runs after the first that did not complete", w)
				}
				want = r.Outcome
			}
		}
		if c.Outcome != want {
			v.fail("%s: outcome %q, the runs say %q", w, c.Outcome, want)
		}
		v.growth(w+" time", c.TimeGrowth)
		v.growth(w+" memory", c.MemoryGrowth)
		if c.TimeGrowth.FromSingleRuns != singleTime || c.MemoryGrowth.FromSingleRuns != singlePeak {
			v.fail("%s: fromSingleRuns of the growth disagrees with the completed runs", w)
		}
		if c.UnitsGrowth != nil {
			v.growth(w+" units", *c.UnitsGrowth)
		}
		growth[key{c.Entrant, growthKey(c.TimeGrowth)}]++
		outcome[key{c.Entrant, string(c.Outcome)}]++
	}
	// The page's entrants are those of its cells; each has a cell for every case, and every framework
	// of the board has an entrant there, so that no tool is silently dropped.
	pageEntrants, pageFrameworks := map[string]bool{}, map[string]bool{}
	for _, c := range h.Cells {
		pageEntrants[c.Entrant] = true
		for _, e := range b.Entrants {
			if e.ID == c.Entrant {
				pageFrameworks[e.Framework] = true
			}
		}
	}
	for cs := range cases {
		for e := range pageEntrants {
			if !seen[[2]string{cs, e}] {
				v.fail("cell %s/%s: missing", cs, e)
			}
		}
	}
	for _, f := range b.Frameworks {
		if len(h.Cases) > 0 && !pageFrameworks[f.ID] {
			v.fail("hostile: no cell of the framework %s", f.ID)
		}
	}
	for _, s := range h.Summary {
		v.ref("summary", "entrant", s.Entrant, entrants)
		for _, c := range s.ByGrowth {
			g := GrowthClass{Class: c.Class, Degree: c.Degree}
			if n := growth[key{s.Entrant, growthKey(g)}]; n != c.Cases {
				v.fail("summary %s: %d cases %s, the cells say %d", s.Entrant, c.Cases, growthKey(g), n)
			}
		}
		for _, c := range s.ByOutcome {
			if n := outcome[key{s.Entrant, c.Class}]; n != c.Cases {
				v.fail("summary %s: %d cases %s, the cells say %d", s.Entrant, c.Cases, c.Class, n)
			}
		}
	}
	for _, s := range h.Stops {
		v.ref("stop", "case", s.Case, cases)
		v.ref("stop", "entrant", s.Entrant, entrants)
		// An unexpected end is not a stop: the parse returned, but not the end its input calls for.
		if !oneOf(s.Outcome, outcomes) || s.Outcome == OutcomeCompletes || s.Outcome == OutcomeUnexpectedEnd {
			v.fail("stop %s/%s: outcome %q is not a stop", s.Case, s.Entrant, s.Outcome)
		}
		v.value("stop "+s.Case+"/"+s.Entrant+" timeNs", s.TimeNs)
		v.value("stop "+s.Case+"/"+s.Entrant+" peakBytes", s.PeakBytes)
	}
	for _, c := range h.Cancel {
		v.ref("cancellation", "entrant", c.Entrant, entrants)
		v.ref("cancellation", "case", c.Case, cases)
		v.value("cancellation "+c.Entrant, c.LatencyNs)
	}
}

// withheld checks the cross-tool hold on publication: only a framework that the board ranks is
// published, and an unpublished framework's entrants show no number anywhere, each of their values
// and series carrying the marker not-yet-measured, with no hostile summary or stop of their own.
func (v *validator) withheld(b *Board) {
	published := map[string]bool{}
	for _, f := range b.Frameworks {
		published[f.ID] = f.Published
		if f.Published && !slices.Contains(RankedFrameworks, f.ID) {
			v.fail("framework %s: published, but the board ranks only %s", f.ID, strings.Join(RankedFrameworks, ", "))
		}
	}
	held := map[string]bool{}
	for _, e := range b.Entrants {
		held[e.ID] = !published[e.Framework]
	}
	none := func(where string, xs ...Value) {
		for _, x := range xs {
			if x.Marker != MarkerNotYetMeasured {
				v.fail("%s: a value of an unpublished framework", where)
				return
			}
		}
	}
	withheld := b.Withheld()
	for _, c := range b.Leaderboard {
		for _, r := range c.Rows {
			w := "leaderboard " + c.Grammar + " " + r.Entrant
			if held[r.Entrant] {
				none(w, r.TimeNs, r.BytesPerSecond, r.AllocBytes, r.Allocs)
				if r.Rank != nil || r.Tie || r.VersusFastest != "" {
					v.fail("%s: a rank, tie or comparison on a row of an unpublished framework", w)
				}
			} else if len(withheld) > 0 && mention(withheld).MatchString(r.VersusFastest) {
				v.fail("%s: a comparison with an unpublished framework", w)
			}
		}
	}
	for _, sc := range b.Scaling {
		for _, s := range sc.Series {
			if held[s.Entrant] && s.Marker != MarkerNotYetMeasured {
				v.fail("scaling %s %s: a series of an unpublished framework", sc.Grammar, s.Entrant)
			}
		}
	}
	h := &b.Hostile
	for _, c := range h.Cells {
		if held[c.Entrant] && c.Marker != MarkerNotYetMeasured {
			v.fail("cell %s/%s: runs of an unpublished framework", c.Case, c.Entrant)
		}
	}
	for _, s := range h.Summary {
		if held[s.Entrant] {
			v.fail("summary %s: a summary of an unpublished framework", s.Entrant)
		}
	}
	for _, s := range h.Stops {
		if held[s.Entrant] {
			v.fail("stop %s/%s: a stop of an unpublished framework", s.Case, s.Entrant)
		}
	}
	for _, c := range h.Cancel {
		if held[c.Entrant] {
			none("cancellation "+c.Entrant, c.LatencyNs)
		}
	}
	for _, l := range b.Latency {
		if held[l.Entrant] {
			none("latency "+l.Kind+" "+l.Grammar+" "+l.Entrant, l.MedianNs, l.P99Ns)
		}
	}
	for _, s := range b.Sizes {
		if held[s.Entrant] {
			none("size "+s.Grammar+" "+s.Entrant, s.GeneratedSourceBytes, s.ProgramBytes, s.GzipBytes)
		}
	}
}

func growthKey(g GrowthClass) string {
	if g.Degree != nil {
		return fmt.Sprintf("%s-%.1f", g.Class, *g.Degree)
	}
	return g.Class
}
