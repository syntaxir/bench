package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// A board is built by the harness that measured its capture, or by a later one that changed
// nothing the measuring commands are made of, so that the board shows what the capture's harness
// measured. The measuring commands are every command of this module but this one; what they are
// made of is derived, not listed, so that a file added later cannot slip past:
//
//   - every file in the directory, or below it, of a package of this module that a measuring command
//     depends on (go list -deps), its test files aside, which no measuring command builds;
//   - every file that belongs to no package of this module: the other modules (parserun, wedge),
//     the scripts, go.mod and go.sum, and any directory added later;
//   - Markdown files are documentation and count only when a package embeds them.
//
// A file under another package of this module (boardgen, conformance, this command) is not part of
// the measuring commands. A board built by a later harness records it, by a "# built-by:" line in
// the header of its results.txt next to harness-sha, with the changes to measuring files that the
// build was told to accept (-accept-measuring-change) and their diff stat.

// thisCommand is the import path of this command, the one command that does not measure.
const thisCommand = "github.com/syntaxir/bench/cmd/board"

// modulePath is the path of this module.
const modulePath = "github.com/syntaxir/bench"

// measuringTree is what the measuring commands of a checkout are made of, as go list describes it.
type measuringTree struct {
	// packages are the directories of this module's packages, relative to the module root, with
	// whether a measuring command depends on the package.
	packages map[string]bool
	// embedded are the files that a measuring package embeds, relative to the module root.
	embedded map[string]bool
}

// measures reports whether a file, relative to the module root and slash-separated, is part of
// the measuring commands.
func (t measuringTree) measures(file string) bool {
	if t.embedded[file] {
		return true
	}
	if strings.HasSuffix(file, ".md") {
		return false
	}
	// The nearest directory that holds a package of this module decides.
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if measuring, ok := t.packages[dir]; ok {
			return measuring && !strings.HasSuffix(file, "_test.go")
		}
		if dir == "." {
			return true
		}
	}
}

// readMeasuringTree derives the measuring tree of the checkout at root by go list.
func readMeasuringTree(root string) (measuringTree, error) {
	list := func(args ...string) ([]string, error) {
		cmd := exec.Command("go", append([]string{"list"}, args...)...)
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list %s: %w\n%s", strings.Join(args, " "), err, stderr.Bytes())
		}
		var lines []string
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			if l := sc.Text(); l != "" {
				lines = append(lines, l)
			}
		}
		return lines, nil
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return measuringTree{}, err
	}
	rel := func(dir string) (string, error) {
		r, ok := strings.CutPrefix(dir, root)
		if !ok {
			return "", fmt.Errorf("package directory %s outside %s", dir, root)
		}
		if r = strings.TrimPrefix(r, "/"); r == "" {
			r = "."
		}
		return r, nil
	}
	t := measuringTree{packages: map[string]bool{}, embedded: map[string]bool{}}
	all, err := list("-f", "{{.ImportPath}}\t{{.Name}}\t{{.Dir}}", "./...")
	if err != nil {
		return t, err
	}
	var commands []string
	for _, l := range all {
		f := strings.Split(l, "\t")
		if len(f) != 3 {
			return t, fmt.Errorf("go list: %q", l)
		}
		dir, err := rel(f[2])
		if err != nil {
			return t, err
		}
		t.packages[dir] = false
		if f[1] == "main" && f[0] != thisCommand {
			commands = append(commands, f[0])
		}
	}
	if len(commands) == 0 {
		return t, errors.New("no measuring commands")
	}
	deps, err := list(append([]string{"-deps", "-f", "{{if .Module}}{{.Module.Path}}\t{{.Dir}}\t{{join .EmbedFiles \"\\t\"}}{{end}}"}, commands...)...)
	if err != nil {
		return t, err
	}
	for _, l := range deps {
		f := strings.Split(l, "\t")
		if f[0] != modulePath {
			continue
		}
		dir, err := rel(f[1])
		if err != nil {
			return t, err
		}
		t.packages[dir] = true
		for _, e := range f[2:] {
			if e != "" {
				t.embedded[path.Join(dir, e)] = true
			}
		}
	}
	return t, nil
}

