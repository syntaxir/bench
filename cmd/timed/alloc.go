package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/freshproc"
	"github.com/syntaxir/bench/internal/journal"
)

// The alloc part counts the allocated bytes and allocations of every Go row of the board: untimed,
// each row once in a process of its own, with the collector off (GOGC=off), over allocIterations
// operations after the benchmark's first, as go test -benchmem reports them (the delta of
// runtime.MemStats' TotalAlloc and Mallocs over the operations, divided by their number and rounded
// down). With no collection inside the operations, the counts depend on the build and the input and
// differ between processes only slightly (freshproc.CountsAgree); a deterministic tenth of the rows
// (freshproc.InSample) run twice, and counts that do not agree fail the part. go test collects once
// before the operations (runtime.GC, which GOGC=off leaves in place, labelled forced); a collection
// that the heap triggers fails the part, read from the runtime's trace of collections
// (GODEBUG=gctrace=1).
// GOMEMLIMIT bounds the heap, so that a row that allocates too much is collected, and so fails,
// instead of exhausting the machine.

// allocMethod is the header line of the alloc part that states how it counts.
var allocMethod = fmt.Sprintf("alloc-method: GOGC=off GOMEMLIMIT=%s, %d operations after the first, one process per row, a tenth twice agreeing within %s allocations and %s bytes",
	allocMemLimit, allocIterations, freshproc.CountAllocBound(), freshproc.CountByteBound())

// allocIterations is the number of operations of an allocation run.
const allocIterations = 20

// allocMemLimit is the GOMEMLIMIT of an allocation run.
const allocMemLimit = "8GiB"

// allocEnv returns the environment of an allocation run, given the collector's setting: off for a
// measurement; tests set it otherwise to see the part refuse the run.
func allocEnv(gogc string, extra []string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k != "GOGC" && k != "GOMEMLIMIT" && k != "GODEBUG" {
			env = append(env, kv)
		}
	}
	return append(append(env, extra...), "GOGC="+gogc, "GOMEMLIMIT="+allocMemLimit, "GODEBUG=gctrace=1")
}

// allocCount is the allocated bytes and allocations of one operation of a row.
type allocCount struct{ bytes, allocs int64 }

// allocRun runs one row of a test binary in dir for allocIterations operations under allocEnv and
// returns its counts. It fails when a collection that go test did not force ran in the process.
func allocRun(bin, dir, row, gogc string, extra []string) (allocCount, error) {
	patterns := coverPatterns([]string{row})
	cmd := exec.Command(bin, "-test.run", "^$", "-test.bench", patterns[0], "-test.benchmem", "-test.count", "1",
		"-test.benchtime", fmt.Sprintf("%dx", allocIterations), "-test.timeout", "0")
	cmd.Dir, cmd.Env = dir, allocEnv(gogc, extra)
	var out, trace bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &trace
	if err := cmd.Run(); err != nil {
		return allocCount{}, fmt.Errorf("%s: %w\n%s%s", row, err, out.String(), trace.String())
	}
	for _, l := range strings.Split(trace.String(), "\n") {
		if strings.HasPrefix(l, "gc ") && !strings.Contains(l, "(forced)") {
			return allocCount{}, fmt.Errorf("%s: the collector ran during an allocation run: %s", row, l)
		}
	}
	var got []allocCount
	for _, l := range strings.Split(out.String(), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || procsSuffix.ReplaceAllString(f[0], "") != row {
			continue
		}
		c, ok := allocCount{-1, -1}, true
		for k := 2; k+1 < len(f); k += 2 {
			v, err := strconv.ParseInt(f[k], 10, 64)
			switch f[k+1] {
			case "B/op":
				c.bytes, ok = v, ok && err == nil
			case "allocs/op":
				c.allocs, ok = v, ok && err == nil
			}
		}
		if !ok || c.bytes < 0 || c.allocs < 0 {
			return allocCount{}, fmt.Errorf("%s: no B/op and allocs/op in %q", row, l)
		}
		got = append(got, c)
	}
	if len(got) != 1 {
		return allocCount{}, fmt.Errorf("%s: %d result lines, want 1\n%s", row, len(got), out.String())
	}
	return got[0], nil
}

// allocRows returns the rows of the units that the board places in a part (board.PlaceRow): the
// rows that a leaderboard shows. listRows lists a unit's rows by a run of each once.
func allocRows(part string, units []goUnit, listRows func(goUnit) ([]string, error)) ([]string, error) {
	var rows []string
	for _, u := range units {
		names, err := listRows(u)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if _, ok := board.PlaceRow(part, name); ok {
				rows = append(rows, name)
			}
		}
	}
	return rows, nil
}

// measureAllocs runs every row once by run, and the rows in the sample (freshproc.InSample of the
// part and the row) twice, and returns the first counts in benchfmt, one line per row
// ("NAME 20 B B/op A allocs/op"). A row whose run fails, or whose two runs do not agree, is
// measured once more; when that fails too, its line says why ("NAME failed: WHY") and the part goes
// on. freshproc.MaxFailures such rows in a row fail the part.
func measureAllocs(part string, rows []string, run func(row string) (allocCount, error)) ([]byte, error) {
	return measureAllocsLogged(part, rows, run, nil)
}

// allocLog is the journal of the alloc part: the line of every row measured, by part and row, and
// the journal that each new line is written to. check, when set, is called before every row that is
// measured, and its error stops the part (the pins: the counts depend on the build, not on the
// machine's lock or power).
type allocLog struct {
	j     *partJournal
	done  map[string]string
	check func() error
}

