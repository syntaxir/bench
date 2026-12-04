// Parse one input of the hostile corpus once with a generated TypeScript parser, in a fresh process,
// and print one line of JSON as cmd/hostile's Go runner (hostilerun) does:
//
//   {"ns":123456,"end":"ok|syntax-error|limit","units":789,"message":"..."}
//
//   node --experimental-strip-types scripts/hostile-ts.mjs --module DIR/parser.ts --input FILE
//        [--missing N] [--edit-start S --edit-end E --edit-text T] [--cancel-after-ns D]
//
// With --cancel-after-ns, the parse gets a cancellation signal that turns aborted D nanoseconds after
// the parse starts; the parse polls it, and the line carries cancelNs, the time from then to the
// parse's return. With an edit, --module is a parser generated with -document: the script opens a Document on the
// input, parses it, and times the edit and the reparse. A thrown exception (a stack overflow, a heap
// limit) is not caught: the process then ends abnormally, and the harness records a crash.
import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import {pathToFileURL} from "node:url";

const args = Object.create(null);
for (let i = 2; i < process.argv.length; i += 2) {
  const key = process.argv[i];
  if (!key?.startsWith("--") || process.argv[i + 1] === undefined) {
    console.error("hostile-ts: expected --key value arguments");
    process.exit(64);
  }
  args[key.slice(2)] = process.argv[i + 1];
}
if (!args.module || !args.input) {
  console.error("hostile-ts: --module and --input are required");
  process.exit(64);
}
const input = readFileSync(resolve(args.input), "utf8");
let mod;
try {
  mod = await import(pathToFileURL(resolve(args.module)).href);
} catch (e) {
  console.error("hostile-ts:", e?.message ?? e);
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

let ns, result, returned;
if (args["edit-start"] === undefined) {
  if (typeof mod.parseWithOptions !== "function") {
    console.error("hostile-ts: the module has no parseWithOptions");
    process.exit(65);
  }
  const start = process.hrtime.bigint();
  if (cancelAfter > 0n) cancelAt = start + cancelAfter;
  result = mod.parseWithOptions(input, options);
  returned = process.hrtime.bigint();
  ns = Number(returned - start);
} else {
  if (typeof mod.createDocument !== "function") {
    console.error("hostile-ts: the module has no createDocument");
    process.exit(65);
  }
  const {document, error} = mod.createDocument(input, missing > 0 ? {missingTokens: missing} : undefined);
  if (error) {
    console.error("hostile-ts:", error.message);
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
  result = editError ? {error: editError} : document.parse({computeReport: report, signal: options.signal});
  returned = process.hrtime.bigint();
  ns = Number(returned - start);
}
const line = {ns, ...end(result.error), units: report.units};
// A cancel that comes after the parse returned is no cancellation of it.
if (cancelAt !== null && cancelAt <= returned) line.cancelNs = Number(returned - cancelAt);
console.log(JSON.stringify(line));
