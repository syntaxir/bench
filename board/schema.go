// Package board defines the files of SyntaxIR's performance board: board.json, the data that the
// site draws the board's pages from; manifest.json, the digests of every file of a board commit;
// and the pin, SyntaxIR's site/benchmarks.json, which names the board commit that the site draws.
// The harness computes every statistic, rank, tie, verdict, growth class, outcome count and marker
// of board.json; the site computes none of them. Both use this package's Decode and Validate
// functions, so that one definition of the format holds on both sides.
//
// Conventions of the format:
//
//   - Units are part of the field names: Ns (nanoseconds), Bytes, BytesPerSecond (10^6 per MB/s),
//     Units (exact compute units). Values are absolute; no field holds a ratio between entrants
//     except the text of Row.VersusFastest.
//   - A measured quantity is a Value: either a number (timed with its interval and A/A ratio, or
//     exact) or a Marker that says why there is none. Exactly one of the two is set.
//   - Lists are in the order the pages show them; identifiers (Entrant.ID, Grammar.ID, Case.ID,
//     Family.ID) are stable across board versions so that views can compare versions.
package board

// SchemaVersion is the version of the format that this package writes. It changes only with a site
// change that draws it.
const SchemaVersion = 1

// Board is the content of board.json.
type Board struct {
	Schema      int           `json:"schema"`
	Run         Run           `json:"run"`
	Frameworks  []Framework   `json:"frameworks"`
	Entrants    []Entrant     `json:"entrants"`
	Grammars    []Grammar     `json:"grammars"`
	Coverage    []Coverage    `json:"coverage"`
	Leaderboard []Contest     `json:"leaderboard"`
	Scaling     []ScalingCard `json:"scaling"`
	Hostile     Hostile       `json:"hostile"`
	Promise     Promise       `json:"promise"`
	Latency     []Latency     `json:"latency"`
	Sizes       []Size        `json:"sizes"`
	Method      Method        `json:"method"`
}

// Run is the provenance of the capture: the Run section and every view's reproduction line.
type Run struct {
	SyntaxIR Commit `json:"syntaxir"`
	Harness  Commit `json:"harness"`
	// WindowStart and WindowEnd bound the measurement window, RFC 3339.
	WindowStart string    `json:"windowStart"`
	WindowEnd   string    `json:"windowEnd"`
	Machine     Machine   `json:"machine"`
	Toolchains  Toolchain `json:"toolchains"`
	// Env is the environment the measured processes ran with: GOMAXPROCS, GOGC, GOMEMLIMIT,
	// GOEXPERIMENT, as "KEY=value".
	Env []string `json:"env"`
	// Parts are the harness parts of the capture with their judgments.
	Parts []Part `json:"parts"`
	// Rerun is the command that reruns the whole capture.
	Rerun string `json:"rerun"`
}

// Commit names a commit of a repository.
type Commit struct {
	Repository string `json:"repository"` // https URL
	Commit     string `json:"commit"`     // full SHA-1
}

// Machine is the reference machine.
type Machine struct {
	Model       string `json:"model"` // "Apple M5 Max"
	CPU         string `json:"cpu"`
	Cores       int    `json:"cores"`
	MemoryBytes int64  `json:"memoryBytes"`
	OS          string `json:"os"`
	// Power is the power guard's verdict over the capture.
	Power string `json:"power"`
}

// Toolchain is the versions of the runtimes of the entrants.
type Toolchain struct {
	Go   string `json:"go"`   // "go1.27.1"
	Node string `json:"node"` // "v24.x.y"; empty when no TypeScript entrant ran
}

// Part is one harness part of the capture.
type Part struct {
	Name  string `json:"name"`  // go, gen, ts, matrix, wedge, size, ladder, hostile, latency, exact
	Timed bool   `json:"timed"` // timed parts have rounds and an A/A judgment
	// Rounds is the most rounds that a value of the part took under the continuation rule; 0 for an
	// untimed part.
	Rounds int `json:"rounds"`
	// AAGeomean is the geomean of the part's control/head medians; 0 for an untimed part.
	AAGeomean float64 `json:"aaGeomean"`
}

// Framework is a framework of the coverage matrix and the entrants' first badge.
type Framework struct {
	ID      string `json:"id"`   // "syntaxir", "go-stdlib", "pigeon", "participle", "antlr", "tree-sitter"
	Name    string `json:"name"` // display name
	Version string `json:"version"`
	URL     string `json:"url"`
	// Reference marks the standard library: the reference SyntaxIR is measured against, whose rows
	// are reference rows wherever its output differs from the class.
	Reference bool `json:"reference"`
	// Published is false for a framework whose new results wait for the cross-tool publication
	// condition; its entrants and cells carry the marker not-yet-measured.
	Published bool `json:"published"`
}

