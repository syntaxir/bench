package main

import "testing"

func TestFormats(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{fmtSig(160.4, 2), "160"},
		{fmtSig(1.84, 2), "1.8"},
		{fmtSig(0.0012345, 3), "0.00123"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
