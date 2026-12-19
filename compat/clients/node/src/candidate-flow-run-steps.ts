// Plan 67 acceptance: an active autolaunched flow runs through the actions
// API (flows/run-autolaunched). The flow is the observation probe, deployed
// under a name unique to the run; expected values are observations 3 and 11
// of docs/compat/plan-67-flow-runtime.md. Everything runs against the
// candidate, never Salesforce.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { bulkHttp, type Row } from "./candidate-bulk-support.ts";
import { deployAndWait, destroy } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip, wrap } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

const PROBE = join(
  ROOT,
  "compat/fixtures/plan-67/force-app/main/default/flows/P67_Probe.flow-meta.xml",
);
const api = "/services/data/v65.0";

/** The flow's API name and the Account name prefix, unique to the run. */
export function runNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return { flow: `Compat_P67_Run_${suffix}`, prefix: `P67 Run ${suffix} ` };
}

/** Observation 3: three interviews of `basic`, in input order. */
export const basicInputs = [
  { mode: "basic", inN: 1.234, inName: "Ann" },
  { mode: "basic", inN: 2, inName: "Bo", inMaybe: "" },
  { mode: "basic", inN: 3, inMaybe: "z" },
];

const basicOutputs = [
  {
    outEqualsEmpty: false,
    outFormula: 2.47,
    outIsNull: true,
    outNullAdd: 1,
    outSum: 3.73,
    outText: "Hello Ann, n=1.23",
    outTextAdd: "x",
  },
  {
    outEqualsEmpty: true,
    outFormula: 4,
    outIsNull: false,
    outNullAdd: 1,
    outSum: 4.5,
    outText: "Hello Bo, n=2.00",
    outTextAdd: "x",
  },
  {
    outEqualsEmpty: false,
    outFormula: 6,
    outIsNull: false,
    outNullAdd: 1,
    outSum: 5.5,
    outText: "Hello , n=3.00",
    outTextAdd: "x",
  },
];

/** Observation 3: HTTP 200, one result per input, the outputs of each. */
export function checkBasic(status: number, results: Row[], name: string) {
  assert.equal(status, 200, "the call succeeds");
  assert.equal(results.length, basicOutputs.length, "one result per input");
  results.forEach((r, i) => {
    assert.equal(r.actionName, name);
    assert.equal(r.isSuccess, true, `interview ${i} succeeds`);
    assert.equal(r.errors, null);
    const out: Row = r.outputValues;
    assert.equal(out.Flow__InterviewStatus, "Finished");
    assert.ok(out.Flow__InterviewGuid, "an interview GUID");
    assert.equal(out.outFault, null);
    assert.equal(out.counter, null);
    for (const [key, want] of Object.entries(basicOutputs[i]!))
      assert.equal(out[key], want, `interview ${i} ${key}`);
  });
}

/** Observation 11: the names of three `createfail` interviews, the second failing. */
export const createFailInputs = (prefix: string) => [
  { mode: "createfail", name: prefix + "CF1" },
  { mode: "createfail", name: prefix + "CF2", failMe: true },
  { mode: "createfail", name: prefix + "CF3" },
];

/** Observation 11: HTTP 200, interviews 1 and 3 finish, 2 fails and is rolled back. */
export function checkCreateFail(
  status: number,
  results: Row[],
  accounts: string[],
  prefix: string,
) {
  assert.equal(status, 200, "another interview succeeded");
  assert.equal(results.length, 3);
  for (const i of [0, 2]) {
    assert.equal(results[i]!.isSuccess, true, `interview ${i} succeeds`);
    assert.equal(results[i]!.outputValues.Flow__InterviewStatus, "Finished");
    assert.match(String(results[i]!.outputValues.outId), /^001/);
  }
  const failed = results[1]!;
  assert.equal(failed.isSuccess, false, "interview 1 fails");
  assert.equal(failed.errors.length, 1);
  assert.equal(failed.errors[0].statusCode, "REQUIRED_FIELD_MISSING");
  assert.equal(
    failed.errors[0].message,
    "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [Name]. You can look up ExceptionCode values in the SOAP API Developer Guide.",
  );
  assert.deepEqual(failed.errors[0].fields, []);
  assert.equal(failed.outputValues.Flow__InterviewStatus, "Error");
  assert.deepEqual(
    accounts,
    [prefix + "CF1", prefix + "CF3"],
    "its Account is rolled back",
  );
}

export async function removeRunFlow(conn: Connection, flow: string) {
  const definition = wrap("FlowDefinition", "");
  const stored = await conn.query<Row>(
    `SELECT Id FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
  );
  if (stored.records.length > 0) {
    const off = deployZip(
      { FlowDefinition: [flow] },
      { [`flowDefinitions/${flow}.flowDefinition`]: definition },
    );
    assert.equal((await deployAndWait(conn, off)).success, true);
    await destroy(conn, { Flow: [flow], FlowDefinition: [flow] });
  }
}

/** flows/run-autolaunched: deploy, activate, invoke, then deactivate and delete. */
export async function flowRunAutolaunched(
  c: GateContext,
  o: { admin: Connection; passed: Passed },
) {
  const conn = o.admin;
  assert.ok(conn.accessToken, "admin access token");
  const http = bulkHttp(c, conn.accessToken);
  const { flow, prefix } = runNames(c.runId);
  const wipe = async () => {
    await removeRunFlow(conn, flow);
    const rows = await conn.query<Row>(
      `SELECT Id FROM Account WHERE Name LIKE '${prefix}%'`,
    );
    for (const row of rows.records)
      await conn.sobject("Account").destroy(row.Id);
  };
  const names = async () =>
    (
      await conn.query<Row>(
        `SELECT Name FROM Account WHERE Name LIKE '${prefix}%' ORDER BY Name`,
      )
    ).records.map((r) => String(r.Name));
  const invoke = (inputs: Row[]) =>
    http("POST", `${api}/actions/custom/flow/${flow}`, { inputs });

  await wipe();
  await withReportCleanup(async () => {
    // The fixture says <status>Active</status>: deploying it activates version 1.
    const xml = readFileSync(PROBE, "utf8");
    const zip = deployZip({ Flow: [flow] }, { [`flows/${flow}.flow`]: xml });
    const deployed = await deployAndWait(conn, zip);
    assert.equal(deployed.success, true, "the deploy succeeds");
    const view = await conn.query<Row>(
      `SELECT ActiveVersionId, IsActive FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
    );
    assert.equal(view.records.length, 1);
    assert.equal(view.records[0]!.IsActive, true, "version 1 is active");
    assert.ok(view.records[0]!.ActiveVersionId);

    const basic = await invoke(basicInputs);
    checkBasic(basic.status, basic.json, flow);

    const failing = await invoke(createFailInputs(prefix));
    checkCreateFail(failing.status, failing.json, await names(), prefix);
    o.passed("run-autolaunched", "flows");
  }, wipe);
  await wipe();
}
