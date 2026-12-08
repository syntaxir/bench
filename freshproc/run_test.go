package freshproc

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/stats"
)

// fakeRunner writes a shell script that behaves as the runner does for the entrant it is given.
func fakeRunner(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "runner")
	script := `#!/bin/sh
case "$*" in *-count-allocs*)
	case "$2" in
	ok) echo "{\"ns\":1,\"end\":\"ok\",\"allocBytes\":4096,\"allocs\":7,\"collections\":0,\"message\":\"GOGC=$GOGC GOMEMLIMIT=$GOMEMLIMIT\"}" ;;
	drift|near) n=$(cat "$0.$2" 2>/dev/null || echo 0); echo $((n + 1)) > "$0.$2"
		step=100; [ "$2" = near ] && step=1
		echo "{\"ns\":1,\"end\":\"ok\",\"allocBytes\":$(( 4096 + n * step * 160 )),\"allocs\":$(( 7 + n * step )),\"collections\":0}" ;;
	gc) echo '{"ns":1,"end":"ok","allocBytes":9000,"allocs":9,"collections":3}' ;;
	gcsecond) n=$(cat "$0.$2" 2>/dev/null || echo 0); echo $((n + 1)) > "$0.$2"
		echo "{\"ns\":1,\"end\":\"ok\",\"allocBytes\":4096,\"allocs\":7,\"collections\":$n}" ;;
	flip) echo '{"ns":1,"end":"syntax-error","allocBytes":1,"allocs":1,"collections":0}' ;;
	bare) echo '{"ns":1,"end":"ok"}' ;;
	hangcount) exec sleep 30 ;;
	esac
	exit 0 ;;
esac
case "$2" in
drift|near|gc|gcsecond|flip|bare|hangcount) echo '{"ns":1500,"end":"ok"}' ;;
tally) echo x >> "$0.tally"; echo '{"ns":1500,"end":"ok"}' ;;
gate) [ -f "$0.pass" ] || kill -SEGV $$; echo '{"ns":1500,"end":"ok"}' ;;
flaky) n=$(cat "$0.flaky" 2>/dev/null || echo 0); echo $((n + 1)) > "$0.flaky"
	[ $((n % 2)) -eq 0 ] && kill -SEGV $$
	echo '{"ns":1500,"end":"ok"}' ;;
ok) echo '{"ns":1500,"end":"ok","units":42,"prepareNs":90000}' ;;
warm) echo "{\"ns\":800,\"end\":\"ok\",\"iterations\":1234,\"firstNs\":5000,\"p50Ns\":790,\"p99Ns\":1500,\"message\":\"$*\"}" ;;
jitter) echo "{\"ns\":$(( $$ % 997 + 1000 )),\"end\":\"ok\"}" ;;
wild) echo "{\"ns\":$(( $$ * 7919 % 1000 * 2 + 1000 )),\"end\":\"ok\"}" ;;
syntax) echo '{"ns":900,"end":"syntax-error","message":"unexpected token"}' ;;
limit) echo '{"ns":700,"end":"limit","message":"limit exceeded: Depth"}' ;;
strange) echo '{"ns":1,"end":"maybe"}' ;;
panic) echo 'panic: boom' >&2; echo 'goroutine 1 [running]:' >&2; exit 2 ;;
silent) exit 0 ;;
signal) kill -SEGV $$ ;;
hang) exec sleep 30 ;;
args) echo "{\"ns\":1,\"end\":\"ok\",\"message\":\"$*\"}" ;;
cancel) echo '{"ns":120000000,"end":"canceled","message":"context canceled","cancelNs":2500}' ;;
setup) echo 'parserun: no such grammar' >&2; exit 65 ;;
*/*) echo '{"ns":800,"end":"ok","iterations":10}' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestRunOnceOutcomes(t *testing.T) {
	bin := fakeRunner(t)
	caps := Caps{Wall: 2 * time.Second, MemoryBytes: 4 << 30, InputBytes: 1 << 20}
	valid := Case{ID: "valid", Valid: true}
	invalid := Case{ID: "invalid", Valid: false}
	cases := []struct {
		entrant string
		c       Case
		caps    Caps
		outcome string
		end     string
		capName string
		message string
	}{
		{"ok", valid, caps, Completes, "ok", "", ""},
		{"ok", invalid, caps, UnexpectedEnd, "ok", "", ""},
		{"syntax", invalid, caps, Completes, "syntax-error", "", "unexpected token"},
		{"syntax", valid, caps, UnexpectedEnd, "syntax-error", "", "unexpected token"},
		{"limit", valid, caps, ControlledStop, "limit", "", "limit exceeded: Depth"},
		{"panic", valid, caps, Crash, "", "", "panic: boom"},
		{"silent", valid, caps, Crash, "", "", "exit status 0"},
		{"signal", valid, caps, Crash, "", "", "segmentation fault"},
		{"hang", valid, Caps{Wall: 300 * time.Millisecond, MemoryBytes: 4 << 30}, Runaway, "", "wall", "killed at the wall cap"},
		{"hang", valid, Caps{Wall: 5 * time.Second, MemoryBytes: 1}, Runaway, "", "memory", "killed at the memory cap"},
	}
	for _, tc := range cases {
		t.Run(tc.entrant+"/"+tc.c.ID+"/"+tc.capName, func(t *testing.T) {
			r, err := RunOnce(Runner{Bin: bin}, tc.caps, tc.c, Entrant{ID: tc.entrant}, "g", "in", make([]byte, 10))
			if err != nil {
				t.Fatal(err)
			}
			if r.Outcome != tc.outcome || r.End != tc.end || r.Cap != tc.capName {
				t.Errorf("got %+v, want outcome %s end %q cap %q", r, tc.outcome, tc.end, tc.capName)
			}
			if !strings.Contains(r.Message, tc.message) {
				t.Errorf("message %q, want it to contain %q", r.Message, tc.message)
			}
			if r.Case != tc.c.ID || r.Entrant != tc.entrant || r.InputBytes != 10 || r.WallNs <= 0 {
				t.Errorf("record %+v", r)
			}
			if tc.outcome == Runaway && r.WallNs > (tc.caps.Wall+2*time.Second).Nanoseconds() {
				t.Errorf("killed after %v, the wall cap is %v", time.Duration(r.WallNs), tc.caps.Wall)
			}
		})
	}
	r, err := RunOnce(Runner{Bin: bin}, caps, valid, Entrant{ID: "ok"}, "g", "in", make([]byte, 10))
	if err != nil || r.ParseNs != 1500 || r.PrepareNs != 90000 || r.Units == nil || *r.Units != 42 || r.PeakBytes <= 0 {
		t.Errorf("ok run: %+v, %v", r, err)
	}
}

func TestRunOncePassesTheCaseOptions(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Valid: true, Missing: 7, Edit: replaceAt(3, "2")}
	r, err := RunOnce(Runner{Bin: bin}, DefaultCaps, c, Entrant{ID: "args"}, "g.sxir", "in", []byte("[1,1,1]"))
	if err != nil {
		t.Fatal(err)
	}
	want := "-entrant args -grammar g.sxir -input in -missing 7 -edit-start 3 -edit-end 4 -edit-text 2"
	if r.Message != want {
		t.Errorf("arguments %q, want %q", r.Message, want)
	}
}

func TestRunnerCommand(t *testing.T) {
	rn := Runner{Bin: "/w/parserun.bin", Node: "node", TSScript: "/h/scripts/parserun-ts.mjs", TSDir: "/w/ts"}
	c := Case{ID: "c", Grammar: "json-recover", Missing: 3, Edit: replaceAt(3, "2")}
	in := []byte("[1,1,1]")
	ts := rn.command(c, Entrant{ID: "syntaxir/ts/generated", TS: true}, "/g/json-recover.sxir", "in", in, mode{})
	want := "node --experimental-strip-types /h/scripts/parserun-ts.mjs --module /w/ts/jsonrecoverdoc/parser.ts --input in --missing 3 --edit-start 3 --edit-end 4 --edit-text 2"
	if got := strings.Join(ts.Args, " "); got != want {
		t.Errorf("TypeScript run:\n%s\nwant\n%s", got, want)
	}
	c.Edit = nil
	goRun := rn.command(c, Entrant{ID: "syntaxir/go/closure"}, "/g/json-recover.sxir", "in", in, mode{})
	want = "/w/parserun.bin -entrant syntaxir/go/closure -grammar /g/json-recover.sxir -input in -missing 3"
	if got := strings.Join(goRun.Args, " "); got != want {
		t.Errorf("Go run:\n%s\nwant\n%s", got, want)
	}
	ts = rn.command(c, Entrant{ID: "syntaxir/ts/generated", TS: true}, "/g/json-recover.sxir", "in", in, mode{})
	if !strings.Contains(strings.Join(ts.Args, " "), "/w/ts/jsonrecover/parser.ts") {
		t.Errorf("a parse case runs the parser without Documents: %v", ts.Args)
	}
	goRun = rn.command(c, Entrant{ID: "syntaxir/go/closure"}, "/g/json-recover.sxir", "in", in, mode{warm: time.Second})
	if got := strings.Join(goRun.Args, " "); !strings.HasSuffix(got, " -warm-ns 1000000000") {
		t.Errorf("warm Go run: %s", got)
	}
	ts = rn.command(c, Entrant{ID: "syntaxir/ts/generated", TS: true}, "/g/json-recover.sxir", "in", in, mode{cancelAfter: time.Millisecond})
	if got := strings.Join(ts.Args, " "); !strings.HasSuffix(got, " --cancel-after-ns 1000000") {
		t.Errorf("TypeScript cancellation run: %s", got)
	}
}

func TestRunWarm(t *testing.T) {
	bin := fakeRunner(t)
	r, err := RunWarm(Runner{Bin: bin}, Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30}, Case{ID: "c", Valid: true}, Entrant{ID: "warm"}, "g", "in", []byte("x"), 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != Completes || r.ParseNs != 800 || r.Iterations != 1234 || r.WarmNs != 300e6 || r.FirstNs != 5000 || r.P50Ns != 790 || r.P99Ns != 1500 {
		t.Errorf("warm run %+v", r)
	}
	if !strings.Contains(r.Message, "-warm-ns 300000000") {
		t.Errorf("the runner was not asked for a warm run: %q", r.Message)
	}
}

func TestRunCancel(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Valid: true}
	r, err := RunCancel(Runner{Bin: bin}, DefaultCaps, c, Entrant{ID: "cancel"}, "g", "in", []byte("x"), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != ControlledStop || r.End != "canceled" || r.CancelNs == nil || *r.CancelNs != 2500 || r.CancelAfterNs != 100e6 {
		t.Errorf("cancellation run: %+v", r)
	}
	r, err = RunCancel(Runner{Bin: bin}, DefaultCaps, c, Entrant{ID: "args"}, "g", "in", []byte("x"), 100*time.Millisecond)
	if err != nil || !strings.HasSuffix(r.Message, "-cancel-after-ns 100000000") {
		t.Errorf("arguments %q, %v", r.Message, err)
	}
	if _, err := RunCancel(Runner{Bin: bin}, DefaultCaps, c, Entrant{ID: "std", NoContext: true}, "g", "in", []byte("x"), time.Millisecond); err == nil {
		t.Error("a cancellation run of a parser without a context")
	}
}

func TestRunOnceRefusesHarnessFaults(t *testing.T) {
	bin := fakeRunner(t)
	if _, err := RunOnce(Runner{Bin: bin}, DefaultCaps, Case{ID: "c"}, Entrant{ID: "setup"}, "g", "in", []byte{0}); !errors.Is(err, ErrSetup) {
		t.Errorf("setup failure: %v, want ErrSetup", err)
	}
	if _, err := RunOnce(Runner{Bin: bin}, DefaultCaps, Case{ID: "c"}, Entrant{ID: "strange"}, "g", "in", []byte{0}); err == nil || !strings.Contains(err.Error(), "unknown end") {
		t.Errorf("unknown end: %v", err)
	}
}

func TestSweepEndsALadderAtARunaway(t *testing.T) {
	bin := fakeRunner(t)
	root := t.TempDir()
	var runs []Run
	s := Sweep{Runner: Runner{Bin: bin}, Root: root, Harness: root, Caps: Caps{Wall: 200 * time.Millisecond, MemoryBytes: 4 << 30, InputBytes: 8 << 10},
		Dir: t.TempDir(), Emit: func(r Run) error { runs = append(runs, r); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	if err := s.Run([]Case{c}, []Entrant{{ID: "hang"}, {ID: "ok"}, {ID: "panic", Grammars: []string{"xml"}}}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range runs {
		got = append(got, r.Entrant+":"+r.Outcome)
	}
	want := "hang:runaway ok:completes ok:completes ok:completes ok:completes"
	if strings.Join(got, " ") != want {
		t.Errorf("runs %v, want %s", got, want)
	}
	if runs[len(runs)-1].InputBytes != 8<<10 {
		t.Errorf("last rung %d, want %d", runs[len(runs)-1].InputBytes, 8<<10)
	}
}

// TestSweepEndsALadderAtAnUnexpectedEnd checks that an entrant's ladder ends at its first
// unexpected end, while another entrant's goes on up the ladder.
func TestSweepEndsALadderAtAnUnexpectedEnd(t *testing.T) {
	bin := fakeRunner(t)
	root := t.TempDir()
	var got []string
	s := Sweep{Runner: Runner{Bin: bin}, Root: root, Harness: root, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30, InputBytes: 4 << 10},
		Dir: t.TempDir(), Emit: func(r Run) error {
			got = append(got, fmt.Sprintf("%s:%d:%s", r.Entrant, r.InputBytes, r.Outcome))
			return nil
		}}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return make([]byte, n) }}
	if err := s.Run([]Case{c}, []Entrant{{ID: "syntax"}, {ID: "ok"}}); err != nil {
		t.Fatal(err)
	}
	want := "syntax:1024:unexpected-end ok:1024:completes ok:2048:completes ok:4096:completes"
	if strings.Join(got, " ") != want {
		t.Errorf("runs %v, want %s", got, want)
	}
}

// TestSweepRecordsInputs checks that the sweep and the timed part record the line of every input
// they write, before its runs, with the size and SHA-256 of the bytes that the runs parse.
func TestSweepRecordsInputs(t *testing.T) {
	bin := fakeRunner(t)
	root := t.TempDir()
	var log []string
	s := Sweep{Runner: Runner{Bin: bin}, Root: root, Harness: root, Caps: Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30, InputBytes: 2 << 10},
		Dir: t.TempDir(), Emit: func(r Run) error { log = append(log, fmt.Sprintf("run %d", r.InputBytes)); return nil },
		RecordInput: func(line string) error { log = append(log, "input "+line); return nil }}
	c := Case{ID: "c", Grammar: "json", Valid: true, Make: func(n int) []byte { return bytes.Repeat([]byte("a"), n) }}
	if err := s.Run([]Case{c}, []Entrant{{ID: "ok"}}); err != nil {
		t.Fatal(err)
	}
	digest := func(n int) string {
		sum := sha256.Sum256(bytes.Repeat([]byte("a"), n))
		return fmt.Sprintf("input c %d sha256:%x", n, sum)
	}
	want := []string{digest(1024), "run 1024", digest(2048), "run 2048"}
	if !slices.Equal(log, want) {
		t.Errorf("sweep log %q, want %q", log, want)
	}
	log = nil
	if err := s.Timed(Runner{Bin: bin}, stats.BoardContinuation, []Unit{{c, Entrant{ID: "ok"}, 1024}}, 0); err != nil {
		t.Fatal(err)
	}
	if len(log) == 0 || log[0] != digest(1024) || slices.Index(log[1:], digest(1024)) >= 0 {
		t.Errorf("timed log %q: want the input's line once, first", log)
	}
}

// TestRunCount checks that a count run runs with the collector off and GOMEMLIMIT at the memory cap,
// whatever the harness's environment sets, and reads the counts: exact when no collection ran.
func TestRunCount(t *testing.T) {
	bin := fakeRunner(t)
	t.Setenv("GOGC", "100")
	t.Setenv("GOMEMLIMIT", "1MiB")
	caps := Caps{Wall: 2 * time.Second, MemoryBytes: 3 << 30, InputBytes: 1 << 20}
	c := Case{ID: "c", Valid: true}
	count := func(entrant string, caps Caps) (Run, error) {
		return RunCount(Runner{Bin: bin}, caps, c, Entrant{ID: entrant}, "g", "in", make([]byte, 10))
	}
	r, err := count("ok", caps)
	if err != nil {
		t.Fatal(err)
	}
	want := Count{Outcome: Completes, Bytes: 4096, Allocs: 7, Message: fmt.Sprintf("GOGC=off GOMEMLIMIT=%d", 3<<30)}
	if r.Count != nil {
		if r.Count.WallNs <= 0 || r.Count.WallNs != r.WallNs {
			t.Errorf("count wall %d, run wall %d", r.Count.WallNs, r.WallNs)
		}
		r.Count.WallNs = 0
	}
	if r.Count == nil || *r.Count != want || !r.Count.Clean() {
		t.Errorf("count %+v, want %+v, exact", r.Count, want)
	}
	if r, err := count("gc", caps); err != nil || r.Count.Clean() || r.Count.Collections != 3 {
		t.Errorf("a parse with collections: %+v, %v; want a count that is not exact", r.Count, err)
	}
	if r, err := count("hangcount", Caps{Wall: 300 * time.Millisecond, MemoryBytes: 4 << 30}); err != nil || r.Count == nil || r.Count.Outcome != Runaway || r.Count.Clean() {
		t.Errorf("a count run at the wall cap: %+v, %v; want a runaway count, not exact", r.Count, err)
	}
	if _, err := count("bare", caps); err == nil {
		t.Error("a count run that returned without counts was accepted")
	}
	if _, err := RunCount(Runner{Bin: bin}, caps, c, Entrant{ID: "ok", TS: true}, "g", "in", nil); err == nil {
		t.Error("a TypeScript entrant counted its allocations")
	}
}

// TestSweepCounts checks that the sweep counts the allocations of every completed run of a Go
// entrant, and only those, twice on its sample, and that it refuses counts that differ between
// the two runs of a sampled rung and a count run that ends otherwise than the sweep's run.
func TestSweepCounts(t *testing.T) {
	bin := fakeRunner(t)
	root := t.TempDir()
	caps := Caps{Wall: 5 * time.Second, MemoryBytes: 4 << 30, InputBytes: 8 << 10}
	// The TypeScript entrant's runner, which node runs: one that completes.
	node := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(node, []byte("#!/bin/sh\necho '{\"ns\":1,\"end\":\"ok\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sweep := func(c Case, es ...Entrant) ([]Run, error) {
		var runs []Run
		s := Sweep{Runner: Runner{Bin: bin, Node: node}, Root: root, Harness: root, Caps: caps, Dir: t.TempDir(),
			Emit: func(r Run) error { runs = append(runs, r); return nil }}
		return runs, s.Run([]Case{c}, es)
	}
	mk := func(n int) []byte { return make([]byte, n) }
	// A case whose 1 KB rung is in the sample of both entrants, and some that are not.
	var id string
	for i := 0; id == ""; i++ {
		if k := fmt.Sprint("c", i); Sampled(k, "ok", 1024) && Sampled(k, "drift", 1024) {
			id = k
		}
	}
	runs, err := sweep(Case{ID: id, Grammar: "json", Valid: true, Make: mk}, Entrant{ID: "ok"}, Entrant{ID: "syntax"}, Entrant{ID: "gc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		switch {
		case r.Outcome != Completes:
			if r.Count != nil {
				t.Errorf("%s %d: a count of a run that ended %s", r.Entrant, r.InputBytes, r.Outcome)
			}
		case r.Count == nil:
			t.Errorf("%s %d: no count of a completed run", r.Entrant, r.InputBytes)
		case r.Count.Repeated != (Sampled(id, r.Entrant, r.InputBytes) && r.Count.Clean()):
			t.Errorf("%s %d: repeated %v, sampled %v", r.Entrant, r.InputBytes, r.Count.Repeated, Sampled(id, r.Entrant, r.InputBytes))
		case r.Entrant == "gc" && r.Count.Clean():
			t.Errorf("gc %d: a count with collections is clean", r.InputBytes)
		}
	}
	// countAt returns the count of the run at 1 KB.
	countAt := func(runs []Run) *Count {
		for _, r := range runs {
			if r.InputBytes == 1024 {
				return r.Count
			}
		}
		return nil
	}
	// Counts 100 allocations apart on a sampled rung, on the try and the retry, are a fault: the
	// count is kept, not clean, and the sweep goes on.
	runs, err = sweep(Case{ID: id, Grammar: "json", Valid: true, Make: mk}, Entrant{ID: "drift"})
	if c := countAt(runs); err != nil || c == nil || c.Clean() || !c.Fault || !strings.Contains(c.Unclean, "do not agree") || c.Allocs != 207 {
		t.Errorf("counts 100 allocations apart on a sampled rung: %v, %+v; want the retry's first count with a fault", err, c)
	}
	// Counts an allocation and 160 B apart agree, and the sweep keeps the first.
	near := Entrant{ID: "near"}
	for i := 0; !Sampled(id, near.ID, 1024); i++ {
		id = fmt.Sprint("n", i)
	}
	runs, err = sweep(Case{ID: id, Grammar: "json", Valid: true, Make: mk}, near)
	if err != nil || runs[0].Count == nil || !runs[0].Count.Repeated || runs[0].Count.Allocs != 7 {
		t.Errorf("counts that agree: %v, %+v", err, runs[0].Count)
	}
	// A sampled rung whose second count ran a collection is near the memory cap, not a fault: the
	// count is kept, not clean, without a retry.
	second := Entrant{ID: "gcsecond"}
	for i := 0; !Sampled(id, second.ID, 1024); i++ {
		id = fmt.Sprint("g", i)
	}
	runs, err = sweep(Case{ID: id, Grammar: "json", Valid: true, Make: mk}, second)
	if c := countAt(runs); err != nil || c == nil || c.Clean() || c.Fault || c.Unclean != "one count ran a collection: 4096 B in 7 allocations, then 1 collection" {
		t.Errorf("a clean count, then one with a collection, on a sampled rung: %v, %+v", err, c)
	}
	// A count run that ends otherwise than the sweep's, on the try and the retry, is a fault.
	runs, err = sweep(Case{ID: "c", Grammar: "json", Valid: true, Make: mk}, Entrant{ID: "flip"})
	if c := countAt(runs); err != nil || c == nil || c.Clean() || !c.Fault || !strings.Contains(c.Unclean, "the count run ended syntax-error") {
		t.Errorf("a count run that ended otherwise: %v, %+v", err, c)
	}
	if runs, err := sweep(Case{ID: "c", Grammar: "json", Valid: true, Make: mk}, Entrant{ID: "ok", TS: true}); err != nil || len(runs) != 4 || runs[0].Outcome != Completes || runs[0].Count != nil {
		t.Errorf("a TypeScript entrant: %v, %+v; want no count", err, runs)
	}
}

// TestCountsAgree checks the agreement of two counts of one parse: within the relative tolerance,
// or within the slack of allocations.
func TestCountsAgree(t *testing.T) {
	for _, tc := range []struct {
		b1, a1, b2, a2 uint64
		want           bool
	}{
		{8568, 23, 8408, 22, true},                         // one allocation of 160 B on a small parse
		{14055000, 100038, 14054984, 100038, true},         // 16 B of map growth
		{7407016, 8665, 7449648, 8671, true},               // a map's extra table: 6 allocations, 43 KB
		{1000, 10, 1000, 26, true},                         // 16 allocations: the slack
		{1000, 10, 1000, 27, false},                        // 17 allocations, over 1%
		{1 << 30, 1000000, 1<<30 + 1<<20, 1010000, true},   // 1 MiB and 1% of each: the tolerance
		{1 << 30, 1000000, 1<<30 + 11<<20, 1000000, false}, // 11 MiB, over 1% of the bytes
		{1 << 30, 1000000, 1 << 30, 1011000, false},        // over 1% of the allocations
		{100, 1, 100 + 64<<10, 1, true},                    // 64 KiB: the byte slack
		{100, 1, 101 + 64<<10, 1, false},
		{1000, 99990, 1000, 101000, true},    // exactly 1% of the larger count of allocations
		{1000, 99989, 1000, 101000, false},   // just over 1% of the allocations
		{9999000, 1, 10100000, 1, true},      // exactly 1% of the larger count of bytes, above the byte slack
		{9998999, 1, 10100000, 1, false},     // just over 1% of the bytes
		{1000, 10, 1000 + 64<<10, 26, true},  // both slacks at once
		{1000, 10, 1001 + 64<<10, 10, false}, // bytes alone do not agree
		{1000, 10, 1000, 27, false},          // allocations alone do not agree
	} {
		// The agreement is symmetric: either count may come first.
		if got := CountsAgree(tc.b1, tc.a1, tc.b2, tc.a2); got != tc.want {
			t.Errorf("CountsAgree(%d, %d, %d, %d) = %v, want %v", tc.b1, tc.a1, tc.b2, tc.a2, got, tc.want)
		}
		if got := CountsAgree(tc.b2, tc.a2, tc.b1, tc.a1); got != tc.want {
			t.Errorf("CountsAgree(%d, %d, %d, %d) = %v, want %v", tc.b2, tc.a2, tc.b1, tc.a1, got, tc.want)
		}
	}
}

// TestCountBounds pins the rule of CountsAgree to the words that the board's texts and record 089
// state, so that a change of CountAllocSlack, CountByteSlack or CountTolerance fails here and is made
// with the texts.
func TestCountBounds(t *testing.T) {
	if got := CountAllocBound(); got != "max(16, 1%)" {
		t.Errorf("CountAllocBound() = %q, want max(16, 1%%)", got)
	}
	if got := CountByteBound(); got != "max(64 KiB, 1%)" {
		t.Errorf("CountByteBound() = %q, want max(64 KiB, 1%%)", got)
	}
	if got := CountPercentOf(); got != "1% of the larger count" {
		t.Errorf("CountPercentOf() = %q, want 1%% of the larger count", got)
	}
}

// TestSampledIsATenth checks that the sample of the count runs is about a tenth of the rungs.
func TestSampledIsATenth(t *testing.T) {
	n := 0
	for i := range 2000 {
		if Sampled(fmt.Sprint("case", i%37), fmt.Sprint("entrant", i/37), 1024<<(i%17)) {
			n++
		}
	}
	if n < 140 || n > 260 {
		t.Errorf("%d of 2000 rungs sampled, want about 200", n)
	}
}

func TestEntrantRuns(t *testing.T) {
	edit := Case{Grammar: "json", Edit: replaceAt(3, "2")}
	parse := Case{Grammar: "json"}
	for _, tc := range []struct {
		e          Entrant
		edit, json bool
	}{
		{Entrant{ID: "a"}, true, true},
		{Entrant{ID: "b", NoEdits: true}, false, true},
		{Entrant{ID: "c", Grammars: []string{"xml"}}, false, false},
	} {
		if got := tc.e.Runs(edit); got != tc.edit {
			t.Errorf("%s runs an edit case: %v", tc.e.ID, got)
		}
		if got := tc.e.Runs(parse); got != tc.json {
			t.Errorf("%s runs a JSON case: %v", tc.e.ID, got)
		}
	}
}

func TestGeneratedSource(t *testing.T) {
	src := generatedSource()
	for _, g := range GrammarNames {
		if _, ok := Grammars[g]; !ok {
			t.Errorf("%s has no grammar file", g)
		}
		p := pkgName(g)
		for _, want := range []string{runnerModule + "/gen/" + p + `"`, runnerModule + "/gen/" + p + `nolimits"`, runnerModule + "/gen/" + p + `doc"`,
			`"` + g + `": {parse: func`, "newDocument: g" + p + "doc.NewDocument"} {
			if !strings.Contains(src, want) {
				t.Errorf("generated.go lacks %s", want)
			}
		}
	}
	if len(GrammarNames) != len(Grammars) {
		t.Errorf("GrammarNames %v and Grammars differ", GrammarNames)
	}
}

// replaceAt returns an edit that replaces the byte at i with text.
func replaceAt(i int, text string) func([]byte) Edit {
	return func([]byte) Edit { return Edit{Start: i, End: i + 1, Text: text} }
}
