package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/internal/probe"
	"github.com/syntaxir/bench/internal/workloads"
	"github.com/syntaxir/bench/stats"
)

// The timed captures run every measurement in arms: head (the checkout of SyntaxIR), control (the same
// code: its differences from head are the noise of the measurement, the A/A spread) and, with
// -base, base (the same measurement built from another revision). Every Go binary of an arm is linked
// once per round with a function order of its own, so that the noise holds the placement of the code. Each round runs every unit (a
// top-level benchmark, a TypeScript workload and entry point) once in every arm, each run a fresh
// process, with the order of the arms rotated by round and unit, so that drift of the machine falls
// on every arm alike. The results record the arm and the round of each run as configuration lines
// ("arm: control", "round: 3"), in the format of go test -bench (benchfmt), so benchstat -col arm
// reads them as they are.

// Arm names.
const (
	armHead    = "head"
	armControl = "control"
	armBase    = "base"
)

// aaLimit is the largest A/A spread that a run may show: a capture whose geomean of the control's
// medians over head's is further than this from 1 is rejected, and a row whose own A/A ratio is
// further is noisy and cannot be cited.
const aaLimit = 0.015

// timedConfig is what a timed capture runs.
type timedConfig struct {
	harness  string // the root of this repository
	root     string // the checkout of SyntaxIR measured as head
	baseRoot string // a checkout of the base revision; empty without -base
	baseRev  string
	work     string
	rounds   int
	// rule, when set, replaces the fixed rounds of the go, gen, ts and wedge parts by the
	// continuation rule.
	rule      *stats.Continuation
	benchtime string
	bench     string // the -bench pattern
	grammars  string // the -grammars of the matrix part, comma-separated

	// dir is the capture's directory, which holds the journals of its parts; fresh measures every
	// part over instead of resuming it (resume.go).
	dir     string
	fresh   bool
	goflags string // the build flags of every arm (useBuildFlags)
	pgo     string // the profile that the build flags name (probe.FlagsProfile)
	// buildDiff are the differences in how the arms are built that the capture is about (-build-diff).
	buildDiff []string
	// commitSHA, harnessSHA and goVersion pin a capture's manifest; lock is the lock and window
	// held, "" for an untimed capture.
	commitSHA, harnessSHA, goVersion, lock string
	// check, when set, is called before every round of a timed part, and its error stops the
	// capture: the lock or the window lost, or bad power.
	check func() error

	sxirBins  map[string]string   // the sxir command built for an arm, by arm
	workloads *workloads.Manifest // head's workload manifest, once exported
}

// sxir returns the sxir command of an arm's checkout, built once.
func (c *timedConfig) sxir(arm string) (string, error) {
	if b, ok := c.sxirBins[arm]; ok {
		return b, nil
	}
	dir := filepath.Join(c.work, "sxir-"+arm)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	b, err := probe.BuildSXIR(c.srcRoot(arm), dir)
	if err != nil {
		return "", fmt.Errorf("building sxir for %s: %w", arm, err)
	}
	if c.sxirBins == nil {
		c.sxirBins = map[string]string{}
	}
	c.sxirBins[arm] = b
	return b, nil
}

// manifest returns head's workload manifest, exported once into the work directory.
func (c *timedConfig) manifest() (*workloads.Manifest, error) {
	if c.workloads != nil {
		return c.workloads, nil
	}
	m, err := workloads.Export(c.root, filepath.Join(c.work, "workloads"))
	if err != nil {
		return nil, err
	}
	c.workloads = m
	return m, nil
}

// arms returns the arms of the capture in their unrotated order.
func (c *timedConfig) arms() []string {
	if c.baseRoot != "" {
		return []string{armHead, armControl, armBase}
	}
	return []string{armHead, armControl}
}

// srcRoot returns the checkout that an arm's binaries are built from and run in.
func (c *timedConfig) srcRoot(arm string) string {
	if arm == armBase {
		return c.baseRoot
	}
	return c.root
}

// rotated returns the arms starting at index i modulo their number.
func rotated(arms []string, i int) []string {
	k := i % len(arms)
	return append(slices.Clone(arms[k:]), arms[:k]...)
}

// goSuite is a set of Go benchmarks: a package, the pattern of its benchmarks and the pattern of
// the top-level benchmarks to leave out (empty for none).
type goSuite struct {
	pkg, pattern, exclude string
	// wedge marks the package of the wedge module of this repository, which is built against the
	// checkout of each arm (see prepareWedge); pkg is then ".".
	wedge bool
}

