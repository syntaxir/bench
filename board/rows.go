package board

import (
	"regexp"
	"strings"
)

// The leaderboard of the first board takes its timed values from the rows that the harness's existing
// parts measure: the Go benchmarks of SyntaxIR's bench package (part go), the generated TypeScript
// parsers (part ts) and the wedge (part wedge). PlaceRow says where each row goes, so that the
// generator of board.json and the continuation rule of the timed parts, which needs a row's ranked
// neighbours, read one definition of the contests.

// ContestKey identifies a contest: one output class on one grammar and input.
type ContestKey struct {
	Grammar     string
	InputName   string
	OutputClass OutputClass
}

// Placement is where a row of a timed part goes on the leaderboard: its contest, its entrant and,
// for a row that is never ranked, why.
type Placement struct {
	Contest ContestKey
	Entrant string
	// Unranked is empty for a headline row, which is ranked unless it turns out noisy; otherwise
	// UnrankedVariant, UnrankedReference or UnrankedUnchecked.
	Unranked Unranked
	// LeavesOut says what a reference row leaves out on its grammar.
	LeavesOut string
}

// Ranked reports whether the row takes part in the ranking of its contest.
func (p Placement) Ranked() bool { return p.Unranked == "" }

// workload is a workload of SyntaxIR's bench package: its grammar and the name of its input.
type workload struct{ grammar, input string }

// workloads are the workloads of BenchmarkParse, BenchmarkRecognize and BenchmarkTS, by name.
var workloads = map[string]workload{
	"JSON":                {"json", "JSON document, 256 KB"},
	"CSV":                 {"csv", "CSV, 5000 records"},
	"XML":                 {"xml", "XML document, 256 KB"},
	"Arith_OperatorsRule": {"calc-operators", "arithmetic, 20000 terms"},
	"Arith_LeftRec":       {"calc-leftrec", "arithmetic, 20000 terms"},
	"Minilang":            {"minilang", "program, 300 functions"},
	"Recovery":            {"minilang", "program, 300 functions, with errors"},
	"Outline":             {"outline", "outline, 5000 lines"},
}

// backends are SyntaxIR's backends by their name in the bench package's rows.
var backends = map[string]string{
	"closure":   "syntaxir/go/closure",
	"bytecode":  "syntaxir/go/vm-recursive",
	"iterative": "syntaxir/go/vm-iterative",
	"generated": "syntaxir/go/generated/node",
}

// stdlibRows are the standard library's entrants of BenchmarkParse and BenchmarkRecognize by their
// row name.
var stdlibRows = map[string]string{
	"encoding_json": "go-stdlib/encoding-json",
	"encoding_csv":  "go-stdlib/encoding-csv",
	"encoding_xml":  "go-stdlib/encoding-xml",
	"go_parser":     "go-stdlib/go-parser",
	"json_Valid":    "go-stdlib/json-valid",
}

// natureReferences are, by grammar and entrant, the reference rows by nature: what an entrant
// leaves out on a grammar whose class its output differs from. An entrant is a reference only on
// the grammars named here; elsewhere its row is in the class.
var natureReferences = map[[2]string]string{
	{"xml", "go-stdlib/encoding-xml"}:         "a tree: it reads the tokens",
	{"calc-operators", "go-stdlib/go-parser"}: "the grammar's own values: it parses the arithmetic as Go expressions",
	{"calc-leftrec", "go-stdlib/go-parser"}:   "the grammar's own values: it parses the arithmetic as Go expressions",
}

// wedgeGrammars and wedgeSizes name the wedge's grammars and inputs on the board.
var (
	wedgeGrammars = map[string]string{"calc": "calc", "filter": "filter", "json": "json"}
	wedgeSizes    = map[string]string{"short": "wedge input, at most 1 KB", "long": "wedge input, at most 128 KB"}
	wedgeTools    = map[string]Placement{
		"sxir":          {Entrant: "syntaxir/go/generated"},
		"sxir_nolimits": {Entrant: "syntaxir/go/generated/limits-off", Unranked: UnrankedVariant},
		"pigeon":        {Entrant: "pigeon/go", Unranked: UnrankedUnchecked},
		"participle":    {Entrant: "participle/go", Unranked: UnrankedUnchecked},
	}
)

var procs = regexp.MustCompile(`-[0-9]+$`)

// PlaceRow returns the placement of a benchmark row of a timed part (go, ts or wedge), by its full
// name with or without the GOMAXPROCS suffix, and false for a row that is not on the leaderboard.
func PlaceRow(part, name string) (Placement, bool) {
	f := strings.Split(procs.ReplaceAllString(name, ""), "/")
	switch part {
	case "go":
		return placeGo(f)
	case "ts":
		return placeTS(f)
	case "wedge":
		return placeWedge(f)
	}
	return Placement{}, false
}

