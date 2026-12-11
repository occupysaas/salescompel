// Plan 45 acceptance: a load killed with SIGKILL after a progress line resumes
// to the same counts as a clean load, and the refusals (invalid 3, blocked 2,
// another input during an unfinished run 5) write nothing.
import assert from "node:assert/strict";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  assertCleanReport,
  firstLine,
  loadOnce,
  loadUntil,
  provisionLoadTenant,
  readReport,
  rowCounts,
  type Expected,
  type Inputs,
} from "./candidate-load-support.ts";

// The fixture has 1,000 contacts, so the 200-row chunks give several
// progress lines; the files phase reports each object as it commits.
const CONTACTS_400 = /^records Contact pass 1: 400 rows committed$/;
const CONTACTS_200 = /^records Contact pass 1: 200 rows committed$/;
const FIRST_FILES = /^files /;

export async function loadCrashFlows(
  c: GateContext,
  i: Inputs,
  e: Expected,
  base: string,
  passed: Passed,
) {
  const t = await provisionLoadTenant(c, "B");
  const out = (n: number) => join(base, `crash-report-${n}`);
  // 1. Killed in the records phase, after two chunks of contacts.
  const first = await loadUntil(c, t, i, i.clean, out(1), CONTACTS_400);
  assert.ok(first.killed, "the progress line appeared before the run ended");
  assert.notEqual(first.exit, 0, "the killed run did not finish");
  const partial = await rowCounts(t);
  assert.ok(partial.Contact >= 400, "committed chunks stay");
  const runId = async (n: number) => (await readReport(out(n))).run;
  // 2. Resumed, then killed again at the first files progress line. A
  // machine fast enough to finish before the signal lands just completes.
  const second = await loadUntil(c, t, i, i.clean, out(2), FIRST_FILES);
  assert.equal(await runId(2), await runId(1), "the second run resumed");
  assert.ok(
    !/^phase (dry-run|users) done$/m.test(second.progress),
    "finished phases were skipped",
  );
  // 3. Resumed to the end.
  const done = await loadOnce(c, t, i, i.clean, out(3));
  assert.ok(
    done.complete && done.exit === 0,
    `final run exit ${done.exit}: ${firstLine(done.stderr)}`,
  );
  assert.equal(await runId(3), await runId(1), "the last run resumed too");
  assertCleanReport(await readReport(out(3)), "resumed load");
  assert.deepEqual(
    await rowCounts(t),
    e.counts,
    "resumed load has the clean load's counts",
  );
  passed("load-crash", "import");
}

export async function loadRefusalsFlows(
  c: GateContext,
  i: Inputs,
  base: string,
  passed: Passed,
) {
  const t = await provisionLoadTenant(c, "C");
  const untouched = await rowCounts(t);
  const invalid = await loadOnce(c, t, i, i.invalid, join(base, "refuse-3"));
  assert.ok(invalid.complete, "invalid input ran");
  assert.equal(invalid.exit, 3, `invalid input: ${firstLine(invalid.stderr)}`);
  const blocked = await loadOnce(c, t, i, i.blocked, join(base, "refuse-2"));
  assert.ok(blocked.complete, "blocked input ran");
  assert.equal(blocked.exit, 2, `blocked input: ${firstLine(blocked.stderr)}`);
  assert.deepEqual(await rowCounts(t), untouched, "refusals wrote records");

  // A different input while a run is unfinished: killed after the first
  // chunk of contacts, then the second export.
  const killed = await loadUntil(
    c,
    t,
    i,
    i.clean,
    join(base, "refuse-5-first"),
    CONTACTS_200,
  );
  assert.ok(killed.killed, "the first run was stopped");
  const written = await rowCounts(t);
  assert.ok(written.Contact >= 200, "the unfinished run committed a chunk");
  const other = await loadOnce(c, t, i, i.second, join(base, "refuse-5"));
  assert.ok(other.complete, "different input ran");
  assert.equal(other.exit, 5, `different input: ${firstLine(other.stderr)}`);
  assert.deepEqual(await rowCounts(t), written, "exit 5 wrote records");
  passed("load-refusals", "import");
}
