package freshproc

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/internal/probe"
	"github.com/syntaxir/bench/stats"
)

// Corpus is what a command of this package runs: a corpus of cases, its cancellation runs if it
// has any, and how its timed part times a parse.
type Corpus struct {
	// Name names the command in its messages.
	Name  string
	Cases []Case
	// Cancellation is the corpus's cancellation part; nil for none.
	Cancellation *Cancellation
	// Warm is the default of -warm: 0 times one parse per run, above 0 the parse repeated warm.
	Warm time.Duration
	// Rule is the continuation rule of the corpus's timed part.
	Rule stats.Continuation
	// SingleBelow is the floor of a timed rung: a rung whose sweep parse took less stays its single
	// run (0: none).
	SingleBelow time.Duration
}

// Main runs the command of a corpus with the arguments: a part of it (-part sweep, cancel or
// timed), with the runners built against a SyntaxIR checkout (-main), writing one JSON line per run
// (-out). It is run from the root of the harness.
func Main(corpus Corpus, args []string) error {
	fl := flag.NewFlagSet(corpus.Name, flag.ExitOnError)
	root := fl.String("main", "", "the SyntaxIR checkout (required)")
	out := fl.String("out", "", "the file of the runs, one JSON line each (required)")
	work := fl.String("work", "", "the work directory (default: a temporary one, removed at the end)")
	cases := fl.String("cases", "", "the cases, comma-separated (default: all)")
	entrants := fl.String("entrants", "", "the entrants, comma-separated (default: all)")
	part := fl.String("part", "sweep", "the part to run: sweep, cancel or timed")
	sweepFile := fl.String("sweep", "", "for -part timed, the runs of the sweep whose rungs it measures")
	node := fl.String("node", "node", "the node command that runs the TypeScript entrant")
	warm := fl.Duration("warm", corpus.Warm, "for -part timed, repeat each parse warm for this long after the first and time the repeats (0: one parse per run)")
	maxBytes := fl.Int("max", DefaultCaps.InputBytes, "the largest input of a ladder, at most the input cap")
	fresh := fl.Bool("fresh", false, "start -out over instead of resuming it")
	fl.Parse(args)
	if *root == "" || *out == "" {
		fl.Usage()
		return fmt.Errorf("-main and -out are required")
	}
	if *part != "sweep" && *part != "cancel" && *part != "timed" {
		return fmt.Errorf("-part %q: want sweep, cancel or timed", *part)
	}
	if *part == "cancel" && corpus.Cancellation == nil {
		return fmt.Errorf("the %s corpus has no cancellation part", corpus.Name)
	}
	if (*part == "timed") != (*sweepFile != "") {
		return fmt.Errorf("-sweep goes with -part timed, and only with it")
	}
	if *warm != corpus.Warm && *part != "timed" {
		return fmt.Errorf("-warm goes with -part timed, and only with it")
	}
	var units []Unit
	if *part == "timed" {
		runs, err := readRuns(*sweepFile)
		if err != nil {
			return err
		}
		if units, err = CorpusUnits(corpus, runs, DefaultCaps, *warm); err != nil {
			return err
		}
	}
	caps := DefaultCaps
	if *maxBytes > caps.InputBytes {
		return fmt.Errorf("-max %d is above the input cap %d", *maxBytes, caps.InputBytes)
	}
	caps.InputBytes = *maxBytes
	var cs []Case
	if *cases == "" {
		cs = corpus.Cases
	} else {
		for _, id := range strings.Split(*cases, ",") {
			c, ok := caseByID(corpus.Cases, id)
			if !ok {
				return fmt.Errorf("unknown case %q", id)
			}
			cs = append(cs, c)
		}
	}
	var es []Entrant
	if *entrants == "" {
		es = Entrants
	} else {
		for _, id := range strings.Split(*entrants, ",") {
			e, ok := EntrantByID(id)
			if !ok {
				return fmt.Errorf("unknown entrant %q", id)
			}
			es = append(es, e)
		}
	}
	harness, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(harness, "parserun", "go.mod")); err != nil {
		return fmt.Errorf("run it from the root of the harness: %w", err)
	}
	absRoot, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	dir := *work
	if dir == "" {
		if dir, err = os.MkdirTemp("", corpus.Name+"-"); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	}
	fmt.Fprintln(os.Stderr, "building the runners against", absRoot)
	rn, err := Prepare(harness, absRoot, dir, *node)
	if err != nil {
		return err
	}
	// -out is the part's journal: a run is written whole and synced as it ends, so that a part that
	// stops resumes from its runs (Sweep.Done). Its manifest names what the runs measured; a
	// rerun with another refuses to mix with them, unless -fresh.
	commit, harnessCommit := gitHead(absRoot), gitHead(harness)
	manifest, err := sweepManifest(corpus, *part, absRoot, rn.PGO, commit, harnessCommit, caps, *warm, *cases, *entrants)
	if err != nil {
		return err
	}
	j, atoms, notes, err := journal.Open(*out, manifest, *fresh)
	if err != nil {
		return err
	}
	defer j.Close()
	done, err := ReadJournal(atoms)
	if err != nil {
		return fmt.Errorf("%s: %w", *out, err)
	}
	if *part == "timed" {
		// The failures that ended a stopped part are tried again, not replayed.
		done = DropTrailingFailures(done)
	}
	have := map[string]bool{}
	for _, n := range notes {
		if strings.HasPrefix(n, "# ended: ") {
			fmt.Fprintf(os.Stderr, "%s has ended; -fresh runs it again\n", *out)
			return nil
		}
		k, _, _ := strings.Cut(n, ": ")
		have[k] = true
		if k == "# input" {
			have[n] = true
		}
	}
	if len(atoms) > 0 {
		fmt.Fprintf(os.Stderr, "resuming %s after %d runs\n", *out, len(done))
	}
	// The header names what the runs measured, so that a board can check that a sweep belongs to
	// the capture that times its rungs. A stop while it was written leaves some of its lines: the
	// others are written now.
	for _, l := range []string{"# corpus: " + corpus.Name, "# part: " + *part, "# commit-sha: " + commit,
		"# harness-sha: " + harnessCommit, "# started: " + time.Now().Format(time.RFC3339)} {
		if k, _, _ := strings.Cut(l, ": "); !have[k] {
			if err := j.Append(l); err != nil {
				return err
			}
		}
	}
	s := Sweep{Runner: rn, Root: absRoot, Harness: harness, Caps: caps, Dir: dir, Done: map[string]Run{}, RecordInput: func(line string) error {
		// An input that a stopped part already wrote is in the header once.
		if l := "# input: " + line; !have[l] {
			have[l] = true
			return j.Append(l)
		}
		return nil
	}, Emit: func(r Run) error {
		cancel := ""
		if r.CancelNs != nil {
			cancel = fmt.Sprintf(" canceled in %.3f ms", float64(*r.CancelNs)/1e6)
		}
		fmt.Fprintf(os.Stderr, "%s %s %d: %s %s %.3fs %d MB%s %s\n", r.Case, r.Entrant, r.InputBytes, r.Outcome, r.End,
			float64(r.WallNs)/1e9, r.PeakBytes>>20, cancel, r.Message)
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		return j.Append(string(line))
	}}
	for _, r := range done {
		s.Done[RunKey(r)] = r
	}
	switch *part {
	case "cancel":
		control, cerr := Control(rn, dir)
		if cerr != nil {
			return cerr
		}
		err = s.Cancel(control, *corpus.Cancellation, es)
	case "timed":
		control, cerr := Control(rn, dir)
		if cerr != nil {
			return cerr
		}
		units = selectUnits(units, cs, es)
		fmt.Fprintf(os.Stderr, "timing %d rungs by %+v\n", len(units), corpus.Rule)
		err = s.Timed(control, corpus.Rule, units, *warm)
	default:
		err = s.Run(cs, es)
	}
	if err != nil {
		return err
	}
	// The journal is the part's output: the failed runs that a resumed part tried again leave it.
	if err := j.Collapse(journalKey); err != nil {
		return err
	}
	if err := j.Append("# ended: " + time.Now().Format(time.RFC3339)); err != nil {
		return err
	}
	return j.Close()
}