// dir returns the directory of a suite's package for an arm; the control arm runs in head's.
func (c *timedConfig) suiteDir(arm string, s goSuite) string {
	if s.wedge {
		if arm == armControl {
			arm = armHead
		}
		return filepath.Join(c.work, "wedge", arm)
	}
	return filepath.Join(c.srcRoot(arm), filepath.FromSlash(s.pkg))
}

// suiteEnv returns the environment that builds a suite's package for an arm.
func (c *timedConfig) suiteEnv(arm string, s goSuite) []string {
	if s.wedge {
		return []string{"GOWORK=" + filepath.Join(c.suiteDir(arm, s), "go.work")}
	}
	return nil
}

// layoutLine returns the header line that states the function orders of the timed binaries of arms.
func layoutLine(arms []string) string {
	return fmt.Sprintf("layouts: a function order per arm and round, -randlayout=(round-1)*%d+K with K from 1 in the order %s",
		len(arms), strings.Join(arms, ", "))
}

// profiles returns the profile that the test binary of each package of suites is built with, by arm.
func (c *timedConfig) profiles(suites []goSuite) func(arm, pkg string) (string, error) {
	return func(arm, pkg string) (string, error) {
		i := slices.IndexFunc(suites, func(s goSuite) bool { return s.pkg == pkg })
		return probe.PGOProfile(c.suiteDir(arm, suites[i]), c.suiteEnv(arm, suites[i]), ".")
	}
}

// suiteManifest returns the manifest of a part that times the test binaries of suites in arms: the
// capture's manifest and the profile that each binary is built with, which a default.pgo of a
// working tree can change between a capture and its resume.
func (c *timedConfig) suiteManifest(part string, arms []string, suites []goSuite) (string, error) {
	var profiles []string
	for _, arm := range arms {
		for _, s := range suites {
			pgo, err := probe.PGOProfile(c.suiteDir(arm, s), c.suiteEnv(arm, s), ".")
			if err != nil {
				return "", fmt.Errorf("the profile of the %s binary of %s: %w", arm, s.importPath(), err)
			}
			profiles = append(profiles, arm+":"+s.importPath()+"="+pgo)
		}
	}
	return c.captureManifest(part, "profiles="+strings.Join(profiles, ",")), nil
}

// importPath returns the import path of a suite's package, as go test prints it.
func (s goSuite) importPath() string {
	if s.wedge {
		return wedgeModule
	}
	return "syntaxir.dev/sxir/" + strings.TrimPrefix(strings.TrimPrefix(s.pkg, "./"), "/")
}

// goUnit is a top-level benchmark of a suite, with the pattern of its sub-benchmarks to run.
type goUnit struct {
	suite   goSuite
	name    string
	pattern string // the -test.bench pattern of the run
}

// testBins are the test binaries of the arms, by arm and package: one per round, each with a function
// order of its own (probe.LayoutSeed), or a single one in the linker's order.
type testBins map[string]map[string][]string

// of returns the binary that an arm runs for a package in a round, counted from 1.
func (b testBins) of(arm, pkg string, round int) string {
	bins := b[arm][pkg]
	return bins[(round-1)%len(bins)]
}

// hash returns the hashes of an arm's binaries: for each package the hash of its only binary, or of
// the hashes of its binaries in the order of the rounds.
func (b testBins) hash(arm string) (string, error) {
	var out []string
	for _, pkg := range slices.Sorted(maps.Keys(b[arm])) {
		var hs []string
		for _, bin := range b[arm][pkg] {
			h, err := fileHash(bin)
			if err != nil {
				return "", err
			}
			hs = append(hs, h)
		}
		h := hs[0]
		if len(hs) > 1 {
			h = bytesHash([]byte(strings.Join(hs, "\n")))
		}
		out = append(out, pkg+"="+h)
	}
	return strings.Join(out, " "), nil
}

