package probe

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"
	"time"
)

// cpuProfile records a CPU profile of this process.
func cpuProfile(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := pprof.StartCPUProfile(&b); err != nil {
		t.Fatal(err)
	}
	x := 1.0
	for start := time.Now(); time.Since(start) < 200*time.Millisecond; {
		x = math.Sqrt(x + 1)
	}
	pprof.StopCPUProfile()
	if x == 0 {
		t.Fatal("unreachable")
	}
	return b.Bytes()
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestPGOProfileAsTheGoCommand checks PGOProfile against the commands that the go command prints: the
// profile it names is the one the go command reads.
func TestPGOProfileAsTheGoCommand(t *testing.T) {
	a, b := string(cpuProfile(t)), string(cpuProfile(t))
	dir := writeFiles(t, map[string]string{
		"go.mod": "module p\n\ngo 1.27\n", "a.pprof": a, "b.pprof": b,
		"cmd/main.go": "package main\n\nfunc main() {}\n", "cmd/main_test.go": "package main\n", "cmd/default.pgo": a,
		"lib/lib.go": "package lib\n", "lib/lib_test.go": "package lib\n", "lib/default.pgo": a,
	})
	for _, c := range []struct {
		pkg     string
		goflags string
		args    []string
		file    string // the profile read, "" for none
	}{
		{"./cmd", "", nil, "cmd/default.pgo"},
		{"./lib", "", nil, ""},
		{"./cmd", "-pgo=off", nil, ""},
		{"./lib", "-pgo=b.pprof", nil, "b.pprof"},
		{"./cmd", "-pgo=off", []string{"-pgo=b.pprof"}, "b.pprof"},
		{"./cmd", "", []string{"-pgo", "b.pprof"}, "b.pprof"},
	} {
		env := []string{"GOFLAGS=" + c.goflags, "GOWORK=off"}
		got, err := PGOProfile(dir, env, c.pkg, c.args...)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", slices.Concat([]string{"test", "-c", "-a", "-n", "-o", "x.test"}, c.args, []string{c.pkg})...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		want := "off"
		if c.file != "" {
			want, err = PGOProfile(dir, []string{"GOFLAGS="}, ".", "-pgo="+c.file)
			if err != nil {
				t.Fatal(err)
			}
		}
		// The go command names the profile by its path, with links resolved or not.
		read := c.file != "" && strings.Contains(string(out), "/"+c.file)
		if got != want || read != (c.file != "") || c.file == "" && strings.Contains(string(out), "-pgoprofile=") {
			t.Errorf("%s GOFLAGS=%q %q: %s, the go command reads %q: %t", c.pkg, c.goflags, c.args, got, c.file, read)
		}
	}
}

// TestBuildsProfiles records binaries that the toolchain built with real profiles: the settings tell
// their profiles apart by content, wherever the files are.
func TestBuildsProfiles(t *testing.T) {
	a, b := string(cpuProfile(t)), string(cpuProfile(t))
	files := func(profile string) map[string]string {
		f := map[string]string{"go.mod": "module p\n\ngo 1.27\n", "main.go": "package main\n\nfunc main() {}\n"}
		if profile != "" {
			f["default.pgo"] = profile
		}
		return f
	}
	type built struct{ path, pgo string }
	build := func(profile string) built {
		dir := writeFiles(t, files(profile))
		env := []string{"GOFLAGS=", "GOWORK=off"}
		out := filepath.Join(dir, "bin")
		if _, err := ExecOut(dir, env, "go", "build", "-o", out, "."); err != nil {
			t.Fatal(err)
		}
		pgo, err := PGOProfile(dir, env, ".")
		if err != nil {
			t.Fatal(err)
		}
		return built{out, pgo}
	}
	withA, sameA, withB, none := build(a), build(a), build(b), build("")
	for _, c := range []struct {
		name  string
		allow []string
		other built
		lines int // 0: refused
	}{
		{"the same content elsewhere", nil, sameA, 1},
		{"another profile", nil, withB, 0},
		{"no profile", nil, none, 0},
		{"another profile, the toolchain allowed", []string{DiffGo}, withB, 0},
		{"another profile, allowed", []string{DiffPGO}, withB, 2},
		{"no profile, allowed", []string{DiffPGO}, none, 2},
	} {
		builds := Builds{Allow: c.allow}
		if err := builds.Add("head", "p", withA.path, withA.pgo); err != nil {
			t.Fatal(err)
		}
		err := builds.Add("base", "p", c.other.path, c.other.pgo)
		switch {
		case c.lines == 0 && (err == nil || !strings.Contains(err.Error(), "-build-diff pgo")):
			t.Errorf("%s: %v, want a refusal that names -build-diff pgo", c.name, err)
		case c.lines != 0 && (err != nil || len(builds.Lines()) != c.lines):
			t.Errorf("%s: %v %q, want %d lines", c.name, err, builds.Lines(), c.lines)
		case c.lines != 0 && !strings.Contains(builds.Lines()[0], "-pgo="+withA.pgo):
			t.Errorf("%s: %q does not record the profile", c.name, builds.Lines())
		}
	}
	// One toolchain runs the tests, so another one is its settings with another version.
	s, err := BuildSettings(withA.path, withA.pgo)
	if err != nil {
		t.Fatal(err)
	}
	other := append([]string{"go1.99"}, s[1:]...)
	for _, allow := range [][]string{nil, {DiffGo}} {
		builds := Builds{Allow: allow}
		if err := builds.add("head", "p", s); err != nil {
			t.Fatal(err)
		}
		if err := builds.add("base", "p", other); (err == nil) != (allow != nil) {
			t.Errorf("another toolchain, allowing %v: %v", allow, err)
		} else if err != nil && !strings.Contains(err.Error(), "-build-diff go ") {
			t.Errorf("another toolchain: %v, want a refusal that names -build-diff go", err)
		}
	}
}
