package boardgen

import (
	"slices"

	"github.com/syntaxir/bench/board"
)

// withhold replaces every measured value of the entrants of unpublished frameworks with the marker
// not-yet-measured: the board names those tools, their entrants and their coverage, and shows none
// of their numbers until their framework is published. Their leaderboard rows move after the
// measured rows, which keep their comparison with the fastest only while the contest keeps a
// ranked row, their scaling series and hostile cells carry the marker, and the hostile summary
// and the stops, which count or cite runs, leave them out.
func withhold(b *board.Board) {
	published := map[string]bool{}
	for _, f := range b.Frameworks {
		published[f.ID] = f.Published
	}
	held := map[string]bool{}
	for _, e := range b.Entrants {
		held[e.ID] = !published[e.Framework]
	}
	none := board.Value{Marker: board.MarkerNotYetMeasured}

	for i := range b.Leaderboard {
		rows := b.Leaderboard[i].Rows
		for j := range rows {
			if r := &rows[j]; held[r.Entrant] {
				*r = board.Row{Entrant: r.Entrant, TimeNs: none, BytesPerSecond: none, AllocBytes: none, Allocs: none,
					Unranked: board.UnrankedMarked}
			}
		}
		// A contest whose ranked rows were all withheld has no fastest left: the rows that stay
		// measured, its variants, lose their comparison with it.
		if !slices.ContainsFunc(rows, func(r board.Row) bool { return r.Rank != nil }) {
			for j := range rows {
				rows[j].VersusFastest = ""
			}
		}
		// Marked rows come last; the order within each group stays.
		slices.SortStableFunc(rows, func(a, b board.Row) int {
			return boolInt(a.TimeNs.Marker != "") - boolInt(b.TimeNs.Marker != "")
		})
	}
	for i := range b.Scaling {
		for j := range b.Scaling[i].Series {
			if s := &b.Scaling[i].Series[j]; held[s.Entrant] {
				*s = board.ScalingSeries{Entrant: s.Entrant, Marker: board.MarkerNotYetMeasured}
			}
		}
	}
	h := &b.Hostile
	for i := range h.Cells {
		if c := &h.Cells[i]; held[c.Entrant] {
			*c = board.Cell{Case: c.Case, Entrant: c.Entrant, Marker: board.MarkerNotYetMeasured}
		}
	}
	h.Summary = slices.DeleteFunc(h.Summary, func(s board.ToolSummary) bool { return held[s.Entrant] })
	h.Stops = slices.DeleteFunc(h.Stops, func(s board.Stop) bool { return held[s.Entrant] })
	for i := range h.Cancel {
		if held[h.Cancel[i].Entrant] {
			h.Cancel[i].LatencyNs = none
		}
	}
	for i := range b.Latency {
		if l := &b.Latency[i]; held[l.Entrant] {
			l.MedianNs, l.P99Ns = none, none
		}
	}
	for i := range b.Sizes {
		if s := &b.Sizes[i]; held[s.Entrant] {
			s.GeneratedSourceBytes, s.ProgramBytes, s.GzipBytes = none, none, none
		}
	}
}

func boolInt(x bool) int {
	if x {
		return 1
	}
	return 0
}
