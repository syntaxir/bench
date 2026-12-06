package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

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

// target is a SyntaxIR parser of one grammar: its Parse with the tree discarded, and its
// NewDocument, which a parser generated without Documents lacks.
type target struct {
	parse       func(string, ...sxirruntime.ParseOption) error
	newDocument func(string, ...sxirruntime.ParseOption) (sxirruntime.Document, error)
}

// runtimeEntrant compiles the grammar with compile and parses with the parser, which convert may
// replace.
func runtimeEntrant(compile func(grammar.Source, ...compiler.Option) (sxirruntime.Parser, error), convert func(sxirruntime.Parser) sxirruntime.Parser) entrant {
	return func(path string, cfg config) (run, error) {
		src, err := os.ReadFile(path)
		if err != nil {
			return run{}, err
		}
		p, err := compile(grammar.FromBytes(path, src))
		if err != nil {
			return run{}, err
		}
		if convert != nil {
			p = convert(p)
		}
		return syntaxirRun(target{
			parse: func(in string, opts ...sxirruntime.ParseOption) error {
				_, err := p.Parse(in, opts...)
				return err
			},
			newDocument: p.NewDocument,
		}, cfg, true)
	}
}

// generatedEntrant parses with the generated parser of the case's grammar, chosen by the name of
// the grammar file without its extension. A parser generated with -no-limits has no compute
// limit, so it reports no units (units false).
func generatedEntrant(targets map[string]target, units bool) entrant {
	return func(path string, cfg config) (run, error) {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		t, ok := targets[name]
		if !ok {
			return run{}, fmt.Errorf("no generated parser of the grammar %q", name)
		}
		if cfg.cancelAfter > 0 && !units {
			return run{}, errors.New("a parser generated without limit controls takes no context")
		}
		return syntaxirRun(t, cfg, units)
	}
}

// syntaxirRun returns the run of a case on a SyntaxIR parser: one timed parse of the input, or,
// for an edit, a Document opened on the input and parsed, then the edit and the reparse timed.
// With units, the timed parse reports its compute units. Every parse of the run, the preparing
// parse and an edit's first parse included, takes the options of the timed parse, with a context
// that nothing cancels and a report that nothing reads in place of the timed parse's: a SyntaxIR
// parser chooses the program it runs, and prepares it on first use, by its options.
func syntaxirRun(t target, cfg config, units bool) (run, error) {
	var opts []sxirruntime.ParseOption
	if cfg.missing > 0 {
		opts = append(opts, sxirruntime.WithMissingTokens(cfg.missing))
	}
	if cfg.edit != nil && t.newDocument == nil {
		return run{}, errors.New("the parser has no Documents")
	}
	// optionsWith returns opts with the report into n, with units, and the context ctx, with a
	// cancellation.
	optionsWith := func(n *uint64, ctx context.Context) []sxirruntime.ParseOption {
		o := slices.Clip(opts)
		if units {
			o = append(o, sxirruntime.WithComputeReport(n))
		}
		if cfg.cancelAfter > 0 {
			o = append(slices.Clip(o), sxirruntime.WithContext(ctx))
		}
		return o
	}
	untimed := func() []sxirruntime.ParseOption { return optionsWith(new(uint64), context.Background()) }
	prepare := func() { _ = t.parse("", untimed()...) }
	// text is the input as a string, converted once for the parses of the same input: the repeats of
	// a warm run would each leave a copy of the input as garbage.
	var text string
	var textOf []byte
	return run{prepare: prepare, parse: func(in []byte) Result {
		var n uint64
		var err error
		var ns int64
		// canceled is when the timer canceled the context, in nanoseconds after base; 0 before.
		var canceled atomic.Int64
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		timedOpts := optionsWith(&n, ctx)
		// The input as a string, and an edit's Document parsed, before the timer starts.
		var s string
		var doc sxirruntime.Document
		if cfg.edit == nil {
			if len(in) != len(textOf) || len(in) > 0 && &in[0] != &textOf[0] {
				text, textOf = string(in), in
			}
			s = text
		} else {
			var derr error
			doc, derr = t.newDocument(string(in), opts...)
			if derr == nil {
				_, derr = doc.Parse(untimed()...)
			}
			if derr != nil && !isSyntaxError(derr) {
				return endOf(Result{}, derr)
			}
		}
		base := time.Now()
		if cfg.cancelAfter > 0 {
			timer := time.AfterFunc(cfg.cancelAfter, func() {
				canceled.Store(max(time.Since(base).Nanoseconds(), 1))
				cancel()
			})
			defer timer.Stop()
		}
		if cfg.edit == nil {
			ns = timed(func() { err = t.parse(s, timedOpts...) })
		} else {
			ns = timed(func() {
				if err = doc.Edit(cfg.edit.start, cfg.edit.end, cfg.edit.text); err == nil {
					_, err = doc.Parse(timedOpts...)
				}
			})
		}
		returned := time.Since(base).Nanoseconds()
		r := Result{Ns: ns}
		if units {
			r.Units = &n
		}
		// A cancel that came after the parse returned is no cancellation of it.
		if c := canceled.Load(); c > 0 && c <= returned {
			d := returned - c
			r.CancelNs = &d
		}
		return endOf(r, err)
	}}, nil
}

// endOf sets the end of a run from the error of its parse. Exhausting the missing-token limit is a
// limit of the parse too, though it is not an ErrLimit.
func endOf(r Result, err error) Result {
	r.End = EndOK
	switch {
	case errors.Is(err, context.Canceled):
		r.End, r.Message = EndCanceled, firstLine(err)
	case isLimit(err):
		r.End, r.Message = EndLimit, firstLine(err)
	case err != nil:
		r.End, r.Message = EndSyntaxError, firstLine(err)
	}
	return r
}

// isLimit reports whether err comes from a limit of the parse.
func isLimit(err error) bool {
	var missing *sxirruntime.MissingTokenLimitError
	return errors.Is(err, sxirruntime.ErrLimit) || errors.As(err, &missing)
}

// isSyntaxError reports whether err is an ordinary syntax error of the input, which leaves a
// Document open for the edit.
func isSyntaxError(err error) bool {
	return err != nil && !isLimit(err)
}

func sortedKeys[V any](m map[string]V) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
