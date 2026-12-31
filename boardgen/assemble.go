package boardgen

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/conformance"
	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
	"github.com/syntaxir/bench/scaling"
	"github.com/syntaxir/bench/stats"
)

// Capture is the raw files of one capture that a board is built from, with the texts of the
// specification at its commit that it quotes.
type Capture struct {
	// Timed are the results of the timed parts by part: go (results.txt), ts, wedge, hostile and
	// scaling (results-PART.txt or .jsonl).
	Timed map[string][]byte
	// HostileSweep and ScalingSweep are the sweeps that the hostile and scaling parts timed.
	HostileSweep, ScalingSweep []byte
	// Alloc is results-alloc.txt, the allocation counts of the go and wedge parts' rows (ReadAllocs).
	Alloc []byte
	// Size is results-size.txt; Promise promise.json; Classes classes.json (Classes); Conformance
	// conformance.json, the standard library's differential checks (conformance.Result).
	Size, Promise, Classes, Conformance []byte
	// Parsing and Proof are spec/runtime/parsing.md and spec/proofs/linear-cost.md at the commit;
	// WedgeGoMod is the harness's wedge/go.mod.
	Parsing, Proof, WedgeGoMod []byte
	Repos                      Repositories
	// Rerun is the command that reruns the whole capture.
	Rerun string
}

// timedOrder are the timed parts of a board, in the order of its Run section.
var timedOrder = []string{"go", "ts", "wedge", "hostile", "scaling"}

// Classification is the classifier's class of a grammar, as sxir lint -classify -f json reports it.
type Classification struct {
	Class  string `json:"class"`
	Degree int    `json:"degree,omitempty"`
}

// label returns the class as the specification's table names it, with the degree of a polynomial.
func (c Classification) label() (string, bool, error) {
	l, ok := exportClasses[c.Class]
	if !ok {
		return "", false, fmt.Errorf("unknown class %q", c.Class)
	}
	inside := l == board.ClassLinear || l == board.ClassLinearEnv
	if l == board.ClassPolynomial {
		if c.Degree < 2 {
			return "", false, fmt.Errorf("polynomial class of degree %d", c.Degree)
		}
		l = strings.Replace(l, "k", strconv.Itoa(c.Degree), 1)
	}
	return l, inside, nil
}

