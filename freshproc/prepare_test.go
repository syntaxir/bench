package freshproc

import (
	"testing"

	"github.com/syntaxir/bench/internal/probe/probetest"
)

// TestPrepareTakesBuildFlags pins that the runners of every part that Prepare builds (the sweeps, the
// timed runs and the board's conformance runs) are built with the checkout's build flags.
func TestPrepareTakesBuildFlags(t *testing.T) {
	root, calls := probetest.Checkout(t)
	if _, err := Prepare("..", root, t.TempDir(), "node"); err == nil {
		t.Fatal("Prepare succeeded with a go command that fails")
	}
	probetest.RequireTrimpath(t, calls(), "build")
}
