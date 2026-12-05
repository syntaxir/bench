package board

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Withheld returns the identifiers of the board's unpublished frameworks, whose numbers wait for
// the cross-tool hold to lift: no file of a board version but board.json, which names them with
// their markers, may mention them.
func (b *Board) Withheld() []string {
	var out []string
	for _, f := range b.Frameworks {
		if !f.Published {
			out = append(out, f.ID)
		}
	}
	return out
}

// mention returns the pattern of a mention of one of the frameworks ids as a word of its own: an
// entrant (pigeon/go), a benchmark row (BenchmarkWedge/json/short/pigeon-18) or a column name.
func mention(ids []string) *regexp.Regexp {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = regexp.QuoteMeta(id)
	}
	return regexp.MustCompile(`(^|[^A-Za-z0-9_])(` + strings.Join(quoted, "|") + `)([^A-Za-z0-9_]|$)`)
}

// DropWithheld returns data, a line-oriented raw file of a capture, without the lines that mention
// a withheld framework, and how many it dropped. A raw file that loses lines starts with a comment
// that says so, without naming the frameworks.
func DropWithheld(data []byte, withheld []string) ([]byte, int) {
	if len(withheld) == 0 {
		return data, 0
	}
	re := mention(withheld)
	var kept [][]byte
	dropped := 0
	for line := range bytes.Lines(data) {
		if re.Match(line) {
			dropped++
			continue
		}
		kept = append(kept, line)
	}
	if dropped == 0 {
		return data, 0
	}
	note := fmt.Appendf(nil, "# withheld: %d lines of the frameworks that this board does not publish\n", dropped)
	return slices.Concat(append([][]byte{note}, kept...)...), dropped
}

// CheckWithheld reports every file of a board version, by its path, that mentions a withheld
// framework; board.json, which names them with their markers, is exempt.
func CheckWithheld(files map[string][]byte, withheld []string) error {
	if len(withheld) == 0 {
		return nil
	}
	re := mention(withheld)
	var errs []error
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if p == "board.json" {
			continue
		}
		if m := re.FindSubmatch(files[p]); m != nil {
			errs = append(errs, fmt.Errorf("%s mentions %s, a framework that the board does not publish", p, m[2]))
		}
	}
	return errors.Join(errs...)
}