// gitHead returns the full commit of the checkout at dir, with " (with uncommitted changes)" when
// its tracked files differ from it, or "unknown".
func gitHead(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	head := strings.TrimSpace(string(out))
	if st, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--untracked-files=no").Output(); err != nil || len(st) > 0 {
		head += " (with uncommitted changes)"
	}
	return head
}

// readRuns reads a file of runs (ReadRuns).
func readRuns(path string) ([]Run, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	runs, err := ReadRuns(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return runs, nil
}

// ReadRuns reads runs, one JSON line each, skipping empty lines and the "# key: value" lines of a
// header. It refuses a field that Run does not have and an outcome that is not one of the five, so
// that a record of another format is never read as a run that completed.
//
// It refuses two runs of one key (RunKey): a part's output holds one outcome per key, and a board
// that read both would count the key twice.
func ReadRuns(data []byte) ([]Run, error) {
	runs, err := parseRuns(data)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range runs {
		if k := RunKey(r); seen[k] {
			return nil, fmt.Errorf("%s %s %d: two runs of arm %q round %d (cancel after %d ns)", r.Case, r.Entrant, r.InputBytes, r.Arm, r.Round, r.CancelAfterNs)
		} else {
			seen[k] = true
		}
	}
	return runs, nil
}

// ReadJournal reads the runs of a part's journal (the atoms that journal.Open returns): a run that a
// resumed part tried again replaces the run of its key that failed, in that run's place
// (journal.LastPerKey), so that every key has one outcome.
func ReadJournal(atoms []string) ([]Run, error) {
	runs, err := parseRuns([]byte(strings.Join(atoms, "\n")))
	if err != nil {
		return nil, err
	}
	return journal.LastPerKey(runs, RunKey), nil
}

// journalKey is the RunKey of a journal's atom, for journal.Collapse.
func journalKey(atom string) (string, error) {
	runs, err := parseRuns([]byte(atom))
	if err != nil || len(runs) != 1 {
		return "", fmt.Errorf("an atom that is not one run: %q", atom)
	}
	return RunKey(runs[0]), nil
}

// parseRuns reads runs as ReadRuns does, a key any number of times.
func parseRuns(data []byte) ([]Run, error) {
	var runs []Run
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var r Run
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		if dec.More() {
			return nil, fmt.Errorf("line %d: data after the run", i+1)
		}
		switch r.Outcome {
		case Completes, UnexpectedEnd, ControlledStop, Runaway, Crash:
		default:
			return nil, fmt.Errorf("line %d: unknown outcome %q", i+1, r.Outcome)
		}
		runs = append(runs, r)
	}
	return runs, nil
}

