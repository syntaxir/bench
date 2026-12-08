package main

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/freshproc"
)

// allocProbe builds a test binary whose benchmark allocates one 1 MiB slice per operation, and
// returns its path and directory.
func allocProbe(t *testing.T) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	files := map[string]string{
		"go.mod": "module allocprobe\n\ngo 1.27.1\n",
		"probe_test.go": `package allocprobe

import "testing"

var sink []byte

func BenchmarkProbe(b *testing.B) {
	b.Run("mib", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sink = make([]byte, 1<<20)
		}
	})
}
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin = filepath.Join(dir, "probe.test")
	cmd := exec.Command("go", "test", "-c", "-o", bin, ".")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the probe: %v\n%s", err, out)
	}
	return bin, dir
}

// TestAllocRunCountsWithTheCollectorOff checks that an allocation run counts a row exactly with the
// collector off, and fails when the collector is on and collects during the operations.
func TestAllocRunCountsWithTheCollectorOff(t *testing.T) {
	bin, dir := allocProbe(t)
	const row = "BenchmarkProbe/mib"
	got, err := allocRun(bin, dir, row, "off", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != (allocCount{bytes: 1 << 20, allocs: 1}) {
		t.Errorf("counts %+v, want 1 MiB in 1 allocation", got)
	}
	// With the collector on, 20 MiB of garbage starts collections at any goal of a few MiB.
	if _, err := allocRun(bin, dir, row, "10", nil); err == nil || !strings.Contains(err.Error(), "the collector ran during an allocation run") {
		t.Errorf("a run with the collector on: %v", err)
	}
	// The environment overrides the collector's settings that the caller's carries.
	t.Setenv("GOGC", "50")
	t.Setenv("GOMEMLIMIT", "1MiB")
	if got2, err := allocRun(bin, dir, row, "off", nil); err != nil || got2 != got {
		t.Errorf("under GOGC=50 GOMEMLIMIT=1MiB in the caller's environment: %+v, %v", got2, err)
	}
	env := allocEnv("off", []string{"X=1"})
	for _, kv := range []string{"GOGC=off", "GOMEMLIMIT=" + allocMemLimit, "GODEBUG=gctrace=1", "X=1"} {
		if !slices.Contains(env, kv) {
			t.Errorf("the environment lacks %s", kv)
		}
	}
	for _, kv := range env {
		if kv == "GOGC=50" || kv == "GOMEMLIMIT=1MiB" {
			t.Errorf("the environment keeps the caller's %s", kv)
		}
	}
}

// TestMeasureAllocs checks that two runs of a row must count alike, and the file's lines.
func TestMeasureAllocs(t *testing.T) {
	// A row in the sample of the go part and one outside it.
	var in, out string
	for i := 0; in == "" || out == ""; i++ {
		row := fmt.Sprintf("BenchmarkParse/W%d/closure/codepoints", i)
		if freshproc.InSample("go\x00" + row) {
			in = cmp.Or(in, row)
		} else {
			out = cmp.Or(out, row)
		}
	}
	var runs map[string][]allocCount
	calls := map[string]int{}
	run := func(row string) (allocCount, error) {
		calls[row]++
		c := runs[row][0]
		runs[row] = runs[row][1:]
		return c, nil
	}
	// Counts an allocation and 8 B/op apart agree; the first is kept.
	runs = map[string][]allocCount{in: {{2048, 12}, {2056, 13}}, out: {{100, 1}}}
	got, err := measureAllocs("go", []string{in, out}, run)
	if err != nil {
		t.Fatal(err)
	}
	if want := in + " 20 2048 B/op 12 allocs/op\n" + out + " 20 100 B/op 1 allocs/op\n"; string(got) != want {
		t.Errorf("measureAllocs =\n%s", got)
	}
	if calls[in] != 2 || calls[out] != 1 {
		t.Errorf("runs: %v; want the sampled row twice and the other once", calls)
	}
	// The edges of the slacks, in either order: 16 allocations or 64 KiB apart agree, 17 or a byte
	// more do not, and either alone fails the row.
	for _, tc := range []struct {
		a, b  allocCount
		agree bool
	}{
		{allocCount{1000, 10}, allocCount{1000, 26}, true},
		{allocCount{1000, 10}, allocCount{1000, 27}, false},
		{allocCount{1000, 10}, allocCount{1000 + 64<<10, 10}, true},
		{allocCount{1000, 10}, allocCount{1001 + 64<<10, 10}, false},
		{allocCount{1000, 10}, allocCount{1000, 40}, false},
	} {
		for _, pair := range [][]allocCount{{tc.a, tc.b}, {tc.b, tc.a}} {
			// A row that does not agree is measured once more, and fails when that does not either.
			runs = map[string][]allocCount{in: append(slices.Clone(pair), pair...)}
			got, err := measureAllocs("go", []string{in}, run)
			if err != nil {
				t.Fatal(err)
			}
			failed := strings.HasPrefix(string(got), in+" failed: ") && strings.Contains(string(got), "do not agree")
			if tc.agree == failed || tc.agree && len(runs[in]) != 2 || !tc.agree && len(runs[in]) != 0 {
				t.Errorf("runs %v: %q, %d runs left; agree %v", pair, got, len(runs[in]), tc.agree)
			}
		}
	}
}

// TestMeasureAllocsToleratesFailures checks that a row that fails is measured once more, that a row
// that fails twice is a failed line and the part goes on, and that freshproc.MaxFailures failed rows
// in a row fail the part.
func TestMeasureAllocsToleratesFailures(t *testing.T) {
	fails := map[string]int{}
	run := func(row string) (allocCount, error) {
		if fails[row] > 0 {
			fails[row]--
			return allocCount{}, fmt.Errorf("the collector ran during an allocation run of %s\nmore", row)
		}
		return allocCount{100, 1}, nil
	}
	rows := []string{"BenchmarkX/a", "BenchmarkX/b", "BenchmarkX/c"}
	// a fails once and passes on its second try; b fails twice; c passes.
	fails["BenchmarkX/a"], fails["BenchmarkX/b"] = 1, 2
	got, err := measureAllocs("none", rows, run)
	if err != nil {
		t.Fatal(err)
	}
	want := "BenchmarkX/a 20 100 B/op 1 allocs/op\n" +
		"BenchmarkX/b failed: the collector ran during an allocation run of BenchmarkX/b\n" +
		"BenchmarkX/c 20 100 B/op 1 allocs/op\n"
	if string(got) != want {
		t.Errorf("measureAllocs =\n%s\nwant\n%s", got, want)
	}
	// MaxFailures rows that fail in a row fail the part; one fewer does not.
	var many []string
	for i := range freshproc.MaxFailures {
		many = append(many, fmt.Sprintf("BenchmarkY/%d", i))
	}
	for _, r := range many[:len(many)-1] {
		fails[r] = 2
	}
	if _, err := measureAllocs("none", many, run); err != nil {
		t.Errorf("%d failed rows in a row: %v", len(many)-1, err)
	}
	for _, r := range many {
		fails[r] = 2
	}
	if _, err := measureAllocs("none", many, run); err == nil || !strings.Contains(err.Error(), "rows in a row failed") {
		t.Errorf("%d failed rows in a row: %v", len(many), err)
	}
}

// TestAllocMethod checks that the alloc part's header states the rule of agreement as the board's
// texts do.
func TestAllocMethod(t *testing.T) {
	want := "alloc-method: GOGC=off GOMEMLIMIT=8GiB, 20 operations after the first, one process per row, " +
		"a tenth twice agreeing within max(16, 1%) allocations and max(64 KiB, 1%) bytes"
	if allocMethod != want {
		t.Errorf("allocMethod = %q, want %q", allocMethod, want)
	}
}

// TestAllocRowsArePlacedRows keeps only the rows that the board places.
func TestAllocRowsArePlacedRows(t *testing.T) {
	rows, err := allocRows("go", []goUnit{{name: "BenchmarkParse"}, {name: "BenchmarkDocumentEdit"}}, func(u goUnit) ([]string, error) {
		if u.name == "BenchmarkParse" {
			return []string{"BenchmarkParse/JSON/closure/codepoints", "BenchmarkParse/Unknown/closure/codepoints"}, nil
		}
		return []string{"BenchmarkDocumentEdit/CSV/same-length/generated-typed"}, nil
	})
	if err != nil || !slices.Equal(rows, []string{"BenchmarkParse/JSON/closure/codepoints"}) {
		t.Errorf("allocRows = %q, %v", rows, err)
	}
}
