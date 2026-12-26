package freshproc

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/syntaxir/bench/internal/probe"
)

// Grammar is a grammar of the corpus.
type Grammar struct {
	// File is the grammar file, relative to the SyntaxIR checkout, or to the harness for a grammar
	// of the harness's own.
	File    string
	Harness bool
}

// Grammars are the grammars of the cases, by name: SyntaxIR's grammars of the board, and the
// recovering JSON of the harness's hostile corpus (hostile/grammars/json-recover.sxir).
var Grammars = map[string]Grammar{
	"json":         {File: "testdata/grammars/json/json.sxir"},
	"xml":          {File: "testdata/grammars/xml/xml.sxir"},
	"csv":          {File: "testdata/grammars/csv/csv.sxir"},
	"golang":       {File: "testdata/grammars/golang/golang.sxir"},
	"json-recover": {File: "hostile/grammars/json-recover.sxir", Harness: true},
}

// GrammarNames are the names of Grammars, in the order the generated parsers are written.
var GrammarNames = []string{"csv", "golang", "json", "json-recover", "xml"}

// Path returns the grammar file under the SyntaxIR checkout root or the harness.
func (g Grammar) Path(root, harness string) string {
	if g.Harness {
		return filepath.Join(harness, filepath.FromSlash(g.File))
	}
	return filepath.Join(root, filepath.FromSlash(g.File))
}

// pkgName is the name of the generated packages of a grammar: its name without hyphens.
func pkgName(grammar string) string { return strings.ReplaceAll(grammar, "-", "") }

// Entrant is a parser that the runs of this package run.
type Entrant struct {
	ID string
	// Grammars are the grammars it parses; nil means all of Grammars.
	Grammars []string
	// Units reports whether it reports compute units.
	Units bool
	// TS marks the generated TypeScript parser, which node runs.
	TS bool
	// NoContext marks a parser that takes no context, which cannot be canceled: the standard
	// library's, and a SyntaxIR parser generated without limit controls.
	NoContext bool
	// NoEdits marks a SyntaxIR parser built without Documents, which does not run the edit cases.
	// The standard library's parsers run them as parses of the edited input from scratch.
	NoEdits bool
}

// Runs reports whether the entrant runs the case.
func (e Entrant) Runs(c Case) bool {
	return e.Parses(c.Grammar) && !(c.Edit != nil && e.NoEdits)
}

// Parses reports whether the entrant parses the grammar.
func (e Entrant) Parses(grammar string) bool {
	if e.Grammars == nil {
		return true
	}
	for _, g := range e.Grammars {
		if g == grammar {
			return true
		}
	}
	return false
}

// Entrants are the entrants of the runs: SyntaxIR on each backend with its default limits,
// the generated Go parser also without them, and the standard library's parser of each grammar
// that it has one for.
var Entrants = []Entrant{
	{ID: "syntaxir/go/closure", Units: true},
	{ID: "syntaxir/go/vm-recursive", Units: true},
	{ID: "syntaxir/go/vm-iterative", Units: true},
	{ID: "syntaxir/go/generated", Units: true},
	{ID: "syntaxir/go/generated/limits-off", NoEdits: true, NoContext: true},
	{ID: "syntaxir/ts/generated", Units: true, TS: true},
	{ID: "go-stdlib/encoding-json", Grammars: []string{"json", "json-recover"}, NoContext: true},
	{ID: "go-stdlib/json-valid", Grammars: []string{"json", "json-recover"}, NoContext: true},
	{ID: "go-stdlib/encoding-xml", Grammars: []string{"xml"}, NoContext: true},
	{ID: "go-stdlib/encoding-csv", Grammars: []string{"csv"}, NoContext: true},
	{ID: "go-stdlib/go-parser", Grammars: []string{"golang"}, NoContext: true},
}

// EntrantByID returns the entrant with the id, or false.
func EntrantByID(id string) (Entrant, bool) {
	for _, e := range Entrants {
		if e.ID == id {
			return e, true
		}
	}
	return Entrant{}, false
}

const runnerModule = "github.com/syntaxir/bench/parserun"

