package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
)

// Workloads of the parsing benchmarks, in the order of the tables. Direct workloads build the
// values of ParseValue without the nodes of Parse; the others convert the tree of Parse.
var (
	allWorkloads    = []string{"JSON", "CSV", "XML", "Arith_OperatorsRule", "Arith_LeftRec", "Minilang", "Recovery", "Outline"}
	directWorkloads = []string{"JSON", "CSV", "XML", "Arith_OperatorsRule", "Arith_LeftRec", "Outline"}
)

// A figure is a number or a range that SyntaxIR's documents quote from the performance board, so
// that they say what the pinned board version says. The documents mark a quoted figure
//
//	<!-- fig:NAME -->0.44–0.61×<!-- /fig -->
//
// board build computes every figure from the version's board.json and writes figures.json, which lists
// the value of each by its name, and go run ./cmd/timed pin copies it into a SyntaxIR checkout and
// rewrites the text between the markers with the value of figure NAME. A test of SyntaxIR's site
// checks that every marked text equals the value of its figure in the copy, and that every marker
// names a figure. figureCatalog is the list of the figures with their meanings.
type figure struct {
	name    string
	meaning string
	value   func(c *figureCalc) string
}

// figureRow is the value of one row of the board that a figure reads: the median time of a parse and
// the bytes it allocates.
type figureRow struct{ ns, bytesPerOp float64 }

// figureCalc reads the board for the value of a figure.
type figureCalc struct {
	// get returns a row by the name of its benchmark without the "Benchmark" prefix and the
	// GOMAXPROCS suffix: Parse/JSON/closure/codepoints, Recognize/JSON/generated, TS/Parse/JSON.
	get  func(name string) figureRow
	meta map[string]string // the run: date and commit
}

// ratios is, for each workload, the figure of a over the figure of b: a and b are the names of
// the benchmarks of a workload w, given by w, and metric picks the measure compared.
func (c *figureCalc) ratios(workloads []string, a, b func(w string) string, metric func(figureRow) float64) []float64 {
	var xs []float64
	for _, w := range workloads {
		xs = append(xs, metric(c.get(a(w)))/metric(c.get(b(w))))
	}
	return xs
}

func nsOf(r figureRow) float64    { return r.ns }
func bytesOf(r figureRow) float64 { return r.bytesPerOp }

func benchName(format string) func(w string) string {
	return func(w string) string { return fmt.Sprintf(format, w) }
}

// factorRange formats the smallest and the largest ratio with two decimals and an ×: "0.44–0.61×",
// or "0.95×" when both give the same text.
func factorRange(xs []float64) string {
	lo, hi := slices.Min(xs), slices.Max(xs)
	return rangeOf(fmtFactor(lo), fmtFactor(hi)) + "×"
}

// sigRange formats the smallest and the largest ratio with two significant digits.
func sigRange(xs []float64) string {
	lo, hi := slices.Min(xs), slices.Max(xs)
	return rangeOf(fmtSig(lo, 2), fmtSig(hi, 2)) + "×"
}

// pairMs is "5.7 → 3.9 ms" for two benchmarks.
func (c *figureCalc) pairMs(a, b string) string {
	return fmt.Sprintf("%s → %s ms", fmtSig(c.get(a).ns/1e6, 2), fmtSig(c.get(b).ns/1e6, 2))
}

