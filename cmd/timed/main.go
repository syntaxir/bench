// Command timed measures a SyntaxIR checkout by the timed measurement method of SyntaxIR's
// docs/performance.md and saves the results in a capture directory, from which the performance
// board is built (go run ./cmd/board); the settings part saves its runs in results/settings/ of this
// repository, from which it writes SETTINGS.md, never edited by hand:
//
//	go run ./cmd/timed -main ../syntaxir -dir CAPTURE              # measure the checkout as it is
//	go run ./cmd/timed -main ../syntaxir -dir CAPTURE -base v0.3.0 # ... and compare it with a revision
//	go run ./cmd/timed -main https://github.com/syntaxir/syntaxir.git -head main -dir CAPTURE
//	go run ./cmd/timed -main ../syntaxir -parts settings  # time every setting against every profile
//	go run ./cmd/timed render                             # rewrite SETTINGS.md
//	go run ./cmd/timed stale -main ../syntaxir -since 2026-12-01
//	go run ./cmd/timed rejudge -dir CAPTURE -part hostile # judge a saved part's A/A again (rejudge.go)
//
// The checkout is used through its commands, go test of its bench package and its public packages
// only: the harness builds its sxir command, runs the benchmarks of its bench package, reads the
// workloads that the package exports (internal/workloads), and builds programs against its public
// packages. -main names a local checkout or a Git URL. Without -head a local checkout is measured as
// it is, uncommitted changes included (the headers say so); with -head, and always for a URL, the
// harness checks the revision out into a temporary worktree. -base checks out another revision the
// same way. The worktrees are removed when the run ends, fails or is interrupted.
//
// Every go command of a capture runs with the build flags that head declares (hack/goflags, through
// its hack/build-flags.sh), base's too. The header records the build settings of every timed binary,
// a build line per package or grammar with the arms that run it, and a part whose arms were built
// differently does not run (buildflags.go), unless -build-diff names that difference as what the
// comparison is about (the headers then carry a build-diff line).
//
// A capture saves its results in -dir, each file with a header that records the
// provenance of the run (the commits of the checkout and of this harness, toolchain, GOMAXPROCS,
// GOGC, GOMEMLIMIT, GOEXPERIMENT, the operating system, power and thermal state, benchtime, rounds,
// the build flags of the capture (goflags), the hashes and build settings of the binaries, the lock
// and window held, the load and the power before and after, and the power guard's verdict over the
// part, power-check):
//
//	results.txt          the Go benchmarks of package bench that the board shows: BenchmarkParse,
//	                     BenchmarkRecognize and BenchmarkDocumentEdit (go)
//	results-gen.txt      generation time (BenchmarkGeneration) and the run-time backend compile
//	                     (BenchmarkRuntimeBackendCompile) (gen)
//	results-ts.txt       parse, typed and recognition times of the generated TypeScript parsers under
//	                     Node (scripts/ts-parse.mjs, one fresh process per measurement) (ts)
//	results-matrix.txt   the language grammars of cmd/profilematrix: time, memory, retained heap, peak
//	                     RSS, GC share, sizes and compile time (matrix)
//	results-wedge.txt    the wedge benchmark: SyntaxIR's generated parsers and other Go parser
//	                     generators' on the same grammars (wedge)
//	results-size.txt     the sizes of the generated Go and TypeScript parsers, as the checkout's
//	                     go run ./bench/metrics collect -parts sizes reports them (size)
//	results-alloc.txt    the allocated bytes and allocations of every Go row of the board, untimed,
//	                     with the collector off, after a "part: go" or "part: wedge" line (alloc.go)
//	results-hostile.jsonl  the board's hostile part: the cancellation runs and the timed runs of the
//	                     rungs that a hostile sweep completed (-hostile-sweep), one JSON line each,
//	                     with an input line (CASE BYTES sha256:HEX) per input in the header (hostile)
//	results-scaling.jsonl  the board's scaling part: the timed runs, warm for -warm, of the rungs
//	                     that a scaling sweep completed (-scaling-sweep), with an input line per
//	                     input in the header (scaling)
//	settings/STAMP-PROFILE.txt  the settings part (settings.go): each flag of the checkout set
//	                     against the profile, timed by cmd/profilematrix against the profile's own
//	                     parsers; only the runs that some flag still takes its last timing from are
//	                     kept
//	results-compare.txt  the A/A analysis of the timed parts and, with -base, the A/B verdicts
//	*-rerun.txt          the rows that -bench (go, ts, wedge) or -grammars (matrix) select, instead of
//	                     the part's file: a rerun of noisy rows or a focused comparison, which leaves
//	                     the document as it is
//	journal-PART.jsonl   a part's journal while it runs (resume.go): its finished processes or runs,
//	                     from which a capture that stops resumes; removed once the part's file is saved
//
// -parts selects the parts (default all but settings, which -settings and -profiles narrow, and the
// board's hostile and scaling parts, which run with -continuation and their sweeps) and
// keeps the files of the others. The timed parts (go, gen, ts, matrix, wedge) run in interleaved,
// rotated rounds with an A/A control arm, the same code as head, and with -base a base arm built from
// that revision. The Go binary of every arm and round has a function order of its own (-randlayout of
// the linker, internal/probe/layout.go; the layouts line of the header), so that the rounds and the
// A/A spread hold the effect of the placement of the code. The rounds are -rounds (at least 20 for a landing
// claim), or with -continuation, for the board, the board's continuation rule: 6 to 20 rounds per
// unit, more while a row's interval is wide, its A/A ratio off or its interval overlaps a ranked
// neighbour's (board.PlaceRow), with the rule and the rounds each unit took in the header. A timed part whose geomean A/A ratio is more than 1.5% from 1
// is rejected: its results go to a .rejected.txt file instead, and the command fails, so that no
// board is built from the capture. The timed parts run only under the exclusive benchmark lock in a declared
// measurement window of the machine, on AC power with at least BENCHLOCK_MIN_CHARGE percent (default
// 50) of charge for the whole run (power.go), unless -force, whose parts are invalid and never
// released. A capture that stops is run again with the same arguments and resumes from its
// journals, keeping the parts it saved; -fresh measures every selected part over (resume.go).
//
// SETTINGS.md is rendered from results/settings/: each flag's last measurement window per profile.
// go run ./cmd/timed stale -main ../syntaxir -since DATE lists the adopted and opt-in flags of the
// checkout whose last window predates DATE, the start of the current milestone.
//
// The figures that SyntaxIR's documents quote are computed from a board version, and go run
// ./cmd/board pin writes them into a SyntaxIR checkout.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/internal/probe"
	"github.com/syntaxir/bench/stats"
)