// Capture runs the timed parts of a corpus against the SyntaxIR checkout at root, with the
// runners built into work: its cancellation runs, if it has any, and the timed runs of the rungs
// that CorpusUnits admits from the sweep, a parse repeated warm for warm after the first above 0.
// Each run goes to emit, and the InputLine of each input that the runs parse to input. The runs of
// done, of a part that stopped, are not run again (Sweep.Done), and check is called before every
// round (Sweep.Check). built is called with the runners' binaries, head's and control's, and the
// profile they are built with, before the first run. It is how a capture of the board times a corpus.
func Capture(corpus Corpus, harness, root, work, node string, sweep []Run, warm time.Duration, emit func(Run) error, input func(string) error,
	done []Run, check func() error, built func(arm, bin, pgo string) error) error {
	return capture(corpus, sweep, warm, func() (Sweep, Runner, error) {
		rn, err := Prepare(harness, root, work, node)
		if err != nil {
			return Sweep{}, Runner{}, err
		}
		control, err := Control(rn, work)
		if err != nil {
			return Sweep{}, Runner{}, err
		}
		for _, a := range []struct{ arm, bin string }{{ArmHead, rn.Bin}, {ArmControl, control.Bin}} {
			if err := built(a.arm, a.bin, rn.PGO); err != nil {
				return Sweep{}, Runner{}, err
			}
		}
		s := Sweep{Runner: rn, Root: root, Harness: harness, Caps: DefaultCaps, Dir: work, Emit: emit, RecordInput: input,
			Done: map[string]Run{}, Check: check}
		for _, r := range done {
			s.Done[RunKey(r)] = r
		}
		return s, control, nil
	})
}

// capture is Capture with the runners from prepare: the head's sweep and the control runner.
func capture(corpus Corpus, sweep []Run, warm time.Duration, prepare func() (Sweep, Runner, error)) error {
	if corpus.Rule.MaxRounds < 1 {
		return fmt.Errorf("the %s corpus has no continuation rule", corpus.Name)
	}
	units, err := CorpusUnits(corpus, sweep, DefaultCaps, warm)
	if err != nil {
		return err
	}
	s, control, err := prepare()
	if err != nil {
		return err
	}
	if corpus.Cancellation != nil {
		if err := s.Cancel(control, *corpus.Cancellation, Entrants); err != nil {
			return err
		}
	}
	return s.Timed(control, corpus.Rule, units, warm)
}

// selectUnits keeps the units of the cases and entrants.
func selectUnits(units []Unit, cs []Case, es []Entrant) []Unit {
	caseOK, entrantOK := map[string]bool{}, map[string]bool{}
	for _, c := range cs {
		caseOK[c.ID] = true
	}
	for _, e := range es {
		entrantOK[e.ID] = true
	}
	var kept []Unit
	for _, u := range units {
		if caseOK[u.Case.ID] && entrantOK[u.Entrant.ID] {
			kept = append(kept, u)
		}
	}
	return kept
}

func caseByID(cases []Case, id string) (Case, bool) {
	for _, c := range cases {
		if c.ID == id {
			return c, true
		}
	}
	return Case{}, false
}

// sweepManifest names what the runs of a sweep's journal measured, the build flags of the checkout at
// root and the profile pgo of the runner among them, so that a journal of other builds is not resumed.
func sweepManifest(corpus Corpus, part, root, pgo, commit, harnessCommit string, caps Caps, warm time.Duration, cases, entrants string) (string, error) {
	flags, err := probe.BuildFlags(root)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("corpus=%s part=%s commit-sha=%s harness-sha=%s go=%s goflags=%q pgo=%s %s max=%d warm=%s cases=%s entrants=%s",
		corpus.Name, part, commit, harnessCommit, runtime.Version(), probe.RecordedFlags(flags), pgo, MachineID(), caps.InputBytes, warm, cases, entrants), nil
}
