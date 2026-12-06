package main

import (
	"runtime/debug"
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

// TestCountCountsTheParse checks that a count run prepares the parser first, outside the counts,
// and counts the heap allocations of the parse call alone, with the collections during it.
func TestCountCountsTheParse(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	var sink [][]byte
	ru := run{
		parse: func([]byte) Result { sink = append(sink, make([]byte, 1<<20)); return Result{Ns: 1, End: EndOK} },
		prepare: func() {
			for range 64 {
				sink = append(sink, make([]byte, 1<<20))
			}
		},
	}
	r := count(ru, nil)
	if r.AllocBytes == nil || r.Allocs == nil || r.Collections == nil {
		t.Fatalf("no counts: %+v", r)
	}
	// The parse allocates 1 MiB in one object and appends to the slice of the preparation, which
	// may grow it once; the 64 MiB of the preparation are not counted.
	if *r.AllocBytes < 1<<20 || *r.AllocBytes > 1<<20+64<<10 || *r.Allocs < 1 || *r.Allocs > 2 || *r.Collections != 0 {
		t.Errorf("counted %d B in %d allocations, %d collections; want 1 MiB in one or two, none", *r.AllocBytes, *r.Allocs, *r.Collections)
	}
	if len(sink) != 65 {
		t.Errorf("%d parses and preparations, want 64 then one parse", len(sink))
	}
}