// testBinaries builds the test binaries of every suite's package for arms, head's and control's from
// head's checkout and base's from its own: one per round for a timed part, so that the rounds of an
// arm, and the control against head, hold the effect of where the linker puts the functions; with no
// rounds, one in the linker's own order, for a part that times nothing.
func testBinaries(c *timedConfig, arms []string, suites []goSuite, rounds int) (testBins, error) {
	bins := testBins{}
	for a, arm := range arms {
		bins[arm] = map[string][]string{}
		dir := filepath.Join(c.work, "bin", arm)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		for _, s := range suites {
			if _, ok := bins[arm][s.pkg]; ok {
				continue
			}
			fmt.Fprintf(os.Stderr, "building %s for %s\n", s.importPath(), arm)
			name := strings.NewReplacer("/", "_", ".", "_").Replace(s.importPath())
			for round := min(1, rounds); round <= rounds; round++ {
				out := filepath.Join(dir, fmt.Sprintf("%s-%d.test", name, round))
				args := []string{"test", "-c", "-o", out}
				if round > 0 {
					layout, err := probe.LayoutArg(c.goflags, probe.LayoutSeed(a, len(arms), round))
					if err != nil {
						return nil, err
					}
					args = append(args, layout)
				}
				if _, err := execOut(c.suiteDir(arm, s), c.suiteEnv(arm, s), "go", append(args, ".")...); err != nil {
					return nil, fmt.Errorf("building the %s test binary of %s: %w", arm, s.pkg, err)
				}
				bins[arm][s.pkg] = append(bins[arm][s.pkg], out)
			}
		}
	}
	return bins, nil
}