// figureCatalog is every figure that a document can quote.
var figureCatalog = []figure{
	{name: "run-commit", meaning: "The commit that the results were measured at",
		value: func(c *figureCalc) string { return c.meta["commit"] }},
	{name: "run-date", meaning: "The date of the run",
		value: func(c *figureCalc) string { return c.meta["date"] }},
	{name: "generated-vs-closure-codepoints", meaning: "Generated Go `Parse` time over closure time, in code points, across the eight workloads",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(allWorkloads, benchName("Parse/%s/generated/codepoints"), benchName("Parse/%s/closure/codepoints"), nsOf))
		}},
	{name: "generated-vs-closure-bytes", meaning: "The same in bytes",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(allWorkloads, benchName("Parse/%s/generated/bytes"), benchName("Parse/%s/closure/bytes"), nsOf))
		}},
	{name: "bytecode-vs-closure", meaning: "Recursive bytecode VM parse time over closure time, both position units together",
		value: func(c *figureCalc) string {
			return factorRange(append(
				c.ratios(allWorkloads, benchName("Parse/%s/bytecode/codepoints"), benchName("Parse/%s/closure/codepoints"), nsOf),
				c.ratios(allWorkloads, benchName("Parse/%s/bytecode/bytes"), benchName("Parse/%s/closure/bytes"), nsOf)...))
		}},
	{name: "iterative-vs-closure", meaning: "Iterative bytecode VM parse time over closure time, both position units together",
		value: func(c *figureCalc) string {
			return factorRange(append(
				c.ratios(allWorkloads, benchName("Parse/%s/iterative/codepoints"), benchName("Parse/%s/closure/codepoints"), nsOf),
				c.ratios(allWorkloads, benchName("Parse/%s/iterative/bytes"), benchName("Parse/%s/closure/bytes"), nsOf)...))
		}},
	{name: "typed-vs-parse-time", meaning: "`ParseValue` time over generated `Parse` time, the workloads whose values are built directly",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(directWorkloads, benchName("Parse/%s/generated_ast"), benchName("Parse/%s/generated/codepoints"), nsOf))
		}},
	{name: "typed-vs-parse-memory", meaning: "`ParseValue` bytes allocated over `Parse` bytes allocated, the workloads whose values are built directly",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(directWorkloads, benchName("Parse/%s/generated_ast"), benchName("Parse/%s/generated/codepoints"), bytesOf))
		}},
	{name: "converted-vs-parse-time", meaning: "`ParseValue` time over `Parse` time, the workloads that convert the tree",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(convertedWorkloads(), benchName("Parse/%s/generated_ast"), benchName("Parse/%s/generated/codepoints"), nsOf))
		}},
	{name: "converted-vs-parse-memory", meaning: "`ParseValue` bytes allocated over `Parse` bytes allocated, the workloads that convert the tree",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(convertedWorkloads(), benchName("Parse/%s/generated_ast"), benchName("Parse/%s/generated/codepoints"), bytesOf))
		}},
	{name: "json-typed-time", meaning: "JSON, generated Go `Parse` time then `ParseValue` time",
		value: func(c *figureCalc) string {
			return c.pairMs("Parse/JSON/generated/codepoints", "Parse/JSON/generated_ast")
		}},
	{name: "json-typed-memory", meaning: "JSON, generated Go `Parse` bytes allocated then `ParseValue` bytes allocated",
		value: func(c *figureCalc) string {
			return fmt.Sprintf("%s → %s MB", fmtSig(c.get("Parse/JSON/generated/codepoints").bytesPerOp/1e6, 2), fmtSig(c.get("Parse/JSON/generated_ast").bytesPerOp/1e6, 2))
		}},
	{name: "recognize-speedup-closure", meaning: "Closure `Parse` time over closure `Recognize` time",
		value: func(c *figureCalc) string {
			return sigRange(c.ratios(allWorkloads, benchName("Parse/%s/closure/codepoints"), benchName("Recognize/%s/closure"), nsOf))
		}},
	{name: "recognize-vs-parse-generated", meaning: "Generated Go `Recognize` time over generated `Parse` time, in code points",
		value: func(c *figureCalc) string {
			return factorRange(c.ratios(allWorkloads, benchName("Recognize/%s/generated"), benchName("Parse/%s/generated/codepoints"), nsOf))
		}},
	{name: "json-recognize-time", meaning: "JSON, generated Go `Parse` time then `Recognize` time",
		value: func(c *figureCalc) string {
			return c.pairMs("Parse/JSON/generated/codepoints", "Recognize/JSON/generated")
		}},
	{name: "csv-recognize-time", meaning: "CSV, generated Go `Parse` time then `Recognize` time",
		value: func(c *figureCalc) string {
			return c.pairMs("Parse/CSV/generated/codepoints", "Recognize/CSV/generated")
		}},
	{name: "operators-closure-time", meaning: "Arith_OperatorsRule, closure `Parse` time in code points",
		value: func(c *figureCalc) string { return fmtTime(c.get("Parse/Arith_OperatorsRule/closure/codepoints").ns) }},
	{name: "leftrec-closure-time", meaning: "Arith_LeftRec, closure `Parse` time in code points",
		value: func(c *figureCalc) string { return fmtTime(c.get("Parse/Arith_LeftRec/closure/codepoints").ns) }},
	{name: "leftrec-over-operators", meaning: "Arith_LeftRec closure time over Arith_OperatorsRule closure time",
		value: func(c *figureCalc) string {
			return fmtSig(c.get("Parse/Arith_LeftRec/closure/codepoints").ns/c.get("Parse/Arith_OperatorsRule/closure/codepoints").ns, 2)
		}},
	{name: "typescript-json-parse-time", meaning: "JSON, generated TypeScript `parse` time under Node, code points",
		value: func(c *figureCalc) string { return fmtSig(c.get("TS/Parse/JSON").ns/1e6, 2) + " ms" }},
}

