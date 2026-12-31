package probe

import (
	"fmt"
	"strings"
)

// A timed comparison of two programs also compares where the linker put their functions: any edit
// moves the functions after it, and the alignment of a hot loop alone changes a time by several
// percent. The effect is the same in every run of a binary, so neither more rounds nor a copy of the
// binary show it. The harness therefore links the binary of every arm and round with a function
// order of its own, so that the spread between rounds, and the A/A spread, hold the effect of the
// layout as well.

// LayoutSeed returns the seed of the function order (-randlayout of the linker) of an arm's binary in
// a round: arm counts from 0 among arms, round from 1. No two binaries of a measurement share a
// seed, the control arm's included, and none has 0, which is the linker's own order.
func LayoutSeed(arm, arms, round int) int { return (round-1)*arms + arm + 1 }

// layoutFlag is the linker flag that shuffles the functions of a binary by a seed.
const layoutFlag = "-randlayout="

// LayoutArg returns the argument of a go build command that links its binary in the function order of
// seed. It fails when goflags, the GOFLAGS of the command, hold -ldflags (see checkLinkerFlags).
func LayoutArg(goflags string, seed int) (string, error) {
	if err := checkLinkerFlags(goflags); err != nil {
		return "", err
	}
	return fmt.Sprintf("-ldflags=%s%d", layoutFlag, seed), nil
}

// checkLinkerFlags refuses GOFLAGS that hold -ldflags, which the -ldflags argument that sets the
// function order of a timed binary would silently replace.
func checkLinkerFlags(goflags string) error {
	if strings.Contains(goflags, "-ldflags") {
		return fmt.Errorf("GOFLAGS %q sets -ldflags, which the function order of a timed binary (-ldflags=%sSEED) would replace", goflags, layoutFlag)
	}
	return nil
}

// isLayout reports whether a recorded build setting is the argument of LayoutArg.
func isLayout(key, value string) bool {
	return key == "-ldflags" && strings.HasPrefix(value, layoutFlag) && !strings.Contains(value, " ")
}