// Build builds a board from a capture. It does not validate it; Validate does.
func Build(c Capture) (*board.Board, error) {
	var headers []PartHeader
	for _, p := range timedOrder {
		data, ok := c.Timed[p]
		if !ok {
			return nil, fmt.Errorf("the capture has no %s part", p)
		}
		headers = append(headers, PartHeader{Name: p, Header: ReadHeader(data)})
	}
	run, err := RunOf(headers, c.Repos, c.Rerun)
	if err != nil {
		return nil, err
	}
	b := &board.Board{Schema: board.SchemaVersion, Run: run}

	// The leaderboard.
	if h := ReadHeader(c.Alloc); h.One("commit-sha") != run.SyntaxIR.Commit || h.One("harness-sha") != run.Harness.Commit {
		return nil, fmt.Errorf("the alloc part measured %q with harness %q, the capture %s with %s",
			h.One("commit-sha"), h.One("harness-sha"), run.SyntaxIR.Commit, run.Harness.Commit)
	}
	allocs, err := ReadAllocs(c.Alloc)
	if err != nil {
		return nil, err
	}
	var parts []Part
	for _, p := range []string{"go", "ts", "wedge"} {
		part := Part{Name: p, Rows: ReadBenchfmt(c.Timed[p]), Failed: ReadFailed(ReadHeader(c.Timed[p]))}
		if p != "ts" {
			if part.Allocs = allocs[p]; part.Allocs == nil {
				return nil, fmt.Errorf("the alloc part has no counts of the %s part", p)
			}
		}
		parts = append(parts, part)
	}
	size, err := InputSizes(headers[:3])
	if err != nil {
		return nil, err
	}
	var conf conformance.Result
	if err := json.Unmarshal(c.Conformance, &conf); err != nil {
		return nil, fmt.Errorf("conformance.json: %w", err)
	}
	if conf.Schema != conformance.Schema {
		return nil, fmt.Errorf("conformance.json: schema %d, want %d", conf.Schema, conformance.Schema)
	}
	references := References(conf.Checks)
	if b.Leaderboard, err = Leaderboard(parts, size, references); err != nil {
		return nil, err
	}

	// The fresh-process parts.
	hl, err := ladder(c.HostileSweep, c.Timed["hostile"], hostile.Corpus())
	if err != nil {
		return nil, fmt.Errorf("hostile: %w", err)
	}
	sl, err := ladder(c.ScalingSweep, c.Timed["scaling"], scaling.Corpus())
	if err != nil {
		return nil, fmt.Errorf("scaling: %w", err)
	}
	if b.Scaling, err = ScalingCards(sl); err != nil {
		return nil, err
	}
	if b.Hostile, err = hostilePage(c, hl); err != nil {
		return nil, err
	}

	// Latency.
	lines, err := strconv.Atoi(headers[0].Header.One("document-lines"))
	if err != nil {
		return nil, fmt.Errorf("go: document-lines %q", headers[0].Header.One("document-lines"))
	}
	docs := map[string]int64{}
	for _, l := range headers[0].Header["input"] {
		in, err := readInput(l)
		if err != nil {
			return nil, fmt.Errorf("go: %w", err)
		}
		if name, ok := strings.CutPrefix(in.Name, "document/"); ok {
			docs[name] = in.Bytes
		}
	}
	edits, err := EditLatencies(parts[0].Rows, lines, docs)
	if err != nil {
		return nil, err
	}
	warm, err := WarmLatencies(sl)
	if err != nil {
		return nil, err
	}
	b.Latency = append(warm, edits...)

	// Sizes, promise, method.
	sizes, commit, err := Sizes(c.Size)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(run.SyntaxIR.Commit, commit) || commit == "" {
		return nil, fmt.Errorf("the size part measured %q, the capture %s", commit, run.SyntaxIR.Commit)
	}
	b.Sizes = sizes
	at := func(path string) string { return c.Repos.SyntaxIR + "/blob/" + run.SyntaxIR.Commit + "/" + path }
	if b.Promise, err = Promise(c.Promise, PromiseSources{Parsing: c.Parsing, Proof: c.Proof,
		ParsingLink: at("spec/runtime/parsing.md"), ProofLink: at("spec/proofs/linear-cost.md")}); err != nil {
		return nil, err
	}
	b.Method = Method(hasLayouts(c))

	// The catalogue of what the views name.
	if b.Entrants, err = entrants(b, run.Toolchains.Node); err != nil {
		return nil, err
	}
	if b.Frameworks, err = Frameworks(b.Entrants, Versions{SyntaxIR: run.SyntaxIR.Commit[:12], Go: run.Toolchains.Go,
		Modules: ModuleVersions(c.WedgeGoMod)}); err != nil {
		return nil, err
	}
	if b.Grammars, err = grammars(b); err != nil {
		return nil, err
	}
	if b.Coverage, err = Coverage(b.Grammars, b.Frameworks, conf.Checks); err != nil {
		return nil, err
	}
	withhold(b)
	return b, nil
}

