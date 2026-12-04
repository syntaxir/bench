// Package boardgen builds board.json from the raw files of one capture: the timed parts of
// cmd/timed (benchfmt with arm and round lines), the runs of cmd/hostile and cmd/scaling, and the
// deterministic parts. Every statistic, rank, tie, verdict and marker of the board is computed here,
// with the statistics of package stats, so that the site computes none of them.
package boardgen

import (
	"bufio"
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// Series are the values of one benchmark row in one arm, one per round, in the order of the file.
type Series struct {
	Ns, Bytes, Allocs []float64
	// P50Ns and P99Ns are the median and the 99th percentile of the operations of a row that
	// reports its distribution (p50-ns/op, p99-ns/op).
	P50Ns, P99Ns []float64
}

var procs = regexp.MustCompile(`-[0-9]+$`)

// ReadBenchfmt reads the results of a timed part, which the "arm: NAME" lines divide by arm (head
// before the first), into the series of each row by arm. Row names lose their GOMAXPROCS suffix.
func ReadBenchfmt(data []byte) map[string]map[string]*Series {
	rows := map[string]map[string]*Series{}
	arm := "head"
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "arm: "); ok {
			arm = strings.TrimSpace(v)
			continue
		}
		if !strings.HasPrefix(line, "Benchmark") {
			continue
		}
		f := strings.Fields(line)
		name := procs.ReplaceAllString(f[0], "")
		if rows[name] == nil {
			rows[name] = map[string]*Series{}
		}
		s := rows[name][arm]
		if s == nil {
			s = &Series{}
			rows[name][arm] = s
		}
		for i := 2; i+1 < len(f); i += 2 {
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				continue
			}
			switch f[i+1] {
			case "ns/op":
				s.Ns = append(s.Ns, v)
			case "B/op":
				s.Bytes = append(s.Bytes, v)
			case "allocs/op":
				s.Allocs = append(s.Allocs, v)
			case "p50-ns/op":
				s.P50Ns = append(s.P50Ns, v)
			case "p99-ns/op":
				s.P99Ns = append(s.P99Ns, v)
			}
		}
	}
	return rows
}