// parts are the parts of a capture, in the order they run; timedParts are the ones that measure
// time.
// defaultParts are the parts that a capture runs unless -parts selects others: all but settings,
// which runs in the windows of a milestone review or of a proposed state change of a flag, and the
// board's fresh-process parts hostile and scaling, which time the rungs of a sweep.
var (
	parts        = []string{"go", "gen", "ts", "matrix", "wedge", "size", "alloc", "settings", "hostile", "scaling"}
	defaultParts = parts[:7]
	timedParts   = map[string]bool{"go": true, "gen": true, "ts": true, "matrix": true, "wedge": true, "settings": true, "hostile": true, "scaling": true}
)

// options are the flags of a capture.
type options struct {
	main, head, base string
	dir, parts, node string
	grammars         string
	settings         string
	profiles         string
	rounds           int
	roundsSet        bool // -rounds was given
	continuation     bool
	benchtime, bench string
	force            bool
	fresh            bool
	buildDiff        string // -build-diff
	// sweeps are the runs of the sweeps of the fresh-process parts, by part; warm is the scaling
	// part's warm time.
	sweeps map[string]string
	warm   time.Duration
}

func main() {
	var err error
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "render":
			err = renderCmd(os.Args[2:])
		case "stale":
			err = staleCmd(os.Args[2:], os.Stdout)
		case "rejudge":
			err = rejudgeCmd(os.Args[2:])
		default:
			err = captureCmd(os.Args[1:])
		}
	} else {
		err = captureCmd(nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "timed:", err)
		os.Exit(1)
	}
}

