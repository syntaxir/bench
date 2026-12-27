package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/internal/probe"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func commitTree(t *testing.T, dir string) string {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "one"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return gitOutput(dir, "rev-parse", "HEAD")
}

// fakeCapture returns a harness with a wedge and a checkout with a benchmark package, both small
// enough for capture to run as far as its journals.
func fakeCapture(t *testing.T) (harness, root string) {
	t.Helper()
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	harness, root = t.TempDir(), t.TempDir()
	writeTree(t, harness, map[string]string{
		"wedge/go.mod":        "module github.com/syntaxir/bench/wedge\n\ngo 1.27\n",
		"wedge/wedge_test.go": "package wedge\n\nimport \"testing\"\n\nfunc BenchmarkWedge(*testing.B) {}\n",
	})
	writeTree(t, root, map[string]string{
		probe.BuildFlagsScript: "echo \"$GOFLAGS -trimpath\"\n",
		"go.mod":               "module syntaxir.dev/sxir\n\ngo 1.27\n",
		"bench/bench_test.go": "package bench\n\nimport \"testing\"\n\n" +
			"func BenchmarkGeneration(b *testing.B) {\n\tfor b.Loop() {\n\t}\n}\n",
	})
	commitTree(t, root)
	return harness, root
}

// stale writes a journal of another manifest for part into dir, runs capture and returns the
// manifest that capture refused it with.
func stale(t *testing.T, harness, dir, part string, o options) string {
	t.Helper()
	writeTree(t, dir, map[string]string{"journal-" + part + ".jsonl": "# manifest: stale\n"})
	err := capture(harness, dir, o)
	if !errors.Is(err, journal.ErrMismatch) {
		t.Fatalf("capture of %s: %v, want a refusal of the journal", part, err)
	}
	return err.Error()
}

// TestCaptureRecordsSuiteProfiles pins that capture opens the journal of a part that times test
// binaries with a manifest of their profiles.
func TestCaptureRecordsSuiteProfiles(t *testing.T) {
	harness, root := fakeCapture(t)
	for part, want := range map[string]string{
		"gen":   "profiles=head:syntaxir.dev/sxir/bench=off,control:syntaxir.dev/sxir/bench=off",
		"alloc": "profiles=head:syntaxir.dev/sxir/bench=off,head:github.com/syntaxir/bench/wedge=off",
	} {
		got := stale(t, harness, t.TempDir(), part, options{parts: part, rounds: 1, force: true, main: root})
		if !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %s", part, got, want)
		}
	}
}

// TestCaptureKeepsAllocWithoutGenerating pins that a capture that keeps its alloc results does not
// generate the wedge's parsers for them.
func TestCaptureKeepsAllocWithoutGenerating(t *testing.T) {
	harness, root := fakeCapture(t)
	dir := t.TempDir()
	o := options{parts: "alloc", rounds: 1, force: true, main: root}
	refusal := stale(t, harness, dir, "alloc", o)
	_, manifest, _ := strings.Cut(refusal, `, the capture "`)
	manifest, _, ok := strings.Cut(manifest, `"; start it fresh`)
	if !ok {
		t.Fatalf("no manifest in %s", refusal)
	}
	writeTree(t, dir, map[string]string{"results-alloc.txt": "#\n# " + manifestKey + ": " + manifest + "\n"})
	writeTree(t, harness, map[string]string{"wedge/generate.go": "package wedge\n\n//go:generate false\n"})
	// A capture takes the build flags into GOFLAGS of its process, and each is a process of its own.
	t.Setenv("GOFLAGS", "")
	if err := capture(harness, dir, o); err != nil {
		t.Errorf("capture with kept alloc results: %v", err)
	}
}

// TestCaptureRefusesAnotherRunnerProfile pins that a fresh-process part that stopped does not
// resume once the default.pgo of the runner changed.
func TestCaptureRefusesAnotherRunnerProfile(t *testing.T) {
	harness, root := fakeCapture(t)
	writeTree(t, harness, map[string]string{"parserun/default.pgo": "one"})
	harnessSHA := commitTree(t, harness)
	sweep := filepath.Join(t.TempDir(), "sweep.jsonl")
	writeTree(t, filepath.Dir(sweep), map[string]string{"sweep.jsonl": "# corpus: hostile\n# part: sweep\n# commit-sha: " +
		gitOutput(root, "rev-parse", "HEAD") + "\n# harness-sha: " + harnessSHA + "\n# ended: x\n"})
	o := options{parts: "hostile", rounds: 1, continuation: true, force: true, main: root,
		sweeps: map[string]string{"hostile": sweep}, warm: time.Second}
	dir := t.TempDir()
	// The harness has no runner to build, so the part stops after it opened its journal.
	run := func() error {
		// A capture takes the build flags into GOFLAGS of its process, and each is a process of its own.
		t.Setenv("GOFLAGS", "")
		err := capture(harness, dir, o)
		if err == nil {
			t.Fatal("the capture built a runner that the harness does not have")
		}
		return err
	}
	if err := run(); errors.Is(err, journal.ErrMismatch) {
		t.Fatal(err)
	}
	if err := run(); errors.Is(err, journal.ErrMismatch) {
		t.Fatalf("the same profile: %v", err)
	}
	writeTree(t, harness, map[string]string{"parserun/default.pgo": "two"})
	if err := run(); !errors.Is(err, journal.ErrMismatch) || !strings.Contains(err.Error(), "runner-pgo=sha256:") {
		t.Errorf("another profile: %v, want a refusal of the journal", err)
	}
}

// TestCaptureRefusesRelativeProfile pins that build flags that name a relative -pgo file, which
// each go command would read from its own directory, are refused.
func TestCaptureRefusesRelativeProfile(t *testing.T) {
	harness, root := fakeCapture(t)
	writeTree(t, root, map[string]string{"default.pgo": "one"})
	t.Setenv("GOFLAGS", "-pgo=default.pgo")
	_, err := newTimedConfig(options{rounds: 1}, harness, arms{head: root}, t.TempDir(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Errorf("a relative -pgo: %v", err)
	}
}
