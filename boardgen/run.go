package boardgen

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/syntaxir/bench/board"
)

// Header is the provenance header of a results file of cmd/timed: its "# key: value" lines, the
// values of each key in their order.
type Header map[string][]string

// ReadHeader reads the header lines of a results file.
func ReadHeader(data []byte) Header {
	h := Header{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "# ")
		if !ok {
			continue
		}
		if k, v, ok := strings.Cut(line, ": "); ok && !strings.Contains(k, " ") {
			h[k] = append(h[k], v)
		}
	}
	return h
}

// One returns the value of a key that the header has once, or "".
func (h Header) One(k string) string {
	if len(h[k]) != 1 {
		return ""
	}
	return h[k][0]
}

// PartHeader is the header of one timed part of a capture, by the part's name.
type PartHeader struct {
	Name   string
	Header Header
}

// Repositories are the public addresses of the two repositories that a board names.
type Repositories struct {
	SyntaxIR, Harness string
}

// RunOf builds the Run section from the headers of the timed parts of a capture. Every part must
// have measured the same clean commits of SyntaxIR and of the harness on one machine with one
// environment, on mains power by the power guard; the window spans the parts' measurements. A
// part's rounds are the most that a value of it took, and its A/A geomean the analysis's. The parts
// keep their order.
func RunOf(parts []PartHeader, repos Repositories, rerun string) (board.Run, error) {
	if len(parts) == 0 {
		return board.Run{}, fmt.Errorf("no parts")
	}
	run := board.Run{SyntaxIR: board.Commit{Repository: repos.SyntaxIR}, Harness: board.Commit{Repository: repos.Harness}, Rerun: rerun}
	same := func(key string, into *string) error {
		v := parts[0].Header.One(key)
		for _, p := range parts {
			if got := p.Header.One(key); got != v {
				return fmt.Errorf("%s: %s %q, %s has %q", p.Name, key, got, parts[0].Name, v)
			}
		}
		if v == "" {
			return fmt.Errorf("the parts record no %s", key)
		}
		*into = v
		return nil
	}
	var cores, memory, gomaxprocs, gogc, gomemlimit, goexperiment string
	for _, f := range []struct {
		key  string
		into *string
	}{
		{"commit-sha", &run.SyntaxIR.Commit}, {"harness-sha", &run.Harness.Commit},
		{"hw", &run.Machine.Model}, {"cores", &cores}, {"memory", &memory}, {"os", &run.Machine.OS},
		{"go", &run.Toolchains.Go}, {"gomaxprocs", &gomaxprocs}, {"gogc", &gogc}, {"gomemlimit", &gomemlimit},
		{"goexperiment", &goexperiment},
	} {
		if err := same(f.key, f.into); err != nil {
			return board.Run{}, err
		}
	}
	run.Machine.CPU = run.Machine.Model
	var err error
	if run.Machine.Cores, err = strconv.Atoi(cores); err != nil {
		return board.Run{}, fmt.Errorf("cores %q: %w", cores, err)
	}
	if run.Machine.MemoryBytes, err = strconv.ParseInt(memory, 10, 64); err != nil {
		return board.Run{}, fmt.Errorf("memory %q: %w", memory, err)
	}
	run.Env = []string{"GOMAXPROCS=" + gomaxprocs, "GOGC=" + gogc, "GOMEMLIMIT=" + gomemlimit, "GOEXPERIMENT=" + goexperiment}
	var start, end time.Time
	for _, p := range parts {
		h := p.Header
		if strings.Contains(h.One("commit"), "uncommitted") || strings.Contains(h.One("harness"), "uncommitted") {
			return board.Run{}, fmt.Errorf("%s: measured with uncommitted changes", p.Name)
		}
		if pc := h.One("power-check"); pc != "ok" {
			return board.Run{}, fmt.Errorf("%s: power check %q", p.Name, pc)
		}
		if n := h.One("node"); n != "" {
			if run.Toolchains.Node != "" && run.Toolchains.Node != n {
				return board.Run{}, fmt.Errorf("%s: node %s, another part ran %s", p.Name, n, run.Toolchains.Node)
			}
			run.Toolchains.Node = n
		}
		s, err := time.Parse(time.RFC3339, h.One("started"))
		if err != nil {
			return board.Run{}, fmt.Errorf("%s: started: %w", p.Name, err)
		}
		e, err := time.Parse(time.RFC3339, h.One("ended"))
		if err != nil {
			return board.Run{}, fmt.Errorf("%s: ended: %w", p.Name, err)
		}
		if start.IsZero() || s.Before(start) {
			start = s
		}
		if e.After(end) {
			end = e
		}
		part := board.Part{Name: p.Name, Timed: true}
		for _, l := range h["rounds-taken"] {
			f := strings.Fields(l)
			if len(f) < 2 {
				return board.Run{}, fmt.Errorf("%s: rounds-taken %q", p.Name, l)
			}
			k, err := strconv.Atoi(f[1])
			if err != nil {
				return board.Run{}, fmt.Errorf("%s: rounds-taken %q", p.Name, l)
			}
			part.Rounds = max(part.Rounds, k)
		}
		if part.Rounds == 0 {
			return board.Run{}, fmt.Errorf("%s: no rounds-taken; a board's parts are measured under the continuation rule", p.Name)
		}
		aa, _, _ := strings.Cut(h.One("aa-geomean"), " ")
		if part.AAGeomean, err = strconv.ParseFloat(aa, 64); err != nil {
			return board.Run{}, fmt.Errorf("%s: aa-geomean %q", p.Name, h.One("aa-geomean"))
		}
		run.Parts = append(run.Parts, part)
	}
	run.Machine.Power = "ok"
	run.WindowStart, run.WindowEnd = start.Format(time.RFC3339), end.Format(time.RFC3339)
	return run, nil
}
