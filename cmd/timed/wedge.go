package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/syntaxir/bench/internal/workloads"
)

// wedgeModule is the module of the wedge benchmark of this repository (wedge/), which compares the
// parsers that SyntaxIR generates with those of other Go parser generators.
const wedgeModule = "github.com/syntaxir/bench/wedge"

// wedgeSuites are the benchmarks of the wedge part.
var wedgeSuites = []goSuite{{pkg: ".", pattern: "^BenchmarkWedge$", wedge: true}}

// prepareWedge lays out the wedge of an arm (head or base) and generates its parsers.
func prepareWedge(c *timedConfig, arm string) error {
	if err := layoutWedge(c, arm); err != nil {
		return err
	}
	return generateWedge(c, arm)
}

// layoutWedge copies the wedge module into the work directory for an arm, with a go.work that
// resolves syntaxir.dev/sxir to the arm's checkout. The go command can then name its packages and
// their profiles.
func layoutWedge(c *timedConfig, arm string) error {
	dir := filepath.Join(c.work, "wedge", arm)
	if err := copyTree(filepath.Join(c.harness, "wedge"), dir); err != nil {
		return err
	}
	work := wedgeWork(c.srcRoot(arm))
	return os.WriteFile(filepath.Join(dir, "go.work"), []byte(work), 0o644)
}

// generateWedge regenerates the parsers of the laid-out wedge of an arm with go generate: the SyntaxIR parsers with the arm's sxir command, so that each arm measures the
// parsers that its own generator writes. The other tools' parsers are regenerated at the versions
// that wedge/go.mod pins, which leaves them as they are.
func generateWedge(c *timedConfig, arm string) error {
	dir := filepath.Join(c.work, "wedge", arm)
	fmt.Fprintf(os.Stderr, "generating the wedge parsers for %s\n", arm)
	if _, err := execOut(dir, []string{"GOWORK=" + filepath.Join(dir, "go.work")}, "go", "generate", "."); err != nil {
		return fmt.Errorf("generating the wedge parsers for %s: %w", arm, err)
	}
	return nil
}

// wedgeWork returns the go.work of a copy of the wedge that resolves syntaxir.dev/sxir to the
// checkout root. The wedge's go.mod requires syntaxir.dev/sxir at v0.0.0, which no proxy serves,
// and the go command reads the go.mod of that version to load the module graph even when the
// workspace uses the checkout; the replace gives it the checkout's.
func wedgeWork(root string) string {
	return fmt.Sprintf("go 1.27.1\n\nuse (\n\t.\n\t%q\n)\n\nreplace syntaxir.dev/sxir v0.0.0 => %q\n", root, root)
}

// recordWedgeInputs writes the inputs of the wedge's benchmark from head's copy of the wedge, which
// prepareWedge generated, and records each as an input line named wedge/GRAMMAR/SIZE.
func recordWedgeInputs(c *timedConfig, prov *provenance) error {
	dir := filepath.Join(c.work, "wedge", armHead)
	out := filepath.Join(c.work, "wedge", "inputs")
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	env := []string{"GOWORK=" + filepath.Join(dir, "go.work"), "WEDGE_INPUTS=" + out}
	if _, err := execOut(dir, env, "go", "test", "-count=1", "-run", "^TestWriteInputs$", "."); err != nil {
		return fmt.Errorf("writing the wedge inputs: %w", err)
	}
	files, err := filepath.Glob(filepath.Join(out, "*-*.txt"))
	if err != nil || len(files) == 0 {
		return fmt.Errorf("the wedge wrote no inputs into %s", out)
	}
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".txt")
		i := strings.LastIndex(base, "-") // GRAMMAR-SIZE; a size name has no hyphen
		g, size := base[:i], base[i+1:]
		in, err := workloads.DescribeFile("wedge/"+g+"/"+size, f)
		if err != nil {
			return err
		}
		prov.extra = append(prov.extra, "input: "+in.String())
	}
	return nil
}
