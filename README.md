# SyntaxIR benchmarks

The timed measurements of [SyntaxIR](https://github.com/syntaxir/syntaxir), a Go parser framework,
and their results. The harness measures a SyntaxIR checkout through its public surface only: its
`sxir` command, `go test` of its `bench` package, and its public packages. It never imports
SyntaxIR's internal packages, so any commit of SyntaxIR that has the benchmarks can be measured and
compared with another.

The results are published as the performance board: each valid capture is a board version, one
commit of the `board` branch with the board's data, the figures that SyntaxIR's documents quote and
the raw result files ([Publishing the board](#publishing-the-board)). SyntaxIR's site pins one board
version and draws it, and its documents quote the figures of that version.
[`SETTINGS.md`](SETTINGS.md) holds the timing of each optimization flag in the measurement window
that last covered it.

## Contents

| Path | What it is |
|:--|:--|
| `cmd/timed` | The harness: runs the benchmarks of a checkout by the timed measurement method and saves the results of a capture |
| `cmd/board` | Builds and publishes the board from a capture, and pins a board version in SyntaxIR |
| `cmd/profilematrix` | Measures what generation options do to the generated parsers of the language grammars |
| `wedge/` | The wedge benchmark: SyntaxIR's generated parsers against other Go parser generators on the same grammars, a module of its own |
| `conformance/` | The differential corpora of the board's coverage matrix: JSONTestSuite's parsing files and an RFC 4180 edge set, run through the standard library's parsers and SyntaxIR's |
| `scripts/ts-parse.mjs` | Times a generated TypeScript parser under Node, one fresh process per measurement |
| `results/settings/` | The saved runs of the settings part, each file with the provenance of its run |
| `SETTINGS.md` | Generated from `results/settings/`; never edited by hand |

## Method

The method is SyntaxIR's [timed measurement
method](https://github.com/syntaxir/syntaxir/blob/main/docs/performance.md#timed-measurement-method).
Every measurement runs in arms: head (the checkout), control (the same code as head, whose
difference from head is the noise of the measurement) and, with `-base`, base (the same
measurement built from another revision). Each round runs every benchmark once in every arm, each
run a fresh process, with the order of the arms rotated. The Go binary of every arm and
round, the control's too, is linked with a function order of its own (`-ldflags=-randlayout=SEED`):
an edit moves the functions after it, and the alignment of a hot loop alone changes a time by several
percent, the same in every run of one binary, so the rounds and the A/A spread must vary it. The
hostile and scaling parts compare entrants of one runner, not two builds, and time a byte-identical
copy as their control. A part whose geomean A/A ratio is further
than 1.5% from 1 is rejected; a row whose own A/A ratio is further is noisy and is not cited. The
geomean of the hostile part is over its parse times: a cancellation latency is judged alone, noisy
when its own ratio is further. A claim against base needs a 95% interval of the ratio that excludes
1 and an effect larger than the row's A/A spread.

The performance board's parts (`-continuation`, and always for `hostile` and `scaling`) take as many
rounds as each value needs instead of a fixed `-rounds`. A value is one row of a part: a Go
benchmark, a TypeScript entry point on a workload, a fresh-process rung of one entrant. Every value
takes at least 6 rounds and at most 20, and after each round from the sixth it takes another while
any of three conditions holds: the 95% interval of its median is wider than 1% of the median; the
ratio of the control's median to head's is more than 1.5% from 1; or, in a ranked contest, its
interval overlaps a neighbour's where the A/A spread does not already tie the two. A value whose
interval is still wider than 3% of its median at round 6 stops there, since its noise would not let
it reach 1% within 20 rounds, and so does a value at round 20 whatever holds; both are shown as
measured, with their interval. Every ranked value runs in the control arm; of the other values, a
quarter of each stratum (the rows of one top-level benchmark, or the rungs of one entrant) does,
spread evenly over the stratum's order, and a value without the control has no A/A ratio. A Go
process runs, in each round, only its rows that still take one, and head runs the rows with the
control in processes apart from the rows without it, the same processes as control runs, so that
both arms measure a row beside the same rows. A leaderboard row's allocated bytes and allocations come
from the `alloc` part; the TypeScript part has none. The header of each part records the
rule and, per value, the rounds it took, why it stopped and its arms, and the board's method section
states it (`stats.BoardContinuation`).

## Running

Go 1.27.1 and Node.js 24 or later (for the TypeScript part):

```bash
go run ./cmd/timed -main ../syntaxir -dir capture                       # measure a checkout as it is
go run ./cmd/timed -main ../syntaxir -dir capture -base main -rounds 20 # compare with a revision
go run ./cmd/timed -main https://github.com/syntaxir/syntaxir.git -head v0.3.0 -dir capture
go run ./cmd/timed -main ../syntaxir -dir capture -parts go -bench 'Parse/JSON' -rounds 2 -force
go run ./cmd/timed render                                               # rewrite SETTINGS.md
```

`-main` names a local checkout or a Git URL; a URL is cloned into the user's cache directory.
Without `-head` a local checkout is measured as it is; any other revision is checked out into a
temporary worktree, which is removed when the run ends, fails or is interrupted. Every arm is built
with the build flags that head declares (`hack/goflags`), and the results record them with the build
settings of every timed binary. The runners of the `hostile` and `scaling` parts, `cmd/hostile`,
`cmd/scaling` and `board exact` build the checkout with the same flags. Arms built differently are
refused; when the difference is what the comparison is about, `-build-diff go` (the toolchain) or
`-build-diff pgo` (the profile: `-pgo`, or the `default.pgo` of a main package, compared by content and
recorded as its hash or `off`), or both separated by a comma, lets them run, and the headers
record it. `-parts` selects
`go`, `gen`, `ts`, `matrix`, `wedge`, `size` and `alloc` (by default), `settings`, and the board's
`hostile` and `scaling` parts; `-bench` and `-grammars` rerun some rows into `-rerun` files. The `go`
part runs the benchmarks whose rows the board shows: `BenchmarkParse`, `BenchmarkRecognize` and
`BenchmarkDocumentEdit` of SyntaxIR's `bench` package. The `alloc` part counts the allocated bytes and
allocations of every Go row of the board's leaderboard (the `go` and `wedge` parts), untimed: each row
in a process of its own with the collector off (`GOGC=off`), over 20 operations after the first, as
`go test -benchmem` reports them per operation, rounded down, and fails when the runtime's trace
shows a collection that go test did not force; a row whose count fails, or whose two counts do not
agree, is counted once more, and when that fails too its line says why and the board shows its
allocations as failed. Without a collection the counts do not depend on the
machine, but they are counted, not exact: about one parse in a hundred counts otherwise than
another process of the same build and input, typically by 1 to 3 allocations and tens to hundreds of
bytes, as a library fills a cache in one and not in the other or a map grows differently under its
per-process random seed; the largest difference observed was 6 allocations and 43 KB (0.6%). A
tenth of the rows, chosen by a hash, run twice, and the two counts agree with allocations within
max(16, 1%) and bytes within max(64 KiB, 1%), 1% of the larger count (`freshproc.CountsAgree`).
`go doc ./cmd/timed` describes every file of a capture.

### Failures and resuming

A capture goes on past a failure. A process or run that fails (a crash, a cap, an end other than
its sweep run's, no results) is run once more; when the retry fails too, the value ends there
without a time: a leaderboard row shows its time as failed, unranked, and says why (the part's
header has a `failed: ROW WHY` line), and a timed rung is shown as its sweep's single run with the
reason `timed-failed`. Five failures in a row stop the capture, as do a lost window or lock, a
power state that the window refuses, pins that drifted (the checkout's commit or state, the
harness's commit), a journal that cannot be written and a runner that does not build.

A capture that stops is run again with the same arguments and goes on where it stopped. Each part
writes a journal into `-dir` (`journal-PART.jsonl`, and the sweep's `-out`), one line per finished
process or run, written whole and synced to the disk; a line that the stop cut short is dropped.
The journal's first line is a manifest of what the part measures (the commits of the checkout and
the harness, the toolchain, the build flags and the profiles they give, the machine and the method's
parameters), and a part with another
manifest refuses to mix with it; each part carries its own manifest, so a capture needs none of its
own. The failures at the end of a stopped part's journal, which may have stopped it, are tried
again rather than replayed, and a retry replaces the failure in the journal, so that every value
has one outcome and a board refuses a part with two runs of one. The lock, window, power and pins
are checked before every process or run, and the pins (the counts depend on the build) before every
row of the untimed alloc part. A resumed part replays its journal, whose samples decide the rounds as they did,
and measures the rest; a part whose results file carries the same manifest (`capture-manifest:`)
is kept, a rejected one is measured again, and `-fresh` measures every selected part over.
`timed rejudge -dir CAPTURE -part hostile` judges a saved fresh-process part again by the harness's
current A/A rule without measuring: its runs and pins stay as measured, its header takes the new
judgment and a `judged-by:` line naming the judging harness (`harness-sha` still names the one
that measured it), and an accepted part becomes its results file; a part that has a journal is
being measured and is refused. A timed
part may resume in a later window on the same machine with the same pins and parameters: its header
lists every window that measured some of it, and its A/A control, interleaved with head in every
round, judges the part as a whole.

## Fresh-process parts of the board

The performance board measures two corpora one fresh process per run, under external caps of
10 s of wall time, 4 GB of memory and 64 MB of input: the hostile corpus (`hostile/`), inputs
built to make parsers blow up, and the scaling ladders (`scaling/`), one ordinary input shape per
grammar from 1 KB upward in doublings. Each runs in two steps. The sweep runs every rung once per
entrant and records how it ended (completes, unexpected end, controlled stop, runaway or crash),
its time, peak memory and compute units; it times nothing, so it runs beside other work. When a Go
entrant's run of a rung completes, a count run parses the same input again in a fresh process with
the collector off (`GOGC=off`, `GOMEMLIMIT` at the memory cap) and records the allocated bytes,
allocations and collections of the parse call; a tenth of the rungs, chosen by a hash, count twice.
A count is clean when no collection ran during the parse. Near the memory cap one count can collect
and the other not: the rung's count is then not clean, with both described, and is not taken again.
Counts that end otherwise than the sweep's run, or two clean counts apart by more than the rule
above, are taken once more; after the retry a failure is a failed outcome (the count's `fault`),
which a scaling ladder shows as a failed last point of its allocated bytes, with why, and the sweep
goes on.
a scaling ladder's allocated bytes end before its first rung without one, and the hostile corpus
records its counts without showing them. A run
completes when it returns the end that its input calls for, a result on a valid input or a syntax
error on an invalid one; one that rejects a valid input or accepts an invalid one ends
unexpectedly, which is a result of its own: the sweep ends the entrant's ladder there, and the hostile
cell and the scaling ladder show it as a labelled single run, the last, never timed or ranked; a
scaling fit uses only the completed points before it. The timed part then measures the rungs that
the sweep completed within 1 s, for the hostile corpus in no less than 50 ms, and for the scaling
ladders, whose runs repeat the parse warm, with a peak of at most half the memory cap: a warm run
holds the previous parse's garbage while the next parse builds its own, and can reach twice the
peak of the sweep's single parse. It measures them in rounds of the measured runners and a
byte-identical control, under the board's continuation rule, except that a hostile rung, whose
time is shown and never ranked, takes exactly 6 rounds, with the control on a quarter of the rungs
as elsewhere. A timed run that ends otherwise than its sweep run, on its try and its retry, ends the
rung's rounds, and the rung is shown as its sweep's single run with the reason `timed-failed`; any
other rung is shown as its single run with the reason for it (`ended`, `slow`, `fast` or
`warm-peak`), and each timed rung carries the sweep time that admitted
it. The hostile part first measures the latency of
a canceled parse; it runs under the exclusive lock like every timed part. Every input that a sweep
or a timed part writes is a header line of its file, `input: CASE BYTES sha256:HEX`, so that a
reader can regenerate a rung and check that it is the same bytes.

The memory cap is checked by polling the process's resident size with `ps` every 20 ms, which
costs the measured process a little CPU in both arms alike, so the A/A ratio cancels it; a process
that rises past the cap and ends between two polls is not caught at the cap, and its peak memory
from the operating system's accounting shows it above the cap.

```bash
go run ./cmd/hostile -main ../syntaxir -out hostile-sweep.jsonl            # the sweeps
go run ./cmd/scaling -main ../syntaxir -out scaling-sweep.jsonl
go run ./cmd/timed -main ../syntaxir -dir capture -continuation -parts hostile,scaling \
  -hostile-sweep hostile-sweep.jsonl -scaling-sweep scaling-sweep.jsonl -warm 1s
```

A sweep's header names its corpus and the commits it ran, and the timed part refuses a sweep of
other commits. A run of one parse first parses the empty input with the case's options, untimed,
and records that time as `prepareNs`: a SyntaxIR parser builds the program of its backend on its
first parse, which for the Go grammar on the VMs takes about 90 ms, so a parse timed without it
would time the build. A scaling run parses once and then repeats the parse for `-warm`, and its
time is the mean of the repeats; its first parse, the first of the process, includes the build;
its peak memory is that of the whole process.

## Publishing the board

A board version is one signed commit of the `board` branch, which shares no history with `main`
and holds one capture: `board.json`, `figures.json`, the capture's raw files under
`results/`, and `manifest.json` with the SHA-256 of every other file. SyntaxIR's
`site/benchmarks.json` pins the commit and the manifest's digest. A capture directory holds the
parts `go`, `ts`, `wedge`, `size`, `alloc`, `hostile` and `scaling` of one SyntaxIR commit, and the
two sweeps as `sweep-hostile.jsonl` and `sweep-scaling.jsonl`; then:

```bash
go run ./cmd/board exact -main ../syntaxir -dir capture          # classes.json, promise.json, conformance.json
go run ./cmd/board build -main ../syntaxir -dir capture -out board-dir
go run ./cmd/board publish -dir board-dir                        # commit on board; prints the pin
```

`exact` adds the files that do not depend on the machine: the classifier's class of each grammar
of the corpora, and SyntaxIR's export of its complexity controls and random-grammar check, both at
the capture's commit (the checkout must be clean there); and the conformance checks, run by the
harness at the capture's harness commit: every case of each corpus parsed in a fresh process by
SyntaxIR's generated Go parser and by each standard-library parser of the grammar, with the cases
where they accept and reject differently. They are the evidence of the standard library's
equivalent cells on JSON and CSV, and the board lists their differences. A reference is a
property of an entrant on a grammar: an entrant is a reference row there, unranked and saying what
it leaves out, when it parses a related language or gives another output by nature (encoding/xml
on XML, go/parser on the arithmetic grammar), or when its own conformance check decides a case of
the corpus otherwise than SyntaxIR; an entrant whose own check agrees stays ranked. A coverage
cell summarizes its entrants on the grammar: it is in the reference state when any of them is a
reference row, and each row's `leavesOut` says which. `build` computes every value, rank,
verdict and marker of `board.json` and refuses a board that does not validate, or a capture whose
parts measured different commits, machines or environments, or ran on battery. Validation also
holds the board's publication rules: only SyntaxIR and the standard library are published and take
ranks, and until SyntaxIR leads the standard library every other tool is named with its coverage
while each of its numbers carries the marker not-yet-measured; another tool's equivalent
cell on JSON or CSV needs its conformance check; a timed value took between the rule's least and
most rounds; and no rung whose sweep took longer than 1 s is timed. The hold covers every file of
the board version, not only `board.json`: the raw files under `results/` lose the lines that
mention a withheld tool, each such file saying how many. The capture's directory, which stays local, keeps every line.
`build` and `publish` refuse a version in which any file but `board.json` names a withheld tool.
`build` reads each ladder run's measured bytes back to the ladder size that made them, by remaking
the case's inputs, and refuses a series whose rungs are not consecutive ladder sizes or an input
line whose length or SHA-256 is not what the case makes.

The board's commands are `cmd/board`, apart from the measuring commands (every other command of
this module), so that a harness later than the capture's may build its board when it changed
nothing they are made of. `exact` runs only at the capture's harness. `build` runs at that harness
or at a clean descendant, and derives the measuring files from the descendant: every file of a
package that a measuring command depends on (`go list -deps`), its test files aside; every file
outside the module's packages (the other modules, the scripts, `go.mod`); Markdown only when
embedded. A change to a measuring file since the capture's harness refuses the build unless
`-accept-measuring-change PATH,...` names exactly the changed measuring files, and a board built by
a later harness says so in its `results/results.txt`, after `harness-sha`: a `built-by:` line with
the building commit and a `built-by-accepted:` line with each accepted file and its diff stat.
`publish` checks the directory against its manifest, refuses a second board of the same commits,
and commits without pushing.

## Settings

The `settings` part, which runs only when `-parts` names it, times each optimization flag of the
checkout against each profile: for every setting of the checkout's workload manifest that reaches
the generated Go parsers, `cmd/profilematrix` generates every row with the flag set against the
profile (off where the profile turns it on, on otherwise) and times it against the profile's own
parsers and their A/A control. A variant has the name of what it sets: `guards=off` where it turns
off a flag that the profile turns on, and the flag alone where it turns the flag on. Each profile's run is saved as `results/settings/STAMP-PROFILE.txt`
with its provenance, and `SETTINGS.md` shows, for each profile and flag, the run that last covered
it. It runs at each milestone review and before a release, over every setting, and for a proposed
state change of a flag, over that flag (`-settings`, and `-profiles` for some profiles). A capture
keeps only the runs that some flag still takes its last timing from, and a rejected or invalid run
newer than those.

```bash
go run ./cmd/timed -main ../syntaxir -parts settings -rounds 20               # every setting
go run ./cmd/timed -main ../syntaxir -parts settings -settings guards -rounds 20
go run ./cmd/timed stale -main ../syntaxir -since 2026-12-01                   # the milestone review
```

`stale` lists the adopted and opt-in flags of the checkout whose last window is older than
`-since`, the start of the current milestone, or that no window has timed. It does not fail: the
review reads it and times the flags it names in the next window.

A timed run needs the machine to itself: it runs only under the exclusive benchmark lock in a
declared measurement window (SyntaxIR's `.agents/scripts/benchlock.sh` and `benchwindow.sh`),
unless `-force`, which marks its results as unlocked and invalid, for local experiments only. Do
not measure on shared CI runners.

A timed run also needs mains power: AC with at least `BENCHLOCK_MIN_CHARGE` percent of charge
(default 50, on AC too) for the whole run. The lock refuses to start otherwise and reads the power
every 30 seconds while the run lasts, into the log it names in `SXIR_POWER_LOG`; the harness
refuses to start on bad power and records each part's readings and verdict in its header
(`power-start`, `power-end`, `power-check`). On a Mac, a failed `pmset` or a reading that names
neither AC nor battery counts as bad power. A part with a bad reading, measured on a system with
no power probe, or measured with `-force`, is invalid. The figure `run-power` sums the verdicts of the timed files: `ok`, `pre-method` for
files measured before the timed method, or `invalid`.

## Figures and the pin

SyntaxIR's documents quote figures of the pinned board version, each marked
`<!-- fig:NAME -->...<!-- /fig -->`: ranges and ratios over the rows of the board's contests, such
as generated Go `Parse` time over closure time across the workloads. `build` computes every figure
from `board.json` (the catalogue with each figure's meaning is `figureCatalog` in
`boardgen/figures.go`) and writes them to the version's `figures.json`; a figure whose row the
board lacks fails the build.

```bash
go run ./cmd/board pin -main ../syntaxir -commit SHA
```

`pin` downloads the manifest, `board.json` and `figures.json` of a board version, checks both files
against the manifest and the board against its validation and the manifest's commits, and then
writes into the SyntaxIR checkout `site/benchmarks.json` (the commit and the manifest's SHA-256),
the version's `figures.json` as `site/figures.json`, and the marked figures of its documents, so
that the bump is one commit.

## Development

```bash
go vet ./... && go test ./...                              # the harness
SXIR_MAIN=../syntaxir go test ./cmd/profilematrix          # with the tests that build parsers
cd wedge && go work init . ../../syntaxir && go work edit -replace syntaxir.dev/sxir@v0.0.0=../../syntaxir && go test ./... # the wedge, against a checkout
```

The root module uses the standard library only.

## Tools and licenses

| Component | License |
|:--|:--|
| This repository | Apache-2.0 ([`LICENCE`](LICENCE)) |
| [SyntaxIR](https://github.com/syntaxir/syntaxir), measured and generating the parsers of `wedge/sxir` | Apache-2.0 |
| [pigeon](https://github.com/mna/pigeon) v1.3.0, generating the parsers of `wedge/pigeon` | BSD-3-Clause |
| [participle](https://github.com/alecthomas/participle) v2.1.4, used by `wedge/participle` | MIT |
| [JSONTestSuite](https://github.com/nst/JSONTestSuite) at 1ef36fa, its `test_parsing` files in `conformance/jsontestsuite` | MIT ([`conformance/jsontestsuite/LICENSE`](conformance/jsontestsuite/LICENSE)) |

The versions of the wedge's tools are pinned in `wedge/go.mod`.