// ladder reads a corpus's sweep and its timed part: the timed runs of its rungs, without the
// cancellation runs, and the admission of its timed part, with the warm time that the timed part's
// header gives (the corpus's default without one).
func ladder(sweepData, timedData []byte, corpus freshproc.Corpus) (Ladder, error) {
	sweep, err := freshproc.ReadRuns(sweepData)
	if err != nil {
		return Ladder{}, err
	}
	all, err := freshproc.ReadRuns(timedData)
	if err != nil {
		return Ladder{}, err
	}
	var timed []freshproc.Run
	for _, r := range all {
		if r.CancelAfterNs == 0 {
			timed = append(timed, r)
		}
	}
	warm := corpus.Warm
	if w := ReadHeader(timedData).One("warm"); w != "" {
		if warm, err = time.ParseDuration(w); err != nil {
			return Ladder{}, fmt.Errorf("warm %q: %w", w, err)
		}
	}
	// The runs record the bytes they parsed; the input lines record their digests. Every run's
	// input must be one that a line names, and the input that the corpus's generator makes at a
	// ladder size.
	steps := NewSteps()
	if err := steps.CheckInputs(corpus.Name+" sweep", sweepData, corpus.Cases, sweep); err != nil {
		return Ladder{}, err
	}
	if err := steps.CheckInputs(corpus.Name+" timed", timedData, corpus.Cases, all); err != nil {
		return Ladder{}, err
	}
	return Ladder{Cases: corpus.Cases, Entrants: freshproc.Entrants, Sweep: sweep, Timed: timed,
		Step:  steps.Step,
		Floor: corpus.SingleBelow, PeakLimit: freshproc.WarmPeakLimit(freshproc.DefaultCaps, warm)}, nil
}

// hostilePage builds the hostile-inputs page: the caps, families and cases, a cell per case and
// entrant (and per other framework of the board, not yet measured), the summaries, the stops at
// the first rung of each case where an entrant stopped, and the cancellation latencies.
func hostilePage(c Capture, l Ladder) (board.Hostile, error) {
	var classes map[string]Classification
	if err := json.Unmarshal(c.Classes, &classes); err != nil {
		return board.Hostile{}, fmt.Errorf("classes.json: %w", err)
	}
	caps := freshproc.DefaultCaps
	h := board.Hostile{Caps: board.Caps{WallNs: caps.Wall.Nanoseconds(), MemoryBytes: caps.MemoryBytes, InputBytes: int64(caps.InputBytes)}}
	harness := c.Repos.Harness + "/blob/" + ReadHeader(c.Timed["hostile"]).One("harness-sha") + "/hostile/cases.go"
	for _, f := range hostile.Families {
		h.Families = append(h.Families, board.Family{ID: f.ID, Name: f.Name, Description: f.Description, Targets: f.Targets, Reproduce: harness})
	}
	cells, err := HostileCells(l)
	if err != nil {
		return board.Hostile{}, err
	}
	for _, cs := range l.Cases {
		cl, ok := classes[cs.Grammar]
		if !ok {
			return board.Hostile{}, fmt.Errorf("classes.json: no class of %s", cs.Grammar)
		}
		label, inside, err := cl.label()
		if err != nil {
			return board.Hostile{}, fmt.Errorf("classes.json: %s: %w", cs.Grammar, err)
		}
		bc := board.Case{ID: cs.ID, Family: cs.Family, Grammar: cs.Grammar, Generator: cs.Shape, Classification: label,
			OutsideConditions: !inside, OtherTools: cs.OtherTools}
		var stopped int64 = math.MaxInt64
		for _, cell := range cells {
			if cell.Case != cs.ID {
				continue
			}
			for _, r := range cell.Runs {
				if !slices.Contains(bc.SizesBytes, r.InputBytes) {
					bc.SizesBytes = append(bc.SizesBytes, r.InputBytes)
				}
				if r.Outcome != board.OutcomeCompletes && r.Outcome != board.OutcomeUnexpectedEnd {
					stopped = min(stopped, r.InputBytes)
				}
			}
		}
		slices.Sort(bc.SizesBytes)
		h.Cases = append(h.Cases, bc)
		if stopped != math.MaxInt64 {
			h.Stops = append(h.Stops, Stops(cells, cs.ID, stopped)...)
		}
	}
	var ids []string
	for _, e := range l.Entrants {
		ids = append(ids, e.ID)
	}
	// The other frameworks of the board have no runner of the fresh-process parts yet.
	for _, id := range []string{"pigeon/go", "participle/go"} {
		for _, cs := range l.Cases {
			cells = append(cells, board.Cell{Case: cs.ID, Entrant: id, Marker: board.MarkerNotYetMeasured})
		}
		ids = append(ids, id)
	}
	h.Cells = cells
	h.Summary = Summaries(cells, ids)
	cancel, err := freshproc.ReadRuns(c.Timed["hostile"])
	if err != nil {
		return board.Hostile{}, err
	}
	var runs []freshproc.Run
	for _, r := range cancel {
		if r.CancelAfterNs != 0 {
			runs = append(runs, r)
		}
	}
	if h.Cancel, err = Cancellations(runs, hostile.DefaultCancellation, l.Entrants); err != nil {
		return board.Hostile{}, err
	}
	return h, nil
}

