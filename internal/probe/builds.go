package probe

import (
	"debug/buildinfo"
	"fmt"
	"slices"
	"strings"
)

// BuildSettings returns the toolchain, then the build settings that the binary at path records, sorted,
// and the profile pgo that it was built with (PGOProfile). They are sorted because the go command
// records them in one order with a profile and in another without. It leaves out those of the version control system
// and DefaultGODEBUG, which follow the revision that is measured rather than the way it is built, the
// recorded -pgo, a file name or a path of one arm, and the function order of LayoutArg, which every
// timed binary has of its own.
func BuildSettings(path, pgo string) ([]string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the build information of %s: %w", path, err)
	}
	words := []string{info.GoVersion}
	for _, s := range info.Settings {
		if s.Key == "DefaultGODEBUG" || s.Key == "-pgo" || s.Key == "vcs" || strings.HasPrefix(s.Key, "vcs.") || isLayout(s.Key, s.Value) {
			continue
		}
		words = append(words, s.Key+"="+s.Value)
	}
	slices.Sort(words[1:])
	return append(words, "-pgo="+pgo), nil
}

// The differences in how two arms are built that a comparison may be about, and so may allow.
const (
	DiffGo  = "go"  // the toolchain, for a comparison of toolchain versions
	DiffPGO = "pgo" // the -pgo profile, for a comparison of profiles
)

// Builds collects the build settings of the binaries that a measurement times, by the name of what
// they measure and the arm that runs each. The arms of a name are compared with each other, so they
// must be built alike, but for the differences that Allow names.
type Builds struct {
	Allow []string // DiffGo, DiffPGO

	names  []string // in the order of their first binary
	groups map[string][]buildGroup
}

// buildGroup is the arms of a name whose binaries record the same settings.
type buildGroup struct {
	settings []string
	arms     []string
}

// required returns the settings that every arm of a name must share.
func (b *Builds) required(settings []string) []string {
	var out []string
	for i, s := range settings {
		if i == 0 && slices.Contains(b.Allow, DiffGo) || strings.HasPrefix(s, "-pgo=") && slices.Contains(b.Allow, DiffPGO) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// Add records the binary at path, built with the profile pgo, as the one that arm runs for name. It
// fails when an earlier arm of name was built differently, which their comparison would measure.
func (b *Builds) Add(arm, name, path, pgo string) error {
	s, err := BuildSettings(path, pgo)
	if err != nil {
		return err
	}
	return b.add(arm, name, s)
}

func (b *Builds) add(arm, name string, s []string) error {
	groups := b.groups[name]
	if len(groups) == 0 {
		if b.groups == nil {
			b.groups = map[string][]buildGroup{}
		}
		b.names = append(b.names, name)
	} else if first := groups[0]; !slices.Equal(b.required(first.settings), b.required(s)) {
		return fmt.Errorf("the arms of %s differ in how they are built: %s has %q, %s has %q; %s", name,
			first.arms[0], strings.Join(first.settings, " "), arm, strings.Join(s, " "), allowedBy(first.settings, s))
	}
	i := slices.IndexFunc(groups, func(g buildGroup) bool { return slices.Equal(g.settings, s) })
	if i < 0 {
		i, groups = len(groups), append(groups, buildGroup{settings: s})
	}
	if !slices.Contains(groups[i].arms, arm) {
		groups[i].arms = append(groups[i].arms, arm)
	}
	b.groups[name] = groups
	return nil
}

// allowedBy says which -build-diff of timed lets arms built with x and y be compared.
func allowedBy(x, y []string) string {
	for _, allow := range [][]string{{DiffGo}, {DiffPGO}, {DiffGo, DiffPGO}} {
		b := Builds{Allow: allow}
		if slices.Equal(b.required(x), b.required(y)) {
			return "-build-diff " + strings.Join(allow, ",") + " of timed allows it when the comparison is about that difference"
		}
	}
	return "-build-diff of timed allows only another toolchain or profile"
}

// Lines returns a line per name and settings: the name, the arms that run it and the settings of their
// binaries.
func (b *Builds) Lines() []string {
	var lines []string
	for _, n := range b.names {
		for _, g := range b.groups[n] {
			lines = append(lines, n+" ["+strings.Join(g.arms, ", ")+"] "+strings.Join(g.settings, " "))
		}
	}
	return lines
}