func captureCmd(args []string) error {
	var o options
	fl := flag.NewFlagSet("timed", flag.ExitOnError)
	fl.StringVar(&o.main, "main", "", "the SyntaxIR checkout to measure: a local directory or a Git URL (required)")
	fl.StringVar(&o.head, "head", "", "the revision to measure (default: a local checkout as it is; main for a URL)")
	fl.StringVar(&o.base, "base", "", "a revision to compare with: adds a base arm built from it, and the A/B verdicts")
	fl.StringVar(&o.dir, "dir", "", "directory of the results files (required but for the settings part, which saves in results/settings/ of this repository)")
	fl.StringVar(&o.parts, "parts", strings.Join(defaultParts, ","), "parts to capture, comma-separated: "+strings.Join(parts, ", "))
	fl.IntVar(&o.rounds, "rounds", 10, "interleaved rounds of every timed measurement (20 for a landing claim)")
	fl.StringVar(&o.benchtime, "benchtime", "1s", "the -benchtime of each Go benchmark and profilematrix run")
	fl.StringVar(&o.bench, "bench", ".", "the rows of the go, ts and wedge parts to run, as go test -bench selects them (TypeScript rows are TS/MODE/WORKLOAD); rerun noisy rows with it")
	fl.StringVar(&o.grammars, "grammars", "", "the rows of the matrix part, comma-separated (default: every row of the manifest)")
	fl.StringVar(&o.settings, "settings", "", "the flags of the settings part, comma-separated (default: every flag that reaches the generated Go parsers)")
	fl.StringVar(&o.profiles, "profiles", "", "the profiles of the settings part, comma-separated (default: every profile)")
	fl.StringVar(&o.buildDiff, "build-diff", "", "differences in how the arms are built that the comparison is about, comma-separated: go (the toolchain), pgo (the profile each arm is built with: -pgo, or the default.pgo of a main package); arms that differ so run, and the headers record it (default: arms built differently are refused)")
	fl.BoolVar(&o.force, "force", false, "measure without the exclusive lock, window and power guard; the headers mark the results as unlocked and invalid, and release refuses them")
	fl.BoolVar(&o.fresh, "fresh", false, "measure every selected part over instead of resuming the capture in -dir")
	fl.StringVar(&o.node, "node", "node", "the Node.js executable for the TypeScript measurements (24 or later)")
	o.sweeps = map[string]string{}
	hostileSweep := fl.String("hostile-sweep", "", "the runs of the hostile sweep (cmd/hostile -part sweep) whose rungs the hostile part times")
	scalingSweep := fl.String("scaling-sweep", "", "the runs of the scaling sweep (cmd/scaling -part sweep) whose rungs the scaling part times")
	fl.DurationVar(&o.warm, "warm", time.Second, "the scaling part's warm time: each run repeats its parse for this long after the first")
	fl.BoolVar(&o.continuation, "continuation", false, "run the go, gen, ts and wedge parts by the board's continuation rule, 6 to 20 rounds per unit, instead of a fixed -rounds")
	fl.Parse(args)
	o.sweeps["hostile"], o.sweeps["scaling"] = *hostileSweep, *scalingSweep
	warmSet := false
	fl.Visit(func(f *flag.Flag) {
		o.roundsSet = o.roundsSet || f.Name == "rounds"
		warmSet = warmSet || f.Name == "warm"
	})
	if warmSet && *scalingSweep == "" {
		return errors.New("-warm sets the warm time of the scaling part, which needs -scaling-sweep")
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q (subcommands: render, stale, rejudge)", fl.Args())
	}
	if _, err := parseBuildDiff(o.buildDiff, o.base); err != nil {
		return err
	}
	if o.main == "" {
		return errors.New("-main names the SyntaxIR checkout to measure")
	}
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	dir := o.dir
	if dir == "" {
		if o.parts != "settings" {
			return errors.New("-dir names the capture's directory; only the settings part saves in this repository")
		}
		dir = filepath.Join(harness, "results")
	}
	if err := capture(harness, dir, o); err != nil {
		return err
	}
	if o.dir != "" {
		return nil // results elsewhere leave SETTINGS.md as it is
	}
	return renderRepository(harness)
}

