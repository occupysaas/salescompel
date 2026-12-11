import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import assert from "node:assert/strict";
import { importTree } from "./candidate-composite-tree.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  candidateRequest,
  createFixture,
} from "./candidate-acceptance-fixtures.ts";
import type { ParsedResult, GateID } from "./candidate-acceptance-contract.ts";
export const stepResult = (
  c: Pick<GateContext, "runId">,
  suite: GateID,
  ids: string[],
): ParsedResult => ({
  schemaVersion: 1,
  runId: c.runId,
  suite,
  complete: true,
  exitCode: 0,
  tests: ids.map((id) => ({ id, outcome: "passed" })),
});
interface RestartBaseline {
  account: string;
  contact: string;
  a: Record<string, any> | null;
  b: Record<string, any> | null;
}
export function assertRestartBaseline(runId: string, before: RestartBaseline) {
  const name = "p15-" + runId + "-restart";
  assert.match(before.account, /^[A-Za-z0-9]{18}$/);
  assert.match(before.contact, /^[A-Za-z0-9]{18}$/);
  assert.equal(before.a?.Id, before.account);
  assert.equal(before.a?.Name, name);
  assert.equal(before.a?.Compat_Text__c, "retained text");
  assert.equal(before.a?.Compat_Key__c, name);
  assert.equal(before.b?.Id, before.contact);
  assert.equal(before.b?.FirstName, "Restart");
  assert.equal(before.b?.LastName, name);
  assert.equal(before.b?.AccountId, before.account);
}
export async function seedRestartFixture(c: GateContext) {
  const name = "p15-" + c.runId + "-restart",
    account = await createFixture(
      c,
      "restart-account",
      "Account",
      { Name: name, Compat_Text__c: "retained text", Compat_Key__c: name },
      [name],
    ),
    contact = await createFixture(
      c,
      "restart-contact",
      "Contact",
      { FirstName: "Restart", LastName: name, AccountId: account },
      [name],
    );
  const before = {
    account,
    contact,
    a: (
      await candidateRequest(
        c,
        "admin",
        `/services/data/v65.0/sobjects/Account/${account}`,
      )
    ).body,
    b: (
      await candidateRequest(
        c,
        "admin",
        `/services/data/v65.0/sobjects/Contact/${contact}`,
      )
    ).body,
  };
  assertRestartBaseline(c.runId, before);
  await writeFile(join(c.scratch, "restart.json"), JSON.stringify(before), {
    mode: 0o600,
    flag: "wx",
  });
  await verifyRestartFixture(c);
}
export async function verifyRestartFixture(
  c: GateContext,
): Promise<ParsedResult> {
  const before = JSON.parse(
    await readFile(join(c.scratch, "restart.json"), "utf8"),
  );
  assertRestartBaseline(c.runId, before);
  for (const [object, id, key] of [
    ["Account", before.account, "a"],
    ["Contact", before.contact, "b"],
  ]) {
    const r = await candidateRequest(
      c,
      "admin",
      `/services/data/v65.0/sobjects/${object}/${id}`,
    );
    assert.equal(r.status, 200);
    assert.deepEqual(r.body, before[key]);
  }
  const q = await candidateRequest(
    c,
    "admin",
    "/services/data/v65.0/query?q=" +
      encodeURIComponent(
        `SELECT Id,LastName,Account.Name FROM Contact WHERE AccountId = '${before.account}'`,
      ),
  );
  assert.equal(q.status, 200);
  const records = (q.body as { records: Array<Record<string, any>> }).records;
  assert.equal(records.length, 1);
  assert.equal(records[0].Id, before.contact);
  assert.equal((records[0].Account as Record<string, any>).Name, before.a.Name);
  assert.equal(
    (
      await candidateRequest(
        c,
        "other",
        `/services/data/v65.0/sobjects/Account/${before.account}`,
      )
    ).status,
    404,
  );
  const restricted = await candidateRequest(
    c,
    "restricted",
    "/services/data/v65.0/query?q=" +
      encodeURIComponent("SELECT Compat_Text__c FROM Account"),
  );
  assert.equal(restricted.status, 400);
  return stepResult(c, "restart", [
    "restart/identity",
    "restart/values",
    "restart/policy",
  ]);
}
export function parseCLIResult(text: string) {
  const r = JSON.parse(text);
  if (r?.status !== 0 || !r.result || typeof r.result !== "object")
    throw new Error("RESULT");
  return r.result;
}
export async function runNativeCLI(c: GateContext): Promise<ParsedResult> {
  const { runCommand } = await import("./candidate-acceptance-process.ts");
  const { ROOT, SF_BIN } = await import("./versions.ts");
  const { recordFixtureEvent } =
    await import("./candidate-acceptance-fixtures.ts");
  const steps: string[] = [];
  const alias = "p15-" + c.runId;
  const cli = async (args: string[]) => {
    let stdout = "";
    const r = await runCommand(
      {
        executable: process.execPath,
        argv: [SF_BIN, ...args, "--json"],
        cwd: c.scratch,
        env: { ...c.env, SF_ACCESS_TOKEN: c.tokens.admin },
        timeout: 60000,
        privateOutput: (out) => {
          stdout = out;
        },
      },
      c.processes,
      "cli",
    );
    if (r.exitCode !== 0 || !r.complete) throw new Error("PROCESS");
    return parseCLIResult(stdout);
  };
  await cli([
    "org",
    "login",
    "access-token",
    "--instance-url",
    c.url,
    "--alias",
    alias,
    "--no-prompt",
  ]);
  steps.push("cli/login");
  const common = [
    "--target-org",
    alias,
    "--api-version",
    "65.0",
    "--sobject",
    "Account",
  ];
  const name = "p15-" + c.runId + "-cli";
  const e = {
    schemaVersion: 1 as const,
    runId: c.runId,
    operationId: "cli-create",
    principal: "admin" as const,
    object: "Account" as const,
    names: [name, name + "-updated"],
    kind: "intent" as const,
  };
  await recordFixtureEvent(c.fixtureJournal, e);
  const created = await cli([
    "data",
    "create",
    "record",
    ...common,
    "--values",
    "Name=" + name,
  ]);
  if (!created.success || typeof created.id !== "string")
    throw new Error("ASSERTION");
  const id = created.id;
  await recordFixtureEvent(c.fixtureJournal, { ...e, kind: "known", id });
  steps.push("cli/create");
  const get = () =>
    cli(["data", "get", "record", ...common, "--record-id", id]);
  assert.equal((await get()).Name, name);
  steps.push("cli/read");
  await cli([
    "data",
    "update",
    "record",
    ...common,
    "--record-id",
    id,
    "--values",
    "Name=" + name + "-updated",
  ]);
  assert.equal((await get()).Name, name + "-updated");
  steps.push("cli/update");
  const failedQueries: string[] = [];
  const checkQuery = async (step: string, check: () => Promise<void>) => {
    try {
      await check();
      steps.push(step);
    } catch {
      failedQueries.push(step);
    }
  };
  const query = (soql: string) =>
    cli([
      "data",
      "query",
      "--target-org",
      alias,
      "--api-version",
      "65.0",
      "--query",
      soql,
    ]);
  await checkQuery("cli/query", async () => {
    const q = await query(`SELECT Id,Name FROM Account WHERE Id = '${id}'`);
    assert.equal(q.records.length, 1);
    assert.equal(q.records[0].Id, id);
    assert.equal(q.records[0].Name, name + "-updated");
  });
  await checkQuery("cli/query-contact", async () => {
    // Separate journaled parent leaves the original CLI delete/absence journey intact.
    const parentName = name + "-query-parent";
    const parent = await createFixture(
      c,
      "cli-query-parent",
      "Account",
      { Name: parentName },
      [parentName],
    );
    const childName = name + "-query-contact";
    const child = await createFixture(
      c,
      "cli-query-contact",
      "Contact",
      { LastName: childName, AccountId: parent },
      [childName],
    );
    const q = await query(
      `SELECT Id,LastName,AccountId FROM Contact WHERE Id = '${child}'`,
    );
    assert.equal(q.records.length, 1);
    assert.equal(q.records[0].Id, child);
    assert.equal(q.records[0].LastName, childName);
    assert.equal(q.records[0].AccountId, parent);
  });
  await checkQuery("cli/query-empty", async () => {
    const q = await query(
      `SELECT Id,Name FROM Account WHERE Name = '${name}-never-created'`,
    );
    assert.equal(q.totalSize, 0);
    assert.deepEqual(q.records, []);
  });
  await checkQuery("cli/query-relationship", async () => {
    const parentName = name + "-relationship-parent";
    const parent = await createFixture(
      c,
      "cli-query-relationship-parent",
      "Account",
      { Name: parentName },
      [parentName],
    );
    const childName = name + "-relationship-contact";
    const child = await createFixture(
      c,
      "cli-query-relationship-contact",
      "Contact",
      { LastName: childName, AccountId: parent },
      [childName],
    );
    const q = await query(
      `SELECT Name, Account.Name FROM Contact WHERE Id = '${child}'`,
    );
    assert.equal(q.records.length, 1);
    assert.equal(q.records[0].Name, childName);
    assert.equal(q.records[0].Account.Name, parentName);
  });
  await checkQuery("cli/query-children", async () => {
    const parentName = name + "-children-parent";
    const parent = await createFixture(
      c,
      "cli-query-children-parent",
      "Account",
      { Name: parentName },
      [parentName],
    );
    const childName = name + "-children-contact";
    await createFixture(
      c,
      "cli-query-children-contact",
      "Contact",
      { LastName: childName, AccountId: parent },
      [childName],
    );
    const q = await query(
      `SELECT Name, (SELECT LastName FROM Contacts) FROM Account WHERE Id = '${parent}'`,
    );
    assert.equal(q.records.length, 1);
    assert.equal(q.records[0].Name, parentName);
    assert.equal(q.records[0].Contacts.totalSize, 1);
    assert.equal(q.records[0].Contacts.records[0].LastName, childName);
  });
  for (const mode of ["files", "plan"] as const)
    await checkQuery("cli/tree-" + mode, () => importTree(c, cli, alias, mode));
  await cli(["data", "delete", "record", ...common, "--record-id", id]);
  steps.push("cli/delete");
  assert.equal(
    (
      await candidateRequest(
        c,
        "admin",
        `/services/data/v65.0/sobjects/Account/${id}`,
      )
    ).status,
    404,
  );
  steps.push("cli/absence");
  const result = stepResult(c, "cli", steps);
  if (failedQueries.length) {
    result.exitCode = 1;
    result.tests.push(
      ...failedQueries.map((id) => ({ id, outcome: "failed" as const })),
    );
  }
  return result;
}
