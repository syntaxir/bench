package boardgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syntaxir/bench/board"
)

// benchfmt writes 6 rounds of rows in the head and control arms; times gives a row's head and
// control ns/op of a round. The head allocates 10, 11 or 12 bytes in 1 allocation, by round; the
// control 99 bytes in 7, which no value may take.
func benchfmt(rows []string, times func(row, arm string, round int) float64) []byte {
	var b strings.Builder
	for round := 1; round <= 6; round++ {
		for _, arm := range []string{"head", "control"} {
			fmt.Fprintf(&b, "arm: %s\nround: %d\n", arm, round)
			bytes, allocs := 10+round%3, 1
			if arm == "control" {
				bytes, allocs = 99, 7
			}
			for _, r := range rows {
				fmt.Fprintf(&b, "%s-8 \t 100\t %.1f ns/op\t 7.00 MB/s\t %d B/op\t %d allocs/op\n", r, times(r, arm, round), bytes, allocs)
			}
		}
	}
	return []byte(b.String())
}

func TestLeaderboard(t *testing.T) {
	const (
		closure = "BenchmarkParse/JSON/closure/codepoints"
		bytesV  = "BenchmarkParse/JSON/closure/bytes"
		gen     = "BenchmarkParse/JSON/generated_ast"
		std     = "BenchmarkParse/JSON/encoding_json"
		vm      = "BenchmarkParse/JSON/bytecode/codepoints"
		iter    = "BenchmarkParse/JSON/iterative/codepoints"
		other   = "BenchmarkControlledParse/JSON/closure/bytes"
	)
	base := map[string]float64{closure: 2000, bytesV: 1500, gen: 1000, std: 1004, vm: 3000, iter: 2500, other: 1}
	data := benchfmt([]string{closure, bytesV, gen, std, vm, iter, other}, func(row, arm string, round int) float64 {
		v := base[row] + float64(round%3)
		switch {
		case row == gen && arm == "control":
			v *= 1.005 // an A/A spread of 0.5%: gen and std, 0.4% apart, tie
		case row == iter && arm == "control":
			v *= 1.05 // noisy
		}
		return v
	})
	var asked board.ContestKey
	contests, err := Leaderboard([]Part{{Name: "go", Rows: ReadBenchfmt(data)}}, func(k board.ContestKey) (int64, error) {
		asked = k
		return 262144, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(contests) != 1 || asked.Grammar != "json" || contests[0].InputBytes != 262144 || contests[0].OutputClass != board.ClassTypedValues {
		t.Fatalf("contests %+v", contests)
	}
	type want struct {
		entrant  string
		rank     int
		unranked board.Unranked
		tie      bool
		versus   string
	}
	wants := []want{
		{"syntaxir/go/generated", 1, "", false, "fastest"},
		{"go-stdlib/encoding-json", 1, "", true, "tied with the fastest"},
		{"syntaxir/go/closure", 3, "", false, "2.00× the fastest's time"},
		{"syntaxir/go/vm-recursive", 4, "", false, "3.00× the fastest's time"},
		{"syntaxir/go/closure/bytes", 0, board.UnrankedVariant, false, "1.50× the fastest's time"},
		{"syntaxir/go/vm-iterative", 0, board.UnrankedNoisy, false, ""},
	}
	rows := contests[0].Rows
	if len(rows) != len(wants) {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	for i, w := range wants {
		r := rows[i]
		rank := 0
		if r.Rank != nil {
			rank = *r.Rank
		}
		if r.Entrant != w.entrant || rank != w.rank || r.Unranked != w.unranked || r.Tie != w.tie || r.VersusFastest != w.versus {
			t.Errorf("row %d: %s rank %d %q tie %v %q; want %+v", i, r.Entrant, rank, r.Unranked, r.Tie, r.VersusFastest, w)
		}
		if r.TimeNs.Kind != board.KindTimed || r.TimeNs.Lo == nil || *r.TimeNs.Lo > *r.TimeNs.Value || *r.TimeNs.Hi < *r.TimeNs.Value {
			t.Errorf("%s: time %+v", r.Entrant, r.TimeNs)
		}
		if bps := *r.BytesPerSecond.Value; bps != 262144/(*r.TimeNs.Value)*1e9 || *r.BytesPerSecond.Lo > bps || *r.BytesPerSecond.Hi < bps {
			t.Errorf("%s: throughput %+v", r.Entrant, r.BytesPerSecond)
		}
		// The medians of the head's B/op and allocs/op, exact.
		if r.AllocBytes.Kind != board.KindExact || *r.AllocBytes.Value != 11 || r.Allocs.Kind != board.KindExact || *r.Allocs.Value != 1 {
			t.Errorf("%s: allocations %+v %+v", r.Entrant, r.AllocBytes, r.Allocs)
		}
	}
	if !rows[5].TimeNs.Noisy || rows[0].TimeNs.Noisy {
		t.Errorf("noisy flags: %v %v", rows[0].TimeNs.Noisy, rows[5].TimeNs.Noisy)
	}

	// An entrant that a conformance check finds deciding cases otherwise is a reference row, and
	// the rows after it move up a rank.
	contests, err = Leaderboard([]Part{{Name: "go", Rows: ReadBenchfmt(data)}}, func(board.ContestKey) (int64, error) { return 262144, nil },
		map[[2]string]string{{"json", "go-stdlib/encoding-json"}: "decides 1 of the 3 cases of a corpus otherwise than SyntaxIR"})
	if err != nil {
		t.Fatal(err)
	}
	ranks := map[string]string{}
	for _, r := range contests[0].Rows {
		ranks[r.Entrant] = fmt.Sprint(r.Unranked)
		if r.Rank != nil {
			ranks[r.Entrant] = fmt.Sprint(*r.Rank)
		}
	}
	if ranks["go-stdlib/encoding-json"] != string(board.UnrankedReference) || ranks["syntaxir/go/closure"] != "2" {
		t.Errorf("with encoding-json a reference: %v", ranks)
	}
}

// TestLeaderboardRows checks a row's allocations when the part has none, as the TS part's rows,
// and refuses a ranked row without control runs.
func TestLeaderboardRows(t *testing.T) {
	rows := []string{"BenchmarkParse/JSON/generated_ast", "BenchmarkParse/JSON/encoding_json"}
	data := benchfmt(rows, func(string, string, int) float64 { return 100 })
	parsed := ReadBenchfmt(data)
	for _, arms := range parsed {
		for _, s := range arms {
			s.Bytes, s.Allocs = nil, nil
		}
	}
	contests, err := Leaderboard([]Part{{Name: "go", Rows: parsed}}, func(board.ContestKey) (int64, error) { return 1, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range contests[0].Rows {
		if r.AllocBytes.Marker != board.MarkerNotYetMeasured || r.Allocs.Marker != board.MarkerNotYetMeasured {
			t.Errorf("%s without B/op: %+v %+v", r.Entrant, r.AllocBytes, r.Allocs)
		}
	}

	var head strings.Builder
	for _, line := range strings.SplitAfter(string(data), "\n") {
		if strings.HasPrefix(line, "arm: control") {
			break
		}
		head.WriteString(line)
	}
	if _, err := Leaderboard([]Part{{Name: "go", Rows: ReadBenchfmt([]byte(head.String()))}}, func(board.ContestKey) (int64, error) { return 1, nil }, nil); err == nil ||
		!strings.Contains(err.Error(), "without A/A control runs") {
		t.Errorf("ranked rows without control runs: %v", err)
	}
}

func TestLeaderboardRefusesTwoRowsOfAnEntrant(t *testing.T) {
	data := benchfmt([]string{"BenchmarkParse/JSON/generated_ast"}, func(string, string, int) float64 { return 100 })
	// The same part read twice puts its row's entrant twice in the contest.
	parts := []Part{{Name: "go", Rows: ReadBenchfmt(data)}, {Name: "go", Rows: ReadBenchfmt(data)}}
	if _, err := Leaderboard(parts, func(board.ContestKey) (int64, error) { return 1, nil }, nil); err == nil {
		t.Error("two rows of one entrant in one contest were accepted")
	}
}
