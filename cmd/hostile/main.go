// Command hostile runs the hostile part of the performance board, in a fresh process per run under
// the external caps, and writes one JSON line per run. -part sweep (the default) is the outcome
// sweep: every case of the hostile corpus at every rung of its ladder, once per entrant. -part
// cancel is the cancellation runs: one long parse, canceled a fixed time after it starts, several
// times per entrant that takes a context. -part timed is the timed runs: every rung of a sweep's
// runs (-sweep) that completed within freshproc.TimedLimit, measured again in rounds of a head arm and
// a control arm, a byte-identical copy of the runners, until the board's continuation rule
// (stats.BoardContinuation) ends the rounds of each rung.
//
//	go run ./cmd/hostile -main ../syntaxir -out sweep.jsonl [-cases json-deep-arrays,...] [-entrants ...] [-max 1048576]
//	go run ./cmd/hostile -main ../syntaxir -out cancel.jsonl -part cancel
//	go run ./cmd/hostile -main ../syntaxir -out timed.jsonl -part timed -sweep sweep.jsonl [-cases ...] [-entrants ...]
//
// It builds the runner (parserun) against the SyntaxIR checkout first. Run it through the
// benchmark lock, one heavy job at a time: its runs reach the memory cap.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
	"github.com/syntaxir/bench/stats"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "hostile:", err)
		os.Exit(1)
	}
}

func run() error {
	root := flag.String("main", "", "the SyntaxIR checkout (required)")
	out := flag.String("out", "", "the file of the runs, one JSON line each (required)")
	work := flag.String("work", "", "the work directory (default: a temporary one, removed at the end)")
	cases := flag.String("cases", "", "the cases, comma-separated (default: all)")
	entrants := flag.String("entrants", "", "the entrants, comma-separated (default: all)")
	part := flag.String("part", "sweep", "the part to run: sweep, cancel or timed")
	sweepFile := flag.String("sweep", "", "for -part timed, the runs of the sweep whose rungs it measures")
	node := flag.String("node", "node", "the node command that runs the TypeScript entrant")
	warm := flag.Duration("warm", 0, "for -part timed, repeat each parse warm for this long after the first and time the repeats (default: one parse per run)")
	maxBytes := flag.Int("max", freshproc.DefaultCaps.InputBytes, "the largest input of a ladder, at most the input cap")
	flag.Parse()
	if *root == "" || *out == "" {
		flag.Usage()
		return fmt.Errorf("-main and -out are required")
	}
	if *part != "sweep" && *part != "cancel" && *part != "timed" {
		return fmt.Errorf("-part %q: want sweep, cancel or timed", *part)
	}
	if (*part == "timed") != (*sweepFile != "") {
		return fmt.Errorf("-sweep goes with -part timed, and only with it")
	}
	if *warm != 0 && *part != "timed" {
		return fmt.Errorf("-warm goes with -part timed, and only with it")
	}
	var units []freshproc.Unit
	if *part == "timed" {
		runs, err := readRuns(*sweepFile)
		if err != nil {
			return err
		}
		if units, err = freshproc.TimedUnits(runs, hostile.Cases); err != nil {
			return err
		}
	}
	caps := freshproc.DefaultCaps
	if *maxBytes > caps.InputBytes {
		return fmt.Errorf("-max %d is above the input cap %d", *maxBytes, caps.InputBytes)
	}
	caps.InputBytes = *maxBytes
	var cs []freshproc.Case
	if *cases == "" {
		cs = hostile.Cases
	} else {
		for _, id := range strings.Split(*cases, ",") {
			c, ok := hostile.CaseByID(id)
			if !ok {
				return fmt.Errorf("unknown case %q", id)
			}
			cs = append(cs, c)
		}
	}
	var es []freshproc.Entrant
	if *entrants == "" {
		es = freshproc.Entrants
	} else {
		for _, id := range strings.Split(*entrants, ",") {
			e, ok := freshproc.EntrantByID(id)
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
		if dir, err = os.MkdirTemp("", "hostile-"); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	}
	fmt.Fprintln(os.Stderr, "building the runners against", absRoot)
	rn, err := freshproc.Prepare(harness, absRoot, dir, *node)
	if err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	s := freshproc.Sweep{Runner: rn, Root: absRoot, Harness: harness, Caps: caps, Dir: dir, Emit: func(r freshproc.Run) error {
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
		err = s.Cancel(hostile.DefaultCancellation, es)
	case "timed":
		control, cerr := freshproc.Control(rn, dir)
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
func readRuns(path string) ([]freshproc.Run, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var runs []freshproc.Run
	dec := json.NewDecoder(f)
	for dec.More() {
		var r freshproc.Run
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		runs = append(runs, r)
	}
	return runs, nil
}

// selectUnits keeps the units of the cases and entrants.
func selectUnits(units []freshproc.Unit, cs []freshproc.Case, es []freshproc.Entrant) []freshproc.Unit {
	caseOK, entrantOK := map[string]bool{}, map[string]bool{}
	for _, c := range cs {
		caseOK[c.ID] = true
	}
	for _, e := range es {
		entrantOK[e.ID] = true
	}
	var kept []freshproc.Unit
	for _, u := range units {
		if caseOK[u.Case.ID] && entrantOK[u.Entrant.ID] {
			kept = append(kept, u)
		}
	}
	return kept
}
