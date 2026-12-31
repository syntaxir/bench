package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// functionOrder returns the names of the functions of a binary by address.
func functionOrder(t *testing.T, bin string) []string {
	t.Helper()
	out, err := exec.Command("go", "tool", "nm", "-n", bin).Output()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for l := range strings.Lines(string(out)) {
		if f := strings.Fields(l); len(f) == 3 && (f[1] == "T" || f[1] == "t") {
			names = append(names, f[2])
		}
	}
	if len(names) < 1000 {
		t.Fatalf("%s: %d functions", bin, len(names))
	}
	return names
}

// TestTimedBinariesHaveLayoutsOfTheirOwn pins that every arm and round of a timed part runs the same
// functions in an order of its own, the control arm against head too, that a second build of the
// same arm and round has the same binary (a resumed capture builds them again), and that a part that
// times nothing takes the linker's own order.
func TestTimedBinariesHaveLayoutsOfTheirOwn(t *testing.T) {
	for _, flags := range []string{"", "-trimpath"} {
		t.Run("GOFLAGS="+flags, func(t *testing.T) {
			t.Setenv("GOFLAGS", flags)
			t.Setenv("GOWORK", "off")
			root := checkoutOfMain(t, nil)
			suites := []goSuite{{pkg: "./cmd"}}
			build := func(rounds int) testBins {
				c := &timedConfig{root: root, work: t.TempDir(), rounds: rounds, goflags: flags}
				bins, err := testBinaries(c, c.arms(), suites, rounds)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := armBuildSettings(c.arms(), bins, func(string, string) (string, error) { return "off", nil }, nil); err != nil {
					t.Errorf("arms that differ in their layouts alone: %v", err)
				}
				return bins
			}
			bins, plain := build(2), build(0)
			seen := [][]string{functionOrder(t, plain.of(armHead, "./cmd", 1))}
			sorted := slices.Sorted(slices.Values(seen[0]))
			for _, arm := range []string{armHead, armControl} {
				for round := 1; round <= 2; round++ {
					order := functionOrder(t, bins.of(arm, "./cmd", round))
					if !slices.Equal(slices.Sorted(slices.Values(order)), sorted) {
						t.Errorf("%s, round %d: other functions than in the linker's order", arm, round)
					}
					if slices.ContainsFunc(seen, func(o []string) bool { return slices.Equal(o, order) }) {
						t.Errorf("%s, round %d: the function order of another binary", arm, round)
					}
					seen = append(seen, order)
				}
			}
			if h, p := mustHash(t, plain, armHead), mustHash(t, plain, armControl); h != p {
				t.Errorf("without rounds the arms differ: %s, %s", h, p)
			}
			if again := mustHash(t, build(2), armHead); again != mustHash(t, bins, armHead) {
				t.Errorf("another build of the same rounds: %s, want %s", again, mustHash(t, bins, armHead))
			}
		})
	}
}

func mustHash(t *testing.T, bins testBins, arm string) string {
	t.Helper()
	h, err := bins.hash(arm)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// TestRoundsRunTheirOwnBinary pins that a part runs, in every arm and round, the binary that was
// linked for that arm and round.
func TestRoundsRunTheirOwnBinary(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv("TIMED_RAN", ran)
	root := checkoutOfMain(t, nil)
	bench := `package main

import (
	"fmt"
	"os"
	"testing"
)

func BenchmarkBinary(b *testing.B) {
	if b.N > 1 {
		return
	}
	f, err := os.OpenFile(os.Getenv("TIMED_RAN"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintln(f, os.Args[0])
}
`
	if err := os.WriteFile(filepath.Join(root, "cmd", "binary_test.go"), []byte(bench), 0o644); err != nil {
		t.Fatal(err)
	}
	const rounds = 3
	c := &timedConfig{root: root, work: t.TempDir(), dir: t.TempDir(), rounds: rounds, benchtime: "1x", bench: "."}
	suites := []goSuite{{pkg: "./cmd", pattern: "."}}
	if _, _, err := runGoSuites(c, "go", "manifest", suites, &provenance{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ran)
	if err != nil {
		t.Fatal(err)
	}
	bins := strings.Fields(string(data))
	if distinct := slices.Compact(slices.Sorted(slices.Values(bins))); len(bins) != 2*rounds || len(distinct) != len(bins) {
		t.Errorf("%d runs of 2 arms in %d rounds ran %d binaries: %q", len(bins), rounds, len(distinct), bins)
	}
}

// TestTimedBinariesRefuseLdflags pins that linker flags of GOFLAGS, which the layout would replace,
// stop a timed part.
func TestTimedBinariesRefuseLdflags(t *testing.T) {
	c := &timedConfig{root: t.TempDir(), work: t.TempDir(), goflags: "'-ldflags=-s -w'"}
	if _, err := testBinaries(c, c.arms(), []goSuite{{pkg: "./cmd"}}, 1); err == nil || !strings.Contains(err.Error(), "-ldflags") {
		t.Errorf("got %v, want a refusal that names -ldflags", err)
	}
}
