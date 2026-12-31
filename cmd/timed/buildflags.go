package main

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/syntaxir/bench/internal/probe"
)

// useBuildFlags sets GOFLAGS of this process to the build flags that the checkout of head declares
// (probe.UseBuildFlags), so that every go command of the capture builds every arm with the same flags:
// base is built with head's flags, whatever it declares itself. It returns the flags that the results
// record.
func useBuildFlags(head string) (string, error) {
	if err := probe.UseBuildFlags(head); err != nil {
		return "", err
	}
	out, err := exec.Command("go", "env", "GOFLAGS").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOFLAGS: %w", err)
	}
	return probe.RecordedFlags(string(out)), nil
}

// buildLines returns the header lines of the build settings of the binaries of b.
func buildLines(b *probe.Builds) []string {
	var lines []string
	for _, l := range b.Lines() {
		lines = append(lines, "build: "+l)
	}
	return lines
}

// armBuildSettings returns the header lines of the test binaries of bins (by arm and package), each
// built with the profile that profile returns. It fails when the arms of a package were built
// differently, but for the differences that allow names.
func armBuildSettings(arms []string, bins testBins, profile func(arm, pkg string) (string, error), allow []string) ([]string, error) {
	b := probe.Builds{Allow: allow}
	for _, arm := range arms {
		var pkgs []string
		for p := range bins[arm] {
			pkgs = append(pkgs, p)
		}
		slices.Sort(pkgs)
		for _, p := range pkgs {
			pgo, err := profile(arm, p)
			if err != nil {
				return nil, fmt.Errorf("the profile of the %s binary of %s: %w", arm, p, err)
			}
			for _, bin := range bins[arm][p] {
				if err := b.Add(arm, p, bin, pgo); err != nil {
					return nil, err
				}
			}
		}
	}
	return buildLines(&b), nil
}

// parseBuildDiff returns the differences that -build-diff names, which only a comparison has.
func parseBuildDiff(value, base string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	if base == "" {
		return nil, errors.New("-build-diff names a difference between arms, which needs -base")
	}
	diffs := strings.Split(value, ",")
	for _, d := range diffs {
		if d != probe.DiffGo && d != probe.DiffPGO {
			return nil, fmt.Errorf("-build-diff takes %q and %q, not %q", probe.DiffGo, probe.DiffPGO, d)
		}
	}
	return diffs, nil
}