func placeGo(f []string) (Placement, bool) {
	if len(f) < 3 {
		return Placement{}, false
	}
	w, ok := workloads[f[1]]
	if !ok {
		return Placement{}, false
	}
	key := func(c OutputClass) ContestKey { return ContestKey{w.grammar, w.input, c} }
	switch {
	case f[0] == "BenchmarkParse" && len(f) == 4:
		// Parse returns the grammar's action values as nodes: typed values in a generic form.
		e, ok := backends[f[2]]
		if !ok {
			return Placement{}, false
		}
		p := Placement{Contest: key(ClassTypedValues), Entrant: e}
		if f[2] == "generated" {
			// The generated parser's headline is ParseValue, its typed API; Parse is a variant.
			p.Unranked = UnrankedVariant
		}
		switch f[3] {
		case "codepoints":
		case "bytes":
			p.Entrant += "/bytes"
			p.Unranked = UnrankedVariant
		default:
			return Placement{}, false
		}
		return p, true
	case f[0] == "BenchmarkParse" && len(f) == 3 && f[2] == "generated_ast":
		return Placement{Contest: key(ClassTypedValues), Entrant: "syntaxir/go/generated"}, true
	case f[0] == "BenchmarkParse" && len(f) == 3:
		return placeStdlib(f[2], key(ClassTypedValues))
	case f[0] == "BenchmarkRecognize" && len(f) == 3:
		if e, ok := backends[f[2]]; ok {
			return Placement{Contest: key(ClassMatching), Entrant: strings.TrimSuffix(e, "/node") + "/recognize"}, true
		}
		return placeStdlib(f[2], key(ClassMatching))
	}
	return Placement{}, false
}

func placeStdlib(name string, k ContestKey) (Placement, bool) {
	e, ok := stdlibRows[name]
	if !ok {
		return Placement{}, false
	}
	p := Placement{Contest: k, Entrant: e}
	if leaves, ok := natureReferences[[2]string{k.Grammar, e}]; ok {
		p.Unranked, p.LeavesOut = UnrankedReference, leaves
	}
	return p, true
}

// placeTS places BenchmarkTS/<entry>/<workload>, which scripts/ts-parse.mjs prints.
func placeTS(f []string) (Placement, bool) {
	if len(f) != 3 || f[0] != "BenchmarkTS" {
		return Placement{}, false
	}
	w, ok := workloads[f[2]]
	if !ok {
		return Placement{}, false
	}
	switch f[1] {
	case "ParseValue":
		return Placement{Contest: ContestKey{w.grammar, w.input, ClassTypedValues}, Entrant: "syntaxir/ts/generated"}, true
	case "Parse":
		return Placement{Contest: ContestKey{w.grammar, w.input, ClassTypedValues}, Entrant: "syntaxir/ts/generated/node", Unranked: UnrankedVariant}, true
	case "Recognize":
		return Placement{Contest: ContestKey{w.grammar, w.input, ClassMatching}, Entrant: "syntaxir/ts/generated/recognize"}, true
	}
	return Placement{}, false
}

// placeWedge places BenchmarkWedge/<grammar>/<size>/<tool>: typed values on the wedge's inputs.
func placeWedge(f []string) (Placement, bool) {
	if len(f) != 4 || f[0] != "BenchmarkWedge" {
		return Placement{}, false
	}
	g, ok1 := wedgeGrammars[f[1]]
	in, ok2 := wedgeSizes[f[2]]
	p, ok3 := wedgeTools[f[3]]
	if !ok1 || !ok2 || !ok3 {
		return Placement{}, false
	}
	p.Contest = ContestKey{g, in, ClassTypedValues}
	return p, true
}

// InputOf returns the grammar and the input name of the leaderboard of a timed part's input by its
// name on the part's "input:" header lines: a workload of the go and ts parts (JSON), or
// wedge/GRAMMAR/SIZE of the wedge part. It returns false for an input that no contest uses.
func InputOf(part, name string) (grammar, input string, ok bool) {
	switch part {
	case "go", "ts":
		w, ok := workloads[name]
		return w.grammar, w.input, ok
	case "wedge":
		f := strings.Split(name, "/")
		if len(f) != 3 || f[0] != "wedge" {
			return "", "", false
		}
		g, ok1 := wedgeGrammars[f[1]]
		in, ok2 := wedgeSizes[f[2]]
		return g, in, ok1 && ok2
	}
	return "", "", false
}
