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
}
