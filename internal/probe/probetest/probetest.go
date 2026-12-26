// Package probetest checks, without building, the build flags that the harness gives the go commands
// that build a checkout.
package probetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syntaxir/bench/internal/probe"
)

// Checkout returns a directory that stands for a SyntaxIR checkout declaring -trimpath. For the rest
// of the test, the go command of PATH records its GOFLAGS and fails; calls returns the records, one
// "SUBCOMMAND GOFLAGS" line per call.
func Checkout(t *testing.T) (root string, calls func() []string) {
	t.Helper()
	root, bin := t.TempDir(), t.TempDir()
	log := filepath.Join(bin, "calls")
	for path, content := range map[string]string{
		filepath.Join(root, filepath.FromSlash(probe.BuildFlagsScript)): "echo \"$GOFLAGS -trimpath\"\n",
		filepath.Join(bin, "go"): "#!/bin/sh\necho \"$1 $GOFLAGS\" >> '" + log + "'\nexit 1\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOFLAGS", "")
	return root, func() []string {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("no go command ran: %v", err)
		}
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

// RequireTrimpath fails the test unless the go commands of calls are those of want, in order, each with
// -trimpath.
func RequireTrimpath(t *testing.T, calls []string, want ...string) {
	t.Helper()
	ok := len(calls) == len(want)
	for i := 0; ok && i < len(want); i++ {
		sub, flags, _ := strings.Cut(calls[i], " ")
		ok = sub == want[i] && strings.Contains(flags, "-trimpath")
	}
	if !ok {
		t.Errorf("go commands %q, want %q, each with -trimpath", calls, want)
	}
}
