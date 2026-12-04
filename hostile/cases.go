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
}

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
	{"json-deep-arrays", "deep-nesting", "json", "[[[…1…]]]", true, func(n int) []byte { return nest(n, "", "[", "1", "]", "") }},
	{"json-deep-objects", "deep-nesting", "json", `{"a":{"a":…1…}}`, true, func(n int) []byte { return nest(n, "", `{"a":`, "1", "}", "") }},
	{"xml-deep-elements", "deep-nesting", "xml", "<a><a>…</a></a>", true, func(n int) []byte { return nest(n, "", "<a>", "", "</a>", "") }},
	{"go-deep-parens", "deep-nesting", "golang", "var x = ((…1…))", true, func(n int) []byte { return nest(n, goPkg, "(", "1", ")", "\n") }},
	// Unclosed nesting.
	{"json-unclosed-arrays", "unclosed-nesting", "json", "[[[…", false, func(n int) []byte { return fill(n, "", "[", "") }},
	{"xml-unclosed-elements", "unclosed-nesting", "xml", "<a><a>…", false, func(n int) []byte { return fill(n, "", "<a>", "") }},
	{"go-unclosed-parens", "unclosed-nesting", "golang", "var x = ((((…", false, func(n int) []byte { return fill(n, goPkg, "(", "") }},
	// Long flat tokens.
	{"json-long-escaped-string", "long-tokens", "json", `"\na\na…"`, true, func(n int) []byte { return fill(n, `"`, `\na`, `"`) }},
	{"csv-long-quoted-field", "long-tokens", "csv", `"""""…"`, true, func(n int) []byte { return fill(n, `"`, `""`, "\"\n") }},
	{"xml-long-text-entities", "long-tokens", "xml", "<a>&amp;&amp;…</a>", true, func(n int) []byte { return fill(n, "<a>", "&amp;", "</a>") }},
	{"go-long-raw-string", "long-tokens", "golang", "var x = `aaa…`", true, func(n int) []byte { return fill(n, goPkg+"`", "a", "`\n") }},
	// Wide flat containers.
	{"json-wide-array", "wide-containers", "json", "[1,1,…,1]", true, func(n int) []byte { return fill(n, "[", "1,", "1]") }},
	{"json-wide-object", "wide-containers", "json", `{"k0":1,"k1":1,…}`, true, func(n int) []byte {
		return numbered(n, "{", func(i int) string { return fmt.Sprintf(`"k%d":1`, i) }, ",", "}")
	}},
	{"xml-many-attributes", "wide-containers", "xml", `<a a0="1" a1="1" …/>`, true, func(n int) []byte {
		return numbered(n, "<a", func(i int) string { return fmt.Sprintf(` a%d="1"`, i) }, "", "/>")
	}},
	{"csv-wide-record", "wide-containers", "csv", "a,a,…,a", true, func(n int) []byte { return fill(n, "", "a,", "a\n") }},
	// Operator chains.
	{"go-operator-chain", "operator-restart", "golang", "var x = 1+1+…+1", true, func(n int) []byte { return fill(n, goPkg, "1+", "1\n") }},
	{"go-operator-chain-invalid", "operator-restart", "golang", "var x = 1+1+…+1+", false, func(n int) []byte { return fill(n, goPkg, "1+", "\n") }},
	{"go-mixed-precedence", "operator-restart", "golang", "var x = 1*1+1<1&&…", true, func(n int) []byte { return fill(n, goPkg, "1*1+1<1&&", "1\n") }},
	// Left-recursive chains.
	{"go-selector-chain", "left-recursive-chains", "golang", "var x = a.b.b.…", true, func(n int) []byte { return fill(n, goPkg+"a", ".b", "\n") }},
	{"go-call-chain", "left-recursive-chains", "golang", "var x = f()()…", true, func(n int) []byte { return fill(n, goPkg+"f", "()", "\n") }},
	{"go-index-chain-invalid", "left-recursive-chains", "golang", "var x = x[0][0]….", false, func(n int) []byte { return fill(n, goPkg+"x", "[0]", ".\n") }},
	// Ambiguity.
	{"go-generic-or-index", "ambiguity", "golang", "var x = T[a, a, …]{", false, func(n int) []byte { return fill(n, goPkg+"T[", "a, ", "a]{\n") }},
	// Error-dense input.
	{"go-error-lines", "error-dense", "golang", "func ;\\n func ;\\n …", false, func(n int) []byte { return fill(n, "package p\n\n", "func ;\n", "") }},
	{"json-error-members", "error-dense", "json", "[x,x,…]", false, func(n int) []byte { return fill(n, "[", "x,", "x]") }},
	// Encoding.
	{"json-surrogate-escapes", "encoding", "json", `"\ud800\ud800…"`, true, func(n int) []byte { return fill(n, `"`, `\ud800`, `"`) }},
	{"json-invalid-utf8", "encoding", "json", `"\xff\xff…"`, false, func(n int) []byte { return fill(n, `"`, "\xff", `"`) }},
	{"json-multibyte", "encoding", "json", `"日日日…"`, true, func(n int) []byte { return fill(n, `"`, "日", `"`) }},
	{"xml-multibyte-text", "encoding", "xml", "<a>日日日…</a>", true, func(n int) []byte { return fill(n, "<a>", "日", "</a>") }},
	// Huge numbers.
	{"json-long-integer", "huge-numbers", "json", "999…", true, func(n int) []byte { return fill(n, "", "9", "") }},
	{"json-long-exponent", "huge-numbers", "json", "1e999…", true, func(n int) []byte { return fill(n, "1e", "9", "") }},
	{"go-long-integer", "huge-numbers", "golang", "var x = 999…", true, func(n int) []byte { return fill(n, goPkg, "9", "\n") }},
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
