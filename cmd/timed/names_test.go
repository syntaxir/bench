package main

import "testing"

// TestSavedLabels checks that the benchmark names of earlier revisions, which a base arm built from
// such a revision prints, map to their current names, and that current names stay as they are.
func TestSavedLabels(t *testing.T) {
	for in, want := range map[string]string{
		"Parse/Arith_Pratt/closure/codepoints":         "Parse/Arith_OperatorsRule/closure/codepoints",
		"Prepare/json/pegoc/parse/bytecode":            "Prepare/json/sxirc/parse/bytecode", // keep-old-name: a label as saved before the rename
		"Parse/Arith_OperatorsRule/closure/codepoints": "Parse/Arith_OperatorsRule/closure/codepoints",
	} {
		if got := savedLabel(in); got != want {
			t.Errorf("savedLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
