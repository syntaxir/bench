// Package scaling is the input corpus of the board's scaling view: one ordinary input shape per
// grammar, which package freshproc runs up its size ladder, from 1 KB in doublings, for the
// outcome, peak memory and units of one parse and the warm time of the rungs that complete. The
// generators are deterministic, built from fixed seeds, and make valid inputs of at most the size
// they are asked for and at least half of it.
package scaling

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/stats"
)

// Family is the family of every scaling case on its page.
const Family = "ordinary"

// Corpus is the scaling corpus as the harness runs it: its cases, each timed rung's parse repeated
// warm for 1 s after the first by default.
func Corpus() freshproc.Corpus {
	return freshproc.Corpus{Name: "scaling", Cases: Cases, Rule: stats.BoardContinuation, Warm: time.Second}
}

// Cases are the scaling cases, one per grammar, in the order the scaling view lists them.
var Cases = []freshproc.Case{
	{ID: "json-records", Family: Family, Grammar: "json", Shape: "an indented array of records: numbers, strings with escapes, booleans, nulls, nested objects and arrays", Valid: true, Make: jsonRecords},
	{ID: "csv-records", Family: Family, Grammar: "csv", Shape: "records of six fields, some quoted with commas, quotes and line breaks", Valid: true, Make: csvRecords},
	{ID: "xml-catalog", Family: Family, Grammar: "xml", Shape: "a catalog of items with attributes, nested elements, entities and comments", Valid: true, Make: xmlCatalog},
	{ID: "go-functions", Family: Family, Grammar: "golang", Shape: "a package of type declarations and functions with loops, conditions, calls and composite literals", Valid: true, Make: goFunctions},
}

// CaseByID returns the case with the id, or false.
func CaseByID(id string) (freshproc.Case, bool) {
	for _, c := range Cases {
		if c.ID == id {
			return c, true
		}
	}
	return freshproc.Case{}, false
}

// units returns prefix, then unit(r, i) for i = 0, 1, … as long as it fits in size with suffix,
// joined by sep, then suffix. r is seeded by seed, so the same size gives the same input, and a
// larger size extends a smaller one's units.
func units(size int, seed uint64, prefix string, unit func(r *rand.Rand, i int) string, sep, suffix string) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; ; i++ {
		u := unit(r, i)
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

var words = []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta", "iota", "kappa", "lambda", "mu"}

func word(r *rand.Rand) string { return words[r.IntN(len(words))] }

func jsonRecords(size int) []byte {
	return units(size, 1, "[\n", func(r *rand.Rand, i int) string {
		tags := make([]string, 1+r.IntN(4))
		for k := range tags {
			tags[k] = fmt.Sprintf("%q", word(r))
		}
		note := "null"
		if r.IntN(3) > 0 {
			note = fmt.Sprintf(`"%s said \"%s\"\n%s\té"`, word(r), word(r), word(r))
		}
		return fmt.Sprintf(`  {
    "id": %d,
    "name": "%s %s",
    "score": %d.%02d,
    "ratio": -%d.%de-%d,
    "active": %t,
    "tags": [%s],
    "note": %s,
    "location": {"x": %d, "y": %d, "labels": {"short": "%s", "long": "%s %s"}}
  }`, i, word(r), word(r), r.IntN(1000), r.IntN(100), r.IntN(10), r.IntN(10), 1+r.IntN(9), r.IntN(2) == 0,
			strings.Join(tags, ", "), note, r.IntN(10000), r.IntN(10000), word(r), word(r), word(r))
	}, ",\n", "\n]\n")
}

func csvRecords(size int) []byte {
	return units(size, 2, "id,name,city,amount,flag,comment\n", func(r *rand.Rand, i int) string {
		comment := word(r)
		switch r.IntN(4) {
		case 0:
			comment = fmt.Sprintf(`"%s, %s"`, word(r), word(r))
		case 1:
			comment = fmt.Sprintf(`"she said ""%s"""`, word(r))
		case 2:
			comment = fmt.Sprintf("\"%s\n%s\"", word(r), word(r))
		}
		return fmt.Sprintf("%d,%s %s,%s,%d.%02d,%t,%s\n", i, word(r), word(r), word(r), r.IntN(100000), r.IntN(100), r.IntN(2) == 0, comment)
	}, "", "")
}

func xmlCatalog(size int) []byte {
	return units(size, 3, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<catalog>\n", func(r *rand.Rand, i int) string {
		var extra string
		if r.IntN(3) == 0 {
			extra = fmt.Sprintf("    <!-- %s %s -->\n", word(r), word(r))
		}
		return fmt.Sprintf(`  <item id="%d" kind="%s" available="%t">
%s    <name>%s &amp; %s</name>
    <price currency="EUR">%d.%02d</price>
    <tags><tag>%s</tag><tag>%s</tag></tags>
    <description>%s &lt;%s&gt; %s</description>
  </item>
`, i, word(r), r.IntN(2) == 0, extra, word(r), word(r), r.IntN(1000), r.IntN(100), word(r), word(r), word(r), word(r), word(r))
	}, "", "</catalog>\n")
}

func goFunctions(size int) []byte {
	return units(size, 4, "package catalog\n\nimport \"fmt\"\n\n", func(r *rand.Rand, i int) string {
		w1, w2 := word(r), word(r)
		return fmt.Sprintf(`// Item%[1]d is an item of the catalog.
type Item%[1]d struct {
	Name  string
	Count int
	Tags  []string
}

// Total%[1]d returns the weighted count of the items named %[2]s.
func Total%[1]d(items []Item%[1]d, weight float64) (float64, error) {
	var total float64
	for i, it := range items {
		if it.Name != %[2]q && it.Count > %[3]d {
			continue
		}
		switch {
		case len(it.Tags) == 0:
			return 0, fmt.Errorf("item %%d has no tags", i)
		case it.Tags[0] == %[4]q:
			total += float64(it.Count) * weight * %[5]d.5
		default:
			total += float64(it.Count+len(it.Tags)) / (weight + 1)
		}
	}
	m := map[string]int{%[2]q: %[3]d, %[4]q: len(items)}
	_ = m
	return total, nil
}
`, i, w1, r.IntN(100), w2, r.IntN(10))
	}, "\n", "")
}
