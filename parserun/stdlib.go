package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"strings"
)

// The standard-library entrants. None takes a limit option; an error that comes from a limit of its
// own (encoding/json's and go/parser's nesting depth) is a controlled stop.
func init() {
	entrants["go-stdlib/encoding-json"] = stdEntrant(func(in []byte) error {
		var v any
		return json.Unmarshal(in, &v)
	})
	entrants["go-stdlib/json-valid"] = stdEntrant(func(in []byte) error {
		if !json.Valid(in) {
			return errors.New("invalid JSON")
		}
		return nil
	})
	entrants["go-stdlib/encoding-xml"] = stdEntrant(func(in []byte) error {
		d := xml.NewDecoder(bytes.NewReader(in))
		for {
			_, err := d.Token()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	entrants["go-stdlib/encoding-csv"] = stdEntrant(func(in []byte) error {
		// Records of any length, as SyntaxIR's grammar and the leaderboard's encoding_csv row take them.
		r := csv.NewReader(bytes.NewReader(in))
		r.FieldsPerRecord = -1
		_, err := r.ReadAll()
		return err
	})
	entrants["go-stdlib/go-parser"] = stdEntrant(func(in []byte) error {
		_, err := parser.ParseFile(token.NewFileSet(), "input.go", in, parser.SkipObjectResolution)
		return err
	})
}

// stdLimitMessages are the texts of the errors that the standard-library parsers return from their
// own limits.
var stdLimitMessages = []string{
	"exceeded max depth",         // encoding/json
	"exceeded max nesting depth", // go/parser
}

// stdEntrant times parse on the input, or on the edited input of an edit: the standard library
// has no incremental reparsing, so an edit costs it a parse from scratch. It inserts no missing
// tokens, and its parsers take no context, so it refuses a cancellation run. Its preparing parse
// parses the empty input.
func stdEntrant(parse func([]byte) error) entrant {
	return func(_ string, cfg config) (run, error) {
		if cfg.cancelAfter > 0 {
			return run{}, errors.New("the parser takes no context")
		}
		return run{prepare: func() { _ = parse(nil) }, parse: func(in []byte) Result {
			if cfg.edit != nil {
				in = cfg.edit.apply(in)
			}
			var err error
			ns := timed(func() { err = parse(in) })
			r := Result{Ns: ns, End: EndOK}
			if err != nil {
				r.End, r.Message = EndSyntaxError, firstLine(err)
				for _, m := range stdLimitMessages {
					if strings.Contains(err.Error(), m) {
						r.End = EndLimit
					}
				}
			}
			return r
		}}, nil
	}
}