func renderCmd(args []string) error {
	fl := flag.NewFlagSet("render", flag.ExitOnError)
	fl.Parse(args)
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	return renderRepository(harness)
}

// renderRepository writes SETTINGS.md of the repository from its results/settings/.
func renderRepository(harness string) error {
	settings, err := renderSettings(filepath.Join(harness, "results"))
	if err != nil {
		return err
	}
	path := filepath.Join(harness, "SETTINGS.md")
	if err := os.WriteFile(path, settings, 0o644); err != nil {
		return err
	}
	fmt.Println("wrote", path)
	return nil
}

// rerun reports whether a part measures a subset of its rows (-bench for the go, ts and wedge parts,
// -grammars for the matrix part). Such a part is saved apart from the full results (results-rerun.txt,
// results-ts-rerun.txt, results-wedge-rerun.txt, results-matrix-rerun.txt): it is a rerun of the
// noisy rows of a capture, or a focused comparison, and no board is built from it.
func (o options) rerun(part string) bool {
	if !strings.Contains(","+o.parts+",", ","+part+",") {
		return false
	}
	switch part {
	case "go", "ts", "wedge":
		return o.bench != "."
	case "matrix":
		return o.grammars != ""
	}
	return false
}

// resultsName returns the name of a part's results file: name, or its -rerun form.
func (o options) resultsName(part, name string) string {
	if o.rerun(part) {
		return strings.TrimSuffix(name, ".txt") + "-rerun.txt"
	}
	return name
}

// errRejected marks a capture with a part whose A/A spread exceeds the limit.
var errRejected = errors.New("rejected")

// newTimedConfig returns the configuration of a capture of the checkouts in work, and sets the build
// flags of this process to those of head, for the builds of every arm.
func newTimedConfig(o options, harness string, checkouts arms, work, dir string) (*timedConfig, error) {
	buildDiff, err := parseBuildDiff(o.buildDiff, o.base)
	if err != nil {
		return nil, err
	}
	root := checkouts.head
	goflags, err := useBuildFlags(root)
	if err != nil {
		return nil, err
	}
	pgo, err := probe.FlagsProfile(root, nil)
	if err != nil {
		return nil, err
	}
	goVersion, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		return nil, err
	}
	return &timedConfig{harness: harness, root: root, baseRoot: checkouts.base, work: work, rounds: o.rounds,
		benchtime: o.benchtime, bench: o.bench, grammars: o.grammars, dir: dir, fresh: o.fresh,
		commitSHA: gitOutput(root, "rev-parse", "HEAD"), harnessSHA: gitOutput(harness, "rev-parse", "HEAD"),
		goVersion: strings.TrimSpace(string(goVersion)), goflags: goflags, pgo: pgo, buildDiff: buildDiff}, nil
}

