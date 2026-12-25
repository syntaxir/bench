package probe

import (
	"debug/buildinfo"
	"fmt"
	"slices"
	"strings"
)

// BuildSettings returns the toolchain and the build settings that the binary at path records, without
// those of the version control system and DefaultGODEBUG, which follow the revision that is measured
// rather than the way it is built.
func BuildSettings(path string) (string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading the build information of %s: %w", path, err)
	}
	words := []string{info.GoVersion}
	for _, s := range info.Settings {
		if s.Key == "DefaultGODEBUG" || s.Key == "vcs" || strings.HasPrefix(s.Key, "vcs.") {
			continue
		}
		words = append(words, s.Key+"="+s.Value)
	}
	return strings.Join(words, " "), nil
}

// Builds collects the build settings of the binaries that a measurement times, by the name of what
// they measure and the arm that runs each. The arms of a name are compared with each other, so they
// must be built alike.
type Builds struct {
	names    []string // in the order of their first binary
	settings map[string]string
	arms     map[string][]string
}

// Add records the binary at path as the one that arm runs for name. It fails when an earlier arm of
// name was built differently, which their comparison would measure.
func (b *Builds) Add(arm, name, path string) error {
	s, err := BuildSettings(path)
	if err != nil {
		return err
	}
	old, ok := b.settings[name]
	if !ok {
		if b.settings == nil {
			b.settings, b.arms = map[string]string{}, map[string][]string{}
		}
		b.names = append(b.names, name)
		b.settings[name] = s
	} else if old != s {
		return fmt.Errorf("the arms of %s differ in how they are built: %s has %q, %s has %q", name, b.arms[name][0], old, arm, s)
	}
	if !slices.Contains(b.arms[name], arm) {
		b.arms[name] = append(b.arms[name], arm)
	}
	return nil
}

// Lines returns a line per name: the name, the arms that run it and the settings of their binaries.
func (b *Builds) Lines() []string {
	var lines []string
	for _, n := range b.names {
		lines = append(lines, n+" ["+strings.Join(b.arms[n], ", ")+"] "+b.settings[n])
	}
	return lines
}
