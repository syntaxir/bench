// Parse one input once with a generated TypeScript parser, in a fresh process, and print one line
// of JSON as the harness's Go runner (parserun) does:
//
//   {"ns":123456,"end":"ok|syntax-error|limit","units":789,"message":"..."}
//
//   node --experimental-strip-types scripts/parserun-ts.mjs --module DIR/parser.ts --input FILE
//        [--missing N] [--edit-start S --edit-end E --edit-text T] [--cancel-after-ns D] [--warm-ns W]
//
// With --cancel-after-ns, the parse gets a cancellation signal that turns aborted D nanoseconds after
// the parse starts; the parse polls it, and the line carries cancelNs, the time from then to the
// parse's return. With an edit, --module is a parser generated with -document: the script opens a Document on the
// input, parses it, and times the edit and the reparse. With --warm-ns, the run then repeats its
// timed part for W nanoseconds and reports the mean of the repeats, with their number as iterations,
// the first parse's time as firstNs and the repeats' median and 99th percentile as p50Ns and p99Ns. A thrown exception (a stack overflow, a heap
// limit) is not caught: the process then ends abnormally, and the harness records a crash. A single
// run first parses the empty input, untimed, and reports its time as prepareNs.
import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import {pathToFileURL} from "node:url";

const args = Object.create(null);
for (let i = 2; i < process.argv.length; i += 2) {
  const key = process.argv[i];
  if (!key?.startsWith("--") || process.argv[i + 1] === undefined) {
    console.error("parserun-ts: expected --key value arguments");
    process.exit(64);
  }
  args[key.slice(2)] = process.argv[i + 1];
}
if (!args.module || !args.input) {
  console.error("parserun-ts: --module and --input are required");
  process.exit(64);
}
const input = readFileSync(resolve(args.input), "utf8");
let mod;
try {
  mod = await import(pathToFileURL(resolve(args.module)).href);
} catch (e) {
  console.error("parserun-ts:", e?.message ?? e);
  process.exit(65);
}
const report = {units: 0};
const options = {computeReport: report};
const missing = Number(args.missing ?? 0);
if (missing > 0) options.missingTokens = missing;

// The errors that come from a limit of the parse: the compute, memory, input and depth limits, the
// missing-token limit, and the stop of a parse whose JavaScript stack overflowed, which the parser
// returns as a plain Error that says the nesting is too deep.
const limitErrors = new Set(["ParseInterruptionError", "MissingTokenLimitError"]);
const isLimit = (error) => limitErrors.has(error.name) || String(error.message ?? "").startsWith("nesting too deep:");

function end(error) {
  if (!error) return {end: "ok"};
  const message = String(error.message ?? error).split("\n")[0];
  if (error.name === "ParseInterruptionError" && error.kind === "canceled") return {end: "canceled", message};
  return {end: isLimit(error) ? "limit" : "syntax-error", message};
}

// cancelAt is when the signal turns aborted, as process.hrtime.bigint() reads it; null without a
// cancel.
let cancelAt = null;
const cancelAfter = args["cancel-after-ns"] === undefined ? 0n : BigInt(args["cancel-after-ns"]);
if (cancelAfter > 0n) {
  options.signal = {get aborted() { return process.hrtime.bigint() >= cancelAt; }, reason: "canceled"};
}

// once runs the timed part of a run: the parse, or the edit and the reparse of a Document opened on
// the input and parsed first, untimed. It returns the time, the result and when the call returned.
function once() {
  if (args["edit-start"] === undefined) {
    const start = process.hrtime.bigint();
    if (cancelAfter > 0n) cancelAt = start + cancelAfter;
    const result = mod.parseWithOptions(input, options);
    const returned = process.hrtime.bigint();
    return {ns: Number(returned - start), result, returned};
  }
  const {document, error} = mod.createDocument(input, missing > 0 ? {missingTokens: missing} : undefined);
  if (error) {
    console.error("parserun-ts:", error.message);
    process.exit(65);
  }
  const first = document.parse();
  if (first.error && isLimit(first.error)) {
    console.log(JSON.stringify({ns: 0, ...end(first.error), units: 0}));
    process.exit(0);
  }
  const s = Number(args["edit-start"]), e = Number(args["edit-end"]);
  const start = process.hrtime.bigint();
  if (cancelAfter > 0n) cancelAt = start + cancelAfter;
  const editError = document.edit(s, e, args["edit-text"] ?? "");
  const result = editError ? {error: editError} : document.parse({computeReport: report, signal: options.signal});
  const returned = process.hrtime.bigint();
  return {ns: Number(returned - start), result, returned};
}

if (args["edit-start"] === undefined ? typeof mod.parseWithOptions !== "function" : typeof mod.createDocument !== "function") {
  console.error("parserun-ts: the module has no", args["edit-start"] === undefined ? "parseWithOptions" : "createDocument");
  process.exit(65);
}
const warm = args["warm-ns"] === undefined ? 0n : BigInt(args["warm-ns"]);
if (warm > 0n && cancelAfter > 0n) {
  console.error("parserun-ts: a cancellation run is a single parse; --warm-ns goes without --cancel-after-ns");
  process.exit(64);
}
// A single run first parses the empty input, untimed, with the options of the timed parse, a signal
// that never aborts and a report that nothing reads, as the Go runner does; prepareNs is its time. A
// warm run's first parse, the first of the process, has nothing before it.
let prepareNs;
if (warm === 0n && typeof mod.parseWithOptions === "function") {
  const prepareOptions = {...options, computeReport: {units: 0}};
  if (cancelAfter > 0n) prepareOptions.signal = {aborted: false, reason: "canceled"};
  const start = process.hrtime.bigint();
  mod.parseWithOptions("", prepareOptions);
  prepareNs = Number(process.hrtime.bigint() - start);
}
let {ns, result, returned} = once();
// The units of the first parse: the repeats of a warm run, the same parse, do not change them.
const units = report.units;
let iterations;
let warmStats;
// With --warm-ns, the parse is repeated, warm, until the repeats have taken that long, and ns is the
// mean of the repeats' own times; the first parse, cold, is not among them.
const firstEnd = end(result.error).end;
if (warm > 0n && (firstEnd === "ok" || firstEnd === "syntax-error")) {
  let sum = 0, n = 0;
  const times = [];
  const start = process.hrtime.bigint();
  while (n === 0 || process.hrtime.bigint() - start < warm) {
    const r = once();
    if (end(r.result.error).end !== firstEnd) {
      console.error(`parserun-ts: a repeat ended ${end(r.result.error).end}, the first parse ${firstEnd}`);
      process.exit(70);
    }
    sum += r.ns;
    n++;
    if (times.length < 1 << 20) times.push(r.ns);
  }
  times.sort((a, b) => a - b);
  // The nearest rank, as the Go runner takes it.
  const percentile = (p) => times[Math.max(Math.ceil(times.length * p / 100) - 1, 0)];
  warmStats = {firstNs: ns, p50Ns: percentile(50), p99Ns: percentile(99)};
  ns = Math.round(sum / n);
  iterations = n;
}
const line = {ns, ...end(result.error), units};
if (prepareNs !== undefined) line.prepareNs = prepareNs;
if (iterations !== undefined) Object.assign(line, {iterations}, warmStats);
// A cancel that comes after the parse returned is no cancellation of it.
if (cancelAt !== null && cancelAt <= returned) line.cancelNs = Number(returned - cancelAt);
console.log(JSON.stringify(line));
