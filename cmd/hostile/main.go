// Command hostile runs the hostile part of the performance board, in a fresh process per run under
// the external caps, and writes one JSON line per run. -part sweep (the default) is the outcome
// sweep: every case of the hostile corpus at every rung of its ladder, once per entrant. -part
// cancel is the cancellation runs: one long parse, canceled a fixed time after it starts, several
// times per entrant that takes a context.
//
//	go run ./cmd/hostile -main ../syntaxir -out sweep.jsonl [-cases json-deep-arrays,...] [-entrants ...] [-max 1048576]
//	go run ./cmd/hostile -main ../syntaxir -out cancel.jsonl -part cancel
//
// It builds the runner (hostilerun) against the SyntaxIR checkout first. Run it through the
// benchmark lock, one heavy job at a time: its runs reach the memory cap.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/syntaxir/bench/hostile"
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
	part := flag.String("part", "sweep", "the part to run: sweep or cancel")
	node := flag.String("node", "node", "the node command that runs the TypeScript entrant")
	maxBytes := flag.Int("max", hostile.DefaultCaps.InputBytes, "the largest input of a ladder, at most the input cap")
	flag.Parse()
	if *root == "" || *out == "" {
		flag.Usage()
		return fmt.Errorf("-main and -out are required")
	}
	if *part != "sweep" && *part != "cancel" {
		return fmt.Errorf("-part %q: want sweep or cancel", *part)
	}
	caps := hostile.DefaultCaps
	if *maxBytes > caps.InputBytes {
		return fmt.Errorf("-max %d is above the input cap %d", *maxBytes, caps.InputBytes)
	}
	caps.InputBytes = *maxBytes
	var cs []hostile.Case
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
	var es []hostile.Entrant
	if *entrants == "" {
		es = hostile.Entrants
	} else {
		for _, id := range strings.Split(*entrants, ",") {
			e, ok := hostile.EntrantByID(id)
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
	if _, err := os.Stat(filepath.Join(harness, "hostilerun", "go.mod")); err != nil {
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
	rn, err := hostile.Prepare(harness, absRoot, dir, *node)
	if err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	s := hostile.Sweep{Runner: rn, Root: absRoot, Harness: harness, Caps: caps, Dir: dir, Emit: func(r hostile.Run) error {
		cancel := ""
		if r.CancelNs != nil {
			cancel = fmt.Sprintf(" canceled in %.3f ms", float64(*r.CancelNs)/1e6)
		}
		fmt.Fprintf(os.Stderr, "%s %s %d: %s %s %.3fs %d MB%s %s\n", r.Case, r.Entrant, r.InputBytes, r.Outcome, r.End,
			float64(r.WallNs)/1e9, r.PeakBytes>>20, cancel, r.Message)
		return enc.Encode(r)
	}}
	if *part == "cancel" {
		err = s.Cancel(hostile.DefaultCancellation, es)
	} else {
		err = s.Run(cs, es)
	}
	if err != nil {
		return err
	}
	return f.Close()
}
