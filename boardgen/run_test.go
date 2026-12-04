package boardgen

import (
	"strings"
	"testing"
)

func header(part, started, ended string, extra ...string) PartHeader {
	lines := []string{"# date: 2026-12-05", "# commit: abc1234", "# harness: def5678",
		"# commit-sha: " + strings.Repeat("a", 40), "# harness-sha: " + strings.Repeat("b", 40),
		"# go: go1.27.1", "# cores: 18", "# memory: 137438953472", "# os: macOS 27.2", "# hw: Apple M5 Max",
		"# gomaxprocs: 18 (default)", "# gogc: 100 (default)", "# gomemlimit: off (default)", "# goexperiment: none",
		"# power-check: ok", "# started: " + started, "# ended: " + ended,
		"# continuation: rounds 6 to 20; ...", "# rounds-taken: ns/op 9 (settled)", "# rounds-taken: B/op 6 (settled)",
		"# aa-geomean: 1.0021 (+0.21%, limit ±1.5%, accepted)", "BenchmarkX-18 1 10 ns/op"}
	lines = append(lines, extra...)
	return PartHeader{Name: part, Header: ReadHeader([]byte(strings.Join(lines, "\n")))}
}

// TestRunOf checks the Run section from two parts' headers, and the refusals.
func TestRunOf(t *testing.T) {
	repos := Repositories{SyntaxIR: "https://github.com/syntaxir/syntaxir", Harness: "https://github.com/syntaxir/bench"}
	parts := []PartHeader{
		header("go", "2026-12-05T10:00:00+09:00", "2026-12-05T11:00:00+09:00"),
		header("ts", "2026-12-05T11:00:05+09:00", "2026-12-05T11:30:00+09:00", "# node: v24.1.0"),
	}
	run, err := RunOf(parts, repos, "go run ./cmd/timed capture")
	if err != nil {
		t.Fatal(err)
	}
	if run.SyntaxIR.Commit != strings.Repeat("a", 40) || run.Machine.Cores != 18 || run.Machine.MemoryBytes != 137438953472 ||
		run.Machine.Model != "Apple M5 Max" || run.Toolchains.Node != "v24.1.0" || run.Machine.Power != "ok" {
		t.Errorf("run: %+v", run)
	}
	if run.WindowStart != "2026-12-05T10:00:00+09:00" || run.WindowEnd != "2026-12-05T11:30:00+09:00" {
		t.Errorf("window %s – %s", run.WindowStart, run.WindowEnd)
	}
	if len(run.Parts) != 2 || run.Parts[0].Name != "go" || run.Parts[0].Rounds != 9 || run.Parts[0].AAGeomean != 1.0021 || !run.Parts[1].Timed {
		t.Errorf("parts: %+v", run.Parts)
	}
	if got := strings.Join(run.Env, " "); got != "GOMAXPROCS=18 (default) GOGC=100 (default) GOMEMLIMIT=off (default) GOEXPERIMENT=none" {
		t.Errorf("env: %s", got)
	}
	for name, change := range map[string]func(h Header){
		"other commit": func(h Header) { h["commit-sha"] = []string{strings.Repeat("c", 40)} },
		"dirty":        func(h Header) { h["commit"] = []string{"abc1234 (with uncommitted changes)"} },
		"battery":      func(h Header) { h["power-check"] = []string{"on battery"} },
		"no rounds":    func(h Header) { delete(h, "rounds-taken") },
		"no end":       func(h Header) { delete(h, "ended") },
	} {
		bad := []PartHeader{parts[0], header("ts", "2026-12-05T11:00:05+09:00", "2026-12-05T11:30:00+09:00")}
		change(bad[1].Header)
		if _, err := RunOf(bad, repos, ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
