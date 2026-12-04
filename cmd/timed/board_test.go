package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// boardDir writes a board directory with its manifest and returns the manifest and its bytes.
func boardDir(t *testing.T, dir string, files map[string]string, syntaxir string) (*board.Manifest, []byte) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := board.NewManifest(dir, board.Commit{Repository: syntaxirRepository, Commit: syntaxir},
		board.Commit{Repository: board.PinRepository, Commit: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := board.Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, board.ManifestName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return m, data
}

// TestPublish commits two board versions on a new branch of a scratch repository: the first on an
// orphan branch, the second replacing its tree; and refuses a second board of the same capture.
func TestPublish(t *testing.T) {
	repo := t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run(repo, "init", "--quiet", "-b", "main")
	run(repo, "config", "user.name", "t")
	run(repo, "config", "user.email", "t@example.com")
	run(repo, "commit", "--quiet", "--allow-empty", "-m", "main")

	first := t.TempDir()
	m, data := boardDir(t, first, map[string]string{"board.json": "{}\n", "RESULTS.md": "# r\n", "figures.json": "{}\n", "results/results.txt": "a\n", "results/old.txt": "x\n"}, strings.Repeat("a", 40))
	sha, pin, err := publish(repo, first, "board", m, data, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := run(repo, "rev-parse", "board"); got != sha {
		t.Errorf("board at %s, published %s", got, sha)
	}
	if n := run(repo, "rev-list", "--count", "board"); n != "1" {
		t.Errorf("the first version has %s commits of history", n)
	}
	p, err := board.DecodePin(pin)
	if err != nil || p.Commit != sha || p.ManifestSHA256 != board.Digest(data) {
		t.Errorf("pin %s: %v", pin, err)
	}

	second := t.TempDir()
	m2, data2 := boardDir(t, second, map[string]string{"board.json": "{\"v\":2}\n", "RESULTS.md": "# r\n", "figures.json": "{}\n", "results/results.txt": "b\n"}, strings.Repeat("c", 40))
	sha2, _, err := publish(repo, second, "board", m2, data2, false)
	if err != nil {
		t.Fatal(err)
	}
	if run(repo, "rev-parse", "board^") != sha {
		t.Error("the second version is not on top of the first")
	}
	files := run(repo, "ls-tree", "-r", "--name-only", sha2)
	if strings.Contains(files, "results/old.txt") || !strings.Contains(files, "manifest.json") {
		t.Errorf("tree of the second version:\n%s", files)
	}
	if _, _, err := publish(repo, second, "board", m2, data2, false); err == nil || !strings.Contains(err.Error(), "already has a board") {
		t.Errorf("a second board of one capture: %v", err)
	}
	if out := run(repo, "worktree", "list"); strings.Count(out, "\n") != 0 {
		t.Errorf("worktrees left behind:\n%s", out)
	}
}

// TestCheckAgainst refuses a board directory whose files differ from its manifest.
func TestCheckAgainst(t *testing.T) {
	dir := t.TempDir()
	m, _ := boardDir(t, dir, map[string]string{"board.json": "{}\n", "RESULTS.md": "# r\n", "figures.json": "{}\n"}, strings.Repeat("a", 40))
	if err := checkAgainst(dir, m); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x"), 0o644)
	if err := checkAgainst(dir, m); err == nil {
		t.Error("a file outside the manifest was accepted")
	}
	os.Remove(filepath.Join(dir, "extra.txt"))
	os.WriteFile(filepath.Join(dir, "RESULTS.md"), []byte("# changed\n"), 0o644)
	if err := checkAgainst(dir, m); err == nil {
		t.Error("a changed file was accepted")
	}
}
