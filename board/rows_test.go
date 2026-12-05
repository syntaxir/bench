package board

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPlaceRow(t *testing.T) {
	cases := []struct {
		part, name string
		want       Placement
	}{
		{"go", "BenchmarkParse/JSON/closure/codepoints-14", Placement{ContestKey{"json", "JSON document, 256 KB", ClassTypedValues}, "syntaxir/go/closure", "", ""}},
		{"go", "BenchmarkParse/JSON/bytecode/bytes", Placement{ContestKey{"json", "JSON document, 256 KB", ClassTypedValues}, "syntaxir/go/vm-recursive/bytes", UnrankedVariant, ""}},
		{"go", "BenchmarkParse/XML/generated/codepoints", Placement{ContestKey{"xml", "XML document, 256 KB", ClassTypedValues}, "syntaxir/go/generated/node", UnrankedVariant, ""}},
		{"go", "BenchmarkParse/CSV/generated_ast", Placement{ContestKey{"csv", "CSV, 5000 records", ClassTypedValues}, "syntaxir/go/generated", "", ""}},
		{"go", "BenchmarkParse/JSON/encoding_json", Placement{ContestKey{"json", "JSON document, 256 KB", ClassTypedValues}, "go-stdlib/encoding-json", "", ""}},
		{"go", "BenchmarkParse/XML/encoding_xml", Placement{ContestKey{"xml", "XML document, 256 KB", ClassTypedValues}, "go-stdlib/encoding-xml", UnrankedReference, "a tree: it reads the tokens"}},
		{"go", "BenchmarkParse/Arith_LeftRec/go_parser", Placement{ContestKey{"calc-leftrec", "arithmetic, 20000 terms", ClassTypedValues}, "go-stdlib/go-parser", UnrankedReference, "the grammar's own values: it parses the arithmetic as Go expressions"}},
		{"go", "BenchmarkParse/Arith_OperatorsRule/go_parser", Placement{ContestKey{"calc-operators", "arithmetic, 20000 terms", ClassTypedValues}, "go-stdlib/go-parser", UnrankedReference, "the grammar's own values: it parses the arithmetic as Go expressions"}},
		{"go", "BenchmarkRecognize/JSON/iterative", Placement{ContestKey{"json", "JSON document, 256 KB", ClassMatching}, "syntaxir/go/vm-iterative/recognize", "", ""}},
		{"go", "BenchmarkRecognize/JSON/generated", Placement{ContestKey{"json", "JSON document, 256 KB", ClassMatching}, "syntaxir/go/generated/recognize", "", ""}},
		{"go", "BenchmarkRecognize/JSON/json_Valid", Placement{ContestKey{"json", "JSON document, 256 KB", ClassMatching}, "go-stdlib/json-valid", "", ""}},
		{"ts", "BenchmarkTS/ParseValue/Outline", Placement{ContestKey{"outline", "outline, 5000 lines", ClassTypedValues}, "syntaxir/ts/generated", "", ""}},
		{"ts", "BenchmarkTS/Parse/Outline", Placement{ContestKey{"outline", "outline, 5000 lines", ClassTypedValues}, "syntaxir/ts/generated/node", UnrankedVariant, ""}},
		{"wedge", "BenchmarkWedge/calc/long/pigeon-8", Placement{ContestKey{"calc", "wedge input, at most 128 KB", ClassTypedValues}, "pigeon/go", UnrankedUnchecked, ""}},
		{"wedge", "BenchmarkWedge/json/short/sxir", Placement{ContestKey{"json", "wedge input, at most 1 KB", ClassTypedValues}, "syntaxir/go/generated", "", ""}},
	}
	for _, tc := range cases {
		got, ok := PlaceRow(tc.part, tc.name)
		if !ok || got != tc.want {
			t.Errorf("PlaceRow(%s, %s) = %+v, %v; want %+v", tc.part, tc.name, got, ok, tc.want)
		}
	}
	for _, off := range []struct{ part, name string }{
		{"go", "BenchmarkControlledParse/JSON/closure/bytes"},
		{"go", "BenchmarkParse/Unknown/closure/bytes"},
		{"go", "BenchmarkParse/JSON/closure/runes"},
		{"go", "BenchmarkParse/JSON/unknown_tool"},
		{"go", "BenchmarkParse/JSON"},
		{"ts", "BenchmarkTS/Other/JSON"},
		{"wedge", "BenchmarkWedge/json/medium/sxir"},
		{"gen", "BenchmarkGeneration/JSON"},
	} {
		if p, ok := PlaceRow(off.part, off.name); ok {
			t.Errorf("PlaceRow(%s, %s) = %+v, want no placement", off.part, off.name, p)
		}
	}
}

