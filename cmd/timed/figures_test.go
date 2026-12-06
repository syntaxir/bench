package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

func TestFormats(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{fmtTime(14_300_000), "14.3 ms"},
		{fmtTime(730_000), "730 µs"},
		{fmtTime(6_832_000), "6.83 ms"},
		{fmtTime(100_385_000), "100 ms"},
		{fmtFactor(1.2649), "1.26"},
		{fmtSig(160.4, 2), "160"},
		{fmtSig(1.84, 2), "1.8"},
		{rangeOf("1.0", "1.0"), "1.0"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// figureRows are the rows that the figures read, by their benchmark names as figureCalc.get takes
// them.
func figureRows() []string {
	var names []string
	for _, w := range allWorkloads {
		for _, b := range []string{"closure", "bytecode", "iterative", "generated"} {
			names = append(names, "Parse/"+w+"/"+b+"/codepoints", "Parse/"+w+"/"+b+"/bytes")
		}
		names = append(names, "Parse/"+w+"/generated_ast", "Recognize/"+w+"/closure", "Recognize/"+w+"/generated")
		if w != "Recovery" {
			names = append(names, "TS/Parse/"+w)
		}
	}
	for _, s := range stdBaselines {
		names = append(names, s.bench)
	}
	return append(names, "Recognize/JSON/json_Valid")
}

// figureBoard returns a board whose leaderboard holds the rows by their benchmark names, each with
// the time and the allocated bytes that value gives.
func figureBoard(t *testing.T, rows map[string][2]float64) *board.Board {
	t.Helper()
	b := &board.Board{}
	b.Run.SyntaxIR.Commit = "0123456789abcdef0123456789abcdef01234567"
	b.Run.WindowStart = "2026-12-06T01:02:03Z"
	contests := map[board.ContestKey]int{}
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		part := "go"
		if strings.HasPrefix(name, "TS/") {
			part = "ts"
		}
		p, ok := board.PlaceRow(part, "Benchmark"+name)
		if !ok {
			t.Fatalf("%s is not on the board", name)
		}
		i, ok := contests[p.Contest]
		if !ok {
			i = len(b.Leaderboard)
			contests[p.Contest] = i
			b.Leaderboard = append(b.Leaderboard, board.Contest{Grammar: p.Contest.Grammar, InputName: p.Contest.InputName, OutputClass: p.Contest.OutputClass})
		}
		ns, bytes := rows[name][0], rows[name][1]
		b.Leaderboard[i].Rows = append(b.Leaderboard[i].Rows, board.Row{Entrant: p.Entrant,
			TimeNs: board.Value{Value: &ns}, AllocBytes: board.Value{Value: &bytes}})
	}
	return b
}

// someRows gives every row of the figures a time and allocated bytes of its own.
func someRows() map[string][2]float64 {
	rows := map[string][2]float64{}
	for i, name := range figureRows() {
		rows[name] = [2]float64{float64(1_000_000 + 37_000*i), float64(500_000 + 11_000*i)}
	}
	return rows
}

// TestFigureValues computes every figure of the catalog from a board: the run's commit and date, a
// time, a ratio and a range of ratios as the rows give them.
func TestFigureValues(t *testing.T) {
	rows := someRows()
	rows["Parse/JSON/generated/codepoints"] = [2]float64{5_670_000, 9_100_000}
	rows["Parse/JSON/generated_ast"] = [2]float64{3_890_000, 2_600_000}
	rows["Parse/JSON/encoding_json"] = [2]float64{3_500_000, 2_000_000}
	got, err := figureValues(figureBoard(t, rows))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(figureCatalog) {
		t.Errorf("%d figures, the catalog has %d", len(got), len(figureCatalog))
	}
	for name, want := range map[string]string{
		"run-commit":        "01234567",
		"run-date":          "2026-12-06",
		"ms-json-parse":     "5.67 ms",
		"ms-json-typed":     "3.89 ms",
		"json-typed-time":   "5.7 → 3.9 ms",
		"json-typed-memory": "9.1 → 2.6 MB",
		"typed-vs-std-json": "1.1×",
	} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

// TestFigureValuesNameMissingRows refuses a board without a row that a figure reads, or with the
// row but no value, and names the row.
func TestFigureValuesNameMissingRows(t *testing.T) {
	rows := someRows()
	delete(rows, "Recognize/JSON/json_Valid")
	if _, err := figureValues(figureBoard(t, rows)); err == nil || !strings.Contains(err.Error(), "Recognize/JSON/json_Valid") {
		t.Errorf("a board without json_Valid: %v", err)
	}
	b := figureBoard(t, someRows())
	for i := range b.Leaderboard {
		for j := range b.Leaderboard[i].Rows {
			if b.Leaderboard[i].Rows[j].Entrant == "syntaxir/ts/generated/node" && b.Leaderboard[i].Grammar == "csv" {
				b.Leaderboard[i].Rows[j].TimeNs = board.Value{Marker: board.MarkerNotMeasured}
			}
		}
	}
	if _, err := figureValues(b); err == nil || !strings.Contains(err.Error(), "TS/Parse/CSV") {
		t.Errorf("a board with a TypeScript row without a value: %v", err)
	}
}

// TestFiguresFileRoundTrips checks that figures.json holds every figure and reads back as written,
// and that a file with an unknown field or without figures is refused.
func TestFiguresFileRoundTrips(t *testing.T) {
	values, err := figureValues(figureBoard(t, someRows()))
	if err != nil {
		t.Fatal(err)
	}
	data, err := encodeFigures(values)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeFigures(data)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, values) {
		t.Errorf("read back %v, wrote %v", got, values)
	}
	if _, err := decodeFigures([]byte(`{"figures": {"a": "1"}, "extra": 1}`)); err == nil {
		t.Error("a figures file with an unknown field was read")
	}
	if _, err := decodeFigures([]byte(`{"figures": {}}`)); err == nil {
		t.Error("a figures file without figures was read")
	}
}

// TestFiguresFollowTheBoard checks that a figure changes with the row it is computed from, and that
// a document quoting it is then stale: the negative control of the pinned figures. It slows the
// closure parse of JSON down tenfold.
func TestFiguresFollowTheBoard(t *testing.T) {
	rows := someRows()
	before, err := figureValues(figureBoard(t, rows))
	if err != nil {
		t.Fatal(err)
	}
	r := rows["Parse/JSON/closure/codepoints"]
	rows["Parse/JSON/closure/codepoints"] = [2]float64{r[0] * 10, r[1]}
	after, err := figureValues(figureBoard(t, rows))
	if err != nil {
		t.Fatal(err)
	}
	const name = "generated-vs-closure-codepoints"
	if after[name] == before[name] {
		t.Errorf("%s did not change when the closure time of JSON did: %s", name, after[name])
	}
	dir := t.TempDir()
	quote := fmt.Sprintf("<!-- fig:%s -->%s<!-- /fig -->\n", name, before[name])
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(quote), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	stale, err := applyFigures(dir, after, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 {
		t.Errorf("stale = %v: a document quoting the figure is not reported stale for a changed board", stale)
	}
}

// TestApplyFigures checks the rewrite of the markers in a scratch tree: a stale text is replaced
// and reported, an up-to-date one is left alone, the text around the marker is kept, and a marker
// that names no figure is an error that names it.
func TestApplyFigures(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs", "guide"), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("README.md", "It takes <!-- fig:a -->1.00×<!-- /fig --> and <!-- fig:b -->old<!-- /fig --> time.\n")
	// A temporary tree, not a repository path.
	guide := filepath.Join("docs", "guide", "g.md")
	put(guide, "Same <!-- fig:a -->1.00×<!-- /fig -->.\n")
	put("docs/plain.md", "No figures.\n")
	values := map[string]string{"a": "1.00×", "b": "0.5–0.7×"}
	stale, err := applyFigures(dir, values, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0] != "README.md" {
		t.Errorf("stale = %v, want [README.md]", stale)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if want := "It takes <!-- fig:a -->1.00×<!-- /fig --> and <!-- fig:b -->0.5–0.7×<!-- /fig --> time.\n"; string(got) != want {
		t.Errorf("README.md = %q, want %q", got, want)
	}
	if stale, err = applyFigures(dir, values, false); err != nil || len(stale) != 0 {
		t.Errorf("second pass: stale %v, err %v", stale, err)
	}
	put(guide, "Unknown <!-- fig:nope -->1<!-- /fig -->.\n")
	if _, err = applyFigures(dir, values, false); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown figure: err = %v, want one naming nope", err)
	}
}
