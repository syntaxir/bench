// Package freshproc runs parsers on generated inputs in a fresh process per run, as the board's
// hostile-inputs and scaling parts do: it builds the runners against a SyntaxIR checkout (Prepare),
// runs an entrant once on an input under external caps and classifies the outcome (RunOnce),
// sweeps a corpus of cases up a size ladder (Sweep.Run), cancels parses (Sweep.Cancel) and times
// the rungs that completed in rounds with an A/A control arm (Sweep.Timed). Every case generator is
// deterministic, so a rerun builds the same inputs, and makes an input of at most the size it is
// asked for and at least half of it.
package freshproc

// Case is one input shape on one grammar: an input generator for a size ladder.
type Case struct {
	ID string
	// Family groups the case on its page, e.g. the hostile family it belongs to.
	Family  string
	Grammar string
	// Shape describes the input in a few words, e.g. "[[[…1…]]]".
	Shape string
	// Valid says whether the inputs are in the grammar's language.
	Valid bool
	// Make returns the input for a size in bytes.
	Make func(size int) []byte
	// Missing, when above 0, lets each SyntaxIR parse insert up to that many missing tokens
	// (runtime.WithMissingTokens); the grammar of such a case marks its closers #missing.
	Missing int
	// Edit, when set, makes the case an edit of its input: a SyntaxIR entrant opens a Document on
	// the input, parses it, applies the edit and parses again, and the run times the edit and the
	// second parse. An entrant without Documents parses the edited input from scratch.
	Edit func(input []byte) Edit
	// OtherTools states what the case means for the entrants outside SyntaxIR where that is not what
	// it means for SyntaxIR: whether they face the same input, and what the case does not aim at.
	OtherTools string
}

// Edit replaces the range [Start, End) of an input with Text. The positions are in code points,
// which are bytes on the ASCII inputs of the edit cases.
type Edit struct {
	Start, End int
	Text       string
}

// Apply returns the input with the edit applied.
func (e Edit) Apply(input []byte) []byte {
	out := append([]byte{}, input[:e.Start]...)
	out = append(out, e.Text...)
	return append(out, input[e.End:]...)
}

// Ladder returns the sizes of a case's ladder: from 1 KB in doublings up to and including max.
func Ladder(max int) []int {
	var s []int
	for n := 1 << 10; n <= max; n *= 2 {
		s = append(s, n)
	}
	return s
}
