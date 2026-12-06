package main

import (
	"testing"
	"time"
)

// TestMeasurePreparesOnlySingleRuns checks that a single run prepares the parser once, before its
// timed parse, and records the time of it, and that a warm run does not prepare: its first parse is
// the first use of the parser.
func TestMeasurePreparesOnlySingleRuns(t *testing.T) {
	var events []string
	ru := run{
		parse: func([]byte) Result { events = append(events, "parse"); return Result{Ns: 1, End: EndOK} },
		prepare: func() {
			events = append(events, "prepare")
			time.Sleep(time.Millisecond)
		},
	}
	r := measure(ru, nil, 0)
	if len(events) != 2 || events[0] != "prepare" || events[1] != "parse" || r.PrepareNs < time.Millisecond.Nanoseconds() {
		t.Errorf("single run: events %v, prepareNs %d; want one prepare, timed, then the parse", events, r.PrepareNs)
	}
	events = nil
	r = measure(ru, nil, time.Millisecond)
	if len(events) < 2 || events[0] != "parse" || r.PrepareNs != 0 || r.Iterations == 0 {
		t.Fatalf("warm run: events %v, %+v; want parses only", events[:min(len(events), 3)], r)
	}
	for _, e := range events {
		if e != "parse" {
			t.Fatalf("warm run prepared: %v", events[:min(len(events), 3)])
		}
	}
	// An entrant without a preparation runs its parse alone.
	events = nil
	if r := measure(run{parse: ru.parse}, nil, 0); len(events) != 1 || r.PrepareNs != 0 {
		t.Errorf("no prepare: events %v, prepareNs %d", events, r.PrepareNs)
	}
}
