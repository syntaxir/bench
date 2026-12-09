package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMeasuringTreeOfThisModule derives what the measuring commands of this checkout are made of,
// and checks the files of each kind: the measuring packages and everything outside the module's
// packages count, a file added in a new directory included; the builder's packages, the test files
// of measuring packages and documentation do not.
func TestMeasuringTreeOfThisModule(t *testing.T) {
	root, err := harnessRoot()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := readMeasuringTree(root)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		"freshproc/run.go":           true,
		"board/schema.go":            true, // the continuation rule places rows by package board
		"hostile/cases.go":           true,
		"cmd/timed/main.go":          true,
		"cmd/hostile/main.go":        true,
		"internal/journal/x.go":      true,
		"scripts/ts-parse.mjs":       true,
		"parserun/main.go":           true,
		"parserun/main_test.go":      true, // another module: every file
		"wedge/wedge_test.go":        true,
		"go.mod":                     true,
		"newdir/x.go":                true,
		"cmd/newcmd/main.go":         true,
		"cmd/timed/rejudge_test.go":  false,
		"boardgen/steps.go":          false,
		"boardgen/testdata/x.json":   false,
		"conformance/conformance.go": false,
		"cmd/board/measuring.go":     false,
		"README.md":                  false,
		"wedge/README.md":            false,
	} {
		if got := tree.measures(file); got != want {
			t.Errorf("%s: measures %v, want %v", file, got, want)
		}
	}
}

// TestMeasuresEmbeddedDocumentation counts a Markdown file that a measuring package embeds.
func TestMeasuresEmbeddedDocumentation(t *testing.T) {
	tree := measuringTree{packages: map[string]bool{"a": true, "b": false}, embedded: map[string]bool{"a/notes.md": true}}
	for file, want := range map[string]bool{"a/notes.md": true, "a/other.md": false, "a/data/x.txt": true, "b/x.go": false, "b/x.md": false} {
		if got := tree.measures(file); got != want {
			t.Errorf("%s: measures %v, want %v", file, got, want)
		}
	}
}

// TestCheckBuildingHarness builds boards in a copy of this repository: the measuring harness
// itself; a later one that changed only the builder; one that changed a measuring file, refused
// unless the build accepts that file, which the results header then records; and the misuses of
// the accept list, a dirty harness and one that does not descend from the measuring harness.
func TestCheckBuildingHarness(t *testing.T) {
	src, err := harnessRoot()
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "bench")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// The copy holds this checkout's files as they are, so that it derives the measuring tree of
	// the code under test.
	ls, err := exec.Command("git", "-C", src, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range strings.Split(strings.TrimSuffix(string(ls), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join(src, f))
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "the measuring harness")
	appendTo := func(file, text string) string {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(repo, file), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(text)
		f.Close()
		git("commit", "-q", "-am", "change "+file)
		return git("rev-parse", "HEAD")
	}
	measured := git("rev-parse", "HEAD")

	b, err := checkBuildingHarness(repo, measured, nil)
	if err != nil || len(b.headerLines()) != 0 {
		t.Fatalf("the measuring harness itself: %v %v", b.headerLines(), err)
	}
	if _, err := checkBuildingHarness(repo, measured, []string{"freshproc/run.go"}); err == nil {
		t.Error("an accept list with the measuring harness itself was taken")
	}

	builder := appendTo("boardgen/hostile.go", "\n// a builder change\n")
	appendTo("README.md", "\na documentation change\n")
	b, err = checkBuildingHarness(repo, measured, nil)
	if err != nil {
		t.Fatalf("a builder change was refused: %v", err)
	}
	if l := b.headerLines(); len(l) != 1 || l[0] != "# built-by: "+git("rev-parse", "HEAD") {
		t.Errorf("header lines %q", l)
	}

	appendTo("freshproc/run.go", "\n// a measuring change\n")
	if _, err := checkBuildingHarness(repo, measured, nil); err == nil || !strings.Contains(err.Error(), "freshproc/run.go") {
		t.Errorf("a measuring change: %v", err)
	}
	if _, err := checkBuildingHarness(repo, builder, nil); err == nil {
		t.Error("a measuring change after the builder's commit was not refused")
	}
	b, err = checkBuildingHarness(repo, measured, []string{"freshproc/run.go"})
	if err != nil {
		t.Fatalf("an accepted measuring change: %v", err)
	}
	if l := b.headerLines(); len(l) != 2 || l[1] != "# built-by-accepted: freshproc/run.go +2 -0" {
		t.Errorf("header lines %q", l)
	}
	if _, err := checkBuildingHarness(repo, measured, []string{"freshproc/run.go", "hostile/cases.go"}); err == nil ||
		!strings.Contains(err.Error(), "hostile/cases.go (accepted, but not a changed measuring file)") {
		t.Errorf("an accepted file that did not change: %v", err)
	}
	if _, err := checkBuildingHarness(repo, measured, []string{"freshproc/run.go", "boardgen/hostile.go"}); err == nil {
		t.Error("an accepted file that is not a measuring file was taken")
	}

	// A new measuring file in a new directory, and the deletion of a measuring file.
	os.MkdirAll(filepath.Join(repo, "newdir"), 0o755)
	os.WriteFile(filepath.Join(repo, "newdir", "x.sh"), []byte("echo\n"), 0o644)
	git("add", "newdir/x.sh")
	git("rm", "-q", "scripts/ts-parse.mjs")
	git("commit", "-q", "-m", "add and delete")
	_, err = checkBuildingHarness(repo, measured, []string{"freshproc/run.go"})
	for _, f := range []string{"newdir/x.sh", "scripts/ts-parse.mjs"} {
		if err == nil || !strings.Contains(err.Error(), f) {
			t.Errorf("%s: %v", f, err)
		}
	}

	os.WriteFile(filepath.Join(repo, "boardgen", "hostile.go"), []byte("package boardgen\n"), 0o644)
	if _, err := checkBuildingHarness(repo, measured, nil); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Errorf("a dirty harness: %v", err)
	}
	git("checkout", "-q", "--", ".")

	git("checkout", "-q", "--orphan", "other")
	git("commit", "-q", "-m", "unrelated")
	if _, err := checkBuildingHarness(repo, measured, nil); err == nil || !strings.Contains(err.Error(), "does not descend") {
		t.Errorf("an unrelated harness: %v", err)
	}
}

// TestWithBuiltBy puts the building harness's lines after harness-sha, and leaves the results of a
// board built by the measuring harness as they are.
func TestWithBuiltBy(t *testing.T) {
	results := []byte("# commit-sha: c\n# harness-sha: h\n# go: go1\nBenchmarkX 1 2 ns/op\n")
	same, err := withBuiltBy(results, buildingHarness{head: "h", measured: "h"})
	if err != nil || string(same) != string(results) {
		t.Errorf("by the measuring harness: %q %v", same, err)
	}
	got, err := withBuiltBy(results, buildingHarness{head: "n", measured: "h", accepted: [][2]string{{"cmd/timed/main.go", "+0 -2"}}})
	want := "# commit-sha: c\n# harness-sha: h\n# built-by: n\n# built-by-accepted: cmd/timed/main.go +0 -2\n# go: go1\nBenchmarkX 1 2 ns/op\n"
	if err != nil || string(got) != want {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := withBuiltBy([]byte("# go: go1\n"), buildingHarness{head: "n", measured: "h"}); err == nil {
		t.Error("results without harness-sha were taken")
	}
}
