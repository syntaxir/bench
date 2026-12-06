# SyntaxIR benchmarks

The timed measurements of [SyntaxIR](https://github.com/syntaxir/syntaxir), a Go parser framework,
and their results. The harness measures a SyntaxIR checkout through its public surface only: its
`sxir` command, `go test` of its `bench` package, and its public packages. It never imports
SyntaxIR's internal packages, so any commit of SyntaxIR that has the benchmarks can be measured and
compared with another.

[`RESULTS.md`](RESULTS.md) holds the latest results, and [`SETTINGS.md`](SETTINGS.md) the timing of
each optimization flag in the measurement window that last covered it. SyntaxIR's site shows the results of a
published release of this repository as its benchmarks page, and SyntaxIR's documents quote the
figures of that release.

## Contents

| Path | What it is |
|:--|:--|
| `cmd/timed` | The harness: runs the benchmarks of a checkout by the timed measurement method, saves the results and renders `RESULTS.md` and `figures.json` |
| `cmd/profilematrix` | Measures what generation options do to the generated parsers of the language grammars |
| `wedge/` | The wedge benchmark: SyntaxIR's generated parsers against other Go parser generators on the same grammars, a module of its own |
| `conformance/` | The differential corpora of the board's coverage matrix: JSONTestSuite's parsing files and an RFC 4180 edge set, run through the standard library's parsers and SyntaxIR's |
| `scripts/ts-parse.mjs` | Times a generated TypeScript parser under Node, one fresh process per measurement |
| `results/` | The saved results, each file with the provenance of its run |
| `RESULTS.md`, `figures.json`, `SETTINGS.md` | Generated from `results/`; never edited by hand |

## Method

The method is SyntaxIR's [timed measurement
method](https://github.com/syntaxir/syntaxir/blob/main/docs/performance.md#timed-measurement-method).
Every measurement runs in arms: head (the checkout), control (a byte-identical copy of head's
binaries, whose difference from head is the noise of the machine) and, with `-base`, base (the same
measurement built from another revision). Each round runs every benchmark once in every arm, each
run a fresh process, with the order of the arms rotated. A part whose geomean A/A ratio is further
than 1.5% from 1 is rejected; a row whose own A/A ratio is further is noisy and is not cited. A claim
against base needs a 95% interval of the ratio that excludes 1 and an effect larger than the row's
A/A spread.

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
process runs, in each round, only its rows that still take one. The header of each part records the
rule and, per value, the rounds it took, why it stopped and its arms, and the board's method section
states it (`stats.BoardContinuation`).

## Running

Go 1.27.1 and Node.js 24 or later (for the TypeScript part):

```bash
go run ./cmd/timed -main ../syntaxir                       # measure a checkout as it is
go run ./cmd/timed -main ../syntaxir -base main -rounds 20 # compare with a revision
go run ./cmd/timed -main https://github.com/syntaxir/syntaxir.git -head v0.3.0
go run ./cmd/timed -main ../syntaxir -parts go -bench 'Parse/JSON' -rounds 2 -force
go run ./cmd/timed render                                  # rewrite RESULTS.md, figures.json, SETTINGS.md
```

`-main` names a local checkout or a Git URL; a URL is cloned into the user's cache directory.
Without `-head` a local checkout is measured as it is; any other revision is checked out into a
temporary worktree, which is removed when the run ends, fails or is interrupted. `-parts` selects
`go`, `gen`, `ts`, `matrix`, `wedge` and `size` (by default), `settings`, and the board's
`hostile` and `scaling` parts; `-bench` and `-grammars` rerun some rows into `-rerun` files without
rendering. `go doc ./cmd/timed` describes every file of `results/`.

## Fresh-process parts of the board

The performance board measures two corpora one fresh process per run, under external caps of
10 s of wall time, 4 GB of memory and 64 MB of input: the hostile corpus (`hostile/`), inputs
built to make parsers blow up, and the scaling ladders (`scaling/`), one ordinary input shape per
grammar from 1 KB upward in doublings. Each runs in two steps. The sweep runs every rung once per
entrant and records how it ended (completes, unexpected end, controlled stop, runaway or crash),
its time, peak memory and compute units; it times nothing, so it runs beside other work. A run
completes when it returns the end that its input calls for, a result on a valid input or a syntax
error on an invalid one; one that rejects a valid input or accepts an invalid one ends
unexpectedly, which is a result of its own: the sweep ends the entrant's ladder there, and the hostile
cell and the scaling ladder show it as a labelled single run, the last, never timed or ranked; a
scaling fit uses only the completed points before it. The timed part then measures the rungs that the sweep completed within 1 s, and for the hostile
corpus in no less than 10 ms, in rounds of the
measured runners and a byte-identical control, under the board's continuation rule, and fails if a
timed run ends otherwise than its sweep run; a longer or, on the hostile corpus, shorter rung is
shown as its single run, and each
timed rung carries the sweep time that admitted it. The hostile part first measures the latency of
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
other commits. A scaling run parses once and then repeats the parse for `-warm`, and its time is
the mean of the repeats; its peak memory is that of the whole process.

## Publishing the board

A board version is one signed commit of the `board` branch, which shares no history with `main`
and holds one capture: `board.json`, `RESULTS.md`, `figures.json`, the capture's raw files under
`results/`, and `manifest.json` with the SHA-256 of every other file. SyntaxIR's
`site/benchmarks.json` pins the commit and the manifest's digest. A capture directory holds the
timed parts `go`, `ts`, `wedge`, `size`, `hostile` and `scaling` of one SyntaxIR commit, and the
two sweeps as `sweep-hostile.jsonl` and `sweep-scaling.jsonl`; then:

```bash
go run ./cmd/timed board exact -main ../syntaxir -dir capture          # classes.json, promise.json, conformance.json
go run ./cmd/timed board build -main ../syntaxir -dir capture -out board-dir
go run ./cmd/timed board publish -dir board-dir                        # commit on board; prints the pin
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
mention a withheld tool, each such file saying how many, and `RESULTS.md` leaves out its section
on the other parser generators. The capture's directory, which stays local, keeps every line.
`build` and `publish` refuse a version in which any file but `board.json` names a withheld tool.
`publish` checks the directory against its manifest, refuses a second board of the same commits,
and commits without pushing.

## Settings

The `settings` part, which runs only when `-parts` names it, times each optimization flag of the
checkout against each profile: for every setting of the checkout's workload manifest that reaches
the generated Go parsers, `cmd/profilematrix` generates every row with the flag set against the
profile (off where the profile turns it on, on otherwise) and times it against the profile's own
parsers and their A/A control. Each profile's run is saved as `results/settings/STAMP-PROFILE.txt`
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

## Releases

A release tagged `results-vN` publishes `RESULTS.md` and `figures.json` of a commit of `main`:

```bash
go run ./cmd/timed release -tag results-v2
go run ./cmd/timed pin -main ../syntaxir -tag results-v2
```

`release` refuses a dirty tree, an `invalid` run-power, generated files that do not match
`results/`, and a commit that is not `main` of the remote. `pin` downloads the release into a
SyntaxIR checkout: it writes `site/benchmarks.json` with the SHA-256 of both assets, the release's
`figures.json` as `site/figures.json`, and the marked figures of SyntaxIR's documents, so that the
bump is one commit. It refuses an `invalid` run-power, and a release without one other than
`results-v1` and `results-v2`, which predate the guard.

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
