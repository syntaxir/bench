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
	value, err := pgoFlag(dir, env, args)
	if err != nil {
		return "", err
	}
	switch value {
	case "off":
		return "off", nil
	case "auto":
		out, err := ExecOut(dir, env, "go", "list", "-f", "{{.Name}}\n{{.Dir}}", pkg)
		if err != nil {
			return "", err
		}
		name, pkgDir, _ := strings.Cut(strings.TrimSpace(out), "\n")
		if name != "main" {
			return "off", nil
		}
		return DefaultProfile(pkgDir)
	}
	return profileHash(dir, value)
}

// DefaultProfile returns the profile that -pgo=auto gives the main package in pkgDir: "sha256:"
// and the hash of the content of its default.pgo, or "off" when it has none.
func DefaultProfile(pkgDir string) (string, error) {
	path := filepath.Join(pkgDir, "default.pgo")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "off", nil
	}
	return profileHash(pkgDir, path)
}

// FlagsProfile returns the profile that the build flags of the go command in dir with env name for
// every package: "off", "sha256:" and the hash of the content of the profile they give, or "auto",
// the default.pgo of each main package. It refuses a relative path: the go command reads it from
// the directory it runs in, so the builds of several directories would read different files.
func FlagsProfile(dir string, env []string) (string, error) {
	value, err := pgoFlag(dir, env, nil)
	if err != nil || value == "off" || value == "auto" {
		return value, err
	}
	if !filepath.IsAbs(value) {
		return "", fmt.Errorf("-pgo=%s in the build flags names a file relative to the directory of each go command: give an absolute path", value)
	}
	return profileHash(dir, value)
}

// pgoFlag returns the value of -pgo that counts for the go command in dir with env and the build
// flags args, "auto" when none gives one.
func pgoFlag(dir string, env, args []string) (string, error) {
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
	if value == "" {
		value = "auto"
	}
	return value, nil
}

// profileHash returns "sha256:" and the hash of the content of the profile at path, which is
// relative to dir unless absolute.
func profileHash(dir, value string) (string, error) {
	if !filepath.IsAbs(value) {
		value = filepath.Join(dir, value)
	}
	data, err := os.ReadFile(value)
	if err != nil {
		return "", fmt.Errorf("reading the -pgo profile: %w", err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}