// TestPlaceRowCoversTheResults places every row of the committed results of the leaderboard's
// benchmarks, and checks that no contest holds an entrant twice and every contest has a ranked row.
func TestPlaceRowCoversTheResults(t *testing.T) {
	type file struct{ part, path, prefix string }
	files := []file{
		{"go", "../results/results.txt", "BenchmarkParse/"},
		{"go", "../results/results.txt", "BenchmarkRecognize/"},
		{"ts", "../results/results-ts.txt", "BenchmarkTS/"},
	}
	entrants := map[ContestKey]map[string]bool{}
	ranked := map[ContestKey]bool{}
	for _, f := range files {
		fh, err := os.Open(f.path)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		seen := 0
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) == 0 {
				continue
			}
			name := fs[0]
			if !strings.HasPrefix(name, f.prefix) {
				continue
			}
			seen++
			p, ok := PlaceRow(f.part, name)
			if !ok {
				t.Errorf("%s: %s has no placement", f.path, name)
				continue
			}
			if entrants[p.Contest] == nil {
				entrants[p.Contest] = map[string]bool{}
			}
			entrants[p.Contest][p.Entrant] = true
			ranked[p.Contest] = ranked[p.Contest] || p.Ranked()
		}
		fh.Close()
		if seen == 0 {
			t.Errorf("%s has no %s rows", f.path, f.prefix)
		}
	}
	for k := range entrants {
		if !ranked[k] {
			t.Errorf("contest %+v has no ranked row", k)
		}
	}
	// One entrant per row name: two row names of one contest never map to one entrant.
	names := map[ContestKey]map[string]string{}
	for _, f := range files {
		data, _ := os.ReadFile(f.path)
		for _, line := range strings.Split(string(data), "\n") {
			fs := strings.Fields(line)
			if len(fs) == 0 {
				continue
			}
			name := procs.ReplaceAllString(fs[0], "")
			p, ok := PlaceRow(f.part, name)
			if !ok {
				continue
			}
			if names[p.Contest] == nil {
				names[p.Contest] = map[string]string{}
			}
			if prev, dup := names[p.Contest][p.Entrant]; dup && prev != name {
				t.Errorf("%s and %s both place %s in %+v", prev, name, p.Entrant, p.Contest)
			}
			names[p.Contest][p.Entrant] = name
		}
	}
}

// TestPlacementsHoldOtherTools checks that every placement that takes part in a ranking is a row of
// a framework that the board ranks, so that the generator never ranks a row that Validate refuses.
func TestPlacementsHoldOtherTools(t *testing.T) {
	var ps []Placement
	for _, p := range wedgeTools {
		ps = append(ps, p)
	}
	for _, e := range backends {
		ps = append(ps, Placement{Entrant: e})
	}
	for _, e := range stdlibRows {
		ps = append(ps, Placement{Entrant: e})
	}
	for _, p := range ps {
		framework, _, _ := strings.Cut(p.Entrant, "/")
		if p.Ranked() && !slices.Contains(RankedFrameworks, framework) {
			t.Errorf("%s: ranked, but the board ranks only %v", p.Entrant, RankedFrameworks)
		}
	}
}
