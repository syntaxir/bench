package freshproc

import "testing"

// TestReadRuns reads the lines of runs, past a header.
func TestReadRuns(t *testing.T) {
	runs, err := ReadRuns([]byte(`# corpus: hostile
{"case":"a","entrant":"e","inputBytes":1024,"outcome":"completes","wallNs":5,"peakBytes":7,"units":3}

{"case":"a","entrant":"e","inputBytes":2048,"outcome":"runaway","wallNs":10000000000,"peakBytes":7,"cap":"wall"}
# ended: 2026-12-05T10:00:00Z
`))
	if err != nil || len(runs) != 2 || *runs[0].Units != 3 || runs[1].Cap != "wall" {
		t.Errorf("runs %+v, %v", runs, err)
	}
	if _, err := ReadRuns([]byte("{\n")); err == nil {
		t.Error("a broken line was accepted")
	}
	// A record of the earlier format, which marked an unexpected end beside the outcome completes,
	// is refused rather than read as a completed run.
	old := `{"case":"a","entrant":"e","inputBytes":1024,"outcome":"completes","end":"syntax-error","unexpected":true,"wallNs":5,"peakBytes":7}`
	if _, err := ReadRuns([]byte(old)); err == nil {
		t.Error("a record with an unknown field was accepted")
	}
	if _, err := ReadRuns([]byte(`{"case":"a","entrant":"e","inputBytes":1024,"outcome":"finished","wallNs":5,"peakBytes":7}`)); err == nil {
		t.Error("an unknown outcome was accepted")
	}
	runs, err = ReadRuns([]byte(`{"case":"a","entrant":"e","inputBytes":1024,"outcome":"unexpected-end","end":"syntax-error","wallNs":5,"peakBytes":7}`))
	if err != nil || len(runs) != 1 || runs[0].Outcome != UnexpectedEnd {
		t.Errorf("an unexpected end: %+v, %v", runs, err)
	}
}