// Method returns the method section: the continuation rule, the bounds of the verdicts and the
// definition of a control that holds. layouts says that every Go benchmark of the capture ran a
// function order per arm and round (hasLayouts).
func Method(layouts bool) board.Method {
	r := stats.BoardContinuation
	bounds := map[board.Measure]float64{}
	for m, v := range Bounds {
		bounds[m] = v
	}
	return board.Method{MinRounds: r.MinRounds, MaxRounds: r.MaxRounds, MaxWidth: r.MaxWidth, FutileWidth: r.FutileWidth,
		Confidence: stats.Confidence, AALimit: r.AALimit, AASample: r.AASample, Bounds: bounds, EditBound: EditBound,
		ComplexityBand: math.Round(math.Pow(2, 1.15)*1e4) / 1e4, PromiseHolds: PromiseHolds, PeakMemory: PeakMemory,
		Rounds: Rounds(r, layouts), SingleAboveNs: freshproc.TimedLimit.Nanoseconds(), SingleBelowNs: stats.BoardSingleBelow.Nanoseconds(),
		HostileRounds: stats.BoardHostile.MaxRounds,
		WarmPeakBytes: freshproc.WarmPeakLimit(freshproc.DefaultCaps, time.Second), Runs: Runs}
}

// hasLayouts reports whether the parts of c that run Go benchmarks ran a function order per arm and
// round, as the "layouts" line of their headers states. A capture of an older cmd/timed has none.
func hasLayouts(c Capture) bool {
	for _, part := range []string{"go", "wedge"} {
		if len(ReadHeader(c.Timed[part])["layouts"]) == 0 {
			return false
		}
	}
	return true
}

// Rounds states the continuation rule r for the method section, and with layouts that every round
// ran a function order of its own.
func Rounds(r stats.Continuation, layouts bool) string {
	s := fmt.Sprintf("Every timed value is measured in interleaved rounds and takes at least %d rounds and at most %d. "+
		"After each round from the %dth, it takes another while any of these holds: the 95%% interval of its median is "+
		"wider than %g%% of the median; the ratio of its A/A control's median to head's is more than %g%% from 1; or, "+
		"in a ranked contest, its interval overlaps a neighbour's where the A/A spread does not already tie the two. ",
		r.MinRounds, r.MaxRounds, r.MinRounds, r.MaxWidth*100, r.AALimit*100)
	if r.FutileWidth > 0 {
		s += fmt.Sprintf("A value whose interval is wider than %g%% of its median after %d rounds stops there: within %d rounds "+
			"it would not narrow to %g%%. ", r.FutileWidth*100, r.MinRounds, r.MaxRounds, r.MaxWidth*100)
	}
	s += fmt.Sprintf("At %d rounds a value stops whatever holds. A value that stops before its interval is %g%% wide is "+
		"shown as measured, with its interval and the rounds it took. ", r.MaxRounds, r.MaxWidth*100)
	s += fmt.Sprintf("A timed hostile rung, whose time is shown and never ranked, takes exactly %d rounds instead. ", stats.BoardHostile.MaxRounds)
	if r.AASample > 0 && r.AASample < 1 {
		s += fmt.Sprintf("Each round runs head and, for every ranked value and for %g%% of the other values of each "+
			"benchmark or entrant, spread evenly over them, an A/A control of the same code; a value without the control "+
			"has no A/A ratio, and the A/A judgment of a part rests on the values with it.", r.AASample*100)
	} else {
		s += "Each round runs head and an A/A control of the same code once."
	}
	if layouts {
		s += " Each round of a Go benchmark, in each arm, runs a binary whose functions the linker placed in an order of their own, " +
			"so that the intervals and the A/A ratios hold the effect of the placement of the code."
	}
	return s
}

