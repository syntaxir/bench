package freshproc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Caps are the external caps of a run, the same for every entrant.
type Caps struct {
	Wall time.Duration
	// MemoryBytes caps the resident memory of the process.
	MemoryBytes int64
	// InputBytes is the largest input of a ladder.
	InputBytes int
}

// DefaultCaps are the caps of the board: 10 s of wall time, 4 GB of memory, inputs up to 64 MB.
var DefaultCaps = Caps{Wall: 10 * time.Second, MemoryBytes: 4 << 30, InputBytes: 64 << 20}

// Outcomes of a run.
const (
	// Completes: the parse returned the end that its input calls for, a result on a valid input or
	// an ordinary syntax error on an invalid one.
	Completes = "completes"
	// UnexpectedEnd: the parse returned an end that its input does not call for, rejecting a valid
	// input or accepting an invalid one. Its time is not that of the parse the case asks for, so it
	// is never timed; End says which.
	UnexpectedEnd = "unexpected-end"
	// ControlledStop: the parse returned an error from the entrant's own limit.
	ControlledStop = "controlled-stop"
	// Runaway: the harness killed the process at a cap.
	Runaway = "runaway"
	// Crash: the process ended abnormally by itself before either cap.
	Crash = "crash"
)

// Run is the record of one run of an entrant on one input.
type Run struct {
	Case       string `json:"case"`
	Entrant    string `json:"entrant"`
	InputBytes int    `json:"inputBytes"`
	// Arm and Round place a run of the timed part: head or control, and its round from 1.
	Arm     string `json:"arm,omitempty"`
	Round   int    `json:"round,omitempty"`
	Outcome string `json:"outcome"`
	// End is the runner's end of a run that returned: ok, syntax-error, limit or canceled.
	End string `json:"end,omitempty"`
	// ParseNs is the time of the parse call that the runner measured; WallNs the time of the whole
	// process, which is all that is known of a run that did not return. PrepareNs is, for a run of
	// one parse, the time of the runner's untimed parse of the empty input before it, which builds
	// what a parser builds on its first use.
	ParseNs   int64 `json:"parseNs,omitempty"`
	PrepareNs int64 `json:"prepareNs,omitempty"`
	WallNs    int64 `json:"wallNs"`
	// PeakBytes is the peak resident memory of the process.
	PeakBytes int64   `json:"peakBytes"`
	Units     *uint64 `json:"units,omitempty"`
	// Cap names the cap that stopped a runaway: wall or memory.
	Cap string `json:"cap,omitempty"`
	// Message is the runner's error message, or how the process ended.
	Message string `json:"message,omitempty"`
	// CancelAfterNs is, for a cancellation run, when the runner canceled the parse's context after
	// the parse started; CancelNs the time from that cancel to the parse's return, absent when the
	// parse returned first.
	CancelAfterNs int64  `json:"cancelAfterNs,omitempty"`
	CancelNs      *int64 `json:"cancelNs,omitempty"`
	// WarmNs is, for a warm run, how long the runner repeated the parse after the first; ParseNs is
	// then the mean of the Iterations repeats.
	WarmNs     int64 `json:"warmNs,omitempty"`
	Iterations int   `json:"iterations,omitempty"`
	// FirstNs, P50Ns and P99Ns are, for a warm run, the time of its first parse, cold, and the median
	// and the 99th percentile of the repeats.
	FirstNs int64 `json:"firstNs,omitempty"`
	P50Ns   int64 `json:"p50Ns,omitempty"`
	P99Ns   int64 `json:"p99Ns,omitempty"`
	// Count is, for a sweep run of a Go entrant that completed, the allocations of the parse,
	// counted by a run of its own (RunCount); absent otherwise.
	Count *Count `json:"count,omitempty"`
}

