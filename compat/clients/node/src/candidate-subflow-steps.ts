// Plan 71 acceptance: a subflow that sends email (flows/subflow-email) and the
// log of a failed flow (flows/failure-log). The fixtures' entry conditions
// match only these steps' records. Everything runs against the candidate,
// never Salesforce.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { bulkHttp, type Row } from "./candidate-bulk-support.ts";
import { removeRunFlow } from "./candidate-flow-run-steps.ts";
import { deployAndWait } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip } from "./metadata-zip.ts";
import {
  sinkHeader,
  waitForSinkMessages,
  type SinkMessage,
} from "./smtp-sink-messages.ts";
import { ROOT } from "./versions.ts";

// Waiting for a mail worker: a deadline only a hang reaches, never a timing
// assertion.
const DEADLINE_MS = 5 * 60 * 1000;
const failuresPath = "/services/data/v65.0/candidate/flowFailures";

/** The address P71_Parent passes to its child. */
export const RECIPIENT = "p71-subflow@example.com";

/** Flow API names and Opportunity names, unique to the run. */
export function subflowNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return {
    parent: `Compat_P71_Parent_${suffix}`,
    child: `Compat_P71_Child_${suffix}`,
    failing: `Compat_P71_Failing_${suffix}`,
    mail: `P71 Mail ${suffix}`,
    fail: `P71 Fail ${suffix}`,
  };
}

export const subflowFixture = (name: string) =>
  readFileSync(
    join(ROOT, `compat/fixtures/plan-71/acceptance/${name}.flow-meta.xml`),
    "utf8",
  );

/** P71_Parent, calling the child by its name in this run. */
export function parentFlow(child: string) {
  const xml = subflowFixture("P71_Parent");
  const call = "<flowName>P71_Child</flowName>";
  assert.equal(xml.split(call).length, 2, "the parent calls P71_Child once");
  return xml.replace(call, `<flowName>${child}</flowName>`);
}

/** The log entry of the refused save: the flow, its element and the error. */
export function checkFailure(entry: Row, flow: string) {
  assert.equal(entry.flow, flow);
  assert.equal(entry.version, 1);
  assert.equal(entry.element, "Create_Contact");
  assert.equal(entry.elementKind, "recordCreates");
  assert.equal(entry.code, "REQUIRED_FIELD_MISSING");
  assert.match(entry.message, /Required fields are missing: \[LastName\]/);
  assert.equal(entry.source, "after-save");
  assert.equal(entry.recordId, "", "the record was never saved");
  assert.equal(entry.emailStatus, "queued");
  assert.ok(entry.interviewGuid, "an interview GUID");
}

interface Options {
  admin: Connection;
  passed: Passed;
}

/** Deploys flows whose files say Active and checks that they are. */
async function deployActive(conn: Connection, flows: Record<string, string>) {
  const names = Object.keys(flows);
  const files = Object.fromEntries(
    names.map((name) => [`flows/${name}.flow`, flows[name]!]),
  );
  const deployed = await deployAndWait(conn, deployZip({ Flow: names }, files));
  assert.equal(deployed.success, true);
  for (const name of names) {
    const view = await conn.query<{ IsActive: boolean }>(
      `SELECT IsActive FROM FlowDefinitionView WHERE ApiName = '${name}'`,
    );
    assert.equal(view.records[0]?.IsActive, true, name + " is active");
  }
}

async function removeOpportunities(conn: Connection, name: string) {
  const rows = await conn.query(
    `SELECT Id FROM Opportunity WHERE Name = '${name}'`,
  );
  for (const row of rows.records)
    await conn.sobject("Opportunity").destroy(row.Id!);
}

const opportunity = (name: string) => ({
  Name: name,
  StageName: "Prospecting",
  CloseDate: "2027-01-01",
});

