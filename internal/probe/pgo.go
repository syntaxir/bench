package probe

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// PGOProfile returns the profile that the go command compiles the binary of package pkg with, when
// it runs in dir with env and the build flags args: "off", or "sha256:" and the hash of the profile's
// content. The binary does not tell: a test binary records no -pgo, and a main binary built with
// -trimpath records only the profile's file name.
//
// The rule is the go command's (cmd/go, setPGOProfilePath). The last -pgo of GOFLAGS and then of args
// counts. An explicit path is relative to the directory the go command runs in. "auto", the default,
// takes default.pgo of the directory of a main package, for its binary and its tests alike, and no
// profile for another package.
func PGOProfile(dir string, env []string, pkg string, args ...string) (string, error) {
	goflags, err := ExecOut(dir, env, "go", "env", "GOFLAGS")
	if err != nil {
		return "", err
	}
	value := "auto"
	flags := append(strings.Fields(goflags), args...)
	for i, f := range flags {
		name, v, ok := strings.Cut(strings.TrimPrefix(f, "-"), "=")
		switch {
		case name != "-pgo" && name != "pgo":
		case ok:
			value = v
		case i+1 < len(flags):
			value = flags[i+1]
		}
	}
	switch value {
	case "off":
		return "off", nil
	case "auto", "":
		out, err := ExecOut(dir, env, "go", "list", "-f", "{{.Name}}\n{{.Dir}}", pkg)
		if err != nil {
			return "", err
		}
		name, pkgDir, _ := strings.Cut(strings.TrimSpace(out), "\n")
		if name != "main" {
			return "off", nil
		}
		value = filepath.Join(pkgDir, "default.pgo")
		if _, err := os.Stat(value); errors.Is(err, fs.ErrNotExist) {
			return "off", nil
		}
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(dir, value)
	}
	data, err := os.ReadFile(value)
	if err != nil {
		return "", fmt.Errorf("reading the -pgo profile: %w", err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}
