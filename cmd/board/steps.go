package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/boardgen"
	"github.com/syntaxir/bench/conformance"
	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/probe"
)

// The performance board is built from one capture in three steps (record 089 of SyntaxIR): exact,
// build and publish (main.go).
//
// CAPTURE holds the files of a capture of the parts go, ts, wedge, size, alloc, hostile and scaling
// (results.txt, results-ts.txt, results-wedge.txt, results-size.txt, results-alloc.txt,
// results-hostile.jsonl, results-scaling.jsonl) and the sweeps that the hostile and scaling parts timed
// (sweep-hostile.jsonl, sweep-scaling.jsonl). exact adds the deterministic files, which any machine
// computes alike: the classifier's classes of the corpus grammars, the promise export and the
// standard library's differential checks against SyntaxIR. build
// writes BOARD: board.json, figures.json computed from it, every raw file under results/, and
// manifest.json; a harness later than the capture's builds it only under the rule of measuring.go.
// publish commits BOARD to the board branch and prints the pin.

// captureFiles are the raw files of a capture by their part or role, as build reads them.
var captureFiles = []struct{ key, name string }{
	{"go", "results.txt"}, {"ts", "results-ts.txt"}, {"wedge", "results-wedge.txt"}, {"size", "results-size.txt"}, {"alloc", "results-alloc.txt"},
	{"hostile", "results-hostile.jsonl"}, {"scaling", "results-scaling.jsonl"},
	{"sweep-hostile", "sweep-hostile.jsonl"}, {"sweep-scaling", "sweep-scaling.jsonl"},
	{"classes", "classes.json"}, {"promise", "promise.json"}, {"conformance", "conformance.json"},
}

// syntaxirRepository is the public address of SyntaxIR's repository.
const syntaxirRepository = "https://github.com/syntaxir/syntaxir"

func boardCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("board: want exact, build, publish or pin")
	}
	switch args[0] {
	case "exact":
		return boardExact(args[1:])
	case "build":
		return boardBuild(args[1:])
	case "publish":
		return boardPublish(args[1:])
	}
	return fmt.Errorf("board: unknown step %q", args[0])
}

// captureCommit returns the SyntaxIR commit of a capture, from its go part, and checks that the
// checkout at root has it.
func captureCommit(dir, root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "results.txt"))
	if err != nil {
		return "", err
	}
	commit := boardgen.ReadHeader(data).One("commit-sha")
	if len(commit) != 40 {
		return "", fmt.Errorf("results.txt: commit-sha %q", commit)
	}
	if got := gitOutput(root, "rev-parse", commit+"^{commit}"); got != commit {
		return "", fmt.Errorf("the checkout %s does not have the capture's commit %s", root, commit)
	}
	return commit, nil
}

// buildCheckout takes the build flags of the checkout at root for every go command of this process,
// and builds its sxir command into work.
func buildCheckout(root, work string) (string, error) {
	if err := probe.UseBuildFlags(root); err != nil {
		return "", err
	}
	sxir, err := probe.BuildSXIR(root, work)
	if err != nil {
		return "", fmt.Errorf("building sxir: %w", err)
	}
	return sxir, nil
}

