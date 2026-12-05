// Command scaling runs the scaling part of the performance board: one ordinary input shape per
// grammar (package scaling) up its size ladder, in a fresh process per run under the external caps,
// and writes one JSON line per run, after a line "# input: CASE BYTES sha256:HEX" for each input it
// writes. -part sweep (the default) runs every rung once per entrant for
// its outcome, peak memory and units; the ladder of an entrant ends at its first runaway or crash.
// -part timed times every rung of a sweep's runs (-sweep) that completed within
// freshproc.TimedLimit: warm, the parse repeated for -warm (1 s) after the first, in rounds of a
// head arm and a control arm, a byte-identical copy of the runners, until the board's continuation
// rule (stats.BoardContinuation) ends the rounds of each rung.
//
//	go run ./cmd/scaling -main ../syntaxir -out sweep.jsonl [-cases json-records,...] [-entrants ...] [-max 1048576]
//	go run ./cmd/scaling -main ../syntaxir -out timed.jsonl -part timed -sweep sweep.jsonl
//
// It builds the runner (parserun) against the SyntaxIR checkout first. Run it through the
// benchmark lock, one heavy job at a time.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/scaling"
)

func main() {
	if err := freshproc.Main(freshproc.Corpus{Name: "scaling", Cases: scaling.Cases, Warm: time.Second}, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "scaling:", err)
		os.Exit(1)
	}
}
