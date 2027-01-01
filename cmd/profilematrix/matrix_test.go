package main

import (
	"bytes"
	"crypto/sha256"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/syntaxir/bench/internal/workloads"
	"github.com/syntaxir/bench/stats"
)

func TestGeomean(t *testing.T) {
	if got := geomean(nil); got != 1 {
		t.Errorf("geomean of nothing = %v, want 1", got)
	}
	if got := geomean([]float64{0.5, 2}); math.Abs(got-1) > 1e-12 {
		t.Errorf("geomean(0.5, 2) = %v, want 1", got)
	}
	if got := geomean([]float64{4, 9}); math.Abs(got-6) > 1e-12 {
		t.Errorf("geomean(4, 9) = %v, want 6", got)
	}
}

func TestRotateStartsEachVariantOnce(t *testing.T) {
	v := []string{"a", "b", "c"}
	first := map[string]int{}
	for round := 0; round < 6; round++ {
		r := rotate(v, round)
		if len(r) != 3 {
			t.Fatalf("round %d: %v", round, r)
		}
		first[r[0]]++
	}
	if !reflect.DeepEqual(first, map[string]int{"a": 2, "b": 2, "c": 2}) {
		t.Errorf("first positions over six rounds = %v", first)
	}
	if got := rotate(v, 1); !reflect.DeepEqual(got, []string{"b", "c", "a"}) {
		t.Errorf("rotate(v, 1) = %v", got)
	}
	if v[0] != "a" {
		t.Errorf("rotate changed its argument: %v", v)
	}
}

func TestSummarize(t *testing.T) {
	c := cells{}
	for g, vals := range map[string][2]float64{"x": {100, 90}, "y": {200, 210}, "z": {50, 25}} {
		c.set(g, "base", "src_bytes", vals[0])
		c.set(g, "small", "src_bytes", vals[1])
	}
	c.set("w", "base", "src_bytes", 0) // a zero base has no ratio
	c.set("w", "small", "src_bytes", 5)
	s := c.summarize([]string{"x", "y", "z", "w", "missing"}, "small", "base", "src_bytes", 0.05)
	if len(s.Ratios) != 3 {
		t.Errorf("ratios = %v, want three", s.Ratios)
	}
	if s.Better != 2 {
		t.Errorf("better = %d, want 2 (x at 0.9 and z at 0.5)", s.Better)
	}
	if s.Worst != 1.05 {
		t.Errorf("worst = %v, want 1.05", s.Worst)
	}
	// A ratio exactly at 1-threshold is not better, and with no threshold only a smaller ratio is.
	if s := c.summarize([]string{"x", "y", "z"}, "small", "base", "src_bytes", 0.5); s.Better != 0 {
		t.Errorf("better = %d at threshold 0.5, want 0 (z is exactly 0.5)", s.Better)
	}
	c.set("same", "base", "src_bytes", 10)
	c.set("same", "small", "src_bytes", 10)
	if s := c.summarize([]string{"same", "y", "x"}, "small", "base", "src_bytes", 0); s.Better != 1 {
		t.Errorf("better = %d at threshold 0, want 1 (x only: same is unchanged)", s.Better)
	}
	want := math.Cbrt(0.9 * 1.05 * 0.5)
	if math.Abs(s.Geomean-want) > 1e-12 {
		t.Errorf("geomean = %v, want %v", s.Geomean, want)
	}
}

func TestCombine(t *testing.T) {
	got := combine([]measurement{
		{NS: 10, GCShare: 0.5, Bytes: 8, Allocs: 3, Retained: 100, RSS: 50},
		{NS: 9, GCShare: 0.1, Bytes: 9, Allocs: 2, Retained: 120, RSS: 60},
		{NS: 30, GCShare: 0.2, Bytes: 9, Allocs: 4, Retained: 110, RSS: 70},
	})
	want := measurement{NS: 10, GCShare: 0.2, Bytes: 8, Allocs: 2, Retained: 100, RSS: 50}
	if got != want {
		t.Errorf("combine = %+v, want %+v", got, want)
	}
}