// boardExact writes the deterministic files of a capture from the SyntaxIR checkout at the
// capture's commit: classes.json, the class of each grammar of the fresh-process corpora by sxir
// lint -classify; promise.json, by SyntaxIR's TestExportPromise over -grammars random grammars; and
// conformance.json, the conformance corpora run through the standard library's parsers and SyntaxIR's
// generated parser (package conformance), by the harness at the capture's harness commit.
func boardExact(args []string) error {
	fl := flag.NewFlagSet("board exact", flag.ExitOnError)
	mainDir := fl.String("main", "", "the SyntaxIR checkout, clean at the capture's commit (required)")
	dir := fl.String("dir", "", "the capture's directory (required)")
	grammars := fl.Int("grammars", 5000, "the random grammars of the promise's slope gate")
	fl.Parse(args)
	if *mainDir == "" || *dir == "" {
		return errors.New("board exact: -main and -dir are required")
	}
	root, err := filepath.Abs(*mainDir)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	commit, err := captureCommit(out, root)
	if err != nil {
		return err
	}
	if head := gitOutput(root, "rev-parse", "HEAD"); head != commit {
		return fmt.Errorf("the checkout is at %s, the capture at %s", head, commit)
	}
	if st := gitOutput(root, "status", "--porcelain", "--untracked-files=no"); st != "" {
		return fmt.Errorf("the checkout has uncommitted changes:\n%s", st)
	}
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	results, err := os.ReadFile(filepath.Join(out, "results.txt"))
	if err != nil {
		return err
	}
	harnessSHA := boardgen.ReadHeader(results).One("harness-sha")
	if head := gitOutput(harness, "rev-parse", "HEAD"); head != harnessSHA {
		return fmt.Errorf("the harness is at %s, the capture's at %q", head, harnessSHA)
	}
	if st := gitOutput(harness, "status", "--porcelain", "--untracked-files=no"); st != "" {
		return fmt.Errorf("the harness has uncommitted changes:\n%s", st)
	}
	work, err := os.MkdirTemp("", "board-exact-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	sxir, err := buildCheckout(root, work)
	if err != nil {
		return err
	}
	classes := map[string]boardgen.Classification{}
	for _, name := range freshproc.GrammarNames {
		path := freshproc.Grammars[name].Path(root, harness)
		data, err := exec.Command(sxir, "lint", "-classify", "-f", "json", "-g", path).Output()
		if len(data) == 0 {
			return fmt.Errorf("classifying %s: %v", path, err)
		}
		var r struct {
			Classification *boardgen.Classification `json:"classification"`
		}
		if err := json.Unmarshal(data, &r); err != nil || r.Classification == nil {
			return fmt.Errorf("classifying %s: no classification in %s", path, data)
		}
		classes[name] = *r.Classification
	}
	data, err := board.Encode(classes)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "classes.json"), data, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "wrote", filepath.Join(out, "classes.json"))
	env := []string{"SXIR_PROMISE_OUT=" + out, fmt.Sprintf("SXIR_PROMISE_GRAMMARS=%d", *grammars)}
	if _, err := probe.ExecOut(root, env, "go", "test", "-count=1", "-timeout", "6h", "-run", "^TestExportPromise$", "./bench"); err != nil {
		return fmt.Errorf("exporting the promise: %w", err)
	}
	if _, err := os.Stat(filepath.Join(out, "promise.json")); err != nil {
		return fmt.Errorf("the promise export wrote no promise.json: %w", err)
	}
	fmt.Fprintln(os.Stderr, "wrote", filepath.Join(out, "promise.json"))

	rn, err := freshproc.Prepare(harness, root, filepath.Join(work, "conformance"), "node")
	if err != nil {
		return fmt.Errorf("preparing the conformance runs: %w", err)
	}
	corpora, err := conformance.Corpora(harnessSHA)
	if err != nil {
		return err
	}
	res, err := conformance.Run(rn, corpora, func(g string) string { return freshproc.Grammars[g].Path(root, harness) },
		filepath.Join(work, "conformance", "inputs"))
	if err != nil {
		return err
	}
	if data, err = board.Encode(res); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "conformance.json"), data, 0o644); err != nil {
		return err
	}
	for _, c := range res.Checks {
		fmt.Fprintf(os.Stderr, "conformance: %s %s against %s: %d of %d agree\n", c.Grammar, c.Entrant, c.Against, c.Agree, c.Cases)
	}
	fmt.Fprintln(os.Stderr, "wrote", filepath.Join(out, "conformance.json"))
	return nil
}

