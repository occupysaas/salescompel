// Plan 72: run the original Visit desk flow as the owner of the interview.
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { bulkHttp, type Row } from "./candidate-bulk-support.ts";
import { removeRunFlow } from "./candidate-flow-run-steps.ts";
import { deployAndWait } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  reportsCleanup,
  withReportCleanup,
} from "./candidate-reports-assertions.ts";
import { deployZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

const base = "/services/data/v65.0/candidate/screenFlows";
const fixture = join(
  ROOT,
  "compat/fixtures/plan-72/acceptance/P72_Visit.flow-meta.xml",
);

export function checkVisitRule(status: number, body: Row) {
  assert.equal(status, 400);
  assert.equal(body.errorCode, "INVALID_ANSWERS");
  assert.deepEqual(body.fields, [
    {
      field: "Visitor",
      code: "RULE",
      message: "Enter at least three letters.",
    },
  ]);
}

export function checkVisitContacts(
  rows: Row[],
  account: string,
  names: string[],
) {
  assert.deepEqual(rows.map((row) => row.LastName).sort(), [...names].sort());
  assert.equal(new Set(rows.map((row) => row.Id)).size, names.length);
  for (const row of rows) {
    assert.ok(row.Id);
    assert.equal(row.AccountId, account);
  }
}

function field(run: Row, name: string): Row {
  const entry = run.screen.fields.find((f: Row) => f.name === name);
  assert.ok(entry, "expected field " + name);
  return entry;
}

export async function flowScreenRun(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const flow = "Compat_P72_Visit_" + suffix;
  const accountName = "P72 Host " + suffix;
  const visitors = ["P72 Arrival " + suffix, "P72 Return " + suffix];
  assert.ok(admin.accessToken);
  const http = bulkHttp(c, admin.accessToken);
  let path = "",
    account = "";
  const contacts = async () =>
    (
      await admin.query<Row>(
        `SELECT Id, LastName, AccountId FROM Contact WHERE LastName IN ('${visitors[0]}', '${visitors[1]}')` +
          (account ? ` OR AccountId = '${account}'` : ""),
      )
    ).records;
  await withReportCleanup(
    async () => {
      const zip = deployZip(
        { Flow: [flow] },
        { [`flows/${flow}.flow`]: readFileSync(fixture, "utf8") },
      );
      const deployed = await deployAndWait(admin, zip);
      assert.equal(deployed.success, true);
      const created = await admin
        .sobject("Account")
        .create({ Name: accountName });
      assert.ok(created.success);
      account = created.id;

      const start = await http("POST", `${base}/${flow}/runs`, {
        requestId: randomUUID(),
        inputs: { recordId: account },
      });
      assert.ok(start.json?.id, "start returned a saved run");
      path = `${base}/-/runs/${start.json.id}`;
      assert.equal(start.status, 201);
      let run = start.json;
      const step = async (action: string, body: Row = {}) => {
        const result = await http("POST", path + "/" + action, {
          revision: run.revision,
          ...body,
        });
        assert.equal(result.status, 200, action);
        run = result.json;
      };
      const onScreen = (name: string) => {
        assert.equal(run.status, "running");
        assert.equal(run.screen?.name, name);
      };
      onScreen("Arrival");
      assert.equal(run.recordId, account);
      const choices = field(run, "Host").choices;
      assert.deepEqual(
        choices.map((choice: Row) => choice.label),
        [accountName],
      );
      const Host = choices[0].id;
      const invalid = await http("POST", path + "/next", {
        revision: run.revision,
        answers: { Visitor: "Jo", Host },
      });
      checkVisitRule(invalid.status, invalid.json);
      checkVisitContacts(await contacts(), account, []);
      await step("next", { answers: { Visitor: visitors[0], Host } });
      onScreen("Handoff");
      await step("previous");
      onScreen("Arrival");
      assert.equal(field(run, "Visitor").value, visitors[0]);
      assert.equal(field(run, "Host").value, Host);
      checkVisitContacts(await contacts(), account, visitors.slice(0, 1));
      await step("next", { answers: { Visitor: visitors[1], Host } });
      onScreen("Handoff");
      const note = "Meet at the west entrance";
      await step("pause", {
        answers: { Note: note },
        reason: "Host is on the way",
      });
      assert.equal(run.status, "paused");
      assert.equal(run.screen, null);
      const paused = await http("GET", base + "/-/runs?status=paused");
      assert.equal(paused.status, 200);
      assert.equal(
        paused.json.runs.find((row: Row) => row.id === run.id)?.reason,
        "Host is on the way",
      );
      await step("resume");
      onScreen("Handoff");
      assert.equal(run.resumed, true);
      assert.equal(field(run, "Note").value, note);
      await step("next", { answers: { Note: note } });
      assert.equal(run.status, "finished");
      checkVisitContacts(await contacts(), account, visitors);
    },
    () =>
      reportsCleanup([
        [
          "resources",
          async () => {
            if (!path) return;
            const removed = await http("DELETE", path);
            // Finish already removed the run. A failed check can leave it open or paused.
            if (removed.status !== 204) {
              assert.equal(removed.status, 404);
              assert.equal(removed.json[0].errorCode, "NOT_FOUND");
            }
          },
        ],
        [
          "resources",
          async () => {
            for (const row of await contacts())
              await admin.sobject("Contact").destroy(row.Id);
          },
        ],
        [
          "resources",
          async () => {
            const rows = await admin.query<Row>(
              `SELECT Id FROM Account WHERE Name = '${accountName}'`,
            );
            for (const row of rows.records)
              await admin.sobject("Account").destroy(row.Id);
          },
        ],
        ["resources", () => removeRunFlow(admin, flow)],
      ]),
  );
  passed("screen-run", "flows");
}
