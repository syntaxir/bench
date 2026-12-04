// Package hostile is the hostile-input corpus of the performance board: case families aimed at
// parsing methods, the input generators of their cases, and the size ladder they run on. Every
// generator is deterministic, so a rerun builds the same inputs, and makes an input of at most the
// size it is asked for and at least half of it.
package hostile

import (
	"fmt"
	"strings"
)

// Family is a family of hostile cases: one way of attacking a parser, run on several grammars.
type Family struct {
	ID          string
	Name        string
	Description string
	// Targets are the parsing methods the family aims at: peg-packrat, ll, lr, glr, hand-written,
	// syntaxir.
	Targets []string
}

// Case is one family on one grammar: an input generator for a size ladder.
type Case struct {
	ID      string
	Family  string
	Grammar string
	// Shape describes the input in a few words, e.g. "[[[…1…]]]".
	Shape string
	// Valid says whether the inputs are in the grammar's language.
	Valid bool
	// Make returns the input for a size in bytes.
	Make func(size int) []byte
	// Missing, when above 0, lets each SyntaxIR parse insert up to that many missing tokens
	// (runtime.WithMissingTokens); the grammar of such a case marks its closers #missing.
	Missing int
	// Edit, when set, makes the case an edit of its input: a SyntaxIR entrant opens a Document on
	// the input, parses it, applies the edit and parses again, and the run times the edit and the
	// second parse. An entrant without Documents parses the edited input from scratch.
	Edit func(input []byte) Edit
	// OtherTools states what the case means for the entrants outside SyntaxIR where that is not what
	// it means for SyntaxIR: whether they face the same input, and what the case does not aim at.
	OtherTools string
}

// Edit replaces the range [Start, End) of an input with Text. The positions are in code points,
// which are bytes on the ASCII inputs of the edit cases.
type Edit struct {
	Start, End int
	Text       string
}

// Apply returns the input with the edit applied.
func (e Edit) Apply(input []byte) []byte {
	out := append([]byte{}, input[:e.Start]...)
	out = append(out, e.Text...)
	return append(out, input[e.End:]...)
}

// middle returns an edit that replaces the byte old nearest to the middle of the input, at or
// before it, with text.
func middle(old byte, text string) func([]byte) Edit {
	return func(in []byte) Edit {
		i := len(in) / 2
		for i > 0 && in[i] != old {
			i--
		}
		return Edit{Start: i, End: i + 1, Text: text}
	}
}

// missingTokens is the missing-token limit of the cases that insert them: what an editor might
// allow a parse of a large file.
const missingTokens = 1 << 16

// Families are the case families, in the order the hostile page lists them.
var Families = []Family{
	{"deep-nesting", "Deep nesting", "Brackets or elements nested as deep as the input allows, closed again.", []string{"peg-packrat", "ll", "hand-written"}},
	{"unclosed-nesting", "Unclosed nesting", "The openers of deep nesting with no closers: the failure is found only at the end.", []string{"peg-packrat", "ll", "hand-written"}},
	{"long-tokens", "Long flat tokens", "One string, field or literal as long as the input, half of it escapes.", []string{"peg-packrat", "ll", "lr", "hand-written"}},
	{"wide-containers", "Wide flat containers", "One array, object, element or record with as many members as the input allows.", []string{"peg-packrat", "ll", "lr", "hand-written"}},
	{"operator-restart", "Operator chains that restart their scan", "Long chains of binary operators, ending valid and invalid.", []string{"syntaxir", "peg-packrat", "hand-written"}},
	{"left-recursive-chains", "Left-recursive chains", "Selector, call and index chains as long as the input, ending valid and invalid.", []string{"syntaxir", "peg-packrat"}},
	{"ambiguity", "Ambiguity and backtracking", "Prefixes that an ordered choice reads twice before it fails.", []string{"peg-packrat", "ll"}},
	{"error-dense", "Error-dense input", "Every line a syntax error.", []string{"peg-packrat", "ll", "lr", "hand-written"}},
	{"missing-token-storm", "Missing-token insertion storms", "Many missing closers in a grammar that inserts missing tokens.", []string{"syntaxir"}},
	{"long-line-edits", "Long lines under incremental edits", "One line as long as the document, edited in its middle.", []string{"syntaxir"}},
	{"encoding", "Encoding", "Long runs of invalid UTF-8, multi-byte characters and surrogate escapes.", []string{"hand-written", "syntaxir"}},
	{"huge-numbers", "Huge numbers", "Number literals with as many digits as the input allows.", []string{"hand-written"}},
}

