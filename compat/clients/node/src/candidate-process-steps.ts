// Plan 74 acceptance: a process with a field update, a launched flow and a
// scheduled action (process/rule), in the oauth group after the workflow step.
// It checks that the scheduled action is queued and cancelled, so it never
// waits for the clock. Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { fillRules } from "./candidate-assignment-steps.ts";
import { bulkHttp, type BulkHttp, type Row } from "./candidate-bulk-support.ts";
import { removeRunFlow } from "./candidate-flow-run-steps.ts";
import { deployAndWait, list } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const processSteps = ["process/rule"];

const flowsPath = "/services/data/v65.0/candidate/flows";

/** The fixture's scheduled action: its wait and event. */
export const SCHEDULED = "Wait_For_Close.Reminder";

/** API names and the start of the records' names, unique to the run. */
export function processNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return {
    process: `Compat_P74_Deal_${suffix}`,
    flow: `Compat_P74_Follow_${suffix}`,
    prefix: `P74 Deal ${suffix}`,
  };
}
export type ProcessNames = ReturnType<typeof processNames>;

/** The process and the flow it launches, as deployed in one run. */
export function processFiles(names: ProcessNames): Record<string, string> {
  const read = (name: string) =>
    readFileSync(
      join(ROOT, `compat/fixtures/plan-74/acceptance/${name}.flow-meta.xml`),
    );
  const values = { FLOW: names.flow, PREFIX: names.prefix };
  return {
    [`flows/${names.process}.flow`]: fillRules(
      read("P74_Deal"),
      values,
    ).toString("utf8"),
    [`flows/${names.flow}.flow`]: read("P74_Follow_Up").toString("utf8"),
  };
}

/** Both can run: a flow stored inactive gets a Warning with the reasons. */
export function checkDeployed(result: Row) {
  assert.equal(result.success, true, "the deploy succeeds");
  const warnings = list<Row>(result.details?.componentSuccesses)
    .filter((m) => m.problemType === "Warning")
    .map((m) => m.problem);
  assert.deepEqual(warnings, []);
}

/** The process is listed with its process type and runs version 1. */
export function checkProcessListed(flows: Row[], name: string) {
  const found = flows.filter((f) => f.apiName === name);
  assert.equal(found.length, 1, "one process named " + name);
  assert.equal(found[0]!.processType, "Workflow");
  assert.equal(found[0]!.activeVersion, 1, "version 1 is active");
}

/** The one scheduled action: untried, for the record, with a due time. */
export function checkScheduled(items: Row[], record: string) {
  assert.equal(items.length, 1, "one scheduled action");
  const item = items[0]!;
  assert.equal(item.kind, "process");
  assert.equal(item.path, SCHEDULED);
  assert.equal(item.recordId, record);
  assert.equal(item.state, "pending");
  assert.equal(item.attempts, 0);
  // Five days before 2030-01-01, at midnight in the org's time zone.
  const due = Date.parse(item.dueAt);
  assert.ok(
    Math.abs(due - Date.parse("2029-12-27T00:00:00Z")) <= 14 * 3600 * 1000,
    "due five days before the close date",
  );
}

async function exerciseProcess(
  conn: Connection,
  http: BulkHttp,
  names: ProcessNames,
) {
  const zip = deployZip(
    { Flow: [names.process, names.flow] },
    processFiles(names),
  );
  checkDeployed(await deployAndWait(conn, zip));
  const listed = await http("GET", flowsPath);
  assert.equal(listed.status, 200);
  checkProcessListed(listed.json, names.process);
  const items = async () => {
    const r = await http("GET", `${flowsPath}/${names.process}/scheduled`);
    assert.equal(r.status, 200);
    return r.json.items as Row[];
  };
  assert.deepEqual(await items(), [], "nothing is scheduled yet");

  const made = await conn.sobject("Opportunity").create({
    Name: names.prefix + " one",
    StageName: "Qualify",
    CloseDate: "2030-01-01",
  });
  assert.ok(made.success && made.id, "the Opportunity is created");
  const saved = await conn.query<Row>(
    `SELECT NextStep, Description FROM Opportunity WHERE Id = '${made.id}'`,
  );
  const record = saved.records[0]!;
  assert.equal(record.NextStep, "Send the proposal", "the field update");
  assert.equal(
    record.Description,
    "Noted by the launched flow",
    "the launched flow's change",
  );
  checkScheduled(await items(), made.id);

  // The record leaves the criteria: its scheduled action goes.
  const edited = await conn
    .sobject("Opportunity")
    .update({ Id: made.id, StageName: "Propose" });
  assert.ok(edited.success, "the Opportunity is edited");
  assert.deepEqual(await items(), [], "the scheduled action is cancelled");
  const tasks = await conn.query<Row>(
    `SELECT Id FROM Task WHERE WhatId = '${made.id}'`,
  );
  assert.equal(tasks.records.length, 0, "the scheduled action never ran");
}

/**
 * process/rule: a save runs the process's field update and launched flow and
 * queues its scheduled action; an edit that leaves the criteria cancels it.
 */
export async function processFlows(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  assert.ok(admin.accessToken, "admin access token");
  const http = bulkHttp(c, admin.accessToken);
  const names = processNames(c.runId);
  const wipe = async () => {
    // Records first: a process with scheduled actions can't be deleted.
    const rows = await admin.query<Row>(
      `SELECT Id FROM Opportunity WHERE Name LIKE '${names.prefix}%'`,
    );
    for (const row of rows.records)
      await admin.sobject("Opportunity").destroy(row.Id!);
    await removeRunFlow(admin, names.process);
    await removeRunFlow(admin, names.flow);
  };
  await withReportCleanup(() => exerciseProcess(admin, http, names), wipe);
  passed("rule", "process");
}
