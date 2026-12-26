package probe

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// BuildFlagsScript is the script of a SyntaxIR checkout that merges the build flags that the checkout
// declares (hack/goflags) into GOFLAGS.
const BuildFlagsScript = "hack/build-flags.sh"

// BuildFlags returns GOFLAGS of this process with the build flags that the checkout at root declares
// added. A checkout without the script declares none. Every go command that builds a checkout takes
// these flags, so that the harness builds it as the machine does: without -trimpath, the go build cache
// keeps a copy of every package for each path a checkout is at.
func BuildFlags(root string) (string, error) {
	script := filepath.Join(root, filepath.FromSlash(BuildFlagsScript))
	switch _, err := os.Stat(script); {
	case errors.Is(err, fs.ErrNotExist):
		return os.Getenv("GOFLAGS"), nil
	case err != nil:
		return "", err
	}
	cmd := exec.Command("bash", script, "merge", root)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("taking the build flags of %s: %w\n%s", root, err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

// UseBuildFlags sets GOFLAGS of this process to BuildFlags(root), for a command that builds one
// checkout, and every arm compared with it, with its go commands.
func UseBuildFlags(root string) error {
	flags, err := BuildFlags(root)
	if err != nil {
		return err
	}
	return os.Setenv("GOFLAGS", flags)
}

// RecordedFlags drops from goflags the flags that wire a job of the machine, -exec and -p, which name
// local paths and do not change a binary, so that results and journals record what builds are made of.
func RecordedFlags(goflags string) string {
	return strings.Join(slices.DeleteFunc(strings.Fields(goflags), func(f string) bool {
		return strings.HasPrefix(f, "-exec=") || strings.HasPrefix(f, "-p=")
	}), " ")
}
