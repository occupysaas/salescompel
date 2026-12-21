// Plan 86 acceptance: a Custom Error element fails the triggering record in a
// before-save and an after-save flow (flows/custom-error). Runs against the
// candidate only. Expected shapes: docs/compat/plan-86-flow-custom-errors.md.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { removeRunFlow } from "./candidate-flow-run-steps.ts";
import { deployAndWait } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

/** One Collections error of a Custom Error message; no field: a window message. */
export const customError = (message: string, ...fields: string[]) => ({
  statusCode: "FIELD_CUSTOM_VALIDATION_EXCEPTION",
  message,
  fields,
});

/**
 * Checks one Collections result per named row: a row in expected fails with
 * exactly those errors, in order, and every other row is saved.
 */
export function checkCustomErrorRows(
  results: unknown[],
  names: string[],
  expected: Map<string, ReturnType<typeof customError>[]>,
) {
  assert.equal(results.length, names.length, "one result per row");
  names.forEach((name, i) => {
    const row = results[i] as { success: boolean; errors: unknown[] };
    const errors = expected.get(name) ?? [];
    const got = { success: row.success, errors: row.errors };
    const want = { success: errors.length === 0, errors };
    assert.deepEqual(got, want, `${name}: ${JSON.stringify(got)}`);
  });
}

export async function flowCustomError(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const before = `Compat_P86_Before_${suffix}`;
  const after = `Compat_P86_After_${suffix}`;
  const opportunities = admin.sobject("Opportunity");
  const wipe = async () => {
    await removeRunFlow(admin, before);
    await removeRunFlow(admin, after);
    const rows = await admin.query(
      `SELECT Id FROM Opportunity WHERE Name LIKE 'P86 % ${suffix}'`,
    );
    for (const row of rows.records) {
      const tasks = await admin.query(
        `SELECT Id FROM Task WHERE WhatId = '${row.Id}'`,
      );
      for (const task of tasks.records)
        await admin.sobject("Task").destroy(task.Id!);
      await opportunities.destroy(row.Id!);
    }
  };
  const activate = async (flow: string, file: string) => {
    const path = join(ROOT, "compat/fixtures/plan-86/acceptance", file);
    // The fixture says <status>Active</status>: deploying it activates version 1.
    const deployed = await deployAndWait(
      admin,
      deployZip(
        { Flow: [flow] },
        { [`flows/${flow}.flow`]: readFileSync(path, "utf8") },
      ),
    );
    assert.equal(deployed.success, true);
    const view = await admin.query<{ IsActive: boolean }>(
      `SELECT IsActive FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
    );
    assert.equal(view.records[0]?.IsActive, true, flow + " is active");
  };
  // JSforce sends an array through sObject Collections.
  const create = (names: string[]) =>
    opportunities.create(
      names.map((Name) => ({
        Name,
        StageName: "Prospecting",
        CloseDate: "2027-01-01",
      })),
      { allOrNone: false },
    );
  await wipe();
  await withReportCleanup(async () => {
    await activate(before, "P86_Before_Error.flow-meta.xml");
    await activate(after, "P86_After_Error.flow-meta.xml");
    const blocked = [`P86 Blocked ${suffix}`, `P86 Blocked2 ${suffix}`];
    const names = [blocked[0]!, `P86 Open ${suffix}`, blocked[1]!];
    const refusals = new Map(
      blocked.map((name) => [
        name,
        [
          customError(`P86 blocked ${name}`),
          customError("P86 amount needs review", "Amount"),
        ],
      ]),
    );
    checkCustomErrorRows(await create(names), names, refusals);

    const stop = `P86 Stop ${suffix}`;
    checkCustomErrorRows(
      await create([stop]),
      [stop],
      new Map([[stop, [customError("P86 after-save stop")]]]),
    );
    // The Task the after-save flow created first rolled back with the record.
    const tasks = await admin.query(
      `SELECT Id FROM Task WHERE Subject = 'P86 after ${stop}'`,
    );
    assert.equal(tasks.records.length, 0, "no Task remains");
    const stored = await admin.query<{ Name: string }>(
      `SELECT Name FROM Opportunity WHERE Name LIKE 'P86 % ${suffix}'`,
    );
    assert.deepEqual(
      stored.records.map((row) => row.Name),
      [names[1]],
      "only the open row is stored",
    );
  }, wipe);
  passed("custom-error", "flows");
}