// EditBound is the bound on the slope of the cost of an edit against the document's size.
const EditBound = 0.10

// entrants returns the entrants that the views name, SyntaxIR's first, each with the command that
// reruns the parts that measure it.
func entrants(b *board.Board, node string) ([]board.Entrant, error) {
	parts := map[string][]string{}
	add := func(id, part string) {
		if !slices.Contains(parts[id], part) {
			parts[id] = append(parts[id], part)
		}
	}
	for _, c := range b.Leaderboard {
		for _, r := range c.Rows {
			add(r.Entrant, partOf(r.Entrant))
		}
	}
	for _, sc := range b.Scaling {
		for _, s := range sc.Series {
			add(s.Entrant, "scaling")
		}
	}
	for _, c := range b.Hostile.Cells {
		add(c.Entrant, "hostile")
	}
	for _, l := range b.Latency {
		p := "scaling"
		if l.Kind == "edit" {
			p = "go"
		}
		add(l.Entrant, p)
	}
	for _, s := range b.Sizes {
		add(s.Entrant, "size")
	}
	var out []board.Entrant
	for id, ps := range parts {
		e, err := EntrantOf(id, node)
		if err != nil {
			return nil, err
		}
		slices.Sort(ps)
		e.Reproduce = "go run ./cmd/timed -main SYNTAXIR -continuation -parts " + strings.Join(ps, ",")
		out = append(out, e)
	}
	rank := map[string]int{}
	for i, f := range frameworkInfo {
		rank[f.f.ID] = i
	}
	slices.SortFunc(out, func(a, b board.Entrant) int {
		return cmp.Or(cmp.Compare(rank[a.Framework], rank[b.Framework]), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// partOf returns the timed part of a leaderboard entrant's rows.
func partOf(id string) string {
	switch {
	case strings.HasPrefix(id, "syntaxir/ts/"):
		return "ts"
	case strings.HasPrefix(id, "pigeon/"), strings.HasPrefix(id, "participle/"), id == "syntaxir/go/generated/limits-off":
		return "wedge"
	}
	return "go"
}

// grammarOrder is the order of the board's grammars.
var grammarOrder = []string{"json", "csv", "xml", "golang", "calc-operators", "calc-leftrec", "minilang", "outline", "calc", "filter",
	"json-recover", "cel", "cue", "duckdb", "python", "typescript", "yaml"}

// grammars returns the grammars that the views name, in grammarOrder.
func grammars(b *board.Board) ([]board.Grammar, error) {
	used := map[string]bool{}
	for _, c := range b.Leaderboard {
		used[c.Grammar] = true
	}
	for _, sc := range b.Scaling {
		used[sc.Grammar] = true
	}
	for _, c := range b.Hostile.Cases {
		used[c.Grammar] = true
	}
	for _, l := range b.Latency {
		used[l.Grammar] = true
	}
	for _, s := range b.Sizes {
		used[s.Grammar] = true
	}
	var out []board.Grammar
	for _, id := range grammarOrder {
		if !used[id] {
			continue
		}
		g, err := GrammarOf(id)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
		delete(used, id)
	}
	for id := range used {
		return nil, fmt.Errorf("grammar %s: not in the catalogue", id)
	}
	return out, nil
}
