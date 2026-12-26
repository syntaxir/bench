package main

import (
	"testing"

	"github.com/syntaxir/bench/internal/probe/probetest"
)

// TestBoardExactTakesBuildFlags pins that board exact builds the checkout with its build flags: its
// first build sets them for this command and every go command after it.
func TestBoardExactTakesBuildFlags(t *testing.T) {
	root, calls := probetest.Checkout(t)
	if _, err := buildCheckout(root, t.TempDir()); err == nil {
		t.Fatal("buildCheckout succeeded with a go command that fails")
	}
	probetest.RequireTrimpath(t, calls(), "build")
}
