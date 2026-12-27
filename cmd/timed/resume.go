package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/journal"
)

// A capture resumes: each timed part keeps a journal in the capture's directory
// (journal-PART.jsonl, internal/journal) of the processes and runs it has finished, each written
// whole and synced as it ends, under a manifest of what they measured (capture.manifest). A capture
// that stops, by a crash, a kill, a lost window or lock, or bad power, is run again with the same
// arguments and goes on from its journals: the rounds replay the finished atoms, which decide the
// rounds as they did, and measure only the rest. A part whose results file holds the same manifest is
// kept as it is. A capture with another manifest (other pins, another harness or other parameters)
// refuses to mix with what it finds, unless -fresh, which measures every selected part over.
//
// Each part carries its own manifest, in its journal and in its results file; a capture needs no
// manifest of its own, since its parts check theirs and the board checks that they agree on the pins.
//
// A resumed timed part may span measurement windows of one machine: its header lists every window
// that measured some of it, and its A/A control, interleaved with head in every round, judges the
// part as a whole.

// manifestKey is the header line of a results file that holds its capture's manifest.
const manifestKey = "capture-manifest"

// captureManifest returns what the atoms of a part measure: the commits of the checkouts and of the
// harness, the toolchain, the machine (freshproc.MachineID), and the parameters of the method that the part depends on, with extra.
func (c *timedConfig) captureManifest(part string, extra ...string) string {
	rule := ""
	if c.rule != nil {
		rule = c.rule.String()
	}
	fields := []string{"part=" + part, "commit-sha=" + c.commitSHA, "harness-sha=" + c.harnessSHA, "go=" + c.goVersion,
		"goflags=" + c.goflags,
		"pgo=" + c.pgo,
		"build-diff=" + strings.Join(c.buildDiff, ","),
		"base=" + c.baseRev, "rounds=" + fmt.Sprint(c.rounds), "rule=" + rule, "benchtime=" + c.benchtime,
		"bench=" + c.bench, "grammars=" + c.grammars, freshproc.MachineID()}
	return strings.Join(append(fields, extra...), " ")
}

// kept returns the results file of a part that a capture with the same manifest saved, and whether
// there is one. A part that the A/A rejected (a .rejected file) is measured again, and with -fresh
// every part is.
func (c *timedConfig) kept(name, manifest string) ([]byte, bool) {
	if c.fresh {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(c.dir, name))
	if err != nil || !strings.Contains(string(data), "\n# "+manifestKey+": "+manifest+"\n") {
		return nil, false
	}
	fmt.Fprintf(os.Stderr, "keeping %s: measured by this capture\n", name)
	return data, true
}

// journalPath is the journal of a part.
func (c *timedConfig) journalPath(part string) string {
	return filepath.Join(c.dir, "journal-"+part+".jsonl")
}

// partJournal is the open journal of a part. It notes the window that measures (the lock of the
// capture) before the first atom that the window adds, so that a rerun that only replays notes none.
type partJournal struct {
	*journal.Journal
	lock    string
	windows []string
	noted   bool
}

// Append writes an atom, after the note of the window that measures it if that is new.
func (j *partJournal) Append(line string) error {
	if !j.noted && !strings.HasPrefix(line, "#") {
		j.noted = true
		if j.lock != "" && (len(j.windows) == 0 || j.windows[len(j.windows)-1] != j.lock) {
			if err := j.Journal.Append("# window: " + j.lock); err != nil {
				return err
			}
			j.windows = append(j.windows, j.lock)
		}
	}
	return j.Journal.Append(line)
}

// openJournal opens the journal of a part (journal.Open) and returns it with its atoms. The journal
// notes when the part began, once, and the windows that measured it.
func (c *timedConfig) openJournal(part, manifest string) (*partJournal, []string, error) {
	j, atoms, notes, err := journal.Open(c.journalPath(part), manifest, c.fresh)
	if err != nil {
		return nil, nil, err
	}
	if len(atoms) > 0 {
		fmt.Fprintf(os.Stderr, "resuming the %s part after %d finished atoms\n", part, len(atoms))
	}
	pj := &partJournal{Journal: j, lock: c.lock}
	started := false
	for _, n := range notes {
		if w, ok := strings.CutPrefix(n, "# window: "); ok {
			pj.windows = append(pj.windows, w)
		}
		started = started || strings.HasPrefix(n, "# started: ")
	}
	if !started {
		if err := j.Append("# started: " + time.Now().Format(time.RFC3339)); err != nil {
			j.Close()
			return nil, nil, err
		}
	}
	return pj, atoms, nil
}

