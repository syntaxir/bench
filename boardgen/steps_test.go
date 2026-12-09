package boardgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/freshproc"
)

// sameStep is the ladder step of test data whose runs parsed exactly the ladder sizes.
func sameStep(_ freshproc.Case, inputBytes int) (int, error) { return inputBytes, nil }

// stepOf is the ladder step of test data whose inputs have made[size] bytes at a ladder size.
func stepOf(made map[int]int) func(freshproc.Case, int) (int, error) {
	return func(c freshproc.Case, inputBytes int) (int, error) {
		for n, b := range made {
			if b == inputBytes {
				return n, nil
			}
		}
		return 0, fmt.Errorf("%s: no ladder size makes %d bytes", c.ID, inputBytes)
	}
}

// shrinking is a case whose generator makes 3n/4+1 bytes at ladder size n, short of the size and
// not a doubling from one size to the next, as the corpora's generators do.
var shrinking = freshproc.Case{ID: "shrinking", Grammar: "json", Valid: true,
	Make: func(n int) []byte { return []byte(strings.Repeat("x", 3*n/4+1)) }}

// TestStepsInvertsTheGenerator maps the bytes a run parsed back to the ladder size that made them.
func TestStepsInvertsTheGenerator(t *testing.T) {
	s := NewSteps()
	for _, n := range []int{1 << 10, 1 << 11, 1 << 12, 1 << 20} {
		got, err := s.Step(shrinking, 3*n/4+1)
		if err != nil || got != n {
			t.Errorf("step of %d bytes: %d, %v; want %d", 3*n/4+1, got, err, n)
		}
	}
	if _, err := s.Step(shrinking, 1000); err == nil {
		t.Error("bytes that no ladder size makes were placed")
	}
	// A generator that makes the same bytes at two ladder sizes cannot be inverted.
	flat := freshproc.Case{ID: "flat", Make: func(int) []byte { return make([]byte, 2048) }}
	if _, err := s.Step(flat, 2048); err == nil || !strings.Contains(err.Error(), "not of exactly one") {
		t.Errorf("an ambiguous size: %v", err)
	}
}

// TestCheckInputs checks the input lines' bytes and digests against the case's generator, and every
// run's input against the lines.
func TestCheckInputs(t *testing.T) {
	line := func(n int, in []byte) string {
		sum := sha256.Sum256(in)
		return fmt.Sprintf("# input: shrinking %d sha256:%s\n", n, hex.EncodeToString(sum[:]))
	}
	cases := []freshproc.Case{shrinking}
	runs := []freshproc.Run{{Case: "shrinking", Entrant: "e", InputBytes: 769}, {Case: "shrinking", Entrant: "e", InputBytes: 1537}}
	good := line(769, shrinking.Make(1024)) + line(1537, shrinking.Make(2048))
	if err := NewSteps().CheckInputs("scaling timed", []byte(good), cases, runs); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"digest":  line(769, []byte(strings.Repeat("y", 769))),
		"bytes":   line(770, shrinking.Make(1024)),
		"unknown": strings.Replace(line(769, shrinking.Make(1024)), "shrinking", "other", 1),
	} {
		if err := NewSteps().CheckInputs("scaling timed", []byte(data), cases, nil); err == nil {
			t.Errorf("%s: a wrong input line was accepted", name)
		}
	}
	// A run whose input no line names, and runs without any input line, are refused.
	if err := NewSteps().CheckInputs("scaling timed", []byte(line(769, shrinking.Make(1024))), cases, runs); err == nil || !strings.Contains(err.Error(), "1537 bytes, which no input line names") {
		t.Errorf("a run without its input line: %v", err)
	}
	if err := NewSteps().CheckInputs("scaling timed", nil, cases, runs); err == nil || !strings.Contains(err.Error(), "2 runs and no input lines") {
		t.Errorf("runs without input lines: %v", err)
	}
}

// TestLadderRungsFollowTheLadder accepts rungs whose bytes are not doublings when their ladder
// sizes are, and refuses a ladder that skips a size.
func TestLadderRungsFollowTheLadder(t *testing.T) {
	c := shrinking
	e, _ := freshproc.EntrantByID("syntaxir/go/closure")
	var sweep []freshproc.Run
	for _, n := range []int{1024, 2048, 4096} {
		sweep = append(sweep, freshproc.Run{Case: c.ID, Entrant: e.ID, InputBytes: 3*n/4 + 1, Outcome: freshproc.Completes, End: "ok", ParseNs: int64(n)})
	}
	l := Ladder{Cases: []freshproc.Case{c}, Entrants: []freshproc.Entrant{e}, Sweep: sweep, Floor: time.Second, Step: NewSteps().Step}
	sw, tm, err := indexRuns(l)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := ladderRungs(c, e, rungsOf(sw, c.ID, e.ID), sw, tm, l)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 || rs[0].n != 769 || rs[2].n != 3073 {
		t.Errorf("rungs: %+v", rs)
	}
	l.Sweep = []freshproc.Run{sweep[0], sweep[2]}
	if sw, tm, err = indexRuns(l); err != nil {
		t.Fatal(err)
	}
	if _, err := ladderRungs(c, e, rungsOf(sw, c.ID, e.ID), sw, tm, l); err == nil || !strings.Contains(err.Error(), "not the next doubling") {
		t.Errorf("a skipped ladder size: %v", err)
	}
}
