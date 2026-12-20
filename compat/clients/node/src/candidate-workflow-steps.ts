// Plan 73 acceptance: a workflow rule with a field update, a task and a time
// trigger (workflow/rule), in the oauth group after the assignment steps. It
// checks that the delayed action is queued and cancelled, so it never waits
// for the clock. Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { fillRules } from "./candidate-assignment-steps.ts";
import { bulkHttp, type BulkHttp, type Row } from "./candidate-bulk-support.ts";
import { deployAndWait, destroy, list } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const workflowSteps = ["workflow/rule"];

const rulesPath = "/services/data/v65.0/candidate/workflowRules";

/** The rule's name and the start of its records' names, unique to the run. */
export function workflowNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return { rule: `Compat_P73_${suffix}`, prefix: `P73 Rule ${suffix}` };
}
export type WorkflowNames = ReturnType<typeof workflowNames>;

/** The fixture for one run, with its rule declared active or inactive. */
export function workflowFile(names: WorkflowNames, active = true): string {
  const template = readFileSync(
    join(ROOT, "compat/fixtures/plan-73/acceptance/Opportunity.workflow"),
  );
  const values = { RULE: names.rule, PREFIX: names.prefix };
  const text = fillRules(template, values).toString("utf8");
  const declared = "<active>true</active>";
  assert.equal(text.split(declared).length, 2, "the file has one active rule");
  return text.replace(declared, `<active>${active}</active>`);
}

/** The rule runs as a whole: the deploy gives no Warning. */
export function checkDeployed(result: Row) {
  assert.equal(result.success, true, "the deploy succeeds");
  const messages = [
    ...list<Row>(result.details?.componentSuccesses),
    ...list<Row>(result.details?.componentFailures),
  ];
  const problems = messages.filter((m) => m.problem).map((m) => m.problem);
  assert.deepEqual(problems, []);
}

/** The one rule with this name in the list, active and able to run. */
export function checkRuleListed(rows: Row[], name: string): string {
  const found = rows.filter((r) => r.name === name);
  assert.equal(found.length, 1, "one rule named " + name);
  const rule = found[0]!;
  assert.equal(rule.object, "Opportunity");
  assert.equal(rule.active, true, "the rule is active");
  assert.equal(rule.runs, true, "the rule can run");
  assert.equal(rule.missing, 0, "every action runs");
  assert.ok(rule.id, "the rule has an ID");
  return rule.id as string;
}

/** The rule's task: its fields, its record and the record's owner. */
export function checkTask(tasks: Row[], owner: string) {
  assert.equal(tasks.length, 1, "one task");
  const task = tasks[0]!;
  assert.equal(task.Subject, "P73 call the customer");
  assert.equal(task.Priority, "High");
  assert.equal(task.Status, "Not Started");
  assert.equal(task.OwnerId, owner, "assigned to the record's owner");
  assert.ok(task.ActivityDate, "the task has a due date");
}

/** The time trigger's one item: pending for the record, due after its creation. */
export function checkPending(items: Row[], record: string, created: string) {
  assert.equal(items.length, 1, "one pending action");
  const item = items[0]!;
  assert.equal(item.recordId, record);
  assert.equal(item.state, "pending");
  assert.equal(item.attempts, 0);
  assert.ok(
    Date.parse(item.dueAt) > Date.parse(created),
    "due after the record was created",
  );
}

async function exerciseRule(
  conn: Connection,
  http: BulkHttp,
  names: WorkflowNames,
) {
  const files = { "workflows/Opportunity.workflow": workflowFile(names) };
  const zip = deployZip({ Workflow: ["Opportunity"] }, files);
  checkDeployed(await deployAndWait(conn, zip));
  const listed = await http("GET", `${rulesPath}?object=Opportunity`);
  assert.equal(listed.status, 200);
  const rule = checkRuleListed(listed.json, names.rule);
  const items = async () => {
    const detail = await http("GET", `${rulesPath}/${rule}`);
    assert.equal(detail.status, 200);
    return detail.json.items as Row[];
  };
  assert.deepEqual(await items(), [], "nothing is pending yet");

  const made = await conn.sobject("Opportunity").create({
    Name: names.prefix + " deal",
    StageName: "Prospecting",
    CloseDate: "2030-01-01",
  });
  assert.ok(made.success && made.id, "the Opportunity is created");
  const saved = await conn.query<Row>(
    `SELECT NextStep, Description, OwnerId, CreatedDate FROM Opportunity WHERE Id = '${made.id}'`,
  );
  const record = saved.records[0]!;
  assert.equal(record.NextStep, "Send the proposal", "the field update");
  assert.equal(record.Description, null, "the delayed update hasn't run");
  const tasks = () =>
    conn.query<Row>(
      `SELECT Subject, Priority, Status, OwnerId, ActivityDate FROM Task WHERE WhatId = '${made.id}'`,
    );
  checkTask((await tasks()).records, record.OwnerId);
  checkPending(await items(), made.id, record.CreatedDate);

  // The record stops matching: its pending action goes, and nothing fires.
  const edited = await conn
    .sobject("Opportunity")
    .update({ Id: made.id, StageName: "Qualification" });
  assert.ok(edited.success, "the Opportunity is edited");
  assert.deepEqual(await items(), [], "the pending action is cancelled");
  assert.equal((await tasks()).records.length, 1, "no second task");
}

/**
 * workflow/rule: a save runs the rule's field update and task and queues its
 * time trigger; an edit after which the record no longer matches cancels it.
 */
export async function workflowFlows(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  assert.ok(admin.accessToken, "admin access token");
  const http = bulkHttp(c, admin.accessToken);
  const names = workflowNames(c.runId);
  const wipe = async () => {
    const rows = await admin.query<Row>(
      `SELECT Id FROM Opportunity WHERE Name LIKE '${names.prefix}%'`,
    );
    for (const row of rows.records) {
      const tasks = await admin.query<Row>(
        `SELECT Id FROM Task WHERE WhatId = '${row.Id}'`,
      );
      for (const task of tasks.records)
        await admin.sobject("Task").destroy(task.Id!);
      await admin.sobject("Opportunity").destroy(row.Id!);
    }
    // An active rule can't be deleted: it goes inactive first.
    const off = {
      "workflows/Opportunity.workflow": workflowFile(names, false),
    };
    const zip = deployZip({ Workflow: ["Opportunity"] }, off);
    const result = await deployAndWait(admin, zip);
    assert.equal(result.success, true, "the inactive file deploys");
    await destroy(admin, { Workflow: ["Opportunity"] });
  };
  await withReportCleanup(() => exerciseRule(admin, http, names), wipe);
  passed("rule", "workflow");
}
