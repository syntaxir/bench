package boardgen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
)

// Versions are the versions of the frameworks of a capture: SyntaxIR's commit, the Go toolchain of
// the standard library, the versions of the other tools that the wedge's go.mod pins, and node.
type Versions struct {
	SyntaxIR, Go, Node string
	Modules            map[string]string // module path → version
}

// frameworkInfo is the static part of a framework. A framework is published exactly when the
// board ranks it (board.RankedFrameworks): until SyntaxIR leads the standard library, another tool is
// named with its coverage, and its numbers wait.
var frameworkInfo = []struct {
	f      board.Framework
	module string // the module whose version is the framework's, for another tool
}{
	{f: board.Framework{ID: "syntaxir", Name: "SyntaxIR", URL: "https://syntaxir.dev"}},
	{f: board.Framework{ID: "go-stdlib", Name: "Go standard library", URL: "https://pkg.go.dev/std", Reference: true}},
	{f: board.Framework{ID: "pigeon", Name: "pigeon", URL: "https://github.com/mna/pigeon"}, module: "github.com/mna/pigeon"},
	{f: board.Framework{ID: "participle", Name: "participle", URL: "https://github.com/alecthomas/participle"}, module: "github.com/alecthomas/participle/v2"},
}

// Frameworks returns the frameworks of the entrants, in the catalogue's order, with their versions.
func Frameworks(entrants []board.Entrant, v Versions) ([]board.Framework, error) {
	used := map[string]bool{}
	for _, e := range entrants {
		used[e.Framework] = true
	}
	var out []board.Framework
	for _, fi := range frameworkInfo {
		if !used[fi.f.ID] {
			continue
		}
		f := fi.f
		f.Published = slices.Contains(board.RankedFrameworks, f.ID)
		switch {
		case f.ID == "syntaxir":
			f.Version = v.SyntaxIR
		case f.ID == "go-stdlib":
			f.Version = v.Go
		default:
			f.Version = v.Modules[fi.module]
		}
		if f.Version == "" {
			return nil, fmt.Errorf("framework %s: no version", f.ID)
		}
		out = append(out, f)
		delete(used, f.ID)
	}
	for id := range used {
		return nil, fmt.Errorf("framework %s: not in the catalogue", id)
	}
	return out, nil
}

// ModuleVersions reads the versions that a go.mod requires, by module path.
func ModuleVersions(gomod []byte) map[string]string {
	out := map[string]string{}
	req := regexp.MustCompile(`^\s*(?:require\s+)?([a-z0-9.\-]+\.[a-z]+/[^\s]+)\s+(v[^\s]+)`)
	for _, l := range strings.Split(string(gomod), "\n") {
		if m := req.FindStringSubmatch(l); m != nil {
			out[m[1]] = m[2]
		}
	}
	return out
}

