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
	m, data := boardDir(t, first, map[string]string{"board.json": "{}\n", "figures.json": "{}\n", "results/results.txt": "a\n", "results/old.txt": "x\n"}, strings.Repeat("a", 40))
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
	m2, data2 := boardDir(t, second, map[string]string{"board.json": "{\"v\":2}\n", "figures.json": "{}\n", "results/results.txt": "b\n"}, strings.Repeat("c", 40))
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
	m, _ := boardDir(t, dir, map[string]string{"board.json": "{}\n", "figures.json": "{}\n"}, strings.Repeat("a", 40))
	if err := checkAgainst(dir, m); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x"), 0o644)
	if err := checkAgainst(dir, m); err == nil {
		t.Error("a file outside the manifest was accepted")
	}
	os.Remove(filepath.Join(dir, "extra.txt"))
	os.WriteFile(filepath.Join(dir, "figures.json"), []byte("{\"changed\": 1}\n"), 0o644)
	if err := checkAgainst(dir, m); err == nil {
		t.Error("a changed file was accepted")
	}
}

// TestPublishedFilesWithhold builds the files of a board version from a capture whose wedge part
// measured pigeon and participle with numbers of their own, and scans every file but board.json for
// their names and numbers. It checks that the version keeps every line when nothing is withheld, and
// fails when a file that is not line-oriented names a withheld framework.
func TestPublishedFilesWithhold(t *testing.T) {
	wedge := syntheticWedge(3)
	wedge = strings.ReplaceAll(wedge, "pigeon-16 100 3000 ns/op", "pigeon-16 100 31415 ns/op")
	wedge = strings.ReplaceAll(wedge, "participle-16 100 4000 ns/op", "participle-16 100 27182 ns/op")
	wedge = "# rounds-taken: BenchmarkWedge/json/long/pigeon 9 (interval)\n" + wedge
	files := map[string][]byte{}
	for _, f := range captureFiles {
		files[f.key] = []byte("{}\n")
	}
	files["go"], files["ts"], files["size"], files["wedge"] = goResults(), []byte(syntheticTS(3)), []byte(syntheticSizes()), []byte(wedge)
	files["alloc"] = []byte("part: wedge\nBenchmarkWedge/json/long/sxir 20 512 B/op 4 allocs/op\nBenchmarkWedge/json/long/pigeon 20 31415 B/op 2 allocs/op\n")
	files["sweep-hostile"] = []byte(`{"entrant":"syntaxir/go/generated","ns":5}` + "\n" + `{"entrant":"pigeon/go","ns":31415}` + "\n")

	figures := []byte(`{"figures": {"run-commit": "aaaaaaaa"}}` + "\n")
	out, err := publishedFiles(files, []byte(`{"frameworks":["pigeon","participle"]}`), figures, []string{"pigeon", "participle"})
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range out {
		if path == "board.json" {
			continue
		}
		for _, leak := range []string{"pigeon", "participle", "31415", "27182", "31.4 µs", "27.2 µs"} {
			if strings.Contains(string(data), leak) {
				t.Errorf("%s publishes %q", path, leak)
			}
		}
	}
	if w := string(out["results/results-wedge.txt"]); !strings.HasPrefix(w, "# withheld: 73 lines") || !strings.Contains(w, "BenchmarkWedge/json/long/sxir-16") {
		t.Errorf("the published wedge results:\n%.300s", w)
	}
	if a := string(out["results/results-alloc.txt"]); !strings.Contains(a, "BenchmarkWedge/json/long/sxir 20 512") {
		t.Errorf("the published alloc results lost SyntaxIR's row:\n%s", a)
	}
	if string(out["figures.json"]) != string(figures) {
		t.Errorf("figures.json %s", out["figures.json"])
	}
	if s := string(out["results/sweep-hostile.jsonl"]); !strings.Contains(s, "syntaxir/go/generated") {
		t.Errorf("the hostile sweep lost SyntaxIR's runs: %s", s)
	}

	all, err := publishedFiles(files, []byte("{}"), figures, nil)
	if err != nil || !strings.Contains(string(all["results/results-wedge.txt"]), "31415") {
		t.Errorf("with nothing withheld the version changed (err %v)", err)
	}

	files["classes"] = []byte(`{"pigeon/go": "Linear"}`)
	if _, err := publishedFiles(files, []byte("{}"), figures, []string{"pigeon", "participle"}); err == nil || !strings.Contains(err.Error(), "results/classes.json mentions pigeon") {
		t.Errorf("a JSON file naming pigeon: err = %v", err)
	}
}