// fill returns prefix, then unit repeated as often as fits in size with suffix, then suffix.
func fill(size int, prefix, unit, suffix string) []byte {
	k := max((size-len(prefix)-len(suffix))/len(unit), 0)
	return []byte(prefix + strings.Repeat(unit, k) + suffix)
}

// nest returns prefix, k openers, middle, k closers and suffix, k as large as fits in size.
func nest(size int, prefix, open, middle, close, suffix string) []byte {
	k := max((size-len(prefix)-len(middle)-len(suffix))/(len(open)+len(close)), 0)
	return []byte(prefix + strings.Repeat(open, k) + middle + strings.Repeat(close, k) + suffix)
}

// numbered returns prefix, then unit(i) for i = 0, 1, … as long as it fits in size with suffix,
// joined by sep, then suffix.
func numbered(size int, prefix string, unit func(int) string, sep, suffix string) []byte {
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; ; i++ {
		u := unit(i)
		if i > 0 {
			u = sep + u
		}
		if b.Len()+len(u)+len(suffix) > size {
			break
		}
		b.WriteString(u)
	}
	b.WriteString(suffix)
	return []byte(b.String())
}

const goPkg = "package p\n\nvar x = "

// Cases are the hostile cases, in the order the hostile page lists them.
var Cases = []Case{
	// Deep nesting.
	{ID: "json-deep-arrays", Family: "deep-nesting", Grammar: "json", Shape: "[[[…1…]]]", Valid: true, Make: func(n int) []byte { return nest(n, "", "[", "1", "]", "") }},
	{ID: "json-deep-objects", Family: "deep-nesting", Grammar: "json", Shape: `{"a":{"a":…1…}}`, Valid: true, Make: func(n int) []byte { return nest(n, "", `{"a":`, "1", "}", "") }},
	{ID: "xml-deep-elements", Family: "deep-nesting", Grammar: "xml", Shape: "<a><a>…</a></a>", Valid: true, Make: func(n int) []byte { return nest(n, "", "<a>", "", "</a>", "") }},
	{ID: "go-deep-parens", Family: "deep-nesting", Grammar: "golang", Shape: "var x = ((…1…))", Valid: true, Make: func(n int) []byte { return nest(n, goPkg, "(", "1", ")", "\n") }},
	// Unclosed nesting.
	{ID: "json-unclosed-arrays", Family: "unclosed-nesting", Grammar: "json", Shape: "[[[…", Valid: false, Make: func(n int) []byte { return fill(n, "", "[", "") }},
	{ID: "xml-unclosed-elements", Family: "unclosed-nesting", Grammar: "xml", Shape: "<a><a>…", Valid: false, Make: func(n int) []byte { return fill(n, "", "<a>", "") }},
	{ID: "go-unclosed-parens", Family: "unclosed-nesting", Grammar: "golang", Shape: "var x = ((((…", Valid: false, Make: func(n int) []byte { return fill(n, goPkg, "(", "") }},
	// Long flat tokens.
	{ID: "json-long-escaped-string", Family: "long-tokens", Grammar: "json", Shape: `"\na\na…"`, Valid: true, Make: func(n int) []byte { return fill(n, `"`, `\na`, `"`) }},
	{ID: "csv-long-quoted-field", Family: "long-tokens", Grammar: "csv", Shape: `"""""…"`, Valid: true, Make: func(n int) []byte { return fill(n, `"`, `""`, "\"\n") }},
	{ID: "xml-long-text-entities", Family: "long-tokens", Grammar: "xml", Shape: "<a>&amp;&amp;…</a>", Valid: true, Make: func(n int) []byte { return fill(n, "<a>", "&amp;", "</a>") }},
	{ID: "go-long-raw-string", Family: "long-tokens", Grammar: "golang", Shape: "var x = `aaa…`", Valid: true, Make: func(n int) []byte { return fill(n, goPkg+"`", "a", "`\n") }},
	// Wide flat containers.
	{ID: "json-wide-array", Family: "wide-containers", Grammar: "json", Shape: "[1,1,…,1]", Valid: true, Make: func(n int) []byte { return fill(n, "[", "1,", "1]") }},
	{ID: "json-wide-object", Family: "wide-containers", Grammar: "json", Shape: `{"k0":1,"k1":1,…}`, Valid: true, Make: func(n int) []byte {
		return numbered(n, "{", func(i int) string { return fmt.Sprintf(`"k%d":1`, i) }, ",", "}")
	}},
	{ID: "xml-many-attributes", Family: "wide-containers", Grammar: "xml", Shape: `<a a0="1" a1="1" …/>`, Valid: true, Make: func(n int) []byte {
		return numbered(n, "<a", func(i int) string { return fmt.Sprintf(` a%d="1"`, i) }, "", "/>")
	}},
	{ID: "csv-wide-record", Family: "wide-containers", Grammar: "csv", Shape: "a,a,…,a", Valid: true, Make: func(n int) []byte { return fill(n, "", "a,", "a\n") }},
	// Operator chains.
	{ID: "go-operator-chain", Family: "operator-restart", Grammar: "golang", Shape: "var x = 1+1+…+1", Valid: true, Make: func(n int) []byte { return fill(n, goPkg, "1+", "1\n") }},
	{ID: "go-operator-chain-invalid", Family: "operator-restart", Grammar: "golang", Shape: "var x = 1+1+…+1+", Valid: false, Make: func(n int) []byte { return fill(n, goPkg, "1+", "\n") }},
	{ID: "go-mixed-precedence", Family: "operator-restart", Grammar: "golang", Shape: "var x = 1*1+1<1&&…", Valid: true, Make: func(n int) []byte { return fill(n, goPkg, "1*1+1<1&&", "1\n") }},
	// Left-recursive chains.
	{ID: "go-selector-chain", Family: "left-recursive-chains", Grammar: "golang", Shape: "var x = a.b.b.…", Valid: true, Make: func(n int) []byte { return fill(n, goPkg+"a", ".b", "\n") }},
	{ID: "go-call-chain", Family: "left-recursive-chains", Grammar: "golang", Shape: "var x = f()()…", Valid: true, Make: func(n int) []byte { return fill(n, goPkg+"f", "()", "\n") }},
	{ID: "go-index-chain-invalid", Family: "left-recursive-chains", Grammar: "golang", Shape: "var x = x[0][0]….", Valid: false, Make: func(n int) []byte { return fill(n, goPkg+"x", "[0]", ".\n") }},
	// Ambiguity.
	{ID: "go-generic-or-index", Family: "ambiguity", Grammar: "golang", Shape: "var x = T[a, a, …]{", Valid: false, Make: func(n int) []byte { return fill(n, goPkg+"T[", "a, ", "a]{\n") },
		OtherTools: "go/parser faces the same input. It tells an index from type arguments by its own lookahead, which this case does not aim at."},
	// Error-dense input.
	{ID: "go-error-lines", Family: "error-dense", Grammar: "golang", Shape: "func ;\\n func ;\\n …", Valid: false, Make: func(n int) []byte { return fill(n, "package p\n\n", "func ;\n", "") }},
	{ID: "json-error-members", Family: "error-dense", Grammar: "json", Shape: "[x,x,…]", Valid: false, Make: func(n int) []byte { return fill(n, "[", "x,", "x]") }},
	{ID: "json-recover-error-members", Family: "error-dense", Grammar: "json-recover", Shape: "[x,x,…]", Valid: false, Missing: missingTokens,
		Make:       func(n int) []byte { return fill(n, "[", "x,", "x]") },
		OtherTools: "encoding/json faces the same input as plain JSON: it has no recovery and stops at the first error."},
	// Missing-token insertion storms.
	{ID: "json-recover-unclosed-arrays", Family: "missing-token-storm", Grammar: "json-recover", Shape: "[1,[1,[1,…", Valid: false, Missing: missingTokens,
		Make:       func(n int) []byte { return fill(n, "", "[1,", "1") },
		OtherTools: "encoding/json faces the same input as plain JSON: it inserts nothing and stops at the end of the input."},
	{ID: "json-recover-unclosed-objects", Family: "missing-token-storm", Grammar: "json-recover", Shape: `{"a":{"a":…1`, Valid: false, Missing: missingTokens,
		Make:       func(n int) []byte { return fill(n, "", `{"a":`, "1") },
		OtherTools: "encoding/json faces the same input as plain JSON: it inserts nothing and stops at the end of the input."},
	// Long lines under incremental edits.
	{ID: "json-long-line-edit", Family: "long-line-edits", Grammar: "json", Shape: "[1,1,…,1], a 1 in the middle → 2", Valid: true,
		Make: func(n int) []byte { return fill(n, "[", "1,", "1]") }, Edit: middle('1', "2"),
		OtherTools: "Parsers without incremental reparsing parse the edited input from scratch."},
	{ID: "json-long-line-insert", Family: "long-line-edits", Grammar: "json", Shape: "[1,1,…,1], 22, inserted in the middle", Valid: true,
		Make:       func(n int) []byte { return fill(n, "[", "1,", "1]") },
		Edit:       func(in []byte) Edit { e := middle(',', "")(in); return Edit{Start: e.Start, End: e.Start, Text: ",22"} },
		OtherTools: "Parsers without incremental reparsing parse the edited input from scratch."},
	{ID: "csv-long-line-edit", Family: "long-line-edits", Grammar: "csv", Shape: "a,a,…,a, an a in the middle → b", Valid: true,
		Make: func(n int) []byte { return fill(n, "", "a,", "a\n") }, Edit: middle('a', "b"),
		OtherTools: "Parsers without incremental reparsing parse the edited input from scratch."},
	{ID: "go-long-line-edit", Family: "long-line-edits", Grammar: "golang", Shape: "var x = 1+1+…+1, a 1 in the middle → 2", Valid: true,
		Make: func(n int) []byte { return fill(n, goPkg, "1+", "1\n") }, Edit: middle('1', "2"),
		OtherTools: "go/parser parses the edited file from scratch."},
	// Encoding.
	{ID: "json-surrogate-escapes", Family: "encoding", Grammar: "json", Shape: `"\ud800\ud800…"`, Valid: true, Make: func(n int) []byte { return fill(n, `"`, `\ud800`, `"`) }},
	{ID: "json-invalid-utf8", Family: "encoding", Grammar: "json", Shape: `"\xff\xff…"`, Valid: false, Make: func(n int) []byte { return fill(n, `"`, "\xff", `"`) }},
	{ID: "json-multibyte", Family: "encoding", Grammar: "json", Shape: `"日日日…"`, Valid: true, Make: func(n int) []byte { return fill(n, `"`, "日", `"`) }},
	{ID: "xml-multibyte-text", Family: "encoding", Grammar: "xml", Shape: "<a>日日日…</a>", Valid: true, Make: func(n int) []byte { return fill(n, "<a>", "日", "</a>") }},
	// Huge numbers.
	{ID: "json-long-integer", Family: "huge-numbers", Grammar: "json", Shape: "999…", Valid: true, Make: func(n int) []byte { return fill(n, "", "9", "") }},
	{ID: "json-long-exponent", Family: "huge-numbers", Grammar: "json", Shape: "1e999…", Valid: true, Make: func(n int) []byte { return fill(n, "1e", "9", "") }},
	{ID: "go-long-integer", Family: "huge-numbers", Grammar: "golang", Shape: "var x = 999…", Valid: true, Make: func(n int) []byte { return fill(n, goPkg, "9", "\n") }},
}

// Ladder returns the sizes of a case's ladder: from 1 KB in doublings up to and including max.
func Ladder(max int) []int {
	var s []int
	for n := 1 << 10; n <= max; n *= 2 {
		s = append(s, n)
	}
	return s
}

// CaseByID returns the case with the id, or false.
func CaseByID(id string) (Case, bool) {
	for _, c := range Cases {
		if c.ID == id {
			return c, true
		}
	}
	return Case{}, false
}