// Prepare builds the runners into work. It copies the parserun module of the harness at harness,
// with a go.work that resolves syntaxir.dev/sxir to the SyntaxIR checkout at root, generates the Go
// parsers of Grammars there with that checkout's sxir (generatedVariants), writes generated.go to
// register them, builds the command and runs its tests. It generates the TypeScript parsers of
// Grammars, with and without Documents, for node, the program that runs them.
func Prepare(harness, root, work, node string) (Runner, error) {
	// The go command finds the go.work of its directory by the real path of the directory, which
	// differs from a path through a symbolic link (the system's temporary directory on macOS); with
	// GOWORK under the linked path it then takes the module for one outside the workspace.
	if err := os.MkdirAll(work, 0o755); err != nil {
		return Runner{}, err
	}
	work, err := filepath.EvalSymlinks(work)
	if err != nil {
		return Runner{}, err
	}
	rn := Runner{Node: node, TSScript: filepath.Join(harness, "scripts", "parserun-ts.mjs"), TSDir: filepath.Join(work, "ts")}
	dir := filepath.Join(work, "parserun")
	for _, d := range []string{dir, rn.TSDir} {
		if err := os.RemoveAll(d); err != nil {
			return rn, err
		}
	}
	if err := copyTree(filepath.Join(harness, "parserun"), dir); err != nil {
		return rn, err
	}
	workFile := fmt.Sprintf("go 1.27.1\n\nuse (\n\t.\n\t%q\n)\n\nreplace syntaxir.dev/sxir v0.0.0 => %q\n", root, root)
	if err := os.WriteFile(filepath.Join(dir, "go.work"), []byte(workFile), 0o644); err != nil {
		return rn, err
	}
	// The runners are built with the checkout's build flags.
	flags, err := probe.BuildFlags(root)
	if err != nil {
		return rn, err
	}
	build := []string{"GOWORK=" + filepath.Join(dir, "go.work"), "GOFLAGS=" + flags}
	env := append(os.Environ(), build...)
	run := func(args ...string) error {
		cmd := exec.Command("go", args...)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	sxir := filepath.Join(work, "sxir.bin")
	if err := run("build", "-o", sxir, "syntaxir.dev/sxir/cmd/sxir"); err != nil {
		return rn, err
	}
	gen := func(args ...string) error {
		cmd := exec.Command(sxir, append([]string{"gen"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("sxir gen %s: %w\n%s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	for _, g := range GrammarNames {
		src := Grammars[g].Path(root, harness)
		for _, v := range generatedVariants {
			pkg := "gen/" + pkgName(g) + v.suffix
			if err := gen(append([]string{"-g", src, "-module", runnerModule + "/" + pkg, "-lib", "import", "-o", pkg}, v.flags...)...); err != nil {
				return rn, err
			}
		}
		for _, v := range tsVariants {
			if err := gen(append([]string{"-lang", "ts", "-g", src, "-o", filepath.Join(rn.TSDir, pkgName(g)+v.suffix)}, v.flags...)...); err != nil {
				return rn, err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "generated.go"), []byte(generatedSource()), 0o644); err != nil {
		return rn, err
	}
	rn.Bin = filepath.Join(work, "parserun.bin")
	if err := run("build", "-o", rn.Bin, "."); err != nil {
		return rn, err
	}
	if rn.PGO, err = probe.PGOProfile(dir, build, "."); err != nil {
		return rn, err
	}
	// The runner's own tests, which need the checkout and so run here rather than with the
	// harness's: what a run times, and that only a single run prepares the parser.
	if err := run("test", "."); err != nil {
		return rn, err
	}
	return rn, nil
}

// tsVariants are the TypeScript parsers generated from each grammar: the default parser, and the
// default parser with Documents for the edit cases.
var tsVariants = []struct {
	suffix string
	flags  []string
}{{"", nil}, {"doc", []string{"-document"}}}

// generatedVariants are the parsers generated from each grammar: the default parser, the parser
// without limit controls, and the default parser with Documents, which the edit cases use and which
// is kept apart so that the other cases run the parser that the board's other parts measure.
var generatedVariants = []struct {
	suffix string
	flags  []string
}{{"", nil}, {"nolimits", []string{"-no-limits"}}, {"doc", []string{"-document"}}}

// generatedSource returns generated.go of the runner: the generated parsers registered as the
// entrants syntaxir/go/generated and syntaxir/go/generated/limits-off.
func generatedSource() string {
	var imp, lim, nolim strings.Builder
	for _, g := range GrammarNames {
		p := pkgName(g)
		for _, v := range generatedVariants {
			fmt.Fprintf(&imp, "\tg%s%s %q\n", p, v.suffix, runnerModule+"/gen/"+p+v.suffix)
		}
		fmt.Fprintf(&lim, "\t\t%q: {parse: func(s string, o ...sxirruntime.ParseOption) error { _, err := g%s.Parse(s, o...); return err }, newDocument: g%sdoc.NewDocument},\n", g, p, p)
		fmt.Fprintf(&nolim, "\t\t%q: {parse: func(s string, o ...sxirruntime.ParseOption) error { _, err := g%snolimits.Parse(s, o...); return err }},\n", g, p)
	}
	return fmt.Sprintf(`// Code generated by freshproc.Prepare of the harness. DO NOT EDIT.

package main

import (
%s
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func init() {
	entrants["syntaxir/go/generated"] = generatedEntrant(map[string]target{
%s	}, true)
	entrants["syntaxir/go/generated/limits-off"] = generatedEntrant(map[string]target{
%s	}, false)
}
`, imp.String(), lim.String(), nolim.String())
}

// copyTree copies the regular files under from to to.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
}