/** The one message with this subject. Other steps' mail shares the sink. */
async function delivered(c: GateContext, subject: string) {
  const dir = c.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR;
  assert.ok(dir, "the run's SMTP sink directory is set");
  const match = (m: SinkMessage) => sinkHeader(m, "Subject") === subject;
  const found = await waitForSinkMessages(dir, match, 1, DEADLINE_MS);
  assert.equal(found.length, 1, "delivered once: " + subject);
  return found[0]!;
}

/**
 * flows/subflow-email: creating an Opportunity runs the parent, its child
 * sends mail, and the parent saves the child's output on the record.
 */
export async function flowSubflowEmail(
  c: GateContext,
  { admin, passed }: Options,
) {
  const names = subflowNames(c.runId);
  const wipe = async () => {
    await removeRunFlow(admin, names.parent);
    await removeRunFlow(admin, names.child);
    await removeOpportunities(admin, names.mail);
  };
  await wipe();
  await withReportCleanup(async () => {
    await deployActive(admin, {
      [names.parent]: parentFlow(names.child),
      [names.child]: subflowFixture("P71_Child"),
    });
    const made = await admin
      .sobject("Opportunity")
      .create(opportunity(names.mail));
    assert.ok(made.success);
    const subject = `P71 subflow ${names.mail}`;
    const saved = await admin.query<{ NextStep: string }>(
      `SELECT NextStep FROM Opportunity WHERE Id = '${made.id}'`,
    );
    assert.equal(saved.records[0]?.NextStep, subject, "the child's output");
    const mail = await delivered(c, subject);
    assert.deepEqual(mail.to, [RECIPIENT]);
    assert.ok(mail.data.includes("Sent by the P71 acceptance subflow."));
  }, wipe);
  passed("subflow-email", "flows");
}

/**
 * flows/failure-log: a failing flow refuses the save and leaves one log entry
 * naming its element, and an error email goes to the user who deployed it.
 */
export async function flowFailureLog(
  c: GateContext,
  { admin, passed }: Options,
) {
  assert.ok(admin.accessToken, "admin access token");
  const http = bulkHttp(c, admin.accessToken);
  const names = subflowNames(c.runId);
  // Deleting the flow deletes its log entries.
  const wipe = async () => {
    await removeRunFlow(admin, names.failing);
    await removeOpportunities(admin, names.fail);
  };
  await wipe();
  await withReportCleanup(async () => {
    await deployActive(admin, {
      [names.failing]: subflowFixture("P71_Failing"),
    });
    await assert.rejects(
      admin.sobject("Opportunity").create(opportunity(names.fail)),
      { errorCode: "REQUIRED_FIELD_MISSING" },
    );
    const rows = await admin.query(
      `SELECT Id FROM Opportunity WHERE Name = '${names.fail}'`,
    );
    assert.equal(rows.records.length, 0, "the save is refused");

    const list = () => http("GET", `${failuresPath}?flow=${names.failing}`);
    const logged = await list();
    assert.equal(logged.status, 200);
    assert.equal(logged.json.items.length, 1, "one entry");
    assert.equal(logged.json.more, false);
    const entry: Row = logged.json.items[0];
    checkFailure(entry, names.failing);
    const one = `${failuresPath}/${entry.id}`;
    const read = await http("GET", one);
    assert.equal(read.status, 200);
    assert.deepEqual(read.json, entry);

    const mail = await delivered(c, `Error in flow ${names.failing}`);
    const user = await admin.query<{ Email: string }>(
      `SELECT Email FROM User WHERE Id = '${entry.runAs}'`,
    );
    assert.deepEqual(mail.to, [user.records[0]?.Email]);
    assert.ok(mail.data.includes("Create_Contact"), "names the element");

    assert.equal((await http("DELETE", one)).status, 204);
    assert.equal((await http("GET", one)).status, 404);
    assert.deepEqual((await list()).json, { items: [], more: false });
  }, wipe);
  passed("failure-log", "flows");
}
