package scaling

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"testing"

	"github.com/syntaxir/bench/freshproc"
)

// stdAccepts reports whether the standard library parser of a grammar accepts the input.
func stdAccepts(t *testing.T, grammar string, in []byte) error {
	switch grammar {
	case "json":
		var v any
		return json.Unmarshal(in, &v)
	case "xml":
		d := xml.NewDecoder(bytes.NewReader(in))
		for {
			_, err := d.Token()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	case "csv":
		_, err := csv.NewReader(bytes.NewReader(in)).ReadAll()
		return err
	case "golang":
		_, err := parser.ParseFile(token.NewFileSet(), "x.go", in, parser.SkipObjectResolution)
		return err
	}
	t.Fatalf("no standard-library parser of %s", grammar)
	return nil
}

// TestCases checks every case on its ladder up to 1 MB: a known grammar, deterministic inputs of at
// most the rung's size and at least half of it, and inputs that the standard library accepts.
func TestCases(t *testing.T) {
	grammars := map[string]bool{}
	for _, c := range Cases {
		if _, ok := freshproc.Grammars[c.Grammar]; !ok {
			t.Errorf("%s: unknown grammar %q", c.ID, c.Grammar)
		}
		if grammars[c.Grammar] {
			t.Errorf("%s: a second case on %s", c.ID, c.Grammar)
		}
		grammars[c.Grammar] = true
		if !c.Valid || c.Family != Family || c.Edit != nil || c.Missing != 0 {
			t.Errorf("%s: not an ordinary valid case: %+v", c.ID, c)
		}
		if got, ok := CaseByID(c.ID); !ok || got.ID != c.ID {
			t.Errorf("CaseByID(%s) = %v", c.ID, ok)
		}
		for _, n := range freshproc.Ladder(1 << 20) {
			in := c.Make(n)
			if len(in) > n || len(in) < n/2 {
				t.Errorf("%s at %d: %d bytes", c.ID, n, len(in))
			}
			if !bytes.Equal(in, c.Make(n)) {
				t.Errorf("%s at %d: not deterministic", c.ID, n)
			}
			if err := stdAccepts(t, c.Grammar, in); err != nil {
				t.Errorf("%s at %d: the standard library rejects it: %v", c.ID, n, err)
			}
		}
	}
	if len(Cases) != 4 {
		t.Errorf("%d cases, want one per grammar of the board", len(Cases))
	}
	if _, ok := CaseByID("nope"); ok {
		t.Error("an unknown case was found")
	}
}
