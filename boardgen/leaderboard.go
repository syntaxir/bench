package boardgen

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/syntaxir/bench/board"
	"github.com/syntaxir/bench/stats"
)

// Part is the results of one timed part of the capture, by its name for board.PlaceRow.
type Part struct {
	Name string
	Rows map[string]map[string]*Series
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

// perOp is the exact value of a measure per operation that a benchmark reports with every round
// (B/op, allocs/op): the median over the head's rounds, which vary by a fraction of a percent. A
// benchmark that does not report it, such as the TypeScript one, carries the marker
// not-yet-measured.
func perOp(xs []float64) board.Value {
	if len(xs) == 0 {
		return board.Value{Marker: board.MarkerNotYetMeasured}
	}
	m := stats.Median(xs)
	return board.Value{Value: &m, Kind: board.KindExact}
}

// Leaderboard builds the contests from the timed parts: every row that board.PlaceRow places, in
// its contest, with its time, throughput, rank, tie and comparison with the fastest. inputBytes
// gives the size of a contest's input. Allocated bytes and allocations are the head's B/op and
// allocs/op (perOp). A row whose entrant references gives on its grammar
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
			byContest[p.Contest] = append(byContest[p.Contest], row{p, Timed(head.Ns, cs), perOp(head.Bytes), perOp(head.Allocs)})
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
