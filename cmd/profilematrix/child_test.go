package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestRetainedIgnoresOneOutlier builds the parsing program against a stand-in parser whose result
// holds 64 KiB and which keeps 1 MiB more of its own during one of the measured parses, as the
// runtime now and then does with a few kilobytes, and checks that the program reports what the
// results hold.
func TestRetainedIgnoresOneOutlier(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	dir := t.TempDir()
	// The program first asks of each of the two inputs whether it parses; the third call is the first
	// that is measured.
	const parser = `package gen

var (
	calls int
	own   []byte
)

// Not inlined, so that the result is on the heap, as a generated parser's is.
//
//go:noinline
func ParseValue(string) (any, error) {
	calls++
	if calls == 3 {
		own = make([]byte, 1<<20)
	}
	return make([]byte, 64<<10), nil
}
`
	for name, text := range map[string]string{
		"go.mod":     "module sizeprobe\n\ngo 1.27.1\n",
		"main.go":    benchMain,
		"gen/gen.go": parser,
		"one":        "a",
		"two":        "b",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", ".", "1x", "one", "two")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			t.Fatalf("%v\n%s", err, e.Stderr)
		}
		t.Fatal(err)
	}
	var m measurement
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// Two inputs of 64 KiB each, and the small box of each result.
	if m.Retained < 2*64<<10 || m.Retained > 2*64<<10+16<<10 {
		t.Errorf("retained = %d, want about %d", m.Retained, 2*64<<10)
	}
}