// Count is the heap allocations of one parse, counted by a count run: a fresh process like the
// sweep's run of the rung, untimed, with the collector off (GOGC=off) and GOMEMLIMIT at the memory
// cap, so that the collector runs only when the heap reaches the cap. The runner reads the deltas
// of runtime.MemStats over the parse call: TotalAlloc, Mallocs and NumGC. With no collection
// during the parse, the counts depend on the build and the input and, slightly, on the process:
// two processes can differ by an allocation or two and by tens to hundreds of bytes, as a library
// fills a cache or a map grows differently under its per-process random seed (CountsAgree).
type Count struct {
	// Outcome is the count run's outcome: completes, or runaway or crash when it did not return
	// (with the collector off, the heap holds every byte the parse allocates, and the memory cap
	// can stop a run that the sweep's run, with the collector on, completed).
	Outcome string `json:"outcome"`
	// Bytes and Allocs are the bytes and the objects that the parse allocated; Collections the
	// collections that ran during it. Set when the count run completed.
	Bytes       uint64 `json:"bytes"`
	Allocs      uint64 `json:"allocs"`
	Collections uint32 `json:"collections"`
	// Message is the runner's error message, or how the process ended.
	Message string `json:"message,omitempty"`
	// Repeated marks a count that the sweep's sample ran twice, with counts that agree.
	Repeated bool `json:"repeated,omitempty"`
	// Unclean says why the count does not stand for the parse although its run may have completed,
	// with both counts of a sampled rung described: one count ran a collection and the other did
	// not, the regime near the memory cap where the collector can run in one process and not in
	// another; or, with Fault, a fault of the measurement that persisted on the count's retry: a
	// run that ended otherwise than the sweep's, or two clean counts apart by more than
	// CountsAgree allows.
	Unclean string `json:"unclean,omitempty"`
	Fault   bool   `json:"fault,omitempty"`
	// WallNs is the wall time of the count's runs, both of a repeated count: what counting adds
	// to the sweep.
	WallNs int64 `json:"wallNs"`
}

// Clean reports whether the count stands for the parse: its run completed, no collection ran
// during the parse, and nothing else makes it stand apart (Unclean).
func (c *Count) Clean() bool {
	return c != nil && c.Outcome == Completes && c.Collections == 0 && c.Unclean == ""
}

// describe states how a count ended, for an error: its counts when it is clean, or why it is not.
func (c *Count) describe() string {
	switch {
	case c.Clean():
		return fmt.Sprintf("%d B in %d allocations", c.Bytes, c.Allocs)
	case c.Outcome != Completes:
		return fmt.Sprintf("a run that ended %s", c.Outcome)
	case c.Unclean != "":
		return c.Unclean
	case c.Collections == 1:
		return "1 collection"
	default:
		return fmt.Sprintf("%d collections", c.Collections)
	}
}

// CountTolerance, CountAllocSlack and CountByteSlack are how far two counts of one parse may differ
// and still agree (CountsAgree).
const (
	CountTolerance  = 0.01
	CountAllocSlack = 16
	CountByteSlack  = 64 << 10
)

// CountsAgree reports whether two counts of one parse agree: their allocations within
// max(CountAllocSlack, CountTolerance of the larger) of each other, and their bytes within
// max(CountByteSlack, CountTolerance of the larger). About one parse in a hundred counts otherwise
// than another process of the same build and input, typically by 1 to 3 allocations and tens to
// hundreds of bytes (a cache that a library fills in one process and not in another, a map that
// grows otherwise under its per-process random seed); the largest difference observed was 6
// allocations and 43 KB (0.6%), when a map took one more table. The check catches a fault of the
// measurement, not this spread.
func CountsAgree(bytesA, allocsA, bytesB, allocsB uint64) bool {
	within := func(a, b, slack uint64) bool {
		d := max(a, b) - min(a, b)
		return d <= slack || float64(d) <= CountTolerance*float64(max(a, b))
	}
	return within(allocsA, allocsB, CountAllocSlack) && within(bytesA, bytesB, CountByteSlack)
}

// CountAllocBound states the bound of CountsAgree on the allocations, for the texts that describe
// it: "max(16, 1%)".
func CountAllocBound() string {
	return fmt.Sprintf("max(%d, %s)", CountAllocSlack, countPercent())
}

// CountPercentOf states what the percentage of CountAllocBound and CountByteBound is taken of, for
// the texts that describe them: "1% of the larger count".
func CountPercentOf() string { return countPercent() + " of the larger count" }

// CountByteBound states the bound of CountsAgree on the bytes, for the texts that describe it:
// "max(64 KiB, 1%)".
func CountByteBound() string {
	slack := fmt.Sprintf("%d B", CountByteSlack)
	if CountByteSlack%1024 == 0 {
		slack = fmt.Sprintf("%d KiB", CountByteSlack/1024)
	}
	return fmt.Sprintf("max(%s, %s)", slack, countPercent())
}

// countPercent is CountTolerance in percent.
func countPercent() string { return strconv.FormatFloat(CountTolerance*100, 'g', -1, 64) + "%" }

// runnerResult is the line that parserun prints.
type runnerResult struct {
	Ns         int64   `json:"ns"`
	End        string  `json:"end"`
	Units      *uint64 `json:"units"`
	Message    string  `json:"message"`
	CancelNs   *int64  `json:"cancelNs"`
	PrepareNs  int64   `json:"prepareNs"`
	Iterations int     `json:"iterations"`
	FirstNs    int64   `json:"firstNs"`
	P50Ns      int64   `json:"p50Ns"`
	P99Ns      int64   `json:"p99Ns"`
	// AllocBytes, Allocs and Collections are the counts of a count run.
	AllocBytes  *uint64 `json:"allocBytes"`
	Allocs      *uint64 `json:"allocs"`
	Collections *uint32 `json:"collections"`
}

