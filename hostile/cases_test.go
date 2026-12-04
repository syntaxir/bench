package hostile

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"slices"
	"testing"
)

// stdAccepts reports whether the standard library parser of a grammar accepts the input, and false
// for a grammar without one.
func stdAccepts(grammar string, in []byte) (accepts, has bool) {
	switch grammar {
	case "json":
		return json.Valid(in), true
	case "xml":
		d := xml.NewDecoder(bytes.NewReader(in))
		for {
			_, err := d.Token()
			if errors.Is(err, io.EOF) {
				return true, true
			}
			if err != nil {
				return false, true
			}
		}
	case "csv":
		_, err := csv.NewReader(bytes.NewReader(in)).ReadAll()
		return err == nil, true
	case "golang":
		_, err := parser.ParseFile(token.NewFileSet(), "x.go", in, parser.SkipObjectResolution)
		return err == nil, true
	}
	return false, false
}

// stdLenient are the cases whose inputs are outside the grammar's language but which the standard
// library accepts: encoding/json replaces invalid UTF-8 in strings instead of rejecting it, which
// RFC 8259 does not allow.
var stdLenient = map[string]bool{"json-invalid-utf8": true}

// TestCases checks every case: a known family and grammar, unique ids, inputs within the size
// bounds at every rung of a ladder to 64 KB, the same input twice, and validity as the standard
// library parser of the grammar judges it at 1 and 4 KB.
func TestCases(t *testing.T) {
	families := map[string]bool{}
	for _, f := range Families {
		families[f.ID] = true
	}
	ids := map[string]bool{}
	for _, c := range Cases {
		if !families[c.Family] {
			t.Errorf("%s: unknown family %q", c.ID, c.Family)
		}
		if ids[c.ID] {
			t.Errorf("%s: duplicate id", c.ID)
		}
		ids[c.ID] = true
		for _, n := range Ladder(64 << 10) {
			in := c.Make(n)
			if len(in) > n || len(in) < n/2 {
				t.Errorf("%s at %d: %d bytes", c.ID, n, len(in))
			}
			if !bytes.Equal(in, c.Make(n)) {
				t.Errorf("%s at %d: not deterministic", c.ID, n)
			}
		}
		for _, n := range []int{1 << 10, 4 << 10} {
			if ok, has := stdAccepts(c.Grammar, c.Make(n)); has && ok != (c.Valid || stdLenient[c.ID]) {
				t.Errorf("%s at %d: the standard library accepts it: %v, the case says valid: %v", c.ID, n, ok, c.Valid)
			}
		}
	}
}

func TestLadder(t *testing.T) {
	if got := Ladder(64 << 20); len(got) != 17 || got[0] != 1024 || got[16] != 64<<20 {
		t.Fatalf("Ladder(64 MB) = %v", got)
	}
	if !slices.IsSorted(Ladder(1 << 20)) {
		t.Fatal("not ascending")
	}
}
