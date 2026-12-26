package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syntaxir/bench/internal/probe"
)

// TestBoardExactTakesBuildFlags pins that board exact builds sxir and runs the checkout's promise
// export with the checkout's build flags. A go command of the test stands for every go command; the
// harness it names has no runners, so board exact stops after the export.
func TestBoardExactTakesBuildFlags(t *testing.T) {
	repo := func() (dir, head string) {
		dir = t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "one"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		return dir, gitOutput(dir, "rev-parse", "HEAD")
	}
	root, commit := repo()
	harness, harnessSHA := repo()
	out, bin := t.TempDir(), t.TempDir()
	log := filepath.Join(bin, "calls")
	stub := `#!/bin/sh
echo "$1 $GOFLAGS" >> '` + log + `'
case $1 in
list) echo '` + harness + `' ;;
build) while [ "$1" != -o ]; do shift; done; printf '#!/bin/sh\necho "{\\"classification\\":{}}"\n' > "$2" && chmod +x "$2" ;;
test) : > "$SXIR_PROMISE_OUT/promise.json" ;;
esac
`
	for path, content := range map[string]string{
		filepath.Join(bin, "go"): stub,
		filepath.Join(root, filepath.FromSlash(probe.BuildFlagsScript)): "echo \"$GOFLAGS -trimpath\"\n",
		filepath.Join(out, "results.txt"):                               "# commit-sha: " + commit + "\n# harness-sha: " + harnessSHA + "\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOFLAGS", "")
	err := boardExact([]string{"-main", root, "-dir", out})
	if err == nil || !strings.Contains(err.Error(), "preparing the conformance runs") {
		t.Fatalf("board exact: %v, want it to stop at the runners", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	// go list finds the harness before the checkout's flags are taken.
	got := strings.Split(strings.TrimSpace(string(data)), "\n")
	for i := range got {
		got[i] = strings.TrimSpace(got[i])
	}
	if want := []string{"list", "build -trimpath", "test -trimpath"}; !slices.Equal(got, want) {
		t.Errorf("go commands %q, want %q", got, want)
	}
}
