package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/vm"
)

// The SyntaxIR entrants of the run-time backends, compiled from the grammar file with the default
// options: limits on, positions in code points. The generated parsers, with limits and without
// (-no-limits), are in generated.go, which the harness writes.
func init() {
	entrants["syntaxir/go/closure"] = runtimeEntrant(compiler.NewReferenceParser, nil)
	entrants["syntaxir/go/vm-recursive"] = runtimeEntrant(compiler.Compile, nil)
	entrants["syntaxir/go/vm-iterative"] = runtimeEntrant(compiler.Compile, func(p sxirruntime.Parser) sxirruntime.Parser {
		return p.(*vm.Parser).Iterative()
	})
}

// runtimeEntrant compiles the grammar with compile and parses with Parse of the parser, which
// convert may replace.
func runtimeEntrant(compile func(grammar.Source, ...compiler.Option) (sxirruntime.Parser, error), convert func(sxirruntime.Parser) sxirruntime.Parser) entrant {
	return func(path string) (parseFunc, error) {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		p, err := compile(grammar.FromBytes(path, src))
		if err != nil {
			return nil, err
		}
		if convert != nil {
			p = convert(p)
		}
		return syntaxirParse(func(in string, opts ...sxirruntime.ParseOption) error {
			_, err := p.Parse(in, opts...)
			return err
		}), nil
	}
}

// syntaxirParse times one parse with its compute report and classifies its end.
func syntaxirParse(parse func(string, ...sxirruntime.ParseOption) error) parseFunc {
	return func(in []byte) Result {
		s := string(in)
		var units uint64
		var err error
		ns := timed(func() { err = parse(s, sxirruntime.WithComputeReport(&units)) })
		r := Result{Ns: ns, End: EndOK, Units: &units}
		switch {
		case errors.Is(err, sxirruntime.ErrLimit):
			r.End, r.Message = EndLimit, firstLine(err)
		case err != nil:
			r.End, r.Message = EndSyntaxError, firstLine(err)
		}
		return r
	}
}

func sortedKeys[V any](m map[string]V) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// generatedParse is the Parse function of a generated parser package, its tree discarded.
type generatedParse func(string, ...sxirruntime.ParseOption) error

// generatedEntrant parses with the generated parser of the case's grammar, chosen by the name of
// the grammar file without its extension. A parser generated with -no-limits has no compute
// limit, so it reports no units (units false).
func generatedEntrant(parsers map[string]generatedParse, units bool) entrant {
	return func(path string) (parseFunc, error) {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		parse, ok := parsers[name]
		if !ok {
			return nil, fmt.Errorf("no generated parser of the grammar %q", name)
		}
		if units {
			return syntaxirParse(parse), nil
		}
		return func(in []byte) Result {
			s := string(in)
			var err error
			ns := timed(func() { err = parse(s) })
			r := Result{Ns: ns, End: EndOK}
			if err != nil {
				r.End, r.Message = EndSyntaxError, firstLine(err)
			}
			return r
		}, nil
	}
}
