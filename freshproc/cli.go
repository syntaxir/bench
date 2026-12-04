package freshproc

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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
		if units, err = TimedUnits(runs, corpus.Cases); err != nil {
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
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	s := Sweep{Runner: rn, Root: absRoot, Harness: harness, Caps: caps, Dir: dir, Emit: func(r Run) error {
		cancel := ""
		if r.CancelNs != nil {
			cancel = fmt.Sprintf(" canceled in %.3f ms", float64(*r.CancelNs)/1e6)
		}
		fmt.Fprintf(os.Stderr, "%s %s %d: %s %s %.3fs %d MB%s %s\n", r.Case, r.Entrant, r.InputBytes, r.Outcome, r.End,
			float64(r.WallNs)/1e9, r.PeakBytes>>20, cancel, r.Message)
		return enc.Encode(r)
	}}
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
		fmt.Fprintf(os.Stderr, "timing %d rungs by %+v\n", len(units), stats.BoardContinuation)
		err = s.Timed(control, stats.BoardContinuation, units, *warm)
	default:
		err = s.Run(cs, es)
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// readRuns reads a file of runs, one JSON line each.
func readRuns(path string) ([]Run, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var runs []Run
	dec := json.NewDecoder(f)
	for dec.More() {
		var r Run
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		runs = append(runs, r)
	}
	return runs, nil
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