// journalWindows sets a part's header from its journal before the part is saved: it started when
// its journal did, and when more than one window measured it, the header lists them all.
func journalWindows(path string, p *provenance) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var windows []string
	for _, l := range strings.Split(string(data), "\n") {
		if w, ok := strings.CutPrefix(l, "# window: "); ok {
			windows = append(windows, w)
		} else if t, ok := strings.CutPrefix(l, "# started: "); ok {
			if p.started, err = time.Parse(time.RFC3339, t); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if len(windows) > 1 {
		for _, w := range windows {
			p.extra = append(p.extra, "window: "+w)
		}
	}
	return nil
}

// procRecord is an atom of the go, gen, ts and wedge parts: one process of a round, by its key
// (round, unit, arm and pattern), with the result lines it printed, go test's configuration lines,
// or why it failed.
type procRecord struct {
	Key    string   `json:"key"`
	Config []string `json:"config,omitempty"`
	Lines  []string `json:"lines,omitempty"`
	Failed string   `json:"failed,omitempty"`
}

// procs runs the processes of a part through its journal: a process that the journal holds is
// replayed, any other is run, retried once if it fails, and journaled.
type procs struct {
	j    *partJournal
	done map[string]procRecord
	// tolerate keeps a process that failed twice as a failed atom instead of failing the part:
	// under the continuation rule, whose rows can end on their own.
	tolerate bool
	failures int
	check    func() error
}

// newProcs replays the atoms of a part's journal. The failed processes at its end, which may have
// stopped the part, are tried again rather than replayed. check, when set, is called before every
// process that runs, and its error stops the part (the lock, the window, the power, the pins).
func newProcs(j *partJournal, atoms []string, tolerate bool, check func() error) (*procs, error) {
	p := &procs{j: j, done: map[string]procRecord{}, tolerate: tolerate, check: check}
	var recs []procRecord
	for _, a := range atoms {
		var r procRecord
		if err := json.Unmarshal([]byte(a), &r); err != nil {
			return nil, fmt.Errorf("a journal line %q: %w", a, err)
		}
		recs = append(recs, r)
	}
	// A process tried again replaces its failed record, in its place.
	recs = journal.LastPerKey(recs, func(r procRecord) string { return r.Key })
	for len(recs) > 0 && recs[len(recs)-1].Failed != "" {
		recs = recs[:len(recs)-1]
	}
	for _, r := range recs {
		p.done[r.Key] = r
	}
	return p, nil
}

// run returns the record of the process of key: the journal's, or run's on its first or second
// try. A process that fails twice fails the part, or, when the part tolerates it, is a failed
// atom; MaxFailures failed atoms in a row fail the part.
func (p *procs) run(key string, run func() (lines, config []string, err error)) (procRecord, error) {
	r, ok := p.done[key]
	if !ok {
		if p.check != nil {
			if err := p.check(); err != nil {
				return r, err
			}
		}
		r = procRecord{Key: key}
		var err error
		for try := 0; try < 2; try++ {
			if r.Lines, r.Config, err = run(); err == nil {
				break
			}
			fmt.Fprintf(os.Stderr, "%s, try %d: %v\n", key, try+1, err)
		}
		if err != nil {
			if !p.tolerate {
				return r, err
			}
			r.Lines, r.Config, r.Failed = nil, nil, firstLine(err.Error())
		}
		line, err := json.Marshal(r)
		if err != nil {
			return r, err
		}
		if err := p.j.Append(string(line)); err != nil {
			return r, err
		}
	}
	if r.Failed == "" {
		p.failures = 0
	} else if p.failures++; p.failures >= freshproc.MaxFailures {
		return r, fmt.Errorf("%d processes in a row failed, the last %s: %s", p.failures, key, r.Failed)
	}
	return r, nil
}

// firstLine returns the first line of a message, at most 300 bytes of it.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