// OutputClass is what a parse's result contains.
type OutputClass string

const (
	ClassMatching    OutputClass = "matching"     // acceptance or rejection, possibly a position
	ClassSyntaxTree  OutputClass = "syntax-tree"  // a concrete syntax tree with spans and kinds
	ClassTypedValues OutputClass = "typed-values" // values shaped by user code or actions
)

// Entrant is one way of parsing: a framework, in one language and runtime, in one variation,
// producing one output class.
type Entrant struct {
	ID        string `json:"id"` // stable, e.g. "syntaxir/go/generated/speed"
	Framework string `json:"framework"`
	// Language is "go", "typescript" or "c".
	Language string `json:"language"`
	// Runtime is the runtime badge text: "Go", "TypeScript on Node 24", "C through cgo".
	Runtime     string      `json:"runtime"`
	Variation   Variation   `json:"variation"`
	OutputClass OutputClass `json:"outputClass"`
	// Headline is true for the default configuration of a SyntaxIR entrant (limits on, spans on,
	// the default position unit) and for every entrant of another framework; false for a labelled
	// variant (limits off, Bytes, another profile).
	Headline bool `json:"headline"`
	// Configuration is the full configuration, e.g. the sxir gen options or the tool's mode.
	Configuration string `json:"configuration"`
	// Reproduce is the command that reruns this entrant's rows.
	Reproduce string `json:"reproduce"`
}

// Variation is the variation badge: a display label and its parts, for filtering.
type Variation struct {
	Label string `json:"label"` // "generated, speed profile"
	// Backend is SyntaxIR's: generated, closure, vm-recursive, vm-iterative; empty for other tools.
	Backend string `json:"backend,omitempty"`
	Profile string `json:"profile,omitempty"` // speed, size
	// Limits is "on" or "off" for SyntaxIR; empty for other tools.
	Limits        string `json:"limits,omitempty"`
	Position      string `json:"position,omitempty"` // codepoints, bytes
	DefaultValues bool   `json:"defaultValues,omitempty"`
	SourceInfo    bool   `json:"sourceInfo,omitempty"`
	// Mode is another tool's mode.
	Mode string `json:"mode,omitempty"`
}

// Grammar is a language that entrants parse.
type Grammar struct {
	ID   string `json:"id"` // "json", "calc", "python"
	Name string `json:"name"`
	// InputShape says how the inputs are made.
	InputShape string        `json:"inputShape"`
	Sources    []InputSource `json:"sources"`
}

