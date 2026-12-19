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

export async function flowAfterSave(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const flow = `Compat_P69_After_${suffix}`;
  const prefix = `P69 After ${suffix} `;
  const opportunities = admin.sobject("Opportunity");
  const wipe = async () => {
    await removeRunFlow(admin, flow);
    const rows = await admin.query(
      `SELECT Id FROM Opportunity WHERE Name LIKE '${prefix}%'`,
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
  await wipe();
  await withReportCleanup(async () => {
    const xml = readFileSync(
      join(
        ROOT,
        "compat/fixtures/plan-69/acceptance/P69_After_Save.flow-meta.xml",
      ),
      "utf8",
    );
    // The fixture says <status>Active</status>: deploying it activates version 1.
    const deployed = await deployAndWait(
      admin,
      deployZip({ Flow: [flow] }, { [`flows/${flow}.flow`]: xml }),
    );
    assert.equal(deployed.success, true);
    const view = await admin.query<{ IsActive: boolean }>(
      `SELECT IsActive FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
    );
    assert.equal(view.records[0]?.IsActive, true);
    const name = `${prefix}Created`;
    const made = await opportunities.create({
      Name: name,
      StageName: "Prospecting",
      CloseDate: "2027-01-01",
    });
    assert.ok(made.success);
    const tasks = await admin.query<{ Subject: string }>(
      `SELECT Subject FROM Task WHERE WhatId = '${made.id}'`,
    );
    assert.equal(tasks.records.length, 1);
    assert.equal(tasks.records[0]?.Subject, `P69 after-save ${name}`);
  }, wipe);
  passed("after-save", "flows");
}
