package main

import (
	"testing"

	"github.com/syntaxir/bench/internal/probe/probetest"
)

// TestProfileMatrixTakesBuildFlags pins that profilematrix builds the checkout with its build flags.
func TestProfileMatrixTakesBuildFlags(t *testing.T) {
	root, calls := probetest.Checkout(t)
	if err := runWithManifest(config{Root: root}, ""); err == nil {
		t.Fatal("runWithManifest succeeded with a go command that fails")
	}
	probetest.RequireTrimpath(t, calls(), "test")
}