// splitPattern splits a -bench pattern at the slashes that are outside brackets and parentheses, as
// go test does: each part matches one level of the benchmark names.
func splitPattern(p string) []string {
	var parts []string
	depth, cs, start := 0, false, 0
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '[':
			cs = true
		case ']':
			cs = false
		case '(':
			if !cs {
				depth++
			}
		case ')':
			if !cs {
				depth--
			}
		case '\\':
			i++
		case '/':
			if depth == 0 && !cs {
				parts = append(parts, p[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, p[start:])
}

// goUnits lists the top-level benchmarks of the suites that the -bench pattern selects, from head's
// binaries. A unit runs the benchmark alone, with the rest of the pattern for its sub-benchmarks.
func goUnits(c *timedConfig, suites []goSuite, bins testBins) ([]goUnit, error) {
	parts := splitPattern(c.bench)
	top, err := regexp.Compile(parts[0])
	if err != nil {
		return nil, fmt.Errorf("-bench: %w", err)
	}
	rest := ""
	if len(parts) > 1 {
		rest = "/" + strings.Join(parts[1:], "/")
	}
	var units []goUnit
	for _, s := range suites {
		var exclude *regexp.Regexp
		if s.exclude != "" {
			exclude = regexp.MustCompile(s.exclude)
		}
		out, err := execOut(c.suiteDir(armHead, s), nil, bins.of(armHead, s.pkg, 1), "-test.list", s.pattern)
		if err != nil {
			return nil, fmt.Errorf("listing the benchmarks of %s: %w", s.importPath(), err)
		}
		for _, name := range strings.Fields(out) {
			if !strings.HasPrefix(name, "Benchmark") || !top.MatchString(name) || exclude != nil && exclude.MatchString(name) {
				continue
			}
			units = append(units, goUnit{suite: s, name: name, pattern: "^" + regexp.QuoteMeta(name) + "$" + rest})
		}
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("-bench %q selects no benchmark", c.bench)
	}
	return units, nil
}

// runGoSuites runs the units of the suites in every arm for the rounds of c, recording the rounds in
// prov when the continuation rule decides them, and returns the results
// in benchfmt: the configuration of go test (goos, goarch, cpu) once, then each run's results after
// its pkg, arm and round. It also returns the SHA-256 of each arm's binaries.
func runGoSuites(c *timedConfig, part, manifest string, suites []goSuite, prov *provenance) (body []byte, hashes map[string]string, err error) {
	rounds := c.rounds
	if c.rule != nil {
		rounds = c.rule.MaxRounds
	}
	bins, err := testBinaries(c, c.arms(), suites, rounds)
	if err != nil {
		return nil, nil, err
	}
	hashes = map[string]string{}
	for arm := range bins {
		if hashes[arm], err = bins.hash(arm); err != nil {
			return nil, nil, err
		}
	}
	prov.extra = append(prov.extra, layoutLine(c.arms()))
	built, err := armBuildSettings(c.arms(), bins, c.profiles(suites), c.buildDiff)
	if err != nil {
		return nil, nil, err
	}
	prov.extra = append(prov.extra, built...)
	units, err := goUnits(c, suites, bins)
	if err != nil {
		return nil, nil, err
	}
	var b bytes.Buffer
	configured := false
	names := make([]string, len(units))
	for i, u := range units {
		names[i] = u.suite.importPath() + " " + u.name
	}
	rs := newRounds(c, part, names)
	if rs.continuation() {
		// The rule decides the rounds of each row, so the rows are listed first, by a run of each
		// unit's benchmarks once in head; it is not recorded.
		for i, u := range units {
			lines, err := runBench(bins.of(armHead, u.suite.pkg, 1), c.suiteDir(armHead, u.suite), u.pattern, "1x", nil)
			if err != nil {
				return nil, nil, fmt.Errorf("listing the rows of %s: %w", u.name, err)
			}
			var rows []string
			for _, l := range lines {
				rows = append(rows, procsSuffix.ReplaceAllString(strings.Fields(l)[0], ""))
			}
			if err := rs.setRows(i, rows); err != nil {
				return nil, nil, err
			}
		}
	}
	if err := rs.plan(); err != nil {
		return nil, nil, err
	}
	j, atoms, err := c.openJournal(part, manifest)
	if err != nil {
		return nil, nil, err
	}
	defer j.Close()
	ps, err := newProcs(j, atoms, rs.continuation(), c.check)
	if err != nil {
		return nil, nil, err
	}
	for round := 1; ; round++ {
		for i, u := range units {
			for _, arm := range rotated(c.arms(), round+i) {
				if !rs.runs(i, arm) {
					continue
				}
				// Without the rule a unit runs whole; under it, only its rows that take this
				// round in the arm, by batch, each of which may need more than one pattern.
				patterns := []string{u.pattern}
				if batches := rs.batches(i, arm); batches != nil {
					patterns = nil
					for _, rows := range batches {
						patterns = append(patterns, coverPatterns(rows)...)
					}
				}
				for _, pattern := range patterns {
					rec, err := ps.run(fmt.Sprintf("%d %s %s %s", round, names[i], arm, pattern), func() ([]string, []string, error) {
						fmt.Fprintf(os.Stderr, "round %d/%d %s %s\n", round, rs.max(), arm, pattern)
						var config []string
						lines, err := runBench(bins.of(arm, u.suite.pkg, round), c.suiteDir(arm, u.suite), pattern, c.benchtime,
							func(l string) { config = append(config, l) })
						if err == nil && len(lines) == 0 && arm != armBase {
							err = fmt.Errorf("no results of %s", pattern)
						}
						return lines, config, err
					})
					if err != nil {
						return nil, nil, fmt.Errorf("%s in %s, round %d: %w", u.name, arm, round, err)
					}
					if rec.Failed != "" {
						if err := rs.fail(i, arm, pattern, rec.Failed); err != nil {
							return nil, nil, err
						}
						continue
					}
					if !configured {
						for _, l := range rec.Config {
							fmt.Fprintln(&b, l)
						}
						configured = len(rec.Config) > 0
					}
					lines := rec.Lines
					if len(lines) == 0 && arm == armBase {
						// The unit is newer than base: its rows are head's and control's alone, and the
						// analysis marks them as not in base.
						continue
					}
					fmt.Fprintf(&b, "pkg: %s\narm: %s\nround: %d\n", u.suite.importPath(), arm, round)
					for _, l := range lines {
						fmt.Fprintln(&b, l)
					}
					if err := rs.record(i, arm, lines); err != nil {
						return nil, nil, err
					}
				}
			}
		}
		more, err := rs.endRound()
		if err != nil {
			return nil, nil, err
		}
		if !more {
			break
		}
	}
	rs.annotate(prov)
	return b.Bytes(), hashes, nil
}

// runBench runs the benchmarks of a test binary that the pattern selects, once each for benchtime,
// in dir, and returns their result lines. config, when set, gets the lines of go test's
// configuration (goos, goarch, cpu).
func runBench(bin, dir, pattern, benchtime string, config func(string)) ([]string, error) {
	cmd := exec.Command(bin, "-test.run", "^$", "-test.bench", pattern,
		"-test.benchmem", "-test.count", "1", "-test.benchtime", benchtime, "-test.timeout", "0")
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out.String())
	}
	var lines []string
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "Benchmark"):
			lines = append(lines, l)
		case config != nil && (strings.HasPrefix(l, "goos: ") || strings.HasPrefix(l, "goarch: ") || strings.HasPrefix(l, "cpu: ")):
			config(l)
		}
	}
	return lines, sc.Err()
}