// boardBuild builds a board directory from a capture: board.json, built and validated; figures.json,
// computed from it; the capture's files under results/; and
// manifest.json over them all. The output directory must not exist.
func boardBuild(args []string) error {
	fl := flag.NewFlagSet("board build", flag.ExitOnError)
	mainDir := fl.String("main", "", "the SyntaxIR checkout that has the capture's commit (required)")
	dir := fl.String("dir", "", "the capture's directory (required)")
	outDir := fl.String("out", "", "the board directory to write, which must not exist (required)")
	accept := fl.String("accept-measuring-change", "", "the measuring files, comma-separated, that this harness changed since the capture's harness and that the build accepts; the board records them")
	fl.Parse(args)
	if *mainDir == "" || *dir == "" || *outDir == "" {
		return errors.New("board build: -main, -dir and -out are required")
	}
	if _, err := os.Stat(*outDir); err == nil {
		return fmt.Errorf("%s exists", *outDir)
	}
	commit, err := captureCommit(*dir, *mainDir)
	if err != nil {
		return err
	}
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, f := range captureFiles {
		data, err := os.ReadFile(filepath.Join(*dir, f.name))
		if err != nil {
			return err
		}
		files[f.key] = data
	}
	harnessSHA := boardgen.ReadHeader(files["go"]).One("harness-sha")
	var accepted []string
	if *accept != "" {
		accepted = strings.Split(*accept, ",")
	}
	builder, err := checkBuildingHarness(harness, harnessSHA, accepted)
	if err != nil {
		return err
	}
	if files["go"], err = withBuiltBy(files["go"], builder); err != nil {
		return err
	}
	show := func(dir, rev, path string) ([]byte, error) {
		cmd := exec.Command("git", "show", rev+":"+path)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git show %s:%s in %s: %w", rev, path, dir, err)
		}
		return out, nil
	}
	parsing, err := show(*mainDir, commit, "spec/runtime/parsing.md")
	if err != nil {
		return err
	}
	proof, err := show(*mainDir, commit, "spec/proofs/linear-cost.md")
	if err != nil {
		return err
	}
	gomod, err := show(harness, harnessSHA, "wedge/go.mod")
	if err != nil {
		return err
	}
	c := boardgen.Capture{
		Timed:        map[string][]byte{},
		HostileSweep: files["sweep-hostile"], ScalingSweep: files["sweep-scaling"],
		Size: files["size"], Alloc: files["alloc"], Promise: files["promise"], Classes: files["classes"], Conformance: files["conformance"],
		Parsing: parsing, Proof: proof, WedgeGoMod: gomod,
		Repos: boardgen.Repositories{SyntaxIR: syntaxirRepository, Harness: board.PinRepository},
		Rerun: "go run ./cmd/timed -main SYNTAXIR -continuation -parts go,ts,wedge,size,alloc,hostile,scaling " +
			"-hostile-sweep sweep-hostile.jsonl -scaling-sweep sweep-scaling.jsonl -warm " + warmOf(files["scaling"]),
	}
	for _, p := range []string{"go", "ts", "wedge", "hostile", "scaling"} {
		c.Timed[p] = files[p]
	}
	for _, s := range []struct{ key, corpus string }{{"sweep-hostile", "hostile"}, {"sweep-scaling", "scaling"}} {
		if err := sweepMatches(files[s.key], s.corpus, commit, harnessSHA); err != nil {
			return fmt.Errorf("%s: %w", s.key, err)
		}
	}
	b, err := boardgen.Build(c)
	if err != nil {
		return err
	}
	if err := b.Validate(); err != nil {
		return fmt.Errorf("the board does not validate:\n%w", err)
	}
	boardJSON, err := board.Encode(b)
	if err != nil {
		return err
	}
	// The figures that SyntaxIR's documents quote, computed from the board.
	values, err := boardgen.Figures(b)
	if err != nil {
		return err
	}
	figures, err := encodeFigures(values)
	if err != nil {
		return err
	}
	out, err := publishedFiles(files, boardJSON, figures, b.Withheld())
	if err != nil {
		return err
	}
	for name, data := range out {
		p := filepath.Join(*outDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
	m, err := board.NewManifest(*outDir, b.Run.SyntaxIR, b.Run.Harness)
	if err != nil {
		return err
	}
	data, err := board.Encode(m)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*outDir, board.ManifestName), data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %s: %d files, manifest %s\n", *outDir, len(m.Files), board.Digest(data))
	return nil
}

// publishedFiles returns the files of a board version by their path: board.json, figures.json and
// the raw files of the capture under results/. The frameworks withheld, which the board does not
// publish yet, leave every file but board.json: the lines of the line-oriented raw files that
// mention them are dropped. The capture's directory, which stays local, keeps every line. A file
// that still mentions a withheld framework fails the version.
func publishedFiles(files map[string][]byte, boardJSON, figures []byte, withheld []string) (map[string][]byte, error) {
	out := map[string][]byte{"board.json": boardJSON, "figures.json": figures}
	for _, f := range captureFiles {
		data := files[f.key]
		if strings.HasSuffix(f.name, ".txt") || strings.HasSuffix(f.name, ".jsonl") {
			data, _ = board.DropWithheld(data, withheld)
		}
		out["results/"+f.name] = data
	}
	if err := board.CheckWithheld(out, withheld); err != nil {
		return nil, fmt.Errorf("the board version would publish what it withholds:\n%w", err)
	}
	return out, nil
}

// warmOf returns the warm time of a scaling part, from its header.
func warmOf(scaling []byte) string {
	if w := boardgen.ReadHeader(scaling).One("warm"); w != "" {
		return w
	}
	return "unknown"
}