// capture checks out the arms, runs the selected parts and saves their results in dir. A timed part
// whose A/A spread exceeds the limit is saved as a .rejected.txt file, and capture then returns an
// error.
func capture(harness, dir string, o options) error {
	selected := map[string]bool{}
	timed := false
	for _, p := range strings.Split(o.parts, ",") {
		p = strings.TrimSpace(p)
		if !strings.Contains(","+strings.Join(parts, ",")+",", ","+p+",") {
			return fmt.Errorf("-parts: unknown part %q (want %s)", p, strings.Join(parts, ", "))
		}
		selected[p] = true
		timed = timed || timedParts[p]
	}
	if o.rounds < 1 {
		return fmt.Errorf("-rounds must be positive")
	}
	if o.continuation && o.roundsSet {
		return fmt.Errorf("-continuation decides the rounds; -rounds goes without it")
	}
	for p := range freshParts {
		if selected[p] != (o.sweeps[p] != "") {
			return fmt.Errorf("the %s part goes with -%s-sweep, and -%s-sweep only with it", p, p, p)
		}
		if selected[p] && (!o.continuation || o.base != "") {
			return fmt.Errorf("the %s part is a board part: it runs with -continuation and without -base", p)
		}
	}
	if o.continuation && (selected["matrix"] || selected["settings"]) {
		return fmt.Errorf("-continuation applies to the go, gen, ts and wedge parts; the matrix and settings parts take a fixed -rounds")
	}
	if selected["settings"] && o.grammars != "" {
		return fmt.Errorf("-grammars selects rows of the matrix part; the settings part times every row")
	}
	if !selected["settings"] && (o.settings != "" || o.profiles != "") {
		return fmt.Errorf("-settings and -profiles select the variants of the settings part, which -parts does not select")
	}
	lock := ""
	var guard *powerGuard
	if timed {
		var err error
		if lock, err = timedLock(o.force); err != nil {
			return err
		}
		if guard, err = timedPower(o.force); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "sxir-timed-")
	if err != nil {
		return err
	}
	// The go command compares the directories of a go.work with the working directory after
	// resolving links (TMPDIR is under /var, a link, on macOS), so the work directory is named by
	// its resolved path.
	if work, err = filepath.EvalSymlinks(work); err != nil {
		return err
	}
	cleanups := newCleanups()
	defer cleanups.run()
	cleanups.add(func() { os.RemoveAll(work) })
	checkouts, err := checkoutArms(o, work, timed, cleanups)
	if err != nil {
		return err
	}
	root := checkouts.head
	commit := describeCommit(root)
	c, err := newTimedConfig(o, harness, checkouts, work, dir)
	if err != nil {
		return err
	}
	c.lock = lock
	goflags, buildDiff := c.goflags, c.buildDiff
	if timed && !o.force {
		// A capture that loses its lock or its window, or whose power goes bad, stops before its
		// next round, and resumes in another window from its journals.
		c.check = func() error {
			if _, err := timedLock(false); err != nil {
				return err
			}
			if why := readPower().refusal(guard.floor); why != "" {
				return fmt.Errorf("the machine is %s: a timed capture needs AC power and at least %d%% charge", why, guard.floor)
			}
			return checkPins(c, commit)
		}
	}
	if o.continuation {
		rule := stats.BoardContinuation
		c.rule = &rule
	}
	if checkouts.base != "" {
		c.baseRev = o.base + " (" + gitOutput(checkouts.base, "rev-parse", "--short", "HEAD") + ")"
	}
	source := checkouts.source
	harnessCommit := describeCommit(harness)
	commitSHA, harnessSHA := c.commitSHA, c.harnessSHA
	var compare bytes.Buffer
	rejected := false
	// save writes a part's results file whole, with the manifest of its capture, and removes the
	// part's journal, whose atoms the file now holds.
	save := func(name, part, manifest string, prov *provenance, body []byte, a *analysis) error {
		if err := journalWindows(c.journalPath(part), prov); err != nil {
			return err
		}
		prov.extra = append(prov.extra, manifestKey+": "+manifest)
		if a != nil {
			prov.extra = append(prov.extra, a.summary()...)
			rejected = rejected || a.rejected
			if a.rejected {
				ext := filepath.Ext(name)
				name = strings.TrimSuffix(name, ext) + ".rejected" + ext
				fmt.Fprintf(os.Stderr, "%s: the A/A spread exceeds ±%.1f%%: the results are rejected\n", name, aaLimit*100)
			}
		}
		data := append(prov.header(), body...)
		fmt.Fprintln(os.Stderr, "saving", filepath.Join(dir, name))
		if err := journal.WriteFile(filepath.Join(dir, name), data); err != nil {
			return err
		}
		if err := os.Remove(c.journalPath(part)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	// keep reads a part's results file that this capture saved, if any, into the comparison.
	keep := func(name, manifest, title string, analyzeData func([]byte) (*analysis, error)) (bool, error) {
		data, ok := c.kept(name, manifest)
		if !ok {
			return false, nil
		}
		a, err := analyzeData(data)
		if err != nil {
			return true, fmt.Errorf("%s: %w", name, err)
		}
		a.write(&compare, title, "ns")
		rejected = rejected || a.rejected
		return true, nil
	}
	timedData := func(data []byte) (*analysis, error) { return analyze(armSamples(data, "ns/op")) }
	newProv := func() *provenance {
		p := newProvenance(commit, lock, o.rounds, o.benchtime, c.arms(), c.baseRev)
		p.source, p.harness, p.guard = source, harnessCommit, guard
		p.commitSHA, p.harnessSHA = commitSHA, harnessSHA
		p.goflags, p.buildDiff = goflags, buildDiff
		return p
	}
	goPart := func(part, name, title string, suites []goSuite, cfg *timedConfig) error {
		manifest, err := cfg.suiteManifest(part, cfg.arms(), suites)
		if err != nil {
			return err
		}
		if ok, err := keep(name, manifest, title, timedData); ok || err != nil {
			return err
		}
		prov := newProv()
		if part == "go" {
			// The inputs of the rows of BenchmarkParse and the benchmarks that share its table.
			m, err := cfg.manifest()
			if err != nil {
				return err
			}
			var names, rels []string
			for _, w := range m.Go {
				names, rels = append(names, w.Name), append(rels, w.Input)
			}
			if err := prov.recordInputs(m, names, rels); err != nil {
				return err
			}
			// The documents of BenchmarkDocumentEdit, as input lines named document/NAME.
			names, rels = nil, nil
			for _, d := range m.Documents {
				names, rels = append(names, "document/"+d.Name), append(rels, d.Input)
			}
			if err := prov.recordInputs(m, names, rels); err != nil {
				return err
			}
			if m.DocumentLines > 0 {
				prov.extra = append(prov.extra, fmt.Sprintf("document-lines: %d", m.DocumentLines))
			}
		}
		if part == "wedge" {
			if err := recordWedgeInputs(cfg, prov); err != nil {
				return err
			}
		}
		body, hashes, err := runGoSuites(cfg, part, manifest, suites, prov)
		if err != nil {
			return err
		}
		prov.measured()
		for arm, h := range hashes {
			prov.binaries[arm] = h
		}
		a, err := analyze(armSamples(body, "ns/op"))
		if err != nil {
			return err
		}
		a.write(&compare, title, "ns/op")
		dists, units, err := analyzeDistributions(body)
		if err != nil {
			return err
		}
		for i, d := range dists {
			d.write(&compare, title+", "+units[i], units[i])
		}
		return save(name, part, manifest, prov, body, a)
	}
	if selected["go"] {
		name := o.resultsName("go", "results.txt")
		if err := goPart("go", name, "Go benchmarks ("+name+")", goSuites, c); err != nil {
			return err
		}
	}
	if selected["gen"] {
		g := *c
		g.bench = "."
		if err := goPart("gen", "results-gen.txt", "Generation and run-time compile (results-gen.txt)", genSuites, &g); err != nil {
			return err
		}
	}
	if selected["ts"] {
		name := o.resultsName("ts", "results-ts.txt")
		version, err := execOut(root, nil, o.node, "--version")
		if err != nil {
			return err
		}
		manifest := c.captureManifest("ts", "node="+strings.TrimSpace(version))
		ok, err := keep(name, manifest, "TypeScript ("+name+")", timedData)
		if err != nil {
			return err
		}
		if !ok {
			prov := newProv()
			body, err := captureTS(c, prov, o.node, manifest)
			if err != nil {
				return err
			}
			prov.measured()
			a, err := analyze(armSamples(body, "ns/op"))
			if err != nil {
				return err
			}
			a.write(&compare, "TypeScript ("+name+")", "ns/op")
			if err := save(name, "ts", manifest, prov, body, a); err != nil {
				return err
			}
		}
	}
	if selected["matrix"] {
		prov := newProv()
		prov.arms = []string{armHead, armControl} // profilematrix compares generation options, not revisions
		prov.baseRev = ""
		body, err := captureMatrix(c, prov)
		if err != nil {
			return err
		}
		prov.measured()
		a, err := analyze(matrixSamples(body))
		if err != nil {
			return err
		}
		name := o.resultsName("matrix", "results-matrix.txt")
		a.write(&compare, "Language grammars ("+name+")", "ns/pass")
		if err := save(name, "matrix", c.captureManifest("matrix"), prov, body, a); err != nil {
			return err
		}
	}
	if selected["wedge"] {
		for _, arm := range c.arms() {
			if arm != armControl {
				if err := prepareWedge(c, arm); err != nil {
					return err
				}
			}
		}
		name := o.resultsName("wedge", "results-wedge.txt")
		if err := goPart("wedge", name, "Wedge ("+name+")", wedgeSuites, c); err != nil {
			return err
		}
	}
	for _, p := range []string{"hostile", "scaling"} {
		if !selected[p] {
			continue
		}
		sweep, err := os.ReadFile(o.sweeps[p])
		if err != nil {
			return err
		}
		manifest, err := c.freshManifest(p, o.warm, sweep)
		if err != nil {
			return err
		}
		title := "Fresh-process runs, " + p + " (" + freshParts[p] + ")"
		ok, err := keep(freshParts[p], manifest, title, func(data []byte) (*analysis, error) {
			runs, err := freshproc.ReadRuns(data)
			if err != nil {
				return nil, err
			}
			a, _, err := analyzeFresh(runs)
			return a, err
		})
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		prov := newProv()
		prov.rounds = 0 // the continuation rule's rounds-taken line replaces it
		body, a, err := captureFresh(c, prov, p, o.sweeps[p], o.node, manifest, o.warm)
		if err != nil {
			return err
		}
		prov.measured()
		a.write(&compare, title, "ns")
		if err := save(freshParts[p], p, manifest, prov, body, a); err != nil {
			return err
		}
	}
	if selected["settings"] {
		m, err := c.manifest()
		if err != nil {
			return err
		}
		profiles, byProfile, err := selectSettings(m, o.settings, o.profiles)
		if err != nil {
			return err
		}
		for _, p := range profiles {
			prov := newProv()
			prov.arms = []string{armHead, armControl}
			prov.baseRev = ""
			prov.extra = append(prov.extra, "profile: "+p)
			for _, v := range byProfile[p] {
				prov.extra = append(prov.extra, fmt.Sprintf("setting: %s %d %s", v.Flag, v.Value, v.State))
			}
			body, err := captureSettings(c, m, p, byProfile[p], prov)
			if err != nil {
				return err
			}
			prov.measured()
			a, err := analyze(matrixSamples(body))
			if err != nil {
				return err
			}
			prov.extra = append(prov.extra, a.summary()...)
			rejected = rejected || a.rejected
			invalid := strings.HasPrefix(prov.lock, "unlocked") || prov.powerCheck != "ok"
			name := settingsFileName(time.Now(), p, a.rejected, invalid)
			a.write(&compare, "Settings, profile "+p+" ("+name+")", "ns/pass")
			if err := os.MkdirAll(filepath.Join(dir, settingsDir), 0o755); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "saving", filepath.Join(dir, name))
			if err := os.WriteFile(filepath.Join(dir, name), append(prov.header(), body...), 0o644); err != nil {
				return err
			}
		}
		if err := pruneSettingsRuns(dir); err != nil {
			return err
		}
	}
	var allocManifest string
	if selected["alloc"] {
		// The board's Go rows of the go and wedge parts, untimed, with the collector off.
		if !selected["wedge"] {
			if err := layoutWedge(c, armHead); err != nil {
				return err
			}
		}
		allocManifest, err = c.suiteManifest("alloc", []string{armHead}, append(slices.Clone(goSuites), wedgeSuites...))
		if err != nil {
			return err
		}
	}
	if _, ok := c.kept("results-alloc.txt", allocManifest); selected["alloc"] && !ok {
		if !selected["wedge"] {
			if err := generateWedge(c, armHead); err != nil {
				return err
			}
		}
		prov := newProv()
		prov.arms, prov.baseRev, prov.rounds = []string{armHead}, "", 0
		// The alloc part is untimed: its journal notes no window, and it needs neither the lock nor
		// the power, but its counts depend on the build, so the pins are checked before every row.
		aj, atoms, err := (&timedConfig{dir: c.dir, fresh: c.fresh}).openJournal("alloc", allocManifest)
		if err != nil {
			return err
		}
		defer aj.Close()
		alog := newAllocLog(aj, atoms, func() error { return checkPins(c, commit) })
		var body []byte
		for _, p := range []struct {
			part   string
			suites []goSuite
		}{{"go", goSuites}, {"wedge", wedgeSuites}} {
			data, err := captureAllocs(c, p.part, p.suites, alog, prov)
			if err != nil {
				return err
			}
			body = append(append(body, "part: "+p.part+"\n"...), data...)
		}
		prov.measured()
		prov.extra = append(prov.extra, allocMethod)
		if err := save("results-alloc.txt", "alloc", allocManifest, prov, body, nil); err != nil {
			return err
		}
	}
	if selected["size"] {
		data, err := captureSizes(root, work)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "results-size.txt")
		if data == nil {
			fmt.Fprintf(os.Stderr, "sizes: not available at %s: it has no %s\n", commit, metricsCommand)
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	if compare.Len() > 0 {
		name := "results-compare.txt"
		if rejected {
			name = "results-compare.rejected.txt"
		}
		os.Stdout.Write(compare.Bytes())
		if err := os.WriteFile(filepath.Join(dir, name), compare.Bytes(), 0o644); err != nil {
			return err
		}
	}
	if rejected {
		return fmt.Errorf("%w: a part's A/A spread exceeds ±%.1f%% (see results-compare.rejected.txt); "+
			"rerun in a quieter window, or rerun the noisy rows with -bench or -grammars", errRejected, aaLimit*100)
	}
	return nil
}

// genSuites are the benchmarks of the generator and of the run-time compile of a grammar, which the
// gen part measures; goSuites are the benchmarks of package bench whose rows the board shows, which
// the go part measures: the parse and recognition contests (BenchmarkParse, BenchmarkRecognize) and
// the edit latency (BenchmarkDocumentEdit). The board's short-input and first-parse latencies come
// from the smallest rung of the scaling part.
var (
	genSuites = []goSuite{{pkg: "./bench", pattern: "^(BenchmarkGeneration|BenchmarkRuntimeBackendCompile)$"}}
	goSuites  = []goSuite{{pkg: "./bench", pattern: "^(BenchmarkParse|BenchmarkRecognize|BenchmarkDocumentEdit)$"}}
)

// checkPins fails when a checkout of the capture moved: head's or the harness's commit, or the
// state of head's tracked files (commit, as describeCommit named it when the capture began). A
// capture measures one state of the code; a moved checkout would mix two.
func checkPins(c *timedConfig, commit string) error {
	if got := gitOutput(c.root, "rev-parse", "HEAD"); got != c.commitSHA {
		return fmt.Errorf("the checkout moved from %s to %s during the capture", c.commitSHA, got)
	}
	if got := describeCommit(c.root); got != commit {
		return fmt.Errorf("the checkout is %s, the capture began at %s", got, commit)
	}
	if got := gitOutput(c.harness, "rev-parse", "HEAD"); got != c.harnessSHA {
		return fmt.Errorf("the harness moved from %s to %s during the capture", c.harnessSHA, got)
	}
	return nil
}

// harnessRoot returns the root of this repository (the directory of its go.mod).
func harnessRoot() (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/syntaxir/bench").Output()
	if err != nil {
		return "", fmt.Errorf("finding the repository (run inside it): %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// describeCommit names the commit of a checkout for the headers of the results, with a note if
// tracked files have uncommitted changes. It is determined once, before a capture writes any result
// file, so that all the files of one capture name the same state.
func describeCommit(root string) string {
	commit := gitOutput(root, "rev-parse", "--short", "HEAD")
	if gitOutput(root, "status", "--porcelain", "--untracked-files=no") != "" {
		commit += " (with uncommitted changes)"
	}
	return commit
}

func gitOutput(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// loadAverage returns the 1, 5 and 15 minute load averages before the run, if the system tells.
func loadAverage() string {
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(data))
		if len(f) >= 3 {
			return strings.Join(f[:3], " ")
		}
	}
	if out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output(); err == nil {
		return strings.Trim(strings.TrimSpace(string(out)), "{ }")
	}
	return ""
}
