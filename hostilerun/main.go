// Command hostilerun parses one input of the hostile corpus with one entrant, once, and prints one
// line of JSON: the time of the parse, how it ended and, for SyntaxIR, its compute units. With an
// edit, it times the edit and the reparse instead (see config). With -warm-ns, it then repeats the
// parse, warm, for that long and reports the mean time of the repeated parses instead. The
// harness starts it in a fresh process per run, enforces the external caps from outside and reads
// the peak memory from the process's resource usage; a run that the harness kills, or that ends
// abnormally by itself, prints nothing.
//
// The module is separate from the harness's, like the wedge's: it requires syntaxir.dev/sxir from
// the checkout that a go.work names, and the harness writes generated.go with the generated
// parsers of that checkout's grammars before it builds the command.
//
//	hostilerun -entrant syntaxir/go/vm-recursive -grammar ../syntaxir/testdata/grammars/json/json.sxir -input in.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
)

// Result is the line that a run prints.
type Result struct {
	// Ns is the wall time of the parse call alone, in nanoseconds.
	Ns int64 `json:"ns"`
	// End is ok (a result), syntax-error (an ordinary error of the input), limit (an error from the
	// entrant's own limit) or canceled (the parse returned because its context was canceled).
	End string `json:"end"`
	// Units are the compute units of a SyntaxIR parse; absent elsewhere.
	Units *uint64 `json:"units,omitempty"`
	// Message is the first line of the error.
	Message string `json:"message,omitempty"`
	// Iterations is, for a warm run, the number of repeated parses that Ns is the mean of; absent
	// for a single parse.
	Iterations int `json:"iterations,omitempty"`
	// CancelNs is, for a cancellation run, the time from the cancel of the parse's context to the
	// return of the parse; absent when the parse returned before the cancel.
	CancelNs *int64 `json:"cancelNs,omitempty"`
}

// Ends of a run that returned.
const (
	EndOK          = "ok"
	EndSyntaxError = "syntax-error"
	EndLimit       = "limit"
	EndCanceled    = "canceled"
)

// parseFunc parses an input once and reports its end. setup has run before; only the call is
// timed.
type parseFunc func(in []byte) Result

// config is what a case asks of a run besides its input.
type config struct {
	// missing, when above 0, is the missing-token limit of a SyntaxIR parse.
	missing int
	// edit, when set, makes the run an edit: SyntaxIR opens a Document on the input, parses it,
	// applies the edit and parses again, timing the edit and the second parse; an entrant without
	// Documents parses the edited input.
	edit *edit
	// cancelAfter, when above 0, makes the run a cancellation run: the parse's context is
	// canceled that long after the parse starts.
	cancelAfter time.Duration
}

// edit replaces [start, end) of the input, in code points, with text.
type edit struct {
	start, end int
	text       string
}

// apply returns the input with the edit applied, its positions taken as bytes: the edit cases have
// ASCII inputs.
func (e *edit) apply(in []byte) []byte {
	out := append([]byte{}, in[:e.start]...)
	out = append(out, e.text...)
	return append(out, in[e.end:]...)
}

// entrant prepares a parse of a grammar's inputs: grammarPath is the SyntaxIR grammar file, which
// standard-library entrants ignore.
type entrant func(grammarPath string, cfg config) (parseFunc, error)

// entrants are every entrant the command runs, by id; generated.go adds the generated parsers.
var entrants = map[string]entrant{}

func main() {
	id := flag.String("entrant", "", "the entrant (required)")
	gram := flag.String("grammar", "", "the SyntaxIR grammar file of the case")
	input := flag.String("input", "", "the input file (required)")
	list := flag.Bool("list", false, "list the entrants and exit")
	missing := flag.Int("missing", 0, "the missing-token limit of a SyntaxIR parse (0: none inserted)")
	editStart := flag.Int("edit-start", -1, "the start of the edit, in code points (-1: no edit)")
	editEnd := flag.Int("edit-end", -1, "the end of the edit, in code points")
	editText := flag.String("edit-text", "", "the text of the edit")
	cancelAfter := flag.Int64("cancel-after-ns", 0, "cancel the parse's context this many nanoseconds after it starts (0: no cancel)")
	warm := flag.Int64("warm-ns", 0, "after the first parse, repeat it for this many nanoseconds and report the mean of the repeats (0: one parse)")
	flag.Parse()
	if *list {
		for _, k := range sortedKeys(entrants) {
			fmt.Println(k)
		}
		return
	}
	e, ok := entrants[*id]
	if !ok {
		fmt.Fprintf(os.Stderr, "hostilerun: unknown entrant %q\n", *id)
		os.Exit(64)
	}
	in, err := os.ReadFile(*input)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostilerun:", err)
		os.Exit(64)
	}
	cfg := config{missing: *missing, cancelAfter: time.Duration(*cancelAfter)}
	if *editStart >= 0 {
		if *editEnd < *editStart || *editEnd > len(in) {
			fmt.Fprintf(os.Stderr, "hostilerun: edit [%d, %d) outside the input of %d bytes\n", *editStart, *editEnd, len(in))
			os.Exit(64)
		}
		cfg.edit = &edit{start: *editStart, end: *editEnd, text: *editText}
	}
	if *warm > 0 && cfg.cancelAfter > 0 {
		fmt.Fprintln(os.Stderr, "hostilerun: a cancellation run is a single parse; -warm-ns goes without -cancel-after-ns")
		os.Exit(64)
	}
	parse, err := e(*gram, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostilerun:", err)
		os.Exit(65)
	}
	r := parse(in)
	if *warm > 0 && (r.End == EndOK || r.End == EndSyntaxError) {
		r = repeat(parse, in, r, time.Duration(*warm))
	}
	out, _ := json.Marshal(r)
	fmt.Println(string(out))
}

// repeat parses the input again until the repeats have taken at least d of wall time, and returns
// first with Ns the mean of the repeats' own times, which leave out any setup of a parse (an edit's
// Document), and Iterations their number. The first parse, cold, is not among them. A repeat that
// ends otherwise than the first is a fault of the entrant, which ends the run as a crash.
func repeat(parse parseFunc, in []byte, first Result, d time.Duration) Result {
	var sum int64
	n := 0
	start := time.Now()
	for n == 0 || time.Since(start) < d {
		r := parse(in)
		if r.End != first.End {
			fmt.Fprintf(os.Stderr, "hostilerun: a repeat ended %s, the first parse %s\n", r.End, first.End)
			os.Exit(70)
		}
		sum += r.Ns
		n++
	}
	first.Ns, first.Iterations = sum/int64(n), n
	return first
}

// timed runs f and returns its wall time.
func timed(f func()) int64 {
	start := time.Now()
	f()
	return time.Since(start).Nanoseconds()
}

// firstLine returns the first line of an error's text.
func firstLine(err error) string {
	s := err.Error()
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}
