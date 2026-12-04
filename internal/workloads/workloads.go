// Package workloads reads the description of the timed workloads that a SyntaxIR checkout exports:
// its bench package writes, with
//
//	SXIR_BENCH_EXPORT=DIR go test ./bench -run '^TestExportWorkloads$'
//
// the manifest DIR/manifest.json and the inputs it names. The harness measures these grammars and
// inputs with these generation options, so that it measures what the checkout's own benchmarks
// measure without importing the packages that make them.
package workloads

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Version is the version of the manifest's format that this package reads.
const Version = 1

// Manifest is the description of the workloads, read from a directory that holds it and its inputs.
type Manifest struct {
	Version int `json:"version"`
	// Go are the workloads of the checkout's Go benchmarks (BenchmarkParse and the benchmarks that
	// share its table), by the names of their rows. A checkout that predates them exports none.
	Go []Go `json:"go"`
	// DocumentLines is the size in lines of the documents of the checkout's Document edit
	// benchmark; 0 from a checkout that predates it. Documents are those documents by the names of
	// the benchmark's rows; none from a checkout that predates them.
	DocumentLines int        `json:"documentLines"`
	Documents     []Document `json:"documents"`
	// TS are the workloads measured on the generated TypeScript parsers.
	TS []TS `json:"ts"`
	// Matrix are the rows of the language-grammar matrix.
	Matrix []Row `json:"matrix"`
	// Settings are the per-setting variants: each optimization flag of the checkout set against each
	// profile. A checkout that predates them exports none.
	Settings []Setting `json:"settings"`
	// Dir is the directory of the manifest, which the paths of the inputs are relative to.
	Dir string `json:"-"`
}

// Go is a workload of the checkout's Go benchmarks: a grammar of the checkout and the full-size
// input of the benchmarks' rows of that name.
type Go struct {
	Name    string `json:"name"`
	Grammar string `json:"grammar"` // relative to the root of the checkout
	Input   string `json:"input"`   // relative to the manifest's directory
	// Partial says that the input has syntax errors that the parse recovers from.
	Partial bool `json:"partial,omitempty"`
}

// Document is a document of the Document edit benchmark: its grammar and the text that each row of
// the name opens before its edits.
type Document struct {
	Name    string `json:"name"`
	Grammar string `json:"grammar"` // relative to the root of the checkout
	Input   string `json:"input"`   // relative to the manifest's directory
}

// TS is a workload of a generated TypeScript parser: a grammar of the checkout and an input.
type TS struct {
	Name    string `json:"name"`
	Grammar string `json:"grammar"` // relative to the root of the checkout
	Input   string `json:"input"`   // relative to the manifest's directory
}

// Row is a row of the language-grammar matrix: a grammar generated with the options Gen followed by
// Extra, and measured by Program on its inputs.
type Row struct {
	Name    string   `json:"name"`
	Grammar string   `json:"grammar"` // relative to the root of the checkout
	Gen     []string `json:"gen"`
	Extra   []string `json:"extra,omitempty"`
	// Program is parse (ParseValue on every input), incremental (one-digit edits of record 25000 of
	// a long CSV file with the generated Document) or stream (ParseStream of a long CSV file).
	Program string   `json:"program"`
	Inputs  []string `json:"inputs"` // relative to the manifest's directory
}

// Setting is a flag of the checkout set against a profile: the unit of the per-setting timing.
type Setting struct {
	Profile string `json:"profile"`
	Flag    string `json:"flag"`
	// Value is 0 where the profile turns the flag on, and otherwise the value that turns it on.
	Value int `json:"value"`
	// State is the flag's state in the checkout's catalog: adopted, opt-in or experiment.
	State string `json:"state"`
	// Args are the options of sxir gen, added to those of a row, that build the variant. They start
	// with -optimize and the profile, which alone build the profile's own parser.
	Args []string `json:"args"`
	// Go says whether the flag reaches the generated Go parsers and keeps their output, so that a
	// timing of them measures it.
	Go bool `json:"go"`
}

// Programs are the measuring programs that a row may name.
var Programs = []string{"parse", "incremental", "stream"}

// Export runs the export of the checkout at root into dir and reads the manifest. The go command
// runs with the environment of this process; env adds variables (for example GOWORK=off).
func Export(root, dir string, env ...string) (*Manifest, error) {
	cmd := exec.Command("go", "test", "./bench", "-run", "^TestExportWorkloads$", "-count=1")
	cmd.Dir = root
	cmd.Env = append(append(os.Environ(), env...), "SXIR_BENCH_EXPORT="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("exporting the workloads of %s (go test ./bench -run TestExportWorkloads): %w\n%s", root, err, out)
	}
	return Load(dir)
}