// mode is how a run parses besides its case: once, canceled after cancelAfter, warm, repeated
// for warm after the first parse, or once counting its allocations with the collector off.
type mode struct {
	cancelAfter, warm time.Duration
	count             bool
}

// ErrSetup is returned by RunOnce when the runner could not prepare the parse: a fault of the
// harness, not an outcome.
var ErrSetup = errors.New("the runner could not prepare the parse")

// Runner is what runs an entrant in a fresh process: the Go runner that Prepare built, and for the
// TypeScript entrant node, the script that drives a generated TypeScript parser, and the directory
// of the parsers that Prepare generated.
type Runner struct {
	Bin            string
	Node, TSScript string
	TSDir          string
	PGO            string // the profile that Bin is built with (probe.PGOProfile)
}

// command returns the command of one run of the entrant on the case's input in inputPath.
func (rn Runner) command(c Case, e Entrant, grammarPath, inputPath string, input []byte, m mode) *exec.Cmd {
	var args []string
	if e.TS {
		module := pkgName(c.Grammar)
		if c.Edit != nil {
			module += "doc"
		}
		args = []string{"--experimental-strip-types", rn.TSScript, "--module", filepath.Join(rn.TSDir, module, "parser.ts"), "--input", inputPath}
	} else {
		args = []string{"-entrant", e.ID, "-grammar", grammarPath, "-input", inputPath}
	}
	// The flags of the Go runner, which take one dash, read the same with two, as the script's do.
	dash := "-"
	if e.TS {
		dash = "--"
	}
	if c.Missing > 0 {
		args = append(args, dash+"missing", strconv.Itoa(c.Missing))
	}
	if c.Edit != nil {
		ed := c.Edit(input)
		args = append(args, dash+"edit-start", strconv.Itoa(ed.Start), dash+"edit-end", strconv.Itoa(ed.End), dash+"edit-text", ed.Text)
	}
	if m.cancelAfter > 0 {
		args = append(args, dash+"cancel-after-ns", strconv.FormatInt(m.cancelAfter.Nanoseconds(), 10))
	}
	if m.warm > 0 {
		args = append(args, dash+"warm-ns", strconv.FormatInt(m.warm.Nanoseconds(), 10))
	}
	if m.count {
		args = append(args, dash+"count-allocs")
	}
	if e.TS {
		return exec.Command(rn.Node, args...)
	}
	return exec.Command(rn.Bin, args...)
}

// RunOnce runs the entrant once, in a fresh process, on one input, which the file at inputPath
// holds, and classifies the outcome. It kills the process when it passes a cap: the wall cap, or
// the memory cap, which it watches by polling the resident size of the process.
func RunOnce(rn Runner, caps Caps, c Case, e Entrant, grammarPath, inputPath string, input []byte) (Run, error) {
	return runOnce(rn, caps, c, e, grammarPath, inputPath, input, mode{})
}

// RunWarm is RunOnce for a warm run: after the first parse, the runner repeats it for warm and
// reports the mean time of the repeats as ParseNs.
func RunWarm(rn Runner, caps Caps, c Case, e Entrant, grammarPath, inputPath string, input []byte, warm time.Duration) (Run, error) {
	r, err := runOnce(rn, caps, c, e, grammarPath, inputPath, input, mode{warm: warm})
	r.WarmNs = warm.Nanoseconds()
	return r, err
}

// RunCancel is RunOnce for a cancellation run: the runner cancels the parse's context cancelAfter
// after the parse starts, and the run records the time from the cancel to the parse's return.
func RunCancel(rn Runner, caps Caps, c Case, e Entrant, grammarPath, inputPath string, input []byte, cancelAfter time.Duration) (Run, error) {
	if e.NoContext {
		return Run{}, fmt.Errorf("%s takes no context", e.ID)
	}
	r, err := runOnce(rn, caps, c, e, grammarPath, inputPath, input, mode{cancelAfter: cancelAfter})
	r.CancelAfterNs = cancelAfter.Nanoseconds()
	return r, err
}

// RunCount counts the allocations of the entrant's parse of one input: a run like RunOnce, in a
// fresh process with the collector off and GOMEMLIMIT at the memory cap (countEnv). It returns
// the run, whose Count holds the counts. Only a Go entrant counts; a count run that completed
// without counts is a fault of the runner.
func RunCount(rn Runner, caps Caps, c Case, e Entrant, grammarPath, inputPath string, input []byte) (Run, error) {
	if e.TS {
		return Run{}, fmt.Errorf("%s does not count its allocations", e.ID)
	}
	r, err := runOnce(rn, caps, c, e, grammarPath, inputPath, input, mode{count: true})
	if err != nil {
		return r, err
	}
	if r.Count == nil {
		if r.Outcome != Runaway && r.Outcome != Crash {
			return r, fmt.Errorf("%s on %s: a count run that returned without counts", e.ID, c.ID)
		}
		r.Count = &Count{}
	}
	r.Count.Outcome, r.Count.Message, r.Count.WallNs = r.Outcome, r.Message, r.WallNs
	return r, nil
}

