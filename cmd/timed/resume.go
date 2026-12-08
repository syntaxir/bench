package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
// A resumed timed part may span measurement windows of one machine: its header lists every window
// that measured some of it, and its A/A control, interleaved with head in every round, judges the
// part as a whole.

// manifestKey is the header line of a results file that holds its capture's manifest.
const manifestKey = "capture-manifest"

// captureManifest returns what the atoms of a part measure: the commits of the checkouts and of the
// harness, the toolchain, and the parameters of the method that the part depends on, with extra.
func (c *timedConfig) captureManifest(part string, extra ...string) string {
	rule := ""
	if c.rule != nil {
		rule = c.rule.String()
	}
	fields := []string{"part=" + part, "commit-sha=" + c.commitSHA, "harness-sha=" + c.harnessSHA, "go=" + c.goVersion,
		"base=" + c.baseRev, "rounds=" + fmt.Sprint(c.rounds), "rule=" + rule, "benchtime=" + c.benchtime,
		"bench=" + c.bench, "grammars=" + c.grammars}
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

// openJournal opens the journal of a part (journal.Open) and, for a timed part, notes the window
// that measures from now on. It returns the journal, its atoms, and the windows of its notes.
func (c *timedConfig) openJournal(part, manifest string) (*journal.Journal, []string, []string, error) {
	j, atoms, notes, err := journal.Open(c.journalPath(part), manifest, c.fresh)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(atoms) > 0 {
		fmt.Fprintf(os.Stderr, "resuming the %s part after %d finished atoms\n", part, len(atoms))
	}
	var windows []string
	for _, n := range notes {
		if w, ok := strings.CutPrefix(n, "# window: "); ok {
			windows = append(windows, w)
		}
	}
	if c.lock != "" && (len(windows) == 0 || windows[len(windows)-1] != c.lock) {
		if err := j.Append("# window: " + c.lock); err != nil {
			j.Close()
			return nil, nil, nil, err
		}
		windows = append(windows, c.lock)
	}
	return j, atoms, windows, nil
}

// noteWindows adds the windows that measured a part to its header, when there was more than the
// current one.
func noteWindows(p *provenance, windows []string) {
	if len(windows) > 1 {
		for _, w := range windows {
			p.extra = append(p.extra, "window: "+w)
		}
	}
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
	j    *journal.Journal
	done map[string]procRecord
	// tolerate keeps a process that failed twice as a failed atom instead of failing the part:
	// under the continuation rule, whose rows can end on their own.
	tolerate bool
	failures int
}

func newProcs(j *journal.Journal, atoms []string, tolerate bool) (*procs, error) {
	p := &procs{j: j, done: map[string]procRecord{}, tolerate: tolerate}
	for _, a := range atoms {
		var r procRecord
		if err := json.Unmarshal([]byte(a), &r); err != nil {
			return nil, fmt.Errorf("a journal line %q: %w", a, err)
		}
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