// otherEntrants are the entrants of the frameworks other than SyntaxIR, by id.
var otherEntrants = map[string]board.Entrant{
	"go-stdlib/encoding-json": {Framework: "go-stdlib", OutputClass: board.ClassTypedValues,
		Variation:     board.Variation{Label: "encoding/json, Unmarshal into any", Mode: "json.Unmarshal into any"},
		Configuration: "encoding/json: json.Unmarshal of the input into a value of type any"},
	"go-stdlib/json-valid": {Framework: "go-stdlib", OutputClass: board.ClassMatching,
		Variation:     board.Variation{Label: "encoding/json, Valid", Mode: "json.Valid"},
		Configuration: "encoding/json: json.Valid of the input"},
	"go-stdlib/encoding-csv": {Framework: "go-stdlib", OutputClass: board.ClassTypedValues,
		Variation:     board.Variation{Label: "encoding/csv, ReadAll", Mode: "csv.Reader.ReadAll"},
		Configuration: "encoding/csv: a csv.Reader's ReadAll of the input, any number of fields per record"},
	"go-stdlib/encoding-xml": {Framework: "go-stdlib", OutputClass: board.ClassTypedValues,
		Variation:     board.Variation{Label: "encoding/xml, Token loop", Mode: "xml.Decoder.Token"},
		Configuration: "encoding/xml: an xml.Decoder's Token until the end of the input"},
	"go-stdlib/go-parser": {Framework: "go-stdlib", OutputClass: board.ClassTypedValues,
		Variation: board.Variation{Label: "go/parser", Mode: "parser.ParseExpr, parser.ParseFile"},
		Configuration: "go/parser: parser.ParseExpr of an arithmetic input, which is a Go expression; parser.ParseFile with " +
			"SkipObjectResolution of a Go file"},
	"pigeon/go": {Framework: "pigeon", OutputClass: board.ClassTypedValues,
		Variation:     board.Variation{Label: "pigeon, generated", Mode: "generated parser"},
		Configuration: "pigeon: the parser that pigeon generates from the wedge's grammar, with its actions"},
	"participle/go": {Framework: "participle", OutputClass: board.ClassTypedValues,
		Variation:     board.Variation{Label: "participle", Mode: "reflection-built parser"},
		Configuration: "participle: the parser that participle builds from the wedge's grammar structs"},
}

// syntaxirBackends are the backends of SyntaxIR's entrant ids, with their badge labels.
var syntaxirBackends = map[string]string{
	"closure":      "closure",
	"vm-recursive": "VM, recursive",
	"vm-iterative": "VM, iterative",
	"generated":    "generated",
}

// EntrantOf returns the entrant of an id, its badges from the id: syntaxir/LANG/BACKEND followed
// by its variations (node: Parse's node values instead of the typed values of ParseValue;
// recognize: Recognize; bytes: byte positions; limits-off: generated without limit controls), or
// another framework's entrant from the catalogue. Every entrant of another framework is its
// framework's headline. node is the runtime's version for a TypeScript entrant.
func EntrantOf(id, node string) (board.Entrant, error) {
	if e, ok := otherEntrants[id]; ok {
		e.ID, e.Language, e.Runtime, e.Headline = id, "go", "Go", true
		return e, nil
	}
	f := strings.Split(id, "/")
	if len(f) < 3 || f[0] != "syntaxir" {
		return board.Entrant{}, fmt.Errorf("entrant %s: not in the catalogue", id)
	}
	e := board.Entrant{ID: id, Framework: "syntaxir", OutputClass: board.ClassTypedValues, Headline: true}
	switch f[1] {
	case "go":
		e.Language, e.Runtime = "go", "Go"
	case "ts":
		if node == "" {
			return board.Entrant{}, fmt.Errorf("entrant %s: no node version", id)
		}
		e.Language, e.Runtime = "typescript", "TypeScript on Node "+strings.TrimPrefix(node, "v")
	default:
		return board.Entrant{}, fmt.Errorf("entrant %s: language %q", id, f[1])
	}
	label, ok := syntaxirBackends[f[2]]
	if !ok || (f[1] == "ts" && f[2] != "generated") {
		return board.Entrant{}, fmt.Errorf("entrant %s: backend %q", id, f[2])
	}
	e.Variation = board.Variation{Backend: f[2], Limits: "on", Position: "codepoints"}
	api := "Parse"
	if f[2] == "generated" {
		api = "ParseValue"
	}
	labels := []string{label}
	for _, m := range f[3:] {
		switch m {
		case "node":
			if f[2] != "generated" {
				return board.Entrant{}, fmt.Errorf("entrant %s: node values are the run-time backends' own", id)
			}
			api, e.Headline = "Parse", false
			labels = append(labels, "node values")
		case "recognize":
			api, e.OutputClass = "Recognize", board.ClassMatching
		case "bytes":
			e.Variation.Position, e.Headline = "bytes", false
			labels = append(labels, "byte positions")
		case "limits-off":
			e.Variation.Limits, e.Headline = "off", false
			labels = append(labels, "limits off")
		default:
			return board.Entrant{}, fmt.Errorf("entrant %s: variation %q", id, m)
		}
	}
	e.Variation.Label = strings.Join(labels, ", ")
	gen := "the run-time " + label + " backend"
	if f[2] == "generated" {
		gen = "a parser generated by sxir gen -lang " + f[1]
		if e.Variation.Limits == "off" {
			gen += " without limit controls"
		}
	}
	e.Configuration = fmt.Sprintf("%s, %s, limits %s, %s positions", gen, api, e.Variation.Limits, map[string]string{"codepoints": "code-point", "bytes": "byte"}[e.Variation.Position])
	return e, nil
}

