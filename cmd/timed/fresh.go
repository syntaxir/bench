package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/hostile"
	"github.com/syntaxir/bench/internal/probe"
	"github.com/syntaxir/bench/scaling"
)

// freshParts are the board's fresh-process parts: each times the rungs of its corpus that a sweep
// (cmd/hostile or cmd/scaling, -part sweep) completed, one fresh process per run, under the board's
// continuation rule, and the hostile part first its cancellation runs. Their results are the runs,
// one JSON line each, after the header.
var freshParts = map[string]string{"hostile": "results-hostile.jsonl", "scaling": "results-scaling.jsonl"}

// freshCorpus returns the corpus of a fresh-process part.
func freshCorpus(part string) freshproc.Corpus {
	if part == "hostile" {
		return hostile.Corpus()
	}
	return scaling.Corpus()
}

// freshManifest returns the manifest of a fresh-process part that runs the runs of sweep: the
// capture's manifest, the parameters of its runs and the profile that the runner is built with. The
// runner is the main package of parserun, built from the harness's working tree.
func (c *timedConfig) freshManifest(part string, warm time.Duration, sweep []byte) (string, error) {
	runner := c.pgo
	if runner == "auto" {
		var err error
		if runner, err = probe.DefaultProfile(filepath.Join(c.harness, "parserun")); err != nil {
			return "", fmt.Errorf("the profile of the runner: %w", err)
		}
	}
	sum := sha256.Sum256(sweep)
	return c.captureManifest(part, "warm="+warm.String(), "sweep=sha256:"+hex.EncodeToString(sum[:]),
		"corpus-rule="+freshCorpus(part).Rule.String(), "runner-pgo="+runner), nil
}

// captureFresh times a fresh-process part on head's checkout from the runs of its sweep, which
// must have run the same commits of SyntaxIR and of this harness, through the part's journal
// (resume.go): the runs that it holds are not run again. It records the continuation rule and the
// most rounds that a rung took, and returns the runs with the A/A analysis of the rungs' parse
// times and of the cancellation latencies.
func captureFresh(c *timedConfig, prov *provenance, part, sweepPath, node, manifest string, warm time.Duration) ([]byte, *analysis, error) {
	corpus := freshCorpus(part)
	data, err := os.ReadFile(sweepPath)
	if err != nil {
		return nil, nil, err
	}
	if err := sweepMatches(data, corpus.Name, gitOutput(c.root, "rev-parse", "HEAD"), gitOutput(c.harness, "rev-parse", "HEAD")); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", sweepPath, err)
	}
	sweep, err := freshproc.ReadRuns(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", sweepPath, err)
	}
	j, atoms, err := c.openJournal(part, manifest)
	if err != nil {
		return nil, nil, err
	}
	defer j.Close()
	done, err := freshproc.ReadJournal(atoms)
	if err != nil {
		return nil, nil, fmt.Errorf("the journal of the %s part: %w", part, err)
	}
	// The failures that ended a stopped part are tried again, not replayed.
	done = freshproc.DropTrailingFailures(done)
	runs := slices.Clone(done)
	emit := func(r freshproc.Run) error {
		fmt.Fprintf(os.Stderr, "%s %s %s %d %s round %d %s\n", part, r.Case, r.Entrant, r.InputBytes, r.Arm, r.Round, r.Outcome)
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		runs = append(runs, r)
		return j.Append(string(line))
	}
	if corpus.Warm > 0 {
		corpus.Warm = warm
		prov.extra = append(prov.extra, "warm: "+warm.String())
	}
	// Each input that a timed or cancellation run parses is a header line, as the other parts' are.
	inputs := map[string]bool{}
	input := func(line string) error {
		if !inputs[line] {
			inputs[line] = true
			prov.extra = append(prov.extra, "input: "+line)
		}
		return nil
	}
	var builds probe.Builds
	built := func(arm, bin, pgo string) error { return builds.Add(arm, "parserun", bin, pgo) }
	if err := freshproc.Capture(corpus, c.harness, c.root, filepath.Join(c.work, "fresh-"+part), node, sweep, corpus.Warm, emit, input,
		done, c.check, built); err != nil {
		return nil, nil, err
	}
	prov.extra = append(prov.extra, buildLines(&builds)...)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, r := range runs {
		if err := enc.Encode(r); err != nil {
			return nil, nil, err
		}
	}
	a, most, err := analyzeFresh(runs)
	if err != nil {
		return nil, nil, err
	}
	prov.extra = append(prov.extra, corpus.Rule.String(), fmt.Sprintf("rounds-taken: runs %d (the most rounds of a rung or a cancellation)", most))
	return b.Bytes(), a, nil
}

// sweepMatches checks the header of a sweep's runs: its corpus, and the clean commits of SyntaxIR
// and of the harness that it ran.
func sweepMatches(data []byte, corpus, commit, harness string) error {
	h := map[string]string{}
	for _, l := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(strings.TrimPrefix(l, "# "), ": "); ok && strings.HasPrefix(l, "# ") {
			h[k] = v
		}
	}
	for _, c := range []struct{ key, want string }{{"corpus", corpus}, {"part", "sweep"}, {"commit-sha", commit}, {"harness-sha", harness}} {
		if h[c.key] != c.want {
			return fmt.Errorf("the sweep has %s %q, the capture needs %q", c.key, h[c.key], c.want)
		}
	}
	if h["ended"] == "" {
		return fmt.Errorf("the sweep did not end")
	}
	return nil
}

// analyzeFresh judges the A/A ratios of a fresh-process part: per rung its parse times, per
// entrant its cancellation latencies, head against control. The part's A/A geomean is over the
// parse times; a cancellation latency is judged alone, noisy when its ratio is beyond the limit. It returns the analysis and the most
// rounds of a rung or a cancellation.
func analyzeFresh(runs []freshproc.Run) (*analysis, int, error) {
	samples := map[string]map[string][]float64{armHead: {}, armControl: {}}
	var order []string
	most := 0
	for _, r := range runs {
		var name string
		var v float64
		switch {
		case r.CancelAfterNs != 0:
			if r.CancelNs == nil {
				continue // not honoured: no latency
			}
			name, v = "cancel/"+r.Case+"/"+r.Entrant, float64(*r.CancelNs)
		case r.Outcome != freshproc.Completes:
			continue // a rung whose timed run failed: its sweep's single run stands
		default:
			name, v = fmt.Sprintf("%s/%s/%d", r.Case, r.Entrant, r.InputBytes), float64(r.ParseNs)
		}
		if r.Arm != armHead && r.Arm != armControl {
			return nil, 0, fmt.Errorf("%s: a run of arm %q", name, r.Arm)
		}
		if _, seen := samples[armHead][name]; !seen {
			if _, seen := samples[armControl][name]; !seen {
				order = append(order, name)
			}
		}
		samples[r.Arm][name] = append(samples[r.Arm][name], v)
		most = max(most, r.Round)
	}
	if len(order) == 0 {
		return nil, 0, fmt.Errorf("no timed runs")
	}
	// A cancellation latency is judged by its own A/A ratio; the part's geomean is over the parse
	// times.
	a, err := analyzeAlone(samples, order, func(name string) bool { return strings.HasPrefix(name, "cancel/") })
	return a, most, err
}