// matchLevels reports whether a -bench pattern selects a row name, level by level as go test does:
// each part of the pattern matches the level of the name at its place, and the name may be deeper.
func matchLevels(pattern, name string) (bool, error) {
	levels := strings.Split(name, "/")
	for i, part := range splitPattern(pattern) {
		if i >= len(levels) {
			break
		}
		re, err := regexp.Compile(part)
		if err != nil {
			return false, fmt.Errorf("-bench: %w", err)
		}
		if !re.MatchString(levels[i]) {
			return false, nil
		}
	}
	return true, nil
}

// armSamples reads the runs of results in benchfmt by arm: the values of one unit (ns/op by default)
// by benchmark name, in the order of the file. A file without arm lines is all head.
func armSamples(data []byte, unit string) (samples map[string]map[string][]float64, order []string) {
	samples = map[string]map[string][]float64{}
	seen := map[string]bool{}
	arm := armHead
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "arm: "); ok {
			arm = strings.TrimSpace(v)
			continue
		}
		if !strings.HasPrefix(line, "Benchmark") {
			continue
		}
		f := strings.Fields(line)
		name := savedLabel(procsSuffix.ReplaceAllString(strings.TrimPrefix(f[0], "Benchmark"), ""))
		for i := 2; i+1 < len(f); i += 2 {
			if f[i+1] != unit {
				continue
			}
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				continue
			}
			if samples[arm] == nil {
				samples[arm] = map[string][]float64{}
			}
			samples[arm][name] = append(samples[arm][name], v)
			if !seen[name] {
				seen[name] = true
				order = append(order, name)
			}
		}
	}
	return samples, order
}

// verdict names what a row lets a reader claim.
type verdict string

const (
	verdictNoisy     verdict = "noisy: no claim"          // the row's own A/A spread exceeds aaLimit
	verdictFew       verdict = "too few rounds: no claim" // no interval at the confidence level
	verdictSame      verdict = "no difference"            // the interval of the ratio holds 1
	verdictInSpread  verdict = "within A/A spread"        // the effect is not larger than the row's A/A spread
	verdictNotInBase verdict = "not in base: no claim"    // base has no such benchmark: head and control only
	verdictNoControl verdict = "no A/A control: no claim" // the row did not run the control arm
)

// row is the analysis of one benchmark of a timed capture.
type row struct {
	name            string
	head, lo, hi    float64 // head's median and its interval
	headCI          bool
	hasAA           bool    // the row ran the control arm, which a continuation rule may leave out
	aa              float64 // stats.Median(control) / stats.Median(head)
	noisy           bool
	hasBase         bool
	ratio, rLo, rHi float64 // stats.Median(head) / stats.Median(base) and its interval
	ratioCI         bool
	p               float64 // Mann-Whitney p-value of head against base
	verdict         verdict
	// alone is set for a row judged by its own A/A ratio only, outside the part's geomean: a
	// cancellation latency, whose sub-millisecond times say how the parse returns, not how fast it
	// parses.
	alone bool
}

// analysis is the A/A judgment of a timed capture and, with a base, the A/B rows.
type analysis struct {
	rows     []row
	geomean  float64 // geomean of the A/A ratios of the rows not judged alone
	rejected bool
	// distribution is set for the analysis of a percentile unit, which judges its rows but never
	// rejects the capture: the capture stands or falls by its mean times.
	distribution bool
}

// percentileUnits are the units of the benchmarks that report the distribution of their operations
// (the Document edit latencies) besides the mean.
var percentileUnits = []string{"p50-ns/op", "p99-ns/op"}

// analyzeDistributions analyzes the percentile units of a Go capture that has them, one analysis
// per unit, each judging its rows without rejecting the capture.
func analyzeDistributions(body []byte) ([]*analysis, []string, error) {
	var as []*analysis
	var units []string
	for _, u := range percentileUnits {
		samples, order := armSamples(body, u)
		if len(order) == 0 {
			continue
		}
		a, err := analyze(samples, order)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", u, err)
		}
		a.distribution, a.rejected = true, false
		as, units = append(as, a), append(units, u)
	}
	return as, units, nil
}

// analyze compares the arms of a capture. The capture is rejected when the geomean of the A/A ratios
// of the rows with the control arm is further than aaLimit from 1. A row is noisy when its own A/A
// ratio is. A claim on a row against base (its verdict) needs the row's A/A ratio, the row not
// noisy, an interval of the ratio that does not hold 1, and an effect larger than the row's own A/A
// spread.
func analyze(samples map[string]map[string][]float64, order []string) (*analysis, error) {
	return analyzeAlone(samples, order, nil)
}