// grammarInfo are the grammars of the board: their names and the shapes of their inputs.
var grammarInfo = map[string]board.Grammar{
	"json": {Name: "JSON", InputShape: "Arrays of objects with numbers, strings with escapes, booleans, nulls and nested values, " +
		"generated; the wedge's JSON inputs are its own generator's"},
	"csv":            {Name: "CSV", InputShape: "Records with quoted fields that hold commas, line breaks and quotes, generated"},
	"xml":            {Name: "XML", InputShape: "Documents with nesting, attributes, references, comments and CDATA, generated"},
	"calc-operators": {Name: "Arithmetic (Operators Rule)", InputShape: "One arithmetic expression with nested parentheses and unary minus, generated"},
	"calc-leftrec":   {Name: "Arithmetic (left recursion)", InputShape: "One arithmetic expression with nested parentheses and unary minus, generated"},
	"minilang":       {Name: "Minilang", InputShape: "Programs of functions with statements and expressions, generated; one input with about one line in seven broken, for recovery"},
	"outline":        {Name: "Outline", InputShape: "Indented outlines nested at most 10 levels deep, generated"},
	"calc":           {Name: "Calculator", InputShape: "Arithmetic expressions with every operator, nested parentheses and unary minus, generated by the wedge"},
	"filter":         {Name: "Filter", InputShape: "Filters of comparisons and membership tests combined with && and ||, some negated or parenthesized, generated by the wedge"},
	"golang":         {Name: "Go", InputShape: "Go files of the scaling and hostile ladders, generated"},
	"json-recover":   {Name: "JSON with error recovery", InputShape: "JSON of the hostile ladders, generated, in a grammar that inserts missing closers"},
	// Grammars of the size section only, which no view parses.
	"cel":        {Name: "CEL"},
	"cue":        {Name: "CUE"},
	"duckdb":     {Name: "DuckDB SQL"},
	"python":     {Name: "Python"},
	"typescript": {Name: "TypeScript"},
	"yaml":       {Name: "YAML"},
}

// GrammarOf returns the grammar of an id from the catalogue. Every input is generated from code
// in SyntaxIR or in the harness at the capture's commits, so every source is reproducible; a
// grammar of the size section only has no inputs.
func GrammarOf(id string) (board.Grammar, error) {
	g, ok := grammarInfo[id]
	if !ok {
		return board.Grammar{}, fmt.Errorf("grammar %s: not in the catalogue", id)
	}
	g.ID = id
	if g.InputShape != "" {
		g.Sources = []board.InputSource{{Kind: "generated", Reproducible: true}}
	}
	return g, nil
}

// coverage is the coverage of the frameworks other than SyntaxIR by grammar; a grammar that a
// framework does not list has no equivalent grammar there.
var coverage = map[string]map[string]board.Coverage{
	"go-stdlib": {
		"json":           {State: board.CoverageEquivalent, Evidence: conformanceEvidence},
		"csv":            {State: board.CoverageEquivalent, Evidence: conformanceEvidence},
		"golang":         {State: board.CoverageEquivalent, Evidence: workloadEvidence},
		"xml":            {State: board.CoverageReference},
		"calc-operators": {State: board.CoverageReference},
		"calc-leftrec":   {State: board.CoverageReference},
	},
	"pigeon":     {"calc": {State: board.CoverageUnchecked}, "filter": {State: board.CoverageUnchecked}, "json": {State: board.CoverageUnchecked}},
	"participle": {"calc": {State: board.CoverageUnchecked}, "filter": {State: board.CoverageUnchecked}, "json": {State: board.CoverageUnchecked}},
}