// boardPublish commits a board directory as one signed commit on the board branch of this
// repository, whose history holds only board versions: the first on a new orphan branch, each
// later one on top of the branch, the tree replaced by the directory's. It checks the directory
// against its manifest first, refuses a board whose commits a version on the branch already has,
// never pushes, and prints the pin of the new commit for SyntaxIR's site/benchmarks.json.
func boardPublish(args []string) error {
	fl := flag.NewFlagSet("board publish", flag.ExitOnError)
	dir := fl.String("dir", "", "the board directory that build wrote (required)")
	branch := fl.String("branch", "board", "the branch of the board versions")
	fl.Parse(args)
	if *dir == "" {
		return errors.New("board publish: -dir is required")
	}
	src, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(src, board.ManifestName))
	if err != nil {
		return err
	}
	m, err := board.DecodeManifest(manifest)
	if err != nil {
		return err
	}
	if err := checkAgainst(src, m); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(src, "board.json"))
	if err != nil {
		return err
	}
	b, err := board.Decode(data)
	if err != nil {
		return fmt.Errorf("board.json: %w", err)
	}
	// No file of the version may mention a framework that the board withholds.
	files := map[string][]byte{}
	for _, f := range m.Files {
		if files[f.Path], err = os.ReadFile(filepath.Join(src, filepath.FromSlash(f.Path))); err != nil {
			return err
		}
	}
	if err := board.CheckWithheld(files, b.Withheld()); err != nil {
		return fmt.Errorf("the board version publishes what it withholds:\n%w", err)
	}
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	sha, pin, err := publish(harness, src, *branch, m, manifest, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "committed %s on %s (not pushed); the pin for SyntaxIR's site/benchmarks.json:\n", sha, *branch)
	os.Stdout.Write(pin)
	return nil
}

// publish commits the board directory src, which its manifest m (the bytes manifest) lists, on
// branch of the repository repo, signed when sign is set, and returns the commit and its pin.
func publish(repo, src, branch string, m *board.Manifest, manifest []byte, sign bool) (string, []byte, error) {
	work, err := os.MkdirTemp("", "board-publish-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(work)
	wt := filepath.Join(work, "tree")
	git := func(dir string, args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	exists := gitOutput(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch) != "unknown"
	if exists {
		if _, err := git(repo, "worktree", "add", "--quiet", wt, branch); err != nil {
			return "", nil, err
		}
	} else {
		if _, err := git(repo, "worktree", "add", "--quiet", "--orphan", "-b", branch, wt); err != nil {
			return "", nil, err
		}
	}
	defer exec.Command("git", "-C", repo, "worktree", "remove", "--force", wt).Run()
	if exists {
		// A version per capture: the same commits of SyntaxIR and of the harness once.
		log, err := git(wt, "log", "--format=%B")
		if err != nil {
			return "", nil, err
		}
		marker := boardTrailer(m)
		if strings.Contains(log, marker) {
			return "", nil, fmt.Errorf("the branch %s already has a board of %s", branch, marker)
		}
		tracked, err := git(wt, "ls-files", "-z")
		if err != nil {
			return "", nil, err
		}
		for _, f := range strings.Split(tracked, "\x00") {
			if f == "" {
				continue
			}
			if _, err := git(wt, "rm", "--quiet", "--", f); err != nil {
				return "", nil, err
			}
		}
	}
	paths := []string{board.ManifestName}
	for _, f := range m.Files {
		paths = append(paths, f.Path)
	}
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(p)))
		if err != nil {
			return "", nil, err
		}
		dst := filepath.Join(wt, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", nil, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return "", nil, err
		}
		if _, err := git(wt, "add", "--", p); err != nil {
			return "", nil, err
		}
	}
	msg := fmt.Sprintf("Publish the board of SyntaxIR %s\n\nThe capture of SyntaxIR %s measured with the harness %s, from %d files\nwhose digests manifest.json lists.\n\n%s\n",
		m.SyntaxIR.Commit[:12], m.SyntaxIR.Commit, m.Harness.Commit, len(m.Files), boardTrailer(m))
	commit := []string{"commit", "--quiet", "-m", msg}
	if sign {
		commit = append(commit, "-S")
	}
	if _, err := git(wt, commit...); err != nil {
		return "", nil, err
	}
	sha, err := git(wt, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	pin, err := board.Encode(board.Pin{Repository: board.PinRepository, Commit: sha, ManifestSHA256: board.Digest(manifest)})
	return sha, pin, err
}

// boardTrailer is the line of a board commit's message that names its capture's commits.
func boardTrailer(m *board.Manifest) string {
	return "Board-Capture: syntaxir " + m.SyntaxIR.Commit + " harness " + m.Harness.Commit
}

// checkAgainst checks a directory against its manifest: every listed file with its digest and size,
// and no other file.
func checkAgainst(dir string, m *board.Manifest) error {
	var listed []string
	for _, f := range m.Files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return err
		}
		if board.Digest(data) != f.SHA256 || int64(len(data)) != f.Bytes {
			return fmt.Errorf("%s differs from the manifest", f.Path)
		}
		listed = append(listed, f.Path)
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if rel != board.ManifestName && !slices.Contains(listed, rel) {
			return fmt.Errorf("%s is not in the manifest", rel)
		}
		return nil
	})
}