// analyzeAlone is analyze with the rows that alone names judged by their own A/A ratio only:
// marked noisy beyond the limit, and left out of the part's geomean.
func analyzeAlone(samples map[string]map[string][]float64, order []string, alone func(name string) bool) (*analysis, error) {
	head, control, base := samples[armHead], samples[armControl], samples[armBase]
	if len(control) == 0 {
		return nil, fmt.Errorf("the results hold no control arm")
	}
	a := &analysis{}
	logSum, n := 0.0, 0
	for _, name := range order {
		h, c := head[name], control[name]
		if len(h) == 0 {
			return nil, fmt.Errorf("%s: missing in the head arm", name)
		}
		r := row{name: name, head: stats.Median(h)}
		r.lo, r.hi, r.headCI = stats.MedianCI(h, stats.Confidence)
		if len(c) > 0 {
			r.hasAA = true
			r.aa = stats.Median(c) / r.head
			r.noisy = math.Abs(r.aa-1) > aaLimit
			if alone != nil && alone(name) {
				r.alone = true
			} else {
				logSum += math.Log(r.aa)
				n++
			}
		}
		if b := base[name]; len(base) > 0 && len(b) == 0 {
			r.verdict = verdictNotInBase
		} else if len(b) > 0 && !r.hasAA {
			r.verdict = verdictNoControl
		} else if len(b) > 0 {
			r.hasBase = true
			r.ratio, r.rLo, r.rHi, r.ratioCI = stats.RatioCI(b, h, stats.Confidence)
			_, r.p = stats.MannWhitney(h, b)
			r.verdict = judge(r.aa, r.ratio, r.rLo, r.rHi, r.ratioCI)
		}
		a.rows = append(a.rows, r)
	}
	if n == 0 {
		return nil, fmt.Errorf("no row that the geomean takes ran the control arm")
	}
	a.geomean = math.Exp(logSum / float64(n))
	a.rejected = math.Abs(a.geomean-1) > aaLimit
	return a, nil
}

// judge returns the verdict on a ratio of medians with its interval (ok when there is one), for a
// row whose A/A ratio is aa: no claim if the row is noisy or the interval is missing, and otherwise a
// claim only if the interval does not hold 1 and the effect is larger than the row's A/A spread.
func judge(aa, ratio, lo, hi float64, ok bool) verdict {
	switch spread := math.Abs(aa - 1); {
	case spread > aaLimit:
		return verdictNoisy
	case !ok:
		return verdictFew
	case lo <= 1 && 1 <= hi:
		return verdictSame
	case math.Abs(ratio-1) <= spread:
		return verdictInSpread
	case ratio < 1:
		return verdict(fmt.Sprintf("faster by %.1f%%", (1-ratio)*100))
	}
	return verdict(fmt.Sprintf("slower by %.1f%%", (ratio-1)*100))
}

// summary returns the lines that the header of the results records about the analysis.
func (a *analysis) summary() []string {
	noisy, withAA, alone, aloneNoisy := 0, 0, 0, 0
	for _, r := range a.rows {
		if r.noisy {
			noisy++
		}
		if r.hasAA {
			withAA++
		}
		if r.alone && r.hasAA {
			alone++
			if r.noisy {
				aloneNoisy++
			}
		}
	}
	state := "accepted"
	if a.rejected {
		state = "rejected"
	} else if a.distribution {
		state = "rows judged alone: a percentile does not reject the capture"
	}
	lines := []string{
		fmt.Sprintf("aa-geomean: %.4f (%+.2f%%, limit ±%.1f%%, %s)", a.geomean, (a.geomean-1)*100, aaLimit*100, state),
		fmt.Sprintf("aa-noisy: %d of %d rows with the control (%d rows)", noisy, withAA, len(a.rows)),
	}
	if alone > 0 {
		lines = append(lines, fmt.Sprintf("aa-alone: %d of the rows with the control judged alone, outside the geomean (cancellation latencies), %d of them noisy", alone, aloneNoisy))
	}
	return lines
}

