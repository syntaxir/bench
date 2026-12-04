package freshproc

import (
	"strings"
	"testing"
)

// TestMainRefusesBadArguments checks the arguments that Main refuses before it builds anything.
func TestMainRefusesBadArguments(t *testing.T) {
	corpus := Corpus{Name: "test", Cases: []Case{{ID: "c", Grammar: "json"}}}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-out", "x"}, "-main and -out are required"},
		{[]string{"-main", "m", "-out", "x", "-part", "edit"}, `-part "edit"`},
		{[]string{"-main", "m", "-out", "x", "-part", "cancel"}, "no cancellation part"},
		{[]string{"-main", "m", "-out", "x", "-part", "timed"}, "-sweep goes with -part timed"},
		{[]string{"-main", "m", "-out", "x", "-sweep", "s.jsonl"}, "-sweep goes with -part timed"},
		{[]string{"-main", "m", "-out", "x", "-warm", "1s"}, "-warm goes with -part timed"},
		{[]string{"-main", "m", "-out", "x", "-max", "1099511627776"}, "above the input cap"},
		{[]string{"-main", "m", "-out", "x", "-cases", "nope"}, `unknown case "nope"`},
		{[]string{"-main", "m", "-out", "x", "-entrants", "nope"}, `unknown entrant "nope"`},
	} {
		err := Main(corpus, tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Main(%q) = %v, want an error with %q", tc.args, err, tc.want)
		}
	}
}
