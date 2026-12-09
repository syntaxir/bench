package boardgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"

	"github.com/syntaxir/bench/freshproc"
)

// made is a ladder input as its case's generator makes it: its length and digest.
type made struct {
	bytes  int
	sha256 string
}

// Steps maps a case's measured input bytes back to the ladder size that made them, by remaking the
// inputs: a case's generator makes at most n and at least n/2 bytes at ladder size n
// (freshproc.Ladder), so the size is one of the ladder's sizes from the bytes up to twice them, and
// it is the one whose input has those bytes. It remembers every input it made, by length and
// digest, so that each is made once.
type Steps struct {
	mu   sync.Mutex
	made map[string]map[int]made
}

// NewSteps returns an empty Steps.
func NewSteps() *Steps { return &Steps{made: map[string]map[int]made{}} }

func (s *Steps) make(c freshproc.Case, n int) made {
	s.mu.Lock()
	defer s.mu.Unlock()
	byN := s.made[c.ID]
	if byN == nil {
		byN = map[int]made{}
		s.made[c.ID] = byN
	}
	m, ok := byN[n]
	if !ok {
		in := c.Make(n)
		sum := sha256.Sum256(in)
		m = made{bytes: len(in), sha256: hex.EncodeToString(sum[:])}
		byN[n] = m
	}
	return m
}

// candidates returns the ladder sizes that can make inputBytes bytes.
func candidates(inputBytes int) []int {
	var out []int
	for n := 1 << 10; n <= 2*inputBytes && n > 0; n *= 2 {
		if n >= inputBytes {
			out = append(out, n)
		}
	}
	return out
}

// Step returns the ladder size whose input of c has inputBytes bytes; it fails unless exactly
// one ladder size does.
func (s *Steps) Step(c freshproc.Case, inputBytes int) (int, error) {
	var found []int
	for _, n := range candidates(inputBytes) {
		if s.make(c, n).bytes == inputBytes {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("%s: %d bytes are the input of ladder sizes %v, not of exactly one", c.ID, inputBytes, found)
	}
	return found[0], nil
}

// CheckInputs checks a ladder part's input lines against its cases and its runs: each line names a
// case of the corpus and the bytes and digest of the input that the case's generator makes at a
// ladder size, and every run of the part parsed an input that a line names, so that the board shows
// only inputs whose bytes it verified. A part with runs and no input lines is refused.
func (s *Steps) CheckInputs(part string, data []byte, cases []freshproc.Case, runs []freshproc.Run) error {
	type input struct {
		cas   string
		bytes int
	}
	verified := map[input]bool{}
	for _, l := range ReadHeader(data)["input"] {
		in, err := readInput(l)
		if err != nil {
			return fmt.Errorf("%s: %w", part, err)
		}
		i := slices.IndexFunc(cases, func(c freshproc.Case) bool { return c.ID == in.Name })
		if i < 0 {
			return fmt.Errorf("%s: input %s names no case of the corpus", part, in.Name)
		}
		n, err := s.Step(cases[i], int(in.Bytes))
		if err != nil {
			return fmt.Errorf("%s: input line %q: %w", part, l, err)
		}
		if got := s.make(cases[i], n).sha256; got != in.SHA256 {
			return fmt.Errorf("%s: input line %q: the case makes sha256:%s at ladder size %d", part, l, got, n)
		}
		verified[input{in.Name, int(in.Bytes)}] = true
	}
	if len(runs) > 0 && len(verified) == 0 {
		return fmt.Errorf("%s: %d runs and no input lines", part, len(runs))
	}
	for _, r := range runs {
		if !verified[input{r.Case, r.InputBytes}] {
			return fmt.Errorf("%s: %s %s parsed %d bytes, which no input line names", part, r.Case, r.Entrant, r.InputBytes)
		}
	}
	return nil
}