// stdBaselines names the benchmark of the Go standard library that each comparable workload is
// measured against, with the key of the workload in figure names.
var stdBaselines = []struct{ key, workload, bench string }{
	{"json", "JSON", "Parse/JSON/encoding_json"},
	{"xml", "XML", "Parse/XML/encoding_xml"},
	{"csv", "CSV", "Parse/CSV/encoding_csv"},
	{"operators", "Arith_OperatorsRule", "Parse/Arith_OperatorsRule/go_parser"},
	{"leftrec", "Arith_LeftRec", "Parse/Arith_LeftRec/go_parser"},
}

func init() {
	for _, s := range stdBaselines {
		gen := "Parse/" + s.workload + "/generated/codepoints"
		typed := "Parse/" + s.workload + "/generated_ast"
		figureCatalog = append(figureCatalog,
			figure{name: "ms-" + s.key + "-parse", meaning: s.workload + ", generated Go `Parse` time",
				value: func(c *figureCalc) string { return fmtTime(c.get(gen).ns) }},
			figure{name: "ms-" + s.key + "-typed", meaning: s.workload + ", generated Go `ParseValue` time",
				value: func(c *figureCalc) string { return fmtTime(c.get(typed).ns) }},
			figure{name: "ms-" + s.key + "-std", meaning: s.workload + ", standard library time (`" + s.bench + "`)",
				value: func(c *figureCalc) string { return fmtTime(c.get(s.bench).ns) }},
			figure{name: "typed-vs-std-" + s.key, meaning: s.workload + ", `ParseValue` time over standard library time, one decimal",
				value: func(c *figureCalc) string { return fmtSig(c.get(typed).ns/c.get(s.bench).ns, 2) + "×" }},
		)
	}
	over := func(num func(s struct{ key, workload, bench string }) string, metric func(figureRow) float64, keys ...string) func(c *figureCalc) []float64 {
		return func(c *figureCalc) []float64 {
			var xs []float64
			for _, s := range stdBaselines {
				if len(keys) == 0 || slices.Contains(keys, s.key) {
					xs = append(xs, metric(c.get(num(s)))/metric(c.get(s.bench)))
				}
			}
			return xs
		}
	}
	genOf := func(s struct{ key, workload, bench string }) string {
		return "Parse/" + s.workload + "/generated/codepoints"
	}
	typedOf := func(s struct{ key, workload, bench string }) string { return "Parse/" + s.workload + "/generated_ast" }
	figureCatalog = append(figureCatalog,
		figure{name: "tree-vs-std", meaning: "Generated Go `Parse` time over standard library time, the five comparable workloads",
			value: func(c *figureCalc) string { return factorRange(over(genOf, nsOf)(c)) }},
		figure{name: "typed-vs-std", meaning: "Generated Go `ParseValue` time over standard library time, the five comparable workloads",
			value: func(c *figureCalc) string { return factorRange(over(typedOf, nsOf)(c)) }},
		figure{name: "tree-vs-std-short", meaning: "The same, two significant digits",
			value: func(c *figureCalc) string { return sigRange(over(genOf, nsOf)(c)) }},
		figure{name: "typed-vs-std-short", meaning: "The same for `ParseValue`, two significant digits",
			value: func(c *figureCalc) string { return sigRange(over(typedOf, nsOf)(c)) }},
		figure{name: "recognize-generated-json-time", meaning: "JSON, generated Go `Recognize` time",
			value: func(c *figureCalc) string { return fmtTime(c.get("Recognize/JSON/generated").ns) }},
		figure{name: "json-valid-time", meaning: "JSON, `json.Valid` time",
			value: func(c *figureCalc) string { return fmtTime(c.get("Recognize/JSON/json_Valid").ns) }},
		figure{name: "typed-vs-std-memory-json-xml", meaning: "`ParseValue` bytes allocated over standard library bytes allocated, JSON then XML",
			value: func(c *figureCalc) string {
				xs := over(typedOf, bytesOf, "json", "xml")(c)
				return fmtFactor(xs[0]) + "×, " + fmtFactor(xs[1]) + "×"
			}},
		figure{name: "recognize-vs-valid", meaning: "Generated Go `Recognize` time over `json.Valid` time, JSON",
			value: func(c *figureCalc) string {
				return fmtFactor(c.get("Recognize/JSON/generated").ns/c.get("Recognize/JSON/json_Valid").ns) + "×"
			}},
		figure{name: "typescript-vs-go", meaning: "Generated TypeScript `parse` time over generated Go `Parse` time (code points), every workload but Recovery, which has no TypeScript benchmark",
			value: func(c *figureCalc) string {
				var xs []float64
				for _, w := range allWorkloads {
					if w != "Recovery" {
						xs = append(xs, c.get("TS/Parse/"+w).ns/c.get("Parse/"+w+"/generated/codepoints").ns)
					}
				}
				return factorRange(xs)
			}},
	)
}