// InputSource is where an input comes from.
type InputSource struct {
	// Kind is generated (from a seed), stored (redistributable, in the bench repository) or
	// reference (fetched by URL and version, hash-checked, never stored).
	Kind    string `json:"kind"`
	Seed    string `json:"seed,omitempty"`
	URL     string `json:"url,omitempty"`
	Version string `json:"version,omitempty"`
	Licence string `json:"licence,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	// Reproducible is false when a reference source is unavailable or its hash differs; the
	// grammar's views then carry the marker not-reproducible.
	Reproducible bool `json:"reproducible"`
}

// CoverageState is a cell of the coverage matrix.
type CoverageState string

const (
	CoverageEquivalent CoverageState = "equivalent"
	// CoverageUnchecked is a grammar measured by the existing harness whose equivalence has not
	// passed the checks of record 089's Decision 6 yet: the existing wedge grammars.
	CoverageUnchecked CoverageState = "equivalence-not-checked"
	// CoverageReference summarizes the framework's entrants on the grammar: at least one of them is
	// a reference row there, because it parses a related language or gives another output (the
	// standard library's go/parser on arithmetic, as Go expressions) or because its own conformance
	// check decides a case otherwise than SyntaxIR. Each such row says what it leaves out; an
	// entrant of the cell whose own check agrees stays ranked.
	CoverageReference      CoverageState = "reference"
	CoverageNotYetMeasured CoverageState = "not-yet-measured"
	CoverageNotWritten     CoverageState = "grammar-not-written"
	CoverageNoEquivalent   CoverageState = "no-equivalent-grammar"
)

// Coverage is one cell of the grammar-by-framework matrix.
type Coverage struct {
	Grammar   string        `json:"grammar"`
	Framework string        `json:"framework"`
	State     CoverageState `json:"state"`
	// Evidence links the differential corpus and the folded-rule list of an equivalent grammar.
	Evidence string `json:"evidence,omitempty"`
	// Checks are the differential checks of the cell's entrants against SyntaxIR: for the standard
	// library on json and csv, a conformance corpus run through both. Their differences are shown
	// with the cell and with the entrants' rows.
	Checks []ConformanceCheck `json:"checks,omitempty"`
}

// ConformanceCheck is one entrant against a SyntaxIR entrant over one differential corpus: how many
// cases the two decide alike (accept or reject), and the cases where they differ.
type ConformanceCheck struct {
	Grammar string `json:"grammar"`
	Entrant string `json:"entrant"`
	Against string `json:"against"`
	// Corpus, Source, Revision and Licence say where the cases come from.
	Corpus      string                  `json:"corpus"`
	Source      string                  `json:"source"`
	Revision    string                  `json:"revision"`
	Licence     string                  `json:"licence"`
	Cases       int                     `json:"cases"`
	Agree       int                     `json:"agree"`
	Differences []ConformanceDifference `json:"differences"`
}

// ConformanceDifference is a case where the two entrants of a check decide differently.
type ConformanceDifference struct {
	Case string `json:"case"`
	// Expect is what the corpus says: accept, reject, or either where the language leaves it open.
	Expect string `json:"expect"`
	// Entrant and Against are the verdicts: accept, reject, runaway or crash.
	Entrant        string `json:"entrant"`
	Against        string `json:"against"`
	EntrantMessage string `json:"entrantMessage,omitempty"`
	AgainstMessage string `json:"againstMessage,omitempty"`
}

// The expectations of a conformance case and the verdicts of a run.
const (
	ConformanceAccept  = "accept"
	ConformanceReject  = "reject"
	ConformanceEither  = "either"
	ConformanceRunaway = "runaway"
	ConformanceCrash   = "crash"
)

// Marker says why a value is absent.
type Marker string

const (
	MarkerNotYetMeasured   Marker = "not-yet-measured" // waits for its stage of publication
	MarkerNotMeasured      Marker = "not-measured"     // not measurable, e.g. TypeScript allocations
	MarkerNoEquivalent     Marker = "no-equivalent-grammar"
	MarkerNotWritten       Marker = "grammar-not-written"
	MarkerNotReproducible  Marker = "not-reproducible"
	MarkerNotHonoured      Marker = "not-honoured"      // cancellation not honoured before the cap
	MarkerGeneratesNothing Marker = "generates-nothing" // a size of a tool that generates no code
	// MarkerFailed: the value's measurement failed on its try and on its retry (a crash, a cap, a
	// wrong end, counts that do not agree); the row's Failure says why. The capture went on.
	MarkerFailed Marker = "failed"
)

// ValueKind is how a value was measured.
type ValueKind string

const (
	// KindTimed is the median of the rounds of the timed method, with its interval and A/A ratio.
	KindTimed ValueKind = "timed"
	// KindExact is a machine-independent value that every run of a build reproduces (compute units,
	// sizes), which has no interval.
	KindExact ValueKind = "exact"
	// KindCounted is an allocation count (allocated bytes, allocations) of one run with the
	// collector off. It does not depend on the machine, and runs of one build and input agree to
	// within the spread that Method.Runs states, not exactly. It has no interval.
	KindCounted ValueKind = "counted"
	// KindSingle is the value of one run, not repeated: the sweep's run of a rung that the timed
	// part leaves out, for the reason that the rung's Single gives. It has no interval and no A/A
	// ratio and is never cited as a timed median.
	KindSingle ValueKind = "single"
)

// SingleReason says why a rung of a hostile cell or a scaling ladder is its sweep's single run and
// not timed (Method.Runs).
type SingleReason string

const (
	// SingleEnded: the run did not complete; it ended unexpectedly, at a stop, at a cap or in a
	// crash.
	SingleEnded SingleReason = "ended"
	// SingleSlow: the sweep's parse took longer than Method.SingleAboveNs.
	SingleSlow SingleReason = "slow"
	// SingleFast: a hostile rung whose sweep parse took less than Method.SingleBelowNs.
	SingleFast SingleReason = "fast"
	// SingleWarmPeak: a scaling rung, whose timed runs repeat the parse warm, with a sweep peak above
	// Method.WarmPeakBytes.
	SingleWarmPeak SingleReason = "warm-peak"
	// SingleTimedFailed: a rung that the timed part measured, whose timed run failed on its try and
	// on its retry although the sweep's run completed; the rung's message gives the outcome.
	SingleTimedFailed SingleReason = "timed-failed"
)

// Value is one measured quantity. Exactly one of Value and Marker is set, and Kind is set exactly
// with Value.
type Value struct {
	Value *float64  `json:"value,omitempty"`
	Kind  ValueKind `json:"kind,omitempty"`
	// Lo and Hi are the 95% interval of the median of a timed measure.
	Lo *float64 `json:"lo,omitempty"`
	Hi *float64 `json:"hi,omitempty"`
	// AA is the row's A/A ratio, median(control)/median(head), of a timed measure.
	AA *float64 `json:"aa,omitempty"`
	// Rounds is the number of rounds of a timed measure: the continuation rule ends each value's
	// rounds on its own.
	Rounds int `json:"rounds,omitempty"`
	// Noisy is true when the row's A/A ratio exceeds the limit: shown, never ranked or cited.
	Noisy  bool   `json:"noisy,omitempty"`
	Marker Marker `json:"marker,omitempty"`
}

// Contest is one card of the leaderboard: the entrants of one output class on one grammar and input.
type Contest struct {
	Grammar     string      `json:"grammar"`
	InputBytes  int64       `json:"inputBytes"`
	InputName   string      `json:"inputName"`
	OutputClass OutputClass `json:"outputClass"`
	// Rows are ordered by rank, then reference and noisy rows, then marked rows.
	Rows []Row `json:"rows"`
}

// Row is one entrant in a contest.
type Row struct {
	Entrant        string `json:"entrant"`
	TimeNs         Value  `json:"timeNs"`
	BytesPerSecond Value  `json:"bytesPerSecond"` // throughput of the median time, with its interval
	AllocBytes     Value  `json:"allocBytes"`
	Allocs         Value  `json:"allocs"`
	// Rank is 1 for the fastest; tied rows share a rank. Ranks are computed over the headline
	// entrants of the class only. Exactly one of Rank and Unranked is set.
	Rank *int `json:"rank,omitempty"`
	// Unranked says why a row has no rank.
	Unranked Unranked `json:"unranked,omitempty"`
	// LeavesOut is set exactly on a reference row and says what the row leaves out on this grammar:
	// what its output lacks against the class ("a tree: it reads the tokens"), or how many cases of
	// its own conformance check it decides otherwise than SyntaxIR. Being a reference is a property
	// of an entrant on a grammar, not of the entrant: go/parser is one on arithmetic, not on Go.
	LeavesOut string `json:"leavesOut,omitempty"`
	// Tie is true when the row's difference from the next better-ranked row is within the A/A
	// spread of either; such rows share the rank.
	Tie bool `json:"tie,omitempty"`
	// VersusFastest is the comparison with the class's fastest as table text, e.g. "fastest",
	// "tied with the fastest", "1.84× the fastest's time"; set for ranked rows and for labelled
	// variants, compared with the fastest ranked row; empty otherwise, and on every row of a contest
	// without a ranked row (its headline entrants all noisy, say), which has no fastest.
	VersusFastest string `json:"versusFastest,omitempty"`
	// Failure says why a measurement of the row failed: set exactly when its time or its allocation
	// counts carry MarkerFailed.
	Failure string `json:"failure,omitempty"`
}

// Unranked is why a leaderboard row has no rank.
type Unranked string

const (
	UnrankedVariant   Unranked = "variant"                 // a labelled, non-default variant
	UnrankedReference Unranked = "reference"               // output differs from the class
	UnrankedNoisy     Unranked = "noisy"                   // A/A ratio beyond the limit
	UnrankedUnchecked Unranked = "equivalence-not-checked" // grammar not checked by Decision 6
	UnrankedMarked    Unranked = "marked"                  // no time: TimeNs carries a marker
)

// Measure names a scaling or hostile measure.
type Measure string

const (
	MeasureTime       Measure = "time"        // ns
	MeasureThroughput Measure = "throughput"  // bytes per second
	MeasurePeakMemory Measure = "peak-memory" // peak RSS bytes of the measuring process (Method.PeakMemory)
	MeasureAllocBytes Measure = "alloc-bytes" // counted
	MeasureUnits      Measure = "units"       // exact compute units (SyntaxIR only)
)

// ScalingCard is one card of the scaling section: every entrant with an equivalent grammar on one
// grammar's size ladder.
type ScalingCard struct {
	Grammar string          `json:"grammar"`
	Series  []ScalingSeries `json:"series"`
}

// ScalingSeries is one entrant's ladder on a grammar, with one fit per measure.
type ScalingSeries struct {
	Entrant string `json:"entrant"`
	Marker  Marker `json:"marker,omitempty"` // the whole series is absent
	Fits    []Fit  `json:"fits,omitempty"`
}

// Point is one rung of a ladder.
type Point struct {
	InputBytes int64 `json:"inputBytes"`
	Value      Value `json:"value"`
	// Outcome is set when the run did not complete: the last point of an entrant that stopped, was
	// killed, crashed or ended unexpectedly. The fit uses no point that ended unexpectedly.
	Outcome Outcome `json:"outcome,omitempty"`
	// Message is, for a point with an outcome, the error of a controlled stop, how the process ended,
	// or what an unexpected end did ("rejected a valid input: ..."); for an allocation count that
	// failed after its retry (Value.Marker MarkerFailed, the series' last point), why; absent for
	// any other completed point.
	Message string `json:"message,omitempty"`
	// SweepNs is, for a timed value, the parse time of the sweep's single run of the rung, which
	// admitted the rung to the timed part: at most Method.SingleAboveNs. It is absent otherwise.
	SweepNs int64 `json:"sweepNs,omitempty"`
	// Single says why the rung is its sweep's single run; absent for a timed rung.
	Single SingleReason `json:"single,omitempty"`
}

// Fit is a measure on a ladder with its slope and verdict.
type Fit struct {
	Measure Measure `json:"measure"`
	Points  []Point `json:"points"`
	// Slope is the least-squares slope of log(c(2n) − c(n)) against log n; absent with too few
	// points.
	Slope *float64 `json:"slope,omitempty"`
	// SlopeNoisy is true when an increment lies within the noise of its two points or is not
	// positive; it can hold beside any verdict, undetermined included.
	SlopeNoisy bool `json:"slopeNoisy,omitempty"`
	// FromSingleRuns is true when the slope uses a point of kind single, which a point that ended
	// unexpectedly never is.
	FromSingleRuns bool `json:"fromSingleRuns,omitempty"`
	// Bound is the slope bound of the verdict: 1.10 for time and peak memory, 1.05 for units and
	// allocated bytes, 0.10 for an edit against the document's size.
	Bound float64 `json:"bound"`
	// Verdict is proportional, grows-faster, noisy, or undetermined when fewer than two increments
	// are positive.
	Verdict string `json:"verdict"`
	// Doubling is the verdict in words: "2× input → 2.0× time".
	Doubling string `json:"doubling"`
	// WorstDoubling is the largest ratio of consecutive increments, at the doubling that starts at
	// WorstDoublingFromBytes.
	WorstDoubling          *float64 `json:"worstDoubling,omitempty"`
	WorstDoublingFromBytes int64    `json:"worstDoublingFromBytes,omitempty"`
}

// Outcome is how one hostile run ended; each run has exactly one.
type Outcome string

const (
	OutcomeCompletes      Outcome = "completes"       // the end the input calls for, a result or an ordinary syntax error, before the caps
	OutcomeUnexpectedEnd  Outcome = "unexpected-end"  // a valid input rejected or an invalid one accepted; a single run, never timed
	OutcomeControlledStop Outcome = "controlled-stop" // an error from the tool's own limit, naming the position
	OutcomeRunaway        Outcome = "runaway"         // killed at the wall-clock or memory cap
	OutcomeCrash          Outcome = "crash"           // panic, stack overflow, OOM, signal before the caps
)

// GrowthClass is the growth of a cost on a ladder.
type GrowthClass struct {
	// Class is linear, polynomial, exponential, or undetermined (too few completed rungs, or a
	// control's series that the bands of the complexity tests do not order).
	Class string `json:"class"`
	// Degree is the polynomial degree, rounded to one decimal; absent otherwise.
	Degree *float64 `json:"degree,omitempty"`
	Slope  *float64 `json:"slope,omitempty"`
	// FromSingleRuns is true when the class rests on a value of kind single.
	FromSingleRuns bool `json:"fromSingleRuns,omitempty"`
}

// Hostile is the hostile-inputs page.
type Hostile struct {
	Caps     Caps     `json:"caps"`
	Families []Family `json:"families"`
	Cases    []Case   `json:"cases"`
	// Cells are case × entrant, every pair, with a marker where the entrant has no equivalent.
	Cells   []Cell         `json:"cells"`
	Summary []ToolSummary  `json:"summary"`
	Stops   []Stop         `json:"stops"`
	Cancel  []Cancellation `json:"cancellation"`
}

// Caps are the external caps of every hostile run, per process.
type Caps struct {
	WallNs      int64 `json:"wallNs"`      // 10 s
	MemoryBytes int64 `json:"memoryBytes"` // 4 GB
	InputBytes  int64 `json:"inputBytes"`  // 64 MB
}

// Family is a family of hostile cases.
type Family struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Targets are the parsing methods it aims at: peg-packrat, ll, lr, glr, hand-written,
	// syntaxir.
	Targets   []string `json:"targets"`
	Reproduce string   `json:"reproduce"` // link to its grammars and generator
}

// Case is one hostile case: a family's input generator for one grammar, on a size ladder.
type Case struct {
	ID         string  `json:"id"`
	Family     string  `json:"family"`
	Grammar    string  `json:"grammar"`
	Generator  string  `json:"generator"`
	SizesBytes []int64 `json:"sizesBytes"`
	// Classification is SyntaxIR's classifier class of the case's grammar (Linear, Linear given an
	// environment bound, Polynomial of degree k, Unknown, Exponential).
	Classification string `json:"classification"`
	// OutsideConditions is true when the grammar is outside the conditions for linear cost.
	OutsideConditions bool `json:"outsideConditions"`
	// OtherTools states what the case means for the tools other than SyntaxIR where that is not
	// what it means for SyntaxIR: whether they face the same input, and what it does not aim at.
	OtherTools string `json:"otherTools,omitempty"`
}

// Cell is one case on one entrant: the runs of the ladder until the first run that does not
// complete, with the growth and the outcome.
type Cell struct {
	Case    string       `json:"case"`
	Entrant string       `json:"entrant"`
	Marker  Marker       `json:"marker,omitempty"` // no equivalent grammar, not yet measured
	Runs    []HostileRun `json:"runs,omitempty"`
	// Outcome is that of the first run that did not complete, or completes.
	Outcome      Outcome     `json:"outcome,omitempty"`
	TimeGrowth   GrowthClass `json:"timeGrowth"`
	MemoryGrowth GrowthClass `json:"memoryGrowth"`
	// UnitsGrowth is the growth in exact compute units, SyntaxIR only.
	UnitsGrowth *GrowthClass `json:"unitsGrowth,omitempty"`
}

// HostileRun is one hostile run.
type HostileRun struct {
	InputBytes int64   `json:"inputBytes"`
	Outcome    Outcome `json:"outcome"`
	// TimeNs is the time of the parse for a run that returned (it completed or stopped), and the
	// wall time of the process for a runaway or a crash, which never returned; PeakBytes is the peak
	// RSS of the process. Both are timed for a rung that the timed part measured, single otherwise.
	TimeNs    Value  `json:"timeNs"`
	PeakBytes Value  `json:"peakBytes"`
	Units     *int64 `json:"units,omitempty"`
	// Message is the error of a controlled stop, what an unexpected end did (with the error of a
	// rejected valid input), or the crash's first line.
	Message string `json:"message,omitempty"`
	// SweepNs is, for a timed run, the parse time of the sweep's single run of the rung, which
	// admitted the rung to the timed part: from Method.SingleBelowNs to Method.SingleAboveNs. It is
	// absent otherwise.
	SweepNs int64 `json:"sweepNs,omitempty"`
	// Single says why the rung is its sweep's single run; absent for a timed rung.
	Single SingleReason `json:"single,omitempty"`
}

// ToolSummary is one entrant's bars on the hostile page.
type ToolSummary struct {
	Entrant   string       `json:"entrant"`
	ByGrowth  []ClassCount `json:"byGrowth"`  // time growth classes, polynomial split by degree
	ByOutcome []ClassCount `json:"byOutcome"` // the five outcomes
}

// ClassCount is a number of cases in one class.
type ClassCount struct {
	Class  string   `json:"class"`
	Degree *float64 `json:"degree,omitempty"`
	Cases  int      `json:"cases"`
}

// Stop is the cost to stop of one entrant on a named case at a named size.
type Stop struct {
	Case       string  `json:"case"`
	InputBytes int64   `json:"inputBytes"`
	Entrant    string  `json:"entrant"`
	Outcome    Outcome `json:"outcome"`
	// TimeNs and PeakBytes are the time and the peak RSS at the stop or the cap, as in HostileRun.
	TimeNs    Value  `json:"timeNs"`
	PeakBytes Value  `json:"peakBytes"`
	Message   string `json:"message,omitempty"`
}

// Cancellation is an entrant's cancellation latency: from the cancel of the parse's context to its
// return. Marker not-honoured for a tool without a context or that does not return before the cap.
type Cancellation struct {
	Entrant   string `json:"entrant"`
	Case      string `json:"case"`
	LatencyNs Value  `json:"latencyNs"`
}

// Promise is SyntaxIR's promise section.
type Promise struct {
	// Classes is the table of classes of the specification's Classification at the pinned commit,
	// quoted, with Source its link (path at commit, with anchor).
	Classes []PromiseClass `json:"classes"`
	Source  string         `json:"source"`
	// ProofStatus is the introduction of the Linear Cost proof at the pinned commit, as Markdown,
	// with ProofSource its link.
	ProofStatus string    `json:"proofStatus"`
	ProofSource string    `json:"proofSource"`
	Controls    []Control `json:"controls"`
	// Held and Total count the controls with a predicted bound (every class but Unknown) and those
	// of them that hold it; ByClass splits them by predicted class.
	Held           int            `json:"held"`
	Total          int            `json:"total"`
	ByClass        []PromiseCount `json:"byClass"`
	RandomGrammars RandomCheck    `json:"randomGrammars"`
	// WorstSlopes is the worst units slope of every case set.
	WorstSlopes []WorstSlope `json:"worstSlopes"`
}

// PromiseClass is a row of the classification table.
type PromiseClass struct {
	Class   string `json:"class"`
	Promise string `json:"promise"`
}

// PromiseCount is the row of a predicted class in the count of the controls that hold it. Promise is
// true for the classes that promise a bound (Linear and Linear given an environment bound); the
// bound of the others is an estimate.
type PromiseCount struct {
	Class   string `json:"class"`
	Promise bool   `json:"promise"`
	Held    int    `json:"held"`
	Total   int    `json:"total"`
}

// Control is one complexity control: a grammar of known growth measured in exact units.
type Control struct {
	Set     string `json:"set"`
	Grammar string `json:"grammar"`
	// Predicted is the classifier's class of the grammar at the pinned commit, a class of the
	// table, with PredictedDegree its degree for Polynomial of degree k.
	Predicted       string      `json:"predicted"`
	PredictedDegree *int        `json:"predictedDegree,omitempty"`
	Points          []Point     `json:"points"` // units against input size
	Measured        GrowthClass `json:"measured"`
	// Holds is true when the measured growth stays within the predicted bound: linear for the two
	// linear classes, at most the degree for a polynomial class, any growth for Exponential. It is
	// absent for Unknown, which predicts no bound.
	Holds *bool `json:"holds,omitempty"`
}

// RandomCheck is the check of random grammars that the classifier calls Linear.
type RandomCheck struct {
	Seed     string   `json:"seed"`
	Grammars int      `json:"grammars"` // generated
	Linear   int      `json:"linear"`   // classified Linear
	Held     int      `json:"held"`     // of those, measured within the bound
	Failures []string `json:"failures,omitempty"`
}

// WorstSlope is the worst slope of a case set.
type WorstSlope struct {
	Set     string  `json:"set"`
	Measure Measure `json:"measure"`
	Slope   float64 `json:"slope"`
	Case    string  `json:"case"`
}

// Latency is one entrant's row of the latency section.
type Latency struct {
	// Kind is short (a warm parse of a short input), first-parse (the first parse in a fresh
	// process) or edit (an edit and reparse of a large Document).
	Kind       string `json:"kind"`
	Grammar    string `json:"grammar"`
	InputBytes int64  `json:"inputBytes"`
	// EditKind is same-length or length-changing for an edit; DocumentLines its document's size.
	EditKind      string `json:"editKind,omitempty"`
	DocumentLines int    `json:"documentLines,omitempty"`
	Entrant       string `json:"entrant"`
	// MedianNs and P99Ns are the median and the 99th percentile of the operations; for first-parse,
	// MedianNs is the median over processes and P99Ns carries a marker where there are too few.
	MedianNs Value `json:"medianNs"`
	P99Ns    Value `json:"p99Ns"`
	// FullReparse is true for an entrant without an incremental reparse of its own, shown as a full
	// reparse beside the Documents.
	FullReparse bool `json:"fullReparse,omitempty"`
}

// Size is what one entrant ships for one grammar.
type Size struct {
	Grammar              string `json:"grammar"`
	Entrant              string `json:"entrant"`
	GeneratedSourceBytes Value  `json:"generatedSourceBytes"`
	ProgramBytes         Value  `json:"programBytes"`
	GzipBytes            Value  `json:"gzipBytes"` // gzipped TypeScript
}

// Method is the numbers that the method section states.
type Method struct {
	// MinRounds and MaxRounds bound the rounds of a timed value, and MaxWidth is the widest interval
	// of a median, as a fraction of it, that ends them (the continuation rule: 6, 20, 0.01).
	MinRounds int     `json:"minRounds"`
	MaxRounds int     `json:"maxRounds"`
	MaxWidth  float64 `json:"maxWidth"`
	// FutileWidth ends the rounds of a value at MinRounds whose interval there is wider than this
	// fraction of its median (0.03): it is shown as measured, with its interval.
	FutileWidth float64 `json:"futileWidth"`
	Confidence  float64 `json:"confidence"` // 0.95
	AALimit     float64 `json:"aaLimit"`    // 0.015
	// AASample is the share of the unranked values of each stratum that run the A/A control arm
	// (0.25); every ranked value does. A value without it has no A/A ratio.
	AASample float64 `json:"aaSample"`
	// Bounds are the slope bounds of the verdicts by measure, and of an edit.
	Bounds    map[Measure]float64 `json:"bounds"`
	EditBound float64             `json:"editBound"`
	// ComplexityBand is the complexity tests' ceiling on a doubling ratio of a linear cost (2^1.15).
	ComplexityBand float64 `json:"complexityBand"`
	// PromiseHolds defines, as Markdown, when a complexity control holds its predicted class.
	PromiseHolds string `json:"promiseHolds"`
	// PeakMemory states, as Markdown, what a peak-memory value covers: the peak resident set of the
	// process that measured it, over its one parse for a hostile or a sweep run, and over the first
	// parse and its warm repeats for a timed scaling rung.
	PeakMemory string `json:"peakMemory"`
	// SingleAboveNs is the longest parse of a rung's sweep run that the timed part measures again: a
	// rung whose sweep parse took longer is shown as its single run, never timed (1 s).
	SingleAboveNs int64 `json:"singleAboveNs"`
	// SingleBelowNs is the shortest parse of a hostile rung's sweep run that the timed part measures
	// again: a hostile rung whose sweep parse took less is shown as its single run (50 ms).
	SingleBelowNs int64 `json:"singleBelowNs"`
	// HostileRounds is the fixed number of rounds of a timed hostile rung (6): hostile times are
	// shown, never ranked, so their rounds do not go on to narrow the interval.
	HostileRounds int `json:"hostileRounds"`
	// WarmPeakBytes is the largest sweep peak of a scaling rung that the timed part measures again,
	// half the memory cap: a warm run holds the previous parse's garbage while the next parse builds
	// its own, and can reach twice the peak of the sweep's single parse.
	WarmPeakBytes int64 `json:"warmPeakBytes"`
	// Runs states, as Markdown, what a run times: the parse after an untimed preparing parse for a
	// single run, the repeats of a warm run, where the allocated bytes of a leaderboard row come
	// from, and why a rung stays a single run.
	Runs string `json:"runs"`
	// Rounds states, as Markdown, the continuation rule of a timed value: the rounds it takes and
	// the conditions that call for another, which the numbers above bound.
	Rounds string `json:"rounds"`
}

// RankedFrameworks are the frameworks whose rows may take a rank. Until SyntaxIR leads the Go
// standard library on the stdlib rows, the board compares no other tool: the rows of every other
// framework are unranked, whatever their measurement. Lifting this hold is a change of this list.
var RankedFrameworks = []string{"syntaxir", "go-stdlib"}

// CheckedGrammars are the grammars with a published differential corpus. Another framework's cell
// on one of them is equivalent only with a check over that corpus, not on the strength of its
// evidence text alone.
var CheckedGrammars = []string{"json", "csv"}

// The classes of the classification table of the specification that a control can predict.
const (
	ClassLinear      = "Linear"
	ClassLinearEnv   = "Linear given an environment bound"
	ClassPolynomial  = "Polynomial of degree k"
	ClassUnknown     = "Unknown"
	ClassExponential = "Exponential"
)

// PromiseClasses says of each class with a bound whether the bound is a promise.
var PromiseClasses = map[string]bool{ClassLinear: true, ClassLinearEnv: true, ClassPolynomial: false, ClassExponential: false}
