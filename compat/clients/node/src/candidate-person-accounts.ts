import assert from "node:assert/strict";
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { LifecycleOptions } from "./candidate-lifecycle.ts";
import { provisionLoadTenant } from "./candidate-load-support.ts";
import { ownerCommand } from "./candidate-schema-runtime.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { sfAs } from "./candidate-permissions.ts";
import { csvObjects, toCsv } from "./candidate-bulk-support.ts";

export async function personAccounts(c: GateContext, o: LifecycleOptions) {
  const { id, conn, token } = await provisionLoadTenant(c, "P");
  await ownerCommand(c, ["person-accounts", "enable", "--tenant", id]);
  const types = await conn.query<{ Id: string }>(
    "SELECT Id FROM RecordType WHERE SobjectType = 'Account' AND IsPersonType = true",
  );
  const RecordTypeId = types.records[0]?.Id;
  assert.ok(RecordTypeId);
  const accounts = conn.sobject("Account");
  const last = "P78" + c.runId;
  const created = await accounts.create({
    RecordTypeId,
    LastName: last + "JS",
  });
  assert.ok(created.success);
  try {
    const email = "person78@example.org";
    await accounts.update({ Id: created.id, PersonEmail: email });
    const {
      records: [person],
    } = await conn.query<Record<string, any>>(
      `SELECT IsPersonAccount, PersonContactId, PersonEmail FROM Account WHERE Id = '${created.id}'`,
    );
    assert.equal(person?.IsPersonAccount, true);
    assert.equal(person?.PersonEmail, email);
    assert.match(person?.PersonContactId, /^003/);
  } finally {
    await accounts.destroy(created.id);
  }
  const probe = await pythonProbe(c, token, "--person-accounts", {
    COMPAT_PROBE_BODY: JSON.stringify({
      RecordTypeId,
      LastName: last + "Python",
    }),
  });
  assert.equal(probe.mirrored, true);

  const alias = "p78-" + c.runId;
  const run = async (...args: string[]) => {
    const r = await sfAs(c, { ...o.sfEnv, SF_ACCESS_TOKEN: token }, args, {
      prefix: "Person",
      stage: "accounts",
      check: "person-accounts",
    });
    assert.equal(r.exit, 0);
    return r.json.result;
  };
  await run(
    "org",
    "login",
    "access-token",
    "--instance-url",
    c.url,
    "--alias",
    alias,
    "--no-prompt",
  );
  const flags = ["--target-org", alias, "--api-version", "65.0", "--wait", "5"];
  const input = join(c.scratch, "person-in.csv"),
    output = join(c.scratch, "person-out.csv");
  const name = last + "CLI";
  const query = `SELECT Id, LastName, PersonContactId FROM Account WHERE LastName = '${name}' AND IsPersonAccount = true`;
  await writeFile(
    input,
    toCsv(["RecordTypeId", "LastName"], [[RecordTypeId, name]]),
  );
  try {
    const result = await run(
      "data",
      "import",
      "bulk",
      ...flags,
      "--sobject",
      "Account",
      "--file",
      input,
    );
    assert.equal(result.successfulRecords, 1);
    await run(
      "data",
      "export",
      "bulk",
      ...flags,
      "--query",
      query,
      "--output-file",
      output,
      "--result-format",
      "csv",
    );
    const rows = csvObjects(await readFile(output, "utf8"));
    assert.equal(rows.length, 1);
    assert.equal(rows[0]!["LastName"], name);
    assert.match(rows[0]!["PersonContactId"]!, /^003/);
  } finally {
    for (const row of (await conn.query<{ Id: string }>(query)).records)
      await accounts.destroy(row.Id);
  }
  o.passed("person-accounts", "accounts");
}