func TestFormatValue(t *testing.T) {
	for in, want := range map[float64]string{12: "12", 0: "0", 0.25: "0.25", 1234567.5: "1.23457e+06"} {
		if got := formatValue(in); got != want {
			t.Errorf("formatValue(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestRunValidatesItsConfiguration(t *testing.T) {
	var out, log bytes.Buffer
	if err := run(config{Root: "../..", Rounds: 1}, &out, &log); err == nil || !strings.Contains(err.Error(), "no -variant") {
		t.Errorf("no variant: %v", err)
	}
	cfg := config{Root: "../..", Rounds: 0, Variants: []variant{{Name: "a"}}}
	if err := run(cfg, &out, &log); err == nil || !strings.Contains(err.Error(), "-rounds") {
		t.Errorf("no rounds: %v", err)
	}
	cfg = config{Root: "../..", Rounds: 1, Variants: []variant{{Name: "a"}, {Name: "a"}}}
	if err := run(cfg, &out, &log); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("duplicate variant: %v", err)
	}
	cfg = config{Root: "../..", Rounds: 1, Control: true, Variants: []variant{{Name: "control"}}}
	if err := run(cfg, &out, &log); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("variant named control with -control: %v", err)
	}
	cfg = config{Root: "../..", Rounds: 1, Variants: []variant{{Name: "a"}}}
	if err := run(cfg, &out, &log); err == nil || !strings.Contains(err.Error(), "no workload manifest") {
		t.Errorf("no manifest: %v", err)
	}
	cfg.Manifest = &workloads.Manifest{Matrix: []workloads.Row{{Name: "json"}}}
	cfg.Grammars = []string{"yaml"}
	if err := run(cfg, &out, &log); err == nil || !strings.Contains(err.Error(), `no row "yaml" (it has json)`) {
		t.Errorf("a row the manifest lacks: %v", err)
	}
}

// parseCells reads the cell lines of an output into value[grammar][variant][metric].
func parseCells(t *testing.T, out string) cells {
	t.Helper()
	c := cells{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 || f[0] != "cell" {
			continue
		}
		v, err := strconv.ParseFloat(f[4], 64)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		c.set(f[1], f[2], f[3], v)
	}
	return c
}

// checkout returns the SyntaxIR checkout that SXIR_MAIN names and its exported workload manifest,
// and skips the test without one or with -short: the test generates, builds and runs parsers.
func checkout(t *testing.T) (string, *workloads.Manifest) {
	t.Helper()
	root := os.Getenv("SXIR_MAIN")
	if root == "" || testing.Short() {
		t.Skip("generates, builds and runs parsers of the SyntaxIR checkout that SXIR_MAIN names")
	}
	m, err := workloads.Export(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root, m
}

// TestRunMeasuresEveryMetric generates json twice, with and without the guards, builds and measures
// both and a control copy of the first, and checks what the output must satisfy: every metric is
// present; the sizes of the control equal the baseline's and its allocation is close, so a difference
// between variants is the option and not the harness; and turning the guards off changes the generated source.
func TestRunMeasuresEveryMetric(t *testing.T) {
	root, m := checkout(t)
	cfg := config{
		Root: root, Manifest: m, Work: t.TempDir(), Grammars: []string{"json"}, Rounds: 2, Benchtime: "30x", Control: true, TS: true,
		Variants: []variant{{Name: "speed"}, {Name: "noguards", Args: []string{"-no-opt", "guards"}}},
	}
	var out, log bytes.Buffer
	if err := run(cfg, &out, &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	// Every variant runs a program of its own in every round, each in another function order.
	ran := map[string]string{}
	for l := range strings.Lines(log.String()) {
		if f := strings.Fields(l); len(f) == 5 && f[0] == "round" {
			run := f[3] + " in round " + f[1]
			if other := ran[f[4]]; other != "" {
				t.Errorf("%s runs %s, the program of %s", run, f[4], other)
			}
			ran[f[4]] = run
		}
	}
	if len(ran) != 6 {
		t.Errorf("3 variants ran %d programs in 2 rounds, want 6:\n%s", len(ran), log.String())
	}
	linked := map[[sha256.Size]byte]string{}
	paths, err := filepath.Glob(filepath.Join(cfg.Work, "bench", "json", "*", "probe-*"))
	if err != nil || len(paths) != len(ran) {
		t.Errorf("%d programs, want the %d that ran: %v", len(paths), len(ran), err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if other := linked[sum]; other != "" {
			t.Errorf("%s has the function order of %s", path, other)
		}
		linked[sum] = path
	}
	c := parseCells(t, out.String())
	for _, v := range []string{"speed", "noguards", "control"} {
		for _, m := range metrics {
			x, ok := c.get("json", v, m.name)
			if !ok {
				t.Errorf("%s %s is missing", v, m.name)
				continue
			}
			if x < 0 {
				t.Errorf("%s %s = %v", v, m.name, x)
			}
			if x == 0 && m.name != "gc_share" && !(m.name == "rss" && runtime.GOOS == "windows") && m.name != "compile_ms" {
				t.Errorf("%s %s is zero", v, m.name)
			}
		}
	}
	for _, m := range []string{"src_bytes", "bin_bytes", "ts_raw", "ts_gzip"} {
		a, _ := c.get("json", "speed", m)
		b, _ := c.get("json", "control", m)
		if a != b {
			t.Errorf("control %s = %v, the baseline has %v", m, b, a)
		}
	}
	// Allocation depends on when the collector runs, so these are equal only approximately.
	for _, m := range []string{"b_op", "allocs_op", "retained"} {
		if r, _ := c.ratio("json", "control", "speed", m); r < 0.9 || r > 1.1 {
			t.Errorf("control %s is %.3f times the baseline's", m, r)
		}
	}
	a, _ := c.get("json", "speed", "src_bytes")
	b, _ := c.get("json", "noguards", "src_bytes")
	if a == b {
		t.Errorf("turning the guards off left the source at %v bytes", a)
	}
	if !strings.Contains(out.String(), "ratio to speed: src_bytes") {
		t.Errorf("no ratio table for src_bytes:\n%s", out.String())
	}
	// Every round's time is a sample line, and the cell is the median of them, printed with six digits.
	for _, v := range []string{"speed", "noguards", "control"} {
		var times []float64
		for _, line := range strings.Split(out.String(), "\n") {
			f := strings.Fields(line)
			if len(f) == 6 && f[0] == "sample" && f[1] == "json" && f[2] == v && f[4] == "ns_op" {
				x, err := strconv.ParseFloat(f[5], 64)
				if err != nil {
					t.Fatalf("%q: %v", line, err)
				}
				times = append(times, x)
			}
		}
		if cell, _ := c.get("json", v, "ns_op"); len(times) != cfg.Rounds || math.Abs(cell/stats.Median(times)-1) > 1e-5 {
			t.Errorf("%s: samples %v, cell %v; want %d samples with the cell their median", v, times, cell, cfg.Rounds)
		}
	}
}

// TestRunSkipsVariantsWithTheSameOutputAndMeasuresTheCSVRows checks that a variant that generates
// the baseline's parser is listed as having no effect and is not measured (the control, which is the
// same on purpose, still is), and that the incremental and stream rows of CSV run for a variant that
// changes the parser.
func TestRunSkipsVariantsWithTheSameOutputAndMeasuresTheCSVRows(t *testing.T) {
	root, m := checkout(t)
	cfg := config{
		Root: root, Manifest: m, Grammars: []string{"csv-incremental", "csv-stream"}, Rounds: 1, Benchtime: "3x", Control: true,
		Variants: []variant{
			{Name: "speed"},
			{Name: "same", Args: []string{"-opt", "guards=1"}},
			{Name: "noguards", Args: []string{"-no-opt", "guards"}},
		},
	}
	var out, log bytes.Buffer
	if err := run(cfg, &out, &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	c := parseCells(t, out.String())
	for _, g := range cfg.Grammars {
		for _, v := range []string{"speed", "noguards", "control"} {
			if x, ok := c.get(g, v, "ns_op"); !ok || x <= 0 {
				t.Errorf("%s %s: ns_op = %v, %v", g, v, x, ok)
			}
		}
		if _, ok := c.get(g, "same", "ns_op"); ok {
			t.Errorf("%s same was measured", g)
		}
		if !strings.Contains(out.String(), "noeffect "+g+" same\n") {
			t.Errorf("%s same is not listed as having no effect:\n%s", g, out.String())
		}
		if strings.Contains(out.String(), "noeffect "+g+" noguards") || strings.Contains(out.String(), "noeffect "+g+" control") {
			t.Errorf("%s: a variant with another output or the control is listed as having no effect", g)
		}
	}
}

func TestParseVariant(t *testing.T) {
	for _, c := range []struct {
		in, name, args string
	}{
		{"speed=", "speed", ""},
		{"head=-optimize speed", "head", "-optimize speed"},
		{"guards=off=-optimize speed -no-opt guards", "guards=off", "-optimize speed -no-opt guards"},
		{"guards=off=", "guards=off", ""},
		{"tables=-opt class-tables=5", "tables", "-opt class-tables=5"},
	} {
		v, err := parseVariant(c.in)
		if got := strings.Join(v.Args, " "); err != nil || v.Name != c.name || got != c.args {
			t.Errorf("parseVariant(%q) = %q with %q, %v; want %q with %q", c.in, v.Name, got, err, c.name, c.args)
		}
	}
	for _, in := range []string{"", "speed", "=-optimize speed", "guards=off", "two words=-optimize speed"} {
		if v, err := parseVariant(in); err == nil {
			t.Errorf("parseVariant(%q) = %+v, want an error", in, v)
		}
	}
}
