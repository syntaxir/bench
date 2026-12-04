package boardgen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
)

// Input is an input of a timed part as its header records it: "NAME BYTES sha256:HEX".
type Input struct {
	Name   string
	Bytes  int64
	SHA256 string
}

// readInput reads an input line's value.
func readInput(s string) (Input, error) {
	f := strings.Fields(s)
	if len(f) != 3 || !strings.HasPrefix(f[2], "sha256:") {
		return Input{}, fmt.Errorf("input %q: want NAME BYTES sha256:HEX", s)
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil || n <= 0 {
		return Input{}, fmt.Errorf("input %q: bytes", s)
	}
	return Input{Name: f[0], Bytes: n, SHA256: strings.TrimPrefix(f[2], "sha256:")}, nil
}

// InputSizes returns the size of the input of every contest that the parts' input lines name, by
// grammar and input name. Two parts that name one contest's input must have measured the same
// bytes, by digest.
func InputSizes(parts []PartHeader) (func(board.ContestKey) (int64, error), error) {
	type key struct{ grammar, input string }
	seen := map[key]Input{}
	for _, p := range parts {
		for _, l := range p.Header["input"] {
			in, err := readInput(l)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p.Name, err)
			}
			g, name, ok := board.InputOf(p.Name, in.Name)
			if !ok {
				continue
			}
			k := key{g, name}
			if old, ok := seen[k]; ok && (old.SHA256 != in.SHA256 || old.Bytes != in.Bytes) {
				return nil, fmt.Errorf("%s: input %s of %s %q differs from another part's %s", p.Name, in.Name, g, name, old.Name)
			}
			seen[k] = in
		}
	}
	return func(c board.ContestKey) (int64, error) {
		in, ok := seen[key{c.Grammar, c.InputName}]
		if !ok {
			return 0, fmt.Errorf("no input line for %s %q", c.Grammar, c.InputName)
		}
		return in.Bytes, nil
	}, nil
}
