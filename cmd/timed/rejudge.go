package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/journal"
)

// rejudgeCmd judges the A/A of a saved fresh-process part again by this harness's rule, without
// measuring anything: timed rejudge -dir CAPTURE -part hostile.
//
// The part's runs stay as they were measured, and so does its header but for the judgment: its
// aa- lines are replaced, and a judged-by line names the harness that judged it, beside the
// harness-sha that measured it. A part that the new judgment accepts is saved as its results file
// and its .rejected file removed; one that it rejects stays a .rejected file, with the new
// judgment. The pins of the capture (commit-sha, harness-sha) are those of its measurements, so a
// board built from the capture checks out the harness that measured it. A part that has a journal
// is being measured and is refused.
func rejudgeCmd(args []string) error {
	fl := flag.NewFlagSet("rejudge", flag.ExitOnError)
	dir := fl.String("dir", "", "the capture's directory (required)")
	part := fl.String("part", "", "the fresh-process part to judge again: hostile or scaling")
	fl.Parse(args)
	name, ok := freshParts[*part]
	if *dir == "" || !ok || fl.NArg() > 0 {
		fl.Usage()
		return errors.New("rejudge: want -dir and -part")
	}
	harness, err := harnessRoot()
	if err != nil {
		return err
	}
	judge := describeCommit(harness)
	if strings.Contains(judge, "uncommitted") {
		return fmt.Errorf("rejudge: the harness has uncommitted changes (%s); a judgment names a commit", judge)
	}
	accepted, err := rejudge(*dir, name, gitOutput(harness, "rev-parse", "HEAD"))
	if err != nil {
		return err
	}
	if !accepted {
		return fmt.Errorf("%w: %s stays rejected by the A/A geomean", errRejected, *part)
	}
	return nil
}

// rejudge judges the part saved in dir as name (or its .rejected form) again, records judge as the
// harness that judged it, and saves it under the name that the judgment gives. It returns whether
// the part is accepted.
func rejudge(dir, name, judge string) (bool, error) {
	// A part with a journal is being measured, or stopped while it was: its results file is the
	// measuring run's to write, not this judgment's.
	part := strings.TrimSuffix(strings.TrimPrefix(name, "results-"), filepath.Ext(name))
	if _, err := os.Stat(filepath.Join(dir, "journal-"+part+".jsonl")); err == nil {
		return false, fmt.Errorf("rejudge: the %s part is being measured (journal-%s.jsonl); judge it once it is saved", part, part)
	}
	ext := filepath.Ext(name)
	rejectedName := strings.TrimSuffix(name, ext) + ".rejected" + ext
	from := rejectedName
	data, err := os.ReadFile(filepath.Join(dir, from))
	if errors.Is(err, os.ErrNotExist) {
		from = name
		data, err = os.ReadFile(filepath.Join(dir, from))
	}
	if err != nil {
		return false, err
	}
	var head, body []string
	for _, l := range strings.SplitAfter(string(data), "\n") {
		if strings.HasPrefix(l, "#") && len(body) == 0 {
			head = append(head, l)
		} else {
			body = append(body, l)
		}
	}
	runs, err := freshproc.ReadRuns([]byte(strings.Join(body, "")))
	if err != nil {
		return false, fmt.Errorf("%s: %w", from, err)
	}
	a, _, err := analyzeFresh(runs)
	if err != nil {
		return false, fmt.Errorf("%s: %w", from, err)
	}
	var out strings.Builder
	for _, l := range head {
		if strings.HasPrefix(l, "# aa-") || strings.HasPrefix(l, "# judged-by: ") {
			continue
		}
		out.WriteString(l)
	}
	for _, l := range a.summary() {
		out.WriteString("# " + l + "\n")
	}
	fmt.Fprintf(&out, "# judged-by: %s\n", judge)
	out.WriteString(strings.Join(body, ""))
	to := name
	if a.rejected {
		to = rejectedName
	}
	if err := journal.WriteFile(filepath.Join(dir, to), []byte(out.String())); err != nil {
		return false, err
	}
	if from != to {
		if err := os.Remove(filepath.Join(dir, from)); err != nil {
			return false, err
		}
	}
	for _, l := range a.summary() {
		fmt.Fprintf(os.Stderr, "%s: %s\n", to, l)
	}
	return !a.rejected, nil
}
