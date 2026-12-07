package boardgen

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/stats"
)

// Part is the results of one timed part of the capture, by its name for board.PlaceRow, with the
// allocation counts of its rows from the alloc part; Allocs is nil for a part whose rows have none.
type Part struct {
	Name   string
	Rows   map[string]map[string]*Series
	Allocs map[string]Alloc
}

// Timed returns the timed value of a row's head series against its control: the median with its
// interval and the A/A ratio, noisy when the ratio is further from 1 than the limit. It returns a
// marker value when the head has too few rounds for an interval.
func Timed(head, control []float64) board.Value {
	m := stats.Median(head)
	lo, hi, ok := stats.MedianCI(head, stats.Confidence)
	if len(head) == 0 || !ok {
		return board.Value{Marker: board.MarkerNotMeasured}
	}
	v := board.Value{Value: &m, Kind: board.KindTimed, Lo: &lo, Hi: &hi, Rounds: len(head)}
	if len(control) > 0 {
		aa := stats.Median(control) / m
		v.AA = &aa
		v.Noisy = math.Abs(aa-1) > stats.BoardContinuation.AALimit
	}
	return v
}

// throughput returns the bytes per second of a time over inputBytes, the interval of a timed time
// the inverse of the time's.
func throughput(t board.Value, inputBytes int64) board.Value {
	if t.Value == nil {
		return board.Value{Marker: t.Marker}
	}
	per := func(ns *float64) *float64 {
		if ns == nil {
			return nil
		}
		x := float64(inputBytes) / *ns * 1e9
		return &x
	}
	return board.Value{Value: per(t.Value), Kind: t.Kind, Lo: per(t.Hi), Hi: per(t.Lo), AA: t.AA, Noisy: t.Noisy, Rounds: t.Rounds}
}

// Alloc is the allocated bytes and allocations of one operation of a row, as the alloc part counts
// them with the collector off: counted values (board.KindCounted).
type Alloc struct{ Bytes, Allocs int64 }

// ReadAllocs reads the alloc part's results (results-alloc.txt): after each "part: NAME" line, a line
// per row in benchfmt with its B/op and allocs/op. It returns the counts by part and row.
func ReadAllocs(data []byte) (map[string]map[string]Alloc, error) {
	out := map[string]map[string]Alloc{}
	part := ""
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		if v, ok := strings.CutPrefix(line, "part: "); ok {
			part = strings.TrimSpace(v)
			if out[part] != nil {
				return nil, fmt.Errorf("alloc: part %s twice", part)
			}
			out[part] = map[string]Alloc{}
			continue
		}
		f := strings.Fields(line)
		if part == "" || len(f) != 6 || f[3] != "B/op" || f[5] != "allocs/op" {
			return nil, fmt.Errorf("alloc: line %q: want NAME N BYTES B/op ALLOCS allocs/op after a part line", line)
		}
		bytes, err1 := strconv.ParseInt(f[2], 10, 64)
		allocs, err2 := strconv.ParseInt(f[4], 10, 64)
		if err1 != nil || err2 != nil || bytes < 0 || allocs < 0 {
			return nil, fmt.Errorf("alloc: line %q: counts", line)
		}
		name := procs.ReplaceAllString(f[0], "")
		if _, dup := out[part][name]; dup {
			return nil, fmt.Errorf("alloc: %s %s twice", part, name)
		}
		out[part][name] = Alloc{bytes, allocs}
	}
	return out, nil
}

// allocValues returns a row's allocated bytes and allocations from its part's counts: counted values,
// or the marker not-yet-measured for a part that has no counts (the TypeScript part).
func allocValues(part Part, name string) (bytes, allocs board.Value, err error) {
	if part.Allocs == nil {
		m := board.Value{Marker: board.MarkerNotYetMeasured}
		return m, m, nil
	}
	a, ok := part.Allocs[name]
	if !ok {
		return board.Value{}, board.Value{}, fmt.Errorf("%s %s: no allocation counts", part.Name, name)
	}
	b, n := float64(a.Bytes), float64(a.Allocs)
	return board.Value{Value: &b, Kind: board.KindCounted}, board.Value{Value: &n, Kind: board.KindCounted}, nil
}

