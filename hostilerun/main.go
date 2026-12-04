// Command hostilerun parses one input of the hostile corpus with one entrant, once, and prints one
// line of JSON: the time of the parse, how it ended and, for SyntaxIR, its compute units. The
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
	// End is ok (a result), syntax-error (an ordinary error of the input) or limit (an error from the
	// entrant's own limit).
	End string `json:"end"`
	// Units are the compute units of a SyntaxIR parse; absent elsewhere.
	Units *uint64 `json:"units,omitempty"`
	// Message is the first line of the error.
	Message string `json:"message,omitempty"`
}

// Ends of a run that returned.
const (
	EndOK          = "ok"
	EndSyntaxError = "syntax-error"
	EndLimit       = "limit"
)

// parseFunc parses an input once and reports its end. setup has run before; only the call is
// timed.
type parseFunc func(in []byte) Result

// entrant prepares a parse of a grammar's inputs: grammarPath is the SyntaxIR grammar file, which
// standard-library entrants ignore.
type entrant func(grammarPath string) (parseFunc, error)

// entrants are every entrant the command runs, by id; generated.go adds the generated parsers.
var entrants = map[string]entrant{}

func main() {
	id := flag.String("entrant", "", "the entrant (required)")
	gram := flag.String("grammar", "", "the SyntaxIR grammar file of the case")
	input := flag.String("input", "", "the input file (required)")
	list := flag.Bool("list", false, "list the entrants and exit")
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
	parse, err := e(*gram)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostilerun:", err)
		os.Exit(65)
	}
	r := parse(in)
	out, _ := json.Marshal(r)
	fmt.Println(string(out))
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
