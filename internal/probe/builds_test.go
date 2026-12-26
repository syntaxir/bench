package probe

import (
	"strings"
	"testing"
)

func TestBuildsAllowedDifferences(t *testing.T) {
	a := []string{"go1.1", "-pgo=a.pgo", "-trimpath=true"}
	b := []string{"go1.2", "-pgo=b.pgo", "-trimpath=true"}
	for _, c := range []struct {
		allow []string
		other []string
		lines int // 0: refused
	}{
		{nil, a, 1},
		{nil, b, 0},
		{[]string{DiffGo}, b, 0},
		{[]string{DiffPGO}, b, 0},
		{[]string{DiffGo, DiffPGO}, b, 2},
		{[]string{DiffGo, DiffPGO}, []string{"go1.2", "-pgo=b.pgo"}, 0},
	} {
		builds := Builds{Allow: c.allow}
		if err := builds.add("head", "p", a); err != nil {
			t.Fatal(err)
		}
		err := builds.add("base", "p", c.other)
		switch {
		case c.lines == 0 && (err == nil || !strings.Contains(err.Error(), "differ")):
			t.Errorf("allow %v, %v: %v, want a refusal", c.allow, c.other, err)
		case c.lines != 0 && (err != nil || len(builds.Lines()) != c.lines):
			t.Errorf("allow %v, %v: %v %q, want %d lines", c.allow, c.other, err, builds.Lines(), c.lines)
		}
	}
}
