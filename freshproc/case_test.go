package freshproc

import (
	"slices"
	"testing"
)

func TestEditApply(t *testing.T) {
	in := []byte("[1,1,1]")
	if got := string((Edit{Start: 3, End: 4, Text: "2"}).Apply(in)); got != "[1,2,1]" {
		t.Errorf("replace: %s", got)
	}
	if got := string((Edit{Start: 2, End: 2, Text: ",22"}).Apply(in)); got != "[1,22,1,1]" {
		t.Errorf("insert: %s", got)
	}
	if string(in) != "[1,1,1]" {
		t.Errorf("Apply changed its input: %s", in)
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