// Load reads the manifest of dir and checks it: its version, the programs of its rows and that every
// input it names exists.
func Load(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	m := &Manifest{}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "manifest.json"), err)
	}
	if m.Version != Version {
		return nil, fmt.Errorf("the workload manifest has version %d; this harness reads version %d", m.Version, Version)
	}
	m.Dir = dir
	var inputs []string
	goNames := map[string]bool{}
	for _, w := range m.Go {
		if goNames[w.Name] {
			return nil, fmt.Errorf("the workload manifest has the Go workload %s twice", w.Name)
		}
		goNames[w.Name] = true
		inputs = append(inputs, w.Input)
	}
	for _, w := range m.TS {
		inputs = append(inputs, w.Input)
	}
	names := map[string]bool{}
	for _, r := range m.Matrix {
		if names[r.Name] {
			return nil, fmt.Errorf("the workload manifest has row %s twice", r.Name)
		}
		names[r.Name] = true
		if !slices.Contains(Programs, r.Program) {
			return nil, fmt.Errorf("row %s: unknown program %q", r.Name, r.Program)
		}
		if len(r.Inputs) == 0 {
			return nil, fmt.Errorf("row %s has no inputs", r.Name)
		}
		inputs = append(inputs, r.Inputs...)
	}
	settings := map[string]bool{}
	for _, v := range m.Settings {
		key := v.Profile + " " + v.Flag
		if settings[key] {
			return nil, fmt.Errorf("the workload manifest has the setting %s of profile %s twice", v.Flag, v.Profile)
		}
		settings[key] = true
		if len(v.Args) < 2 || v.Args[0] != "-optimize" || v.Args[1] != v.Profile {
			return nil, fmt.Errorf("setting %s of profile %s: the options %q do not start with -optimize %s", v.Flag, v.Profile, v.Args, v.Profile)
		}
	}
	for _, in := range inputs {
		if _, err := os.Stat(m.Path(in)); err != nil {
			return nil, fmt.Errorf("the workload manifest names a missing input: %w", err)
		}
	}
	return m, nil
}

// Path returns the path of an input that the manifest names.
func (m *Manifest) Path(rel string) string { return filepath.Join(m.Dir, filepath.FromSlash(rel)) }

// Input is an input of the manifest by its size and SHA-256, which a capture records so that a
// board can state the size of every contest's input and a reader can check that it is the same input.
type Input struct {
	Name   string
	Bytes  int64
	SHA256 string // lowercase hex
}

// String returns the input as a capture's header records it: NAME BYTES sha256:HEX.
func (in Input) String() string { return fmt.Sprintf("%s %d sha256:%s", in.Name, in.Bytes, in.SHA256) }

// ParseInput reads an input from its String form.
func ParseInput(s string) (Input, error) {
	f := strings.Fields(s)
	if len(f) != 3 || !strings.HasPrefix(f[2], "sha256:") {
		return Input{}, fmt.Errorf("input %q: want NAME BYTES sha256:HEX", s)
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil || n < 0 {
		return Input{}, fmt.Errorf("input %q: bad size", s)
	}
	h := strings.TrimPrefix(f[2], "sha256:")
	if len(h) != 64 || strings.Trim(h, "0123456789abcdef") != "" {
		return Input{}, fmt.Errorf("input %q: bad SHA-256", s)
	}
	return Input{Name: f[0], Bytes: n, SHA256: h}, nil
}

// Describe returns the size and SHA-256 of the input of the manifest named rel, under name.
func (m *Manifest) Describe(name, rel string) (Input, error) {
	return DescribeFile(name, m.Path(rel))
}

// DescribeFile returns the size and SHA-256 of the input file at path, under a name.
func DescribeFile(name, path string) (Input, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Input{}, err
	}
	sum := sha256.Sum256(data)
	return Input{Name: name, Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}, nil
}

// Row returns the matrix row of a name.
func (m *Manifest) Row(name string) (Row, bool) {
	for _, r := range m.Matrix {
		if r.Name == name {
			return r, true
		}
	}
	return Row{}, false
}

// Profiles lists the profiles of the settings in the manifest's order.
func (m *Manifest) Profiles() []string {
	var names []string
	for _, v := range m.Settings {
		if !slices.Contains(names, v.Profile) {
			names = append(names, v.Profile)
		}
	}
	return names
}

// RowNames lists the names of the matrix rows in the manifest's order.
func (m *Manifest) RowNames() []string {
	var names []string
	for _, r := range m.Matrix {
		names = append(names, r.Name)
	}
	return names
}