// write prints the analysis as a table: per row head's median and interval, the A/A ratio and, with
// a base, the ratio to base with its interval, the p-value and the verdict.
func (a *analysis) write(w io.Writer, title, unit string) {
	fmt.Fprintf(w, "## %s\n\n", title)
	for _, l := range a.summary() {
		fmt.Fprintln(w, l)
	}
	fmt.Fprintln(w)
	hasBase := slices.ContainsFunc(a.rows, func(r row) bool { return r.hasBase })
	fmt.Fprintf(w, "%-60s %14s %27s %8s", "benchmark", "head "+unit, "95% CI", "A/A")
	if hasBase {
		fmt.Fprintf(w, " %8s %19s %7s  %s", "head/base", "95% CI", "p", "verdict")
	}
	fmt.Fprintln(w)
	for _, r := range a.rows {
		ci := "–"
		if r.headCI {
			ci = fmt.Sprintf("[%s, %s]", fmtSig(r.lo, 4), fmtSig(r.hi, 4))
		}
		aa := "–"
		if r.hasAA {
			aa = fmt.Sprintf("%.4f", r.aa)
		}
		if r.noisy {
			aa += "!"
		}
		fmt.Fprintf(w, "%-60s %14s %27s %8s", r.name, fmtSig(r.head, 4), ci, aa)
		if hasBase && !r.hasBase {
			fmt.Fprintf(w, " %8s %19s %7s  %s", "–", "–", "–", r.verdict)
		}
		if r.hasBase {
			rci := "–"
			if r.ratioCI {
				rci = fmt.Sprintf("[%.4f, %.4f]", r.rLo, r.rHi)
			}
			fmt.Fprintf(w, " %8.4f %19s %7.3f  %s", r.ratio, rci, r.p, r.verdict)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w)
}

// captureMatrix runs cmd/profilematrix on the rows of head's manifest with their options as the
// baseline (head) and its control, in the rounds and benchtime of c, with the sizes of the
// TypeScript parsers, and returns its output: a "cell GRAMMAR VARIANT METRIC VALUE" line per value
// (ns_op the median over the rounds; b_op, allocs_op, retained, rss, gc_share, src_bytes, bin_bytes,
// compile_ms, ts_raw, ts_gzip), then its table of ratios.
func captureMatrix(c *timedConfig, prov *provenance) ([]byte, error) {
	m, err := c.manifest()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "run", "./cmd/profilematrix", "-variant", armHead+"=", "-control",
		"-rounds", strconv.Itoa(c.rounds), "-benchtime", c.benchtime, "-ts", "-root", c.root, "-manifest", m.Dir)
	if c.grammars != "" {
		cmd.Args = append(cmd.Args, "-grammars", c.grammars)
	}
	out, err := runMatrix(c, cmd, prov)
	if err != nil {
		return nil, fmt.Errorf("running profilematrix: %w", err)
	}
	return out, nil
}

// runMatrix runs cmd, a command of cmd/profilematrix, from the harness and returns its output. It adds
// to prov the build settings of the programs that the command timed.
func runMatrix(c *timedConfig, cmd *exec.Cmd, prov *provenance) ([]byte, error) {
	builds := filepath.Join(c.work, "matrix-builds.txt")
	cmd.Args = append(cmd.Args, "-builds", builds)
	cmd.Dir = c.harness
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	fmt.Fprintf(os.Stderr, "running %s\n", strings.Join(cmd.Args, " "))
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(builds)
	if err != nil {
		return nil, err
	}
	prov.extra = append(prov.extra, "layouts: a function order per variant and round (probe.LayoutSeed)")
	for l := range strings.Lines(string(data)) {
		if l = strings.TrimSpace(l); l != "" {
			prov.extra = append(prov.extra, "build: "+l)
		}
	}
	return out.Bytes(), nil
}

// matrixSamples reads the sample lines of profilematrix's output, the time of every round, as the
// samples of the head and control arms by grammar, the grammars in the order of their first sample.
func matrixSamples(data []byte) (map[string]map[string][]float64, []string) {
	samples := map[string]map[string][]float64{}
	var order []string
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Fields(l)
		if len(f) != 6 || f[0] != "sample" || f[4] != "ns_op" {
			continue
		}
		v, err := strconv.ParseFloat(f[5], 64)
		if err != nil {
			continue
		}
		if samples[f[2]] == nil {
			samples[f[2]] = map[string][]float64{}
		}
		if f[2] == armHead && !slices.Contains(order, f[1]) {
			order = append(order, f[1])
		}
		samples[f[2]][f[1]] = append(samples[f[2]][f[1]], v)
	}
	return samples, order
}
