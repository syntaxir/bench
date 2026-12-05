// Command hostile runs the hostile part of the performance board, in a fresh process per run under
// the external caps, and writes one JSON line per run, after a line "# input: CASE BYTES
// sha256:HEX" for each input it writes. -part sweep (the default) is the outcome
// sweep: every case of the hostile corpus at every rung of its ladder, once per entrant. -part
// cancel is the cancellation runs: one long parse, canceled a fixed time after it starts, in rounds
// of a head and a control run per entrant that takes a context. -part timed is the timed runs: every rung of a sweep's
// runs (-sweep) that completed within freshproc.TimedLimit, measured again, one parse per run, in
// rounds of a head arm and a control arm, a byte-identical copy of the runners, until the board's
// continuation rule (stats.BoardContinuation) ends the rounds of each rung.
//
//	go run ./cmd/hostile -main ../syntaxir -out sweep.jsonl [-cases json-deep-arrays,...] [-entrants ...] [-max 1048576]
//	go run ./cmd/hostile -main ../syntaxir -out cancel.jsonl -part cancel
//	go run ./cmd/hostile -main ../syntaxir -out timed.jsonl -part timed -sweep sweep.jsonl [-cases ...] [-entrants ...]
//
// It builds the runner (parserun) against the SyntaxIR checkout first. Run it through the
// benchmark lock, one heavy job at a time: its runs reach the memory cap.
package main

import (
	"fmt"
	"os"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
)

func main() {
	cancel := hostile.DefaultCancellation
	if err := freshproc.Main(freshproc.Corpus{Name: "hostile", Cases: hostile.Cases, Cancellation: &cancel}, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hostile:", err)
		os.Exit(1)
	}
}
