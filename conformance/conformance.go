// Package conformance holds the differential corpora that compare the standard library's parsers
// with SyntaxIR's grammars on what they accept and reject, and runs them. A standard-library cell of
// the board's coverage matrix counts as equivalent on json and csv with this check as its evidence:
// every case of the grammar's corpus is parsed, in a fresh process, by SyntaxIR's generated Go parser
// and by each standard-library entrant of the grammar, and the cases where the two disagree are
// published with the board.
package conformance

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
)

// Corpus is a differential corpus of one grammar.
type Corpus struct {
	Grammar string
	// Name, Source, Revision and Licence say where the cases come from.
	Name, Source, Revision, Licence string
	Cases                           []Input
}

// Input is one case of a corpus.
type Input struct {
	Name string
	// Expect is what the corpus says of the input: accept, reject, or either where the language
	// leaves it to the implementation.
	Expect string
	Data   []byte
}

// What a corpus expects of an input, and the verdicts of a parse besides accept and reject.
const (
	Accept  = board.ConformanceAccept
	Reject  = board.ConformanceReject
	Either  = board.ConformanceEither
	Runaway = board.ConformanceRunaway
	Crash   = board.ConformanceCrash
)

//go:embed jsontestsuite/*.json
var jsonSuite embed.FS

// JSONRevision is the commit of JSONTestSuite whose test_parsing files jsontestsuite/ holds.
const JSONRevision = "1ef36fa01286573e846ac449e8683f8833c5b26a"

// JSON is JSONTestSuite's parsing corpus: files named y_ must be accepted, n_ rejected, and i_ are
// left to the implementation by RFC 8259.
func JSON() (Corpus, error) {
	c := Corpus{Grammar: "json", Name: "JSONTestSuite (test_parsing)", Source: "https://github.com/nst/JSONTestSuite",
		Revision: JSONRevision, Licence: "MIT (jsontestsuite/LICENSE)"}
	entries, err := fs.ReadDir(jsonSuite, "jsontestsuite")
	if err != nil {
		return c, err
	}
	for _, e := range entries {
		data, err := jsonSuite.ReadFile("jsontestsuite/" + e.Name())
		if err != nil {
			return c, err
		}
		expect, ok := map[byte]string{'y': Accept, 'n': Reject, 'i': Either}[e.Name()[0]]
		if !ok || e.Name()[1] != '_' {
			return c, fmt.Errorf("%s: not named y_, n_ or i_", e.Name())
		}
		c.Cases = append(c.Cases, Input{Name: strings.TrimSuffix(e.Name(), ".json"), Expect: expect, Data: data})
	}
	return c, nil
}

// Corpora returns every corpus, by grammar, at harness, the commit of the harness.
func Corpora(harness string) ([]Corpus, error) {
	j, err := JSON()
	if err != nil {
		return nil, err
	}
	return []Corpus{j, CSV(harness)}, nil
}

// Reference is the SyntaxIR entrant that the standard library is compared with: the generated Go
// parser of the leaderboard's headline, with its default limits.
const Reference = "syntaxir/go/generated"

// Compared are the standard-library entrants compared on each grammar.
var Compared = map[string][]string{
	"json": {"go-stdlib/encoding-json", "go-stdlib/json-valid"},
	"csv":  {"go-stdlib/encoding-csv"},
}

// Result is the file of a check, conformance.json of a capture.
type Result struct {
	Schema int     `json:"schema"`
	Checks []Check `json:"checks"`
}

// Schema is the version of Result.
const Schema = 1

// Check is one standard-library entrant against Reference over one corpus; Difference a case where
// they disagree.
type (
	Check      = board.ConformanceCheck
	Difference = board.ConformanceDifference
)

// Verdict is what a run says of its input. An error, from the grammar or from the entrant's own
// limit, rejects it (record 089, Decision 6); a run killed at a cap or ended abnormally is neither.
func Verdict(r freshproc.Run) string {
	switch {
	case r.Outcome == freshproc.Runaway:
		return Runaway
	case r.Outcome == freshproc.Crash:
		return Crash
	case r.End == "ok":
		return Accept
	}
	return Reject
}

// Run parses every case of the corpora with Reference and the compared entrants, in a fresh process
// each under the board's caps, with the runner that freshproc.Prepare built; grammarPath gives the
// SyntaxIR grammar file of a grammar, and work is a directory for the inputs.
func Run(rn freshproc.Runner, corpora []Corpus, grammarPath func(string) string, work string) (Result, error) {
	res := Result{Schema: Schema}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return res, err
	}
	run := func(c Corpus, in Input, id string) (freshproc.Run, error) {
		e, ok := freshproc.EntrantByID(id)
		if !ok {
			return freshproc.Run{}, fmt.Errorf("no entrant %s", id)
		}
		path := filepath.Join(work, c.Grammar+"-"+in.Name)
		if err := os.WriteFile(path, in.Data, 0o644); err != nil {
			return freshproc.Run{}, err
		}
		fc := freshproc.Case{ID: c.Grammar + "/" + in.Name, Grammar: c.Grammar, Valid: in.Expect == Accept}
		return freshproc.RunOnce(rn, freshproc.DefaultCaps, fc, e, grammarPath(c.Grammar), path, in.Data)
	}
	for _, c := range corpora {
		ids := Compared[c.Grammar]
		if len(ids) == 0 {
			return res, fmt.Errorf("%s: no entrant to compare", c.Grammar)
		}
		checks := make([]Check, len(ids))
		for i, id := range ids {
			checks[i] = Check{Grammar: c.Grammar, Entrant: id, Against: Reference, Corpus: c.Name, Source: c.Source,
				Revision: c.Revision, Licence: c.Licence, Differences: []Difference{}}
		}
		for _, in := range c.Cases {
			ref, err := run(c, in, Reference)
			if err != nil {
				return res, err
			}
			for i, id := range ids {
				r, err := run(c, in, id)
				if err != nil {
					return res, err
				}
				checks[i].Cases++
				if Verdict(r) == Verdict(ref) {
					checks[i].Agree++
					continue
				}
				checks[i].Differences = append(checks[i].Differences, Difference{Case: in.Name, Expect: in.Expect,
					Entrant: Verdict(r), Against: Verdict(ref), EntrantMessage: r.Message, AgainstMessage: ref.Message})
			}
		}
		res.Checks = append(res.Checks, checks...)
	}
	slices.SortStableFunc(res.Checks, func(a, b Check) int { return strings.Compare(a.Grammar, b.Grammar) })
	return res, nil
}