// Leaderboard builds the contests from the timed parts: every row that board.PlaceRow places, in
// its contest, with its time, throughput, rank, tie and comparison with the fastest. inputBytes
// gives the size of a contest's input. Allocated bytes and allocations are the part's counts
// (allocValues). A row whose entrant references gives on its grammar
// (see References) is a reference row, never ranked.
func Leaderboard(parts []Part, inputBytes func(board.ContestKey) (int64, error), references map[[2]string]string) ([]board.Contest, error) {
	type row struct {
		p             board.Placement
		time          board.Value
		bytes, allocs board.Value
	}
	byContest := map[board.ContestKey][]row{}
	var keys []board.ContestKey
	for _, part := range parts {
		for _, name := range slices.Sorted(maps.Keys(part.Rows)) {
			p, ok := board.PlaceRow(part.Name, name)
			if !ok {
				continue
			}
			if leaves, ref := references[[2]string{p.Contest.Grammar, p.Entrant}]; ref {
				// A reference by its own check outweighs any other reason; one by nature as well
				// says both what it leaves out by nature and what its check finds.
				if p.Unranked == board.UnrankedReference {
					p.LeavesOut += "; " + leaves
				} else {
					p.Unranked, p.LeavesOut = board.UnrankedReference, leaves
				}
			}
			arms := part.Rows[name]
			head, control := arms["head"], arms["control"]
			if head == nil {
				return nil, fmt.Errorf("%s %s: no head runs", part.Name, name)
			}
			var cs []float64
			if control != nil {
				cs = control.Ns
			}
			if p.Ranked() && len(cs) == 0 {
				return nil, fmt.Errorf("%s %s: a ranked row without A/A control runs", part.Name, name)
			}
			if _, seen := byContest[p.Contest]; !seen {
				keys = append(keys, p.Contest)
			}
			for _, r := range byContest[p.Contest] {
				if r.p.Entrant == p.Entrant {
					return nil, fmt.Errorf("%s: two rows of %s in %+v", name, p.Entrant, p.Contest)
				}
			}
			bytes, allocs, err := allocValues(part, name)
			if err != nil {
				return nil, err
			}
			byContest[p.Contest] = append(byContest[p.Contest], row{p, Timed(head.Ns, cs), bytes, allocs})
		}
	}
	var out []board.Contest
	for _, k := range keys {
		n, err := inputBytes(k)
		if err != nil {
			return nil, err
		}
		rows := byContest[k]
		median := func(r row) float64 { return *r.time.Value }
		measured := func(r row) bool { return r.time.Value != nil }
		ranked := func(r row) bool { return r.p.Ranked() && measured(r) && !r.time.Noisy }
		// Ranked rows first by time, then the other measured rows by time, then marked rows.
		slices.SortStableFunc(rows, func(a, b row) int {
			ga, gb := group(ranked(a), measured(a)), group(ranked(b), measured(b))
			if ga != gb {
				return cmp.Compare(ga, gb)
			}
			if measured(a) {
				return cmp.Compare(median(a), median(b))
			}
			return 0
		})
		c := board.Contest{Grammar: k.Grammar, InputBytes: n, InputName: k.InputName, OutputClass: k.OutputClass}
		var fastest *board.Value
		rank := 0
		for i := range rows {
			r := rows[i]
			out := board.Row{Entrant: r.p.Entrant, TimeNs: r.time, BytesPerSecond: throughput(r.time, n), AllocBytes: r.bytes, Allocs: r.allocs}
			switch {
			case ranked(r):
				// A row tied with the next better-ranked row shares its rank.
				if i > 0 && tied(rows[i-1].time, r.time) {
					out.Tie = true
				} else {
					rank = i + 1
				}
				out.Rank = ptr(rank)
				if fastest == nil {
					fastest = &rows[i].time
				}
				out.VersusFastest = versus(*fastest, r.time, i == 0)
			case !measured(r):
				out.Unranked = board.UnrankedMarked
			case r.p.Unranked != "":
				out.Unranked, out.LeavesOut = r.p.Unranked, r.p.LeavesOut
			default:
				out.Unranked = board.UnrankedNoisy
			}
			if out.Unranked == board.UnrankedVariant && fastest != nil {
				out.VersusFastest = versus(*fastest, r.time, false)
			}
			c.Rows = append(c.Rows, out)
		}
		out = append(out, c)
	}
	return out, nil
}

// group orders the rows of a contest: ranked, other measured, marked.
func group(ranked, measured bool) int {
	switch {
	case ranked:
		return 0
	case measured:
		return 1
	}
	return 2
}

// tied reports whether two times differ by no more than the A/A spread of either (record 089,
// Decision 5.5).
func tied(a, b board.Value) bool {
	spread := func(v board.Value) float64 {
		if v.AA == nil {
			return 0
		}
		return math.Abs(*v.AA - 1)
	}
	return math.Abs(*b.Value / *a.Value - 1) <= max(spread(a), spread(b))
}

// versus is the comparison of a time with the fastest ranked row's, as the table shows it.
func versus(fastest, t board.Value, isFastest bool) string {
	switch {
	case isFastest:
		return "fastest"
	case tied(fastest, t):
		return "tied with the fastest"
	}
	return fmt.Sprintf("%.2f× the fastest's time", *t.Value / *fastest.Value)
}

func ptr[T any](x T) *T { return &x }
