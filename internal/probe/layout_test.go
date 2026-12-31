package probe

import (
	"strings"
	"testing"
)

// TestLayoutSeed pins that no two binaries of a measurement share a function order and that none has
// the linker's own (seed 0).
func TestLayoutSeed(t *testing.T) {
	for arms := 1; arms <= 4; arms++ {
		seen := map[int]bool{0: true}
		for round := 1; round <= 20; round++ {
			for arm := range arms {
				s := LayoutSeed(arm, arms, round)
				if seen[s] {
					t.Errorf("%d arms: arm %d, round %d takes the seed %d again", arms, arm, round, s)
				}
				seen[s] = true
			}
		}
	}
}

// TestIsLayout pins that only the argument of LayoutArg is left out of the recorded build settings.
func TestIsLayout(t *testing.T) {
	for value, want := range map[string]bool{"-randlayout=7": true, "-s -w": false, "-randlayout=7 -s": false, "": false} {
		if got := isLayout("-ldflags", value); got != want {
			t.Errorf("isLayout(-ldflags, %q) = %v", value, got)
		}
	}
	if isLayout("-gcflags", "-randlayout=7") {
		t.Error("isLayout holds for -gcflags")
	}
}

// TestLayoutsRefuseLdflags pins that linker flags of GOFLAGS, which the layout would replace, stop the
// build of a timed binary and of a timed program.
func TestLayoutsRefuseLdflags(t *testing.T) {
	const flags = "'-ldflags=-s -w'"
	if _, err := LayoutArg(flags, 1); err == nil || !strings.Contains(err.Error(), "-ldflags") {
		t.Errorf("LayoutArg: got %v, want a refusal that names -ldflags", err)
	}
	t.Setenv("GOFLAGS", flags)
	if _, err := BuildProgramLayouts(t.TempDir(), t.TempDir(), t.TempDir(), "package main", []int{1}); err == nil || !strings.Contains(err.Error(), "sets -ldflags") {
		t.Errorf("BuildProgramLayouts: got %v, want a refusal that names -ldflags", err)
	}
}
