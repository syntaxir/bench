// Command board builds, publishes and pins the performance board from a capture that cmd/timed
// measured (record 089 of SyntaxIR):
//
//	go run ./cmd/board exact -main ../syntaxir -dir CAPTURE   # classes.json, promise.json, conformance.json
//	go run ./cmd/board build -main ../syntaxir -dir CAPTURE -out BOARD
//	go run ./cmd/board publish -dir BOARD                     # a signed commit on board
//	go run ./cmd/board pin -main ../syntaxir -commit SHA      # pin a board version in SyntaxIR
//
// It is a command of its own so that the measuring commands (cmd/timed, cmd/hostile, cmd/scaling,
// cmd/profilematrix) do not contain it: a board can be built by a later harness than the one that
// measured its capture, as long as that harness changed nothing that the measuring commands are
// made of (measuring.go).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: board exact|build|publish|pin ...")
		os.Exit(2)
	}
	var err error
	if os.Args[1] == "pin" {
		err = pinCmd(os.Args[2:])
	} else {
		err = boardCmd(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// The helpers below are copies of cmd/timed's, kept apart from the measuring package on purpose:
// sharing them would make a change to the board's tools a change to the measuring commands.

// harnessRoot returns the root of this repository (the directory of its go.mod).
func harnessRoot() (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/syntaxir/bench").Output()
	if err != nil {
		return "", fmt.Errorf("finding the repository (run inside it): %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// gitOutput returns the trimmed output of git in dir, or "unknown" when git fails.
func gitOutput(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// sweepMatches checks the header of a sweep's runs: its corpus, and the clean commits of SyntaxIR
// and of the harness that it ran.
func sweepMatches(data []byte, corpus, commit, harness string) error {
	h := map[string]string{}
	for _, l := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(strings.TrimPrefix(l, "# "), ": "); ok && strings.HasPrefix(l, "# ") {
			h[k] = v
		}
	}
	for _, c := range []struct{ key, want string }{{"corpus", corpus}, {"part", "sweep"}, {"commit-sha", commit}, {"harness-sha", harness}} {
		if h[c.key] != c.want {
			return fmt.Errorf("the sweep has %s %q, the capture needs %q", c.key, h[c.key], c.want)
		}
	}
	if h["ended"] == "" {
		return fmt.Errorf("the sweep did not end")
	}
	return nil
}
