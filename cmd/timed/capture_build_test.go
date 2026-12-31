package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/internal/probe"
	"github.com/syntaxir/bench/internal/probe/probetest"
)

// checkoutOfMain writes a checkout that declares -trimpath, with a main package cmd whose
// default.pgo is profile.
func checkoutOfMain(t *testing.T, profile []byte) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		probe.BuildFlagsScript: "echo \"$GOFLAGS -trimpath\"\n",
		"go.mod":               "module syntaxir.dev/sxir\n\ngo 1.27\n",
		"cmd/main.go":          "package main\n\nfunc main() {}\n",
		"cmd/default.pgo":      string(profile),
		"cmd/main_test.go":     "package main\n\nimport \"testing\"\n\nfunc TestNothing(*testing.T) {}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestCaptureBuildsArms builds the test binaries of a capture's arms as the capture does: each
// carries the build flags of head, and arms built with other profiles are refused.
func TestCaptureBuildsArms(t *testing.T) {
	var a, b bytes.Buffer
	for _, buf := range []*bytes.Buffer{&a, &b} {
		if err := pprof.StartCPUProfile(buf); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); time.Since(start) < 200*time.Millisecond; {
		}
		pprof.StopCPUProfile()
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	checkouts := arms{head: checkoutOfMain(t, a.Bytes()), base: checkoutOfMain(t, b.Bytes())}
	work := t.TempDir()
	c, err := newTimedConfig(options{rounds: 1, base: "base"}, t.TempDir(), checkouts, work, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	suites := []goSuite{{pkg: "./cmd"}}
	bins, err := testBinaries(c, c.arms(), suites, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range c.arms() {
		s, err := probe.BuildSettings(bins.of(arm, "./cmd", 2), "off")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(s, "-trimpath=true") {
			t.Errorf("the %s test binary is built with %q, without -trimpath", arm, s)
		}
	}
	if _, err := armBuildSettings(c.arms(), bins, c.profiles(suites), nil); err == nil || !strings.Contains(err.Error(), "-build-diff pgo") {
		t.Errorf("arms with other profiles: %v, want a refusal that names -build-diff pgo", err)
	}
	lines, err := armBuildSettings(c.arms(), bins, c.profiles(suites), []string{probe.DiffPGO})
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "[head, control] ") || !strings.Contains(lines[0], "-pgo=sha256:") {
		t.Errorf("arms with other profiles, allowed: %q %v", lines, err)
	}
}

// TestStaleTakesBuildFlags pins that the stale listing exports the workloads with the checkout's
// build flags.
func TestStaleTakesBuildFlags(t *testing.T) {
	root, calls := probetest.Checkout(t)
	if err := staleCmd([]string{"-main", root, "-since", "2026-01-01", "-dir", t.TempDir()}, io.Discard); err == nil {
		t.Fatal("stale succeeded with a go command that fails")
	}
	probetest.RequireTrimpath(t, calls(), "test")
}

// TestCaptureManifestNamesTheBuilds pins that a journal or results file of other build flags or
// allowed differences, or of a capture that recorded none, is not of this capture.
func TestCaptureManifestNamesTheBuilds(t *testing.T) {
	c := &timedConfig{dir: t.TempDir(), goflags: "-trimpath", pgo: "off", buildDiff: []string{probe.DiffPGO}}
	manifest := c.captureManifest("go")
	for name, other := range map[string]*timedConfig{
		"other flags":      {goflags: "", pgo: c.pgo, buildDiff: c.buildDiff},
		"other difference": {goflags: c.goflags, pgo: c.pgo},
	} {
		if other.captureManifest("go") == manifest {
			t.Errorf("%s: the manifest does not change: %s", name, manifest)
		}
	}
	old := strings.Replace(manifest, " goflags=-trimpath pgo=off build-diff=pgo", "", 1)
	if old == manifest {
		t.Fatalf("the manifest names no goflags= and build-diff=: %s", manifest)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "results.txt"), []byte("#\n# "+manifestKey+": "+old+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.kept("results.txt", manifest); ok {
		t.Error("a results file of an old manifest is kept")
	}
}

// TestCaptureManifestNamesTheProfiles pins that a changed profile, a default.pgo of a suite's package
// or the file that -pgo of the build flags names, changes the manifest, so that a resumed capture
// refuses its journals.
func TestCaptureManifestNamesTheProfiles(t *testing.T) {
	profile := func() []byte {
		var b bytes.Buffer
		if err := pprof.StartCPUProfile(&b); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); time.Since(start) < 200*time.Millisecond; {
		}
		pprof.StopCPUProfile()
		return b.Bytes()
	}
	a, b := profile(), profile()
	t.Setenv("GOWORK", "off")
	root := checkoutOfMain(t, a)
	outside := filepath.Join(t.TempDir(), "outside.pgo")
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	suites := []goSuite{{pkg: "./cmd"}}
	manifests := func(goflags string) (flags, suite string) {
		t.Setenv("GOFLAGS", goflags)
		c, err := newTimedConfig(options{rounds: 1}, t.TempDir(), arms{head: root}, t.TempDir(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		suite, err = c.suiteManifest("go", c.arms(), suites)
		if err != nil {
			t.Fatal(err)
		}
		return c.captureManifest("ts"), suite
	}

	_, before := manifests("")
	write(filepath.Join(root, "cmd", "default.pgo"), b)
	if _, after := manifests(""); after == before {
		t.Errorf("another default.pgo does not change the manifest: %s", after)
	}

	write(outside, a)
	flagsBefore, suiteBefore := manifests("-pgo=" + outside)
	write(outside, b)
	flagsAfter, suiteAfter := manifests("-pgo=" + outside)
	if flagsAfter == flagsBefore || suiteAfter == suiteBefore {
		t.Errorf("another content of -pgo does not change the manifests: %s; %s", flagsAfter, suiteAfter)
	}
}
