package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/syntaxir/bench/internal/probe"
)

// buildFlagsScript is the script of a SyntaxIR checkout that merges the build flags that the checkout
// declares (hack/goflags) into GOFLAGS.
const buildFlagsScript = "hack/build-flags.sh"

// useBuildFlags sets GOFLAGS of this process to the build flags that the checkout of head declares,
// added to those it has, so that every go command of the capture builds every arm with the same flags:
// base is built with head's flags, whatever it declares itself. A checkout without the script declares
// none. It returns the flags that the results record.
func useBuildFlags(head string) (string, error) {
	script := filepath.Join(head, filepath.FromSlash(buildFlagsScript))
	switch _, err := os.Stat(script); {
	case err == nil:
		cmd := exec.Command("bash", script, "merge", head)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("taking the build flags of head: %w", err)
		}
		if err := os.Setenv("GOFLAGS", strings.TrimSpace(string(out))); err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	out, err := exec.Command("go", "env", "GOFLAGS").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOFLAGS: %w", err)
	}
	return recordedFlags(string(out)), nil
}

// recordedFlags drops from goflags the flags that wire a job of the machine, -exec and -p, which name
// local paths and do not change a binary.
func recordedFlags(goflags string) string {
	return strings.Join(slices.DeleteFunc(strings.Fields(goflags), func(f string) bool {
		return strings.HasPrefix(f, "-exec=") || strings.HasPrefix(f, "-p=")
	}), " ")
}

// buildLines returns the header lines of the build settings of the binaries of b.
func buildLines(b *probe.Builds) []string {
	var lines []string
	for _, l := range b.Lines() {
		lines = append(lines, "build: "+l)
	}
	return lines
}

// armBuildSettings returns the header lines of the test binaries of bins (by arm and package). It
// fails when the arms of a package were built differently.
func armBuildSettings(arms []string, bins map[string]map[string]string) ([]string, error) {
	var b probe.Builds
	for _, arm := range arms {
		var pkgs []string
		for p := range bins[arm] {
			pkgs = append(pkgs, p)
		}
		slices.Sort(pkgs)
		for _, p := range pkgs {
			if err := b.Add(arm, p, bins[arm][p]); err != nil {
				return nil, err
			}
		}
	}
	return buildLines(&b), nil
}