// The evidence of the standard library's equivalent cells: a conformance corpus run through it and
// SyntaxIR, whose checks the cell carries; or, for Go, where no such corpus is at hand, the workload
// inputs that it parses.
const (
	conformanceEvidence = "The language's standard implementation. A conformance corpus is run through it and SyntaxIR's generated parser; the checks give the corpus and every case where the two decide differently."
	workloadEvidence    = "The language's standard implementation; SyntaxIR's bench checks that it accepts every workload input."
)

// decidedDifference reports whether a check differs on a case that its corpus decides.
func decidedDifference(checks []board.ConformanceCheck) bool {
	for _, ch := range checks {
		for _, d := range ch.Differences {
			if d.Expect != board.ConformanceEither {
				return true
			}
		}
	}
	return false
}

// References returns, of each entrant that its own check finds deciding a case of its corpus
// otherwise than SyntaxIR, keyed by grammar and entrant, what its rows on that grammar leave out:
// such an entrant is a reference row there, unranked. Another entrant of the same cell whose own
// check agrees stays ranked.
func References(checks []board.ConformanceCheck) map[[2]string]string {
	out := map[[2]string]string{}
	for _, ch := range checks {
		n := 0
		for _, d := range ch.Differences {
			if d.Expect != board.ConformanceEither {
				n++
			}
		}
		if n > 0 {
			out[[2]string{ch.Grammar, ch.Entrant}] = fmt.Sprintf("decides %d of the %d cases of %s otherwise than SyntaxIR", n, ch.Cases, ch.Corpus)
		}
	}
	return out
}

// Coverage returns the coverage matrix of the grammars by the frameworks, grammars first, with the
// differential checks on the cells whose evidence is a conformance corpus. SyntaxIR covers every
// grammar of the board, its own. A cell that needs checks and has none, and a check of no such cell,
// are errors.
func Coverage(grammars []board.Grammar, frameworks []board.Framework, checks []board.ConformanceCheck) ([]board.Coverage, error) {
	var out []board.Coverage
	used := make([]bool, len(checks))
	for _, g := range grammars {
		for _, f := range frameworks {
			c := board.Coverage{State: board.CoverageEquivalent}
			if f.ID != "syntaxir" {
				c = coverage[f.ID][g.ID]
				if c.State == "" {
					c.State = board.CoverageNoEquivalent
				}
			}
			c.Grammar, c.Framework = g.ID, f.ID
			if c.Evidence == conformanceEvidence {
				for i, ch := range checks {
					if ch.Grammar == g.ID && strings.HasPrefix(ch.Entrant, f.ID+"/") {
						c.Checks, used[i] = append(c.Checks, ch), true
					}
				}
				if len(c.Checks) == 0 {
					return nil, fmt.Errorf("coverage %s/%s: no conformance check", g.ID, f.ID)
				}
				// A difference on a case that the corpus decides fails the check: its entrant is then a
				// reference row on the grammar, unranked, with its differences, and the cell, which
				// summarizes its entrants, is in the reference state; another entrant of the cell
				// whose own check agrees stays ranked. A difference on a case that the language
				// leaves open is listed and keeps the cell equivalent.
				if decidedDifference(c.Checks) {
					c.State = board.CoverageReference
				}
			}
			out = append(out, c)
		}
	}
	for i, ch := range checks {
		if !used[i] {
			return nil, fmt.Errorf("conformance check of %s on %s: no cell takes it", ch.Entrant, ch.Grammar)
		}
	}
	return out, nil
}