// newAllocLog replays the alloc part's journal, whose atoms are "PART LINE", one per row: a row
// measured again replaces its failed atom, in its place (journal.LastPerKey). The failed rows at the
// end, which may have stopped the part, are measured again.
func newAllocLog(j *partJournal, atoms []string, check func() error) *allocLog {
	atoms = journal.LastPerKey(atoms, allocKey)
	for len(atoms) > 0 && strings.Contains(atoms[len(atoms)-1], " failed: ") {
		atoms = atoms[:len(atoms)-1]
	}
	l := &allocLog{j: j, done: map[string]string{}, check: check}
	for _, a := range atoms {
		_, line, _ := strings.Cut(a, " ")
		l.done[allocKey(a)] = line
	}
	return l
}

// allocKey is the "PART ROW" of an alloc journal's atom.
func allocKey(atom string) string {
	part, line, _ := strings.Cut(atom, " ")
	row, _, _ := strings.Cut(line, " ")
	return part + " " + row
}

// measureAllocsLogged is measureAllocs through the part's journal, when log is set: a row that it
// holds is replayed, and each row measured is written to it as it ends.
func measureAllocsLogged(part string, rows []string, run func(row string) (allocCount, error), log *allocLog) ([]byte, error) {
	var b bytes.Buffer
	failures := 0
	for _, row := range rows {
		line, ok := "", false
		if log != nil {
			line, ok = log.done[part+" "+row]
		}
		if !ok {
			if log != nil && log.check != nil {
				if err := log.check(); err != nil {
					return nil, err
				}
			}
			line = measureRow(part, row, run)
			if log != nil {
				if err := log.j.Append(part + " " + line); err != nil {
					return nil, err
				}
			}
		}
		if _, why, failed := strings.Cut(line, " failed: "); failed {
			if failures++; failures >= freshproc.MaxFailures {
				return nil, fmt.Errorf("%d rows in a row failed, the last %s: %s", failures, row, why)
			}
		} else {
			failures = 0
		}
		b.WriteString(line + "\n")
	}
	return b.Bytes(), nil
}

// measureRow measures one row, with a retry, and returns its line.
func measureRow(part, row string, run func(row string) (allocCount, error)) string {
	var first allocCount
	var why string
	for try := 0; try < 2 && (try == 0 || why != ""); try++ {
		first, why = measureAlloc(part, row, run)
		if why != "" {
			fmt.Fprintf(os.Stderr, "alloc %s, try %d: %s\n", row, try+1, why)
		}
	}
	if why != "" {
		return fmt.Sprintf("%s failed: %s", row, firstLine(why))
	}
	return fmt.Sprintf("%s %d %d B/op %d allocs/op", row, allocIterations, first.bytes, first.allocs)
}

// measureAlloc is one try of a row: its first count, and why it fails, or "".
func measureAlloc(part, row string, run func(row string) (allocCount, error)) (allocCount, string) {
	first, err := run(row)
	if err != nil {
		return first, err.Error()
	}
	if freshproc.InSample(part + "\x00" + row) {
		second, err := run(row)
		if err != nil {
			return first, "the second run: " + err.Error()
		}
		if !freshproc.CountsAgree(uint64(first.bytes), uint64(first.allocs), uint64(second.bytes), uint64(second.allocs)) {
			return first, fmt.Sprintf("two allocation runs counted %d B in %d allocations and %d B in %d, which do not agree",
				first.bytes, first.allocs, second.bytes, second.allocs)
		}
	}
	return first, ""
}

// captureAllocs measures the allocations of the board's Go rows of a part's suites in head's
// checkout, with head's test binaries.
func captureAllocs(c *timedConfig, part string, suites []goSuite, log *allocLog, prov *provenance) ([]byte, error) {
	h := *c
	h.baseRoot, h.bench = "", "."
	bins, err := testBinaries(&h, []string{armHead}, suites, 0)
	if err != nil {
		return nil, err
	}
	built, err := armBuildSettings([]string{armHead}, bins, h.profiles(suites), nil)
	if err != nil {
		return nil, err
	}
	prov.extra = append(prov.extra, built...)
	units, err := goUnits(&h, suites, bins)
	if err != nil {
		return nil, err
	}
	bin := func(u goUnit) string { return bins.of(armHead, u.suite.pkg, 1) }
	rows, err := allocRows(part, units, func(u goUnit) ([]string, error) {
		lines, err := runBench(bin(u), h.suiteDir(armHead, u.suite), u.pattern, "1x", nil)
		if err != nil {
			return nil, fmt.Errorf("listing the rows of %s: %w", u.name, err)
		}
		var names []string
		for _, l := range lines {
			names = append(names, procsSuffix.ReplaceAllString(strings.Fields(l)[0], ""))
		}
		return names, nil
	})
	if err != nil {
		return nil, err
	}
	unitOf := map[string]goUnit{}
	for _, u := range units {
		unitOf[u.name] = u
	}
	return measureAllocsLogged(part, rows, func(row string) (allocCount, error) {
		top, _, _ := strings.Cut(row, "/")
		u := unitOf[top]
		fmt.Fprintf(os.Stderr, "alloc %s %s\n", part, row)
		return allocRun(bin(u), h.suiteDir(armHead, u.suite), row, "off", nil)
	}, log)
}