// convertedWorkloads are the workloads whose ParseValue converts the tree of Parse.
func convertedWorkloads() []string {
	var ws []string
	for _, w := range allWorkloads {
		if !slices.Contains(directWorkloads, w) {
			ws = append(ws, w)
		}
	}
	return ws
}

// figureValues computes the figures of the catalog from a board. A figure that reads a row the
// board lacks, or a row without a value, is an error that names the row.
func figureValues(b *board.Board) (map[string]string, error) {
	type key struct {
		contest board.ContestKey
		entrant string
	}
	rows := map[key]board.Row{}
	for _, c := range b.Leaderboard {
		for _, r := range c.Rows {
			rows[key{board.ContestKey{Grammar: c.Grammar, InputName: c.InputName, OutputClass: c.OutputClass}, r.Entrant}] = r
		}
	}
	var missing []string
	get := func(name string) figureRow {
		part := "go"
		if strings.HasPrefix(name, "TS/") {
			part = "ts"
		}
		p, ok := board.PlaceRow(part, "Benchmark"+name)
		r, found := rows[key{p.Contest, p.Entrant}]
		if !ok || !found || r.TimeNs.Value == nil || r.AllocBytes.Value == nil && part == "go" {
			if !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
			return figureRow{ns: 1, bytesPerOp: 1}
		}
		out := figureRow{ns: *r.TimeNs.Value}
		if r.AllocBytes.Value != nil {
			out.bytesPerOp = *r.AllocBytes.Value
		}
		return out
	}
	commit := b.Run.SyntaxIR.Commit
	c := &figureCalc{get: get, meta: map[string]string{"commit": commit[:min(len(commit), 8)], "date": b.Run.WindowStart[:min(len(b.Run.WindowStart), 10)]}}
	values := map[string]string{}
	for _, f := range figureCatalog {
		values[f.name] = f.value(c)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the board lacks the values of %s, which figures read", strings.Join(missing, ", "))
	}
	return values, nil
}

var figureMarker = regexp.MustCompile(`<!-- fig:([a-z0-9-]+) -->(.*?)<!-- /fig -->`)

// figuresFile is the format of figures.json: the value of every figure by its name.
type figuresFile struct {
	Figures map[string]string `json:"figures"`
}

// encodeFigures returns the contents of figures.json for the values of the figures.
func encodeFigures(values map[string]string) ([]byte, error) {
	data, err := json.MarshalIndent(figuresFile{Figures: values}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// decodeFigures reads the contents of figures.json.
func decodeFigures(data []byte) (map[string]string, error) {
	var f figuresFile
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("figures.json: %w", err)
	}
	if len(f.Figures) == 0 {
		return nil, fmt.Errorf("figures.json lists no figures")
	}
	return f.Figures, nil
}

// figureDocuments lists the documents of a SyntaxIR checkout that may quote figures: README.md and
// the Markdown files of docs/.
func figureDocuments(root string) ([]string, error) {
	docs := []string{filepath.Join(root, "README.md")}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".md") {
			docs = append(docs, path)
		}
		return nil
	})
	return docs, err
}

// applyFigures sets the text of every figure marker in the documents to the value of its figure. It
// returns the documents whose markers were stale, and writes them when write is set. A marker
// that names no figure, or a figure that this run lacks, is an error.
func applyFigures(root string, values map[string]string, write bool) (stale []string, err error) {
	docs, err := figureDocuments(root)
	if err != nil {
		return nil, err
	}
	for _, path := range docs {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var bad []string
		out := figureMarker.ReplaceAllStringFunc(string(data), func(m string) string {
			sub := figureMarker.FindStringSubmatch(m)
			v, ok := values[sub[1]]
			if !ok {
				bad = append(bad, sub[1])
				return m
			}
			return "<!-- fig:" + sub[1] + " -->" + v + "<!-- /fig -->"
		})
		if len(bad) > 0 {
			rel, _ := filepath.Rel(root, path)
			return nil, fmt.Errorf("%s quotes figures that the results do not give: %s", rel, strings.Join(bad, ", "))
		}
		if out == string(data) {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		stale = append(stale, rel)
		if write {
			if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
				return nil, err
			}
		}
	}
	return stale, nil
}
