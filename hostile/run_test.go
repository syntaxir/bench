package hostile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRunner writes a shell script that behaves as the runner does for the entrant it is given.
func fakeRunner(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "runner")
	script := `#!/bin/sh
case "$2" in
ok) echo '{"ns":1500,"end":"ok","units":42}' ;;
warm) echo "{\"ns\":800,\"end\":\"ok\",\"iterations\":1234,\"message\":\"$*\"}" ;;
jitter) echo "{\"ns\":$(( $$ % 997 + 1000 )),\"end\":\"ok\"}" ;;
syntax) echo '{"ns":900,"end":"syntax-error","message":"unexpected token"}' ;;
limit) echo '{"ns":700,"end":"limit","message":"limit exceeded: Depth"}' ;;
strange) echo '{"ns":1,"end":"maybe"}' ;;
panic) echo 'panic: boom' >&2; echo 'goroutine 1 [running]:' >&2; exit 2 ;;
silent) exit 0 ;;
signal) kill -SEGV $$ ;;
hang) exec sleep 30 ;;
args) echo "{\"ns\":1,\"end\":\"ok\",\"message\":\"$*\"}" ;;
cancel) echo '{"ns":120000000,"end":"canceled","message":"context canceled","cancelNs":2500}' ;;
setup) echo 'hostilerun: no such grammar' >&2; exit 65 ;;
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
		entrant    string
		c          Case
		caps       Caps
		outcome    string
		end        string
		unexpected bool
		capName    string
		message    string
	}{
		{"ok", valid, caps, Completes, "ok", false, "", ""},
		{"ok", invalid, caps, Completes, "ok", true, "", ""},
		{"syntax", invalid, caps, Completes, "syntax-error", false, "", "unexpected token"},
		{"syntax", valid, caps, Completes, "syntax-error", true, "", "unexpected token"},
		{"limit", valid, caps, ControlledStop, "limit", false, "", "limit exceeded: Depth"},
		{"panic", valid, caps, Crash, "", false, "", "panic: boom"},
		{"silent", valid, caps, Crash, "", false, "", "exit status 0"},
		{"signal", valid, caps, Crash, "", false, "", "segmentation fault"},
		{"hang", valid, Caps{Wall: 300 * time.Millisecond, MemoryBytes: 4 << 30}, Runaway, "", false, "wall", "killed at the wall cap"},
		{"hang", valid, Caps{Wall: 5 * time.Second, MemoryBytes: 1}, Runaway, "", false, "memory", "killed at the memory cap"},
	}
	for _, tc := range cases {
		t.Run(tc.entrant+"/"+tc.c.ID+"/"+tc.capName, func(t *testing.T) {
			r, err := RunOnce(Runner{Bin: bin}, tc.caps, tc.c, Entrant{ID: tc.entrant}, "g", "in", make([]byte, 10))
			if err != nil {
				t.Fatal(err)
			}
			if r.Outcome != tc.outcome || r.End != tc.end || r.Unexpected != tc.unexpected || r.Cap != tc.capName {
				t.Errorf("got %+v, want outcome %s end %q unexpected %v cap %q", r, tc.outcome, tc.end, tc.unexpected, tc.capName)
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
	if err != nil || r.ParseNs != 1500 || r.Units == nil || *r.Units != 42 || r.PeakBytes <= 0 {
		t.Errorf("ok run: %+v, %v", r, err)
	}
}

func TestRunOncePassesTheCaseOptions(t *testing.T) {
	bin := fakeRunner(t)
	c := Case{ID: "c", Valid: true, Missing: 7, Edit: middle('1', "2")}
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
	rn := Runner{Bin: "/w/hostilerun.bin", Node: "node", TSScript: "/h/scripts/hostile-ts.mjs", TSDir: "/w/ts"}
	c := Case{ID: "c", Grammar: "json-recover", Missing: 3, Edit: middle('1', "2")}
	in := []byte("[1,1,1]")
	ts := rn.command(c, Entrant{ID: "syntaxir/ts/generated", TS: true}, "/g/json-recover.sxir", "in", in, mode{})
	want := "node --experimental-strip-types /h/scripts/hostile-ts.mjs --module /w/ts/jsonrecoverdoc/parser.ts --input in --missing 3 --edit-start 3 --edit-end 4 --edit-text 2"
	if got := strings.Join(ts.Args, " "); got != want {
		t.Errorf("TypeScript run:\n%s\nwant\n%s", got, want)
	}
	c.Edit = nil
	goRun := rn.command(c, Entrant{ID: "syntaxir/go/closure"}, "/g/json-recover.sxir", "in", in, mode{})
	want = "/w/hostilerun.bin -entrant syntaxir/go/closure -grammar /g/json-recover.sxir -input in -missing 3"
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
	if r.Outcome != Completes || r.ParseNs != 800 || r.Iterations != 1234 || r.WarmNs != 300e6 {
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

func TestDefaultCancellation(t *testing.T) {
	c, ok := CaseByID(DefaultCancellation.Case)
	if !ok || !c.Valid || c.Edit != nil || DefaultCancellation.Runs < 6 || DefaultCancellation.InputBytes > DefaultCaps.InputBytes {
		t.Errorf("cancellation %+v on case %+v", DefaultCancellation, c)
	}
	var cancelable int
	for _, e := range Entrants {
		if !e.NoContext && e.Runs(c) {
			cancelable++
		}
	}
	if cancelable != 5 {
		t.Errorf("%d entrants take a context on %s, want the five SyntaxIR backends with limits", cancelable, c.ID)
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

func TestEntrantRuns(t *testing.T) {
	edit := Case{Grammar: "json", Edit: middle('1', "2")}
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
	for _, c := range Cases {
		if _, ok := Grammars[c.Grammar]; !ok {
			t.Errorf("%s: grammar %q is not in Grammars", c.ID, c.Grammar)
		}
	}
}