// countEnv returns the environment of a count run: the harness's, with the collector off and
// GOMEMLIMIT at the memory cap, in place of any setting of either.
func countEnv(caps Caps) []string {
	var env []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k != "GOGC" && k != "GOMEMLIMIT" {
			env = append(env, kv)
		}
	}
	return append(env, "GOGC=off", "GOMEMLIMIT="+strconv.FormatInt(caps.MemoryBytes, 10))
}

func runOnce(rn Runner, caps Caps, c Case, e Entrant, grammarPath, inputPath string, input []byte, m mode) (Run, error) {
	r := Run{Case: c.ID, Entrant: e.ID, InputBytes: len(input)}
	cmd := rn.command(c, e, grammarPath, inputPath, input, m)
	if m.count {
		cmd.Env = countEnv(caps)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return r, err
	}
	done := make(chan struct{})
	capHit := make(chan string, 1)
	go watch(cmd.Process.Pid, caps, start, done, capHit, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	close(done)
	r.WallNs = time.Since(start).Nanoseconds()
	if u, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		r.PeakBytes = maxrssBytes(u.Maxrss)
	}
	select {
	case cp := <-capHit:
		r.Outcome, r.Cap = Runaway, cp
		r.Message = "killed at the " + cp + " cap"
		return r, nil
	default:
	}
	code := cmd.ProcessState.ExitCode()
	if err != nil && (code == 64 || code == 65) {
		return r, fmt.Errorf("%w: %s on %s: %s", ErrSetup, e.ID, c.ID, strings.TrimSpace(stderr.String()))
	}
	var res runnerResult
	if err != nil || json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res) != nil || res.End == "" {
		r.Outcome = Crash
		r.Message = crashMessage(cmd, stderr.Bytes())
		return r, nil
	}
	r.End, r.ParseNs, r.Units, r.Message, r.CancelNs, r.Iterations = res.End, res.Ns, res.Units, res.Message, res.CancelNs, res.Iterations
	r.FirstNs, r.P50Ns, r.P99Ns, r.PrepareNs = res.FirstNs, res.P50Ns, res.P99Ns, res.PrepareNs
	if m.count {
		if res.AllocBytes == nil || res.Allocs == nil || res.Collections == nil {
			return r, fmt.Errorf("%s on %s: a count run without counts", e.ID, c.ID)
		}
		r.Count = &Count{Bytes: *res.AllocBytes, Allocs: *res.Allocs, Collections: *res.Collections}
	}
	switch res.End {
	case "limit", "canceled":
		r.Outcome = ControlledStop
	case "ok", "syntax-error":
		r.Outcome = Completes
		if (res.End == "ok") != c.Valid {
			r.Outcome = UnexpectedEnd
		}
	default:
		return r, fmt.Errorf("%s on %s: unknown end %q", e.ID, c.ID, res.End)
	}
	return r, nil
}

// watch kills the process when it passes the wall cap or the memory cap, and reports which.
func watch(pid int, caps Caps, start time.Time, done <-chan struct{}, capHit chan<- string, kill func()) {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(caps.Wall - time.Since(start))
	defer deadline.Stop()
	for {
		select {
		case <-done:
			return
		case <-deadline.C:
			capHit <- "wall"
			kill()
			return
		case <-tick.C:
			if rss, ok := residentBytes(pid); ok && rss > caps.MemoryBytes {
				capHit <- "memory"
				kill()
				return
			}
		}
	}
}

// residentBytes returns the resident size of a process, as ps reports it.
func residentBytes(pid int) (int64, bool) {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, false
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0, false
	}
	return kb << 10, true
}

// maxrssBytes converts ru_maxrss to bytes: darwin reports bytes, other systems kilobytes.
func maxrssBytes(v int64) int64 {
	if runtime.GOOS == "darwin" {
		return v
	}
	return v << 10
}

// crashMessage describes how a process ended abnormally, with the first line of what it printed
// that names the fault.
func crashMessage(cmd *exec.Cmd, stderr []byte) string {
	how := cmd.ProcessState.String()
	for _, line := range strings.Split(string(stderr), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "fatal error:") || strings.HasPrefix(line, "panic:") || strings.HasPrefix(line, "runtime:") {
			return how + ": " + line
		}
	}
	return how
}