// buildingHarness is the harness that builds a board, against the one that measured its capture.
type buildingHarness struct {
	// head is the building harness's commit; measured is the capture's harness-sha.
	head, measured string
	// accepted are the changes to measuring files between them that the build accepted, by path,
	// with their diff stat ("+added -deleted", or "binary").
	accepted [][2]string
}

// headerLines returns the lines that the published results.txt carries next to harness-sha: none
// when the measuring harness built the board.
func (b buildingHarness) headerLines() []string {
	if b.head == b.measured {
		return nil
	}
	lines := []string{"# built-by: " + b.head}
	for _, a := range b.accepted {
		lines = append(lines, fmt.Sprintf("# built-by-accepted: %s %s", a[0], a[1]))
	}
	return lines
}

// checkBuildingHarness checks that the clean harness at root may build a board of a capture that
// the harness at measured measured: it is that commit, or a descendant whose changes to the
// measuring files are exactly those in accept.
func checkBuildingHarness(root, measured string, accept []string) (buildingHarness, error) {
	if st := gitOutput(root, "status", "--porcelain", "--untracked-files=no"); st != "" {
		return buildingHarness{}, fmt.Errorf("the harness has uncommitted changes:\n%s", st)
	}
	head := gitOutput(root, "rev-parse", "HEAD")
	b := buildingHarness{head: head, measured: measured}
	if head == measured {
		if len(accept) > 0 {
			return b, errors.New("-accept-measuring-change with the measuring harness itself")
		}
		return b, nil
	}
	if err := exec.Command("git", "-C", root, "merge-base", "--is-ancestor", measured, head).Run(); err != nil {
		return b, fmt.Errorf("the harness at %s does not descend from the capture's harness %s", head, measured)
	}
	t, err := readMeasuringTree(root)
	if err != nil {
		return b, err
	}
	diff := exec.Command("git", "-C", root, "diff", "--no-renames", "--numstat", "-z", measured, head)
	out, err := diff.Output()
	if err != nil {
		return b, fmt.Errorf("git diff %s %s: %w", measured, head, err)
	}
	var refused []string
	matched := map[string]bool{}
	for _, rec := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\t", 3)
		if len(f) != 3 {
			return b, fmt.Errorf("git diff: %q", rec)
		}
		file := f[2]
		if !t.measures(file) {
			continue
		}
		if !slices.Contains(accept, file) {
			refused = append(refused, file)
			continue
		}
		matched[file] = true
		stat := "+" + f[0] + " -" + f[1]
		if f[0] == "-" {
			stat = "binary"
		}
		b.accepted = append(b.accepted, [2]string{file, stat})
	}
	for _, a := range accept {
		if !matched[a] {
			refused = append(refused, a+" (accepted, but not a changed measuring file)")
		}
	}
	if len(refused) > 0 {
		return b, fmt.Errorf("the harness at %s changed measuring files since the capture's harness %s:\n  %s",
			head, measured, strings.Join(refused, "\n  "))
	}
	return b, nil
}

// withBuiltBy returns a results file with the building harness's lines after its harness-sha line.
func withBuiltBy(results []byte, b buildingHarness) ([]byte, error) {
	lines := b.headerLines()
	if len(lines) == 0 {
		return results, nil
	}
	at := bytes.Index(results, []byte("# harness-sha: "))
	if at < 0 {
		return nil, errors.New("results.txt has no harness-sha line")
	}
	end := bytes.IndexByte(results[at:], '\n')
	if end < 0 {
		return nil, errors.New("results.txt ends in its harness-sha line")
	}
	end += at + 1
	var out bytes.Buffer
	out.Write(results[:end])
	for _, l := range lines {
		out.WriteString(l + "\n")
	}
	out.Write(results[end:])
	return out.Bytes(), nil
}
