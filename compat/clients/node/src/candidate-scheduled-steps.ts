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

// Waiting for the scheduler to run the path: a deadline only a hang reaches,
// never a timing assertion.
const DEADLINE_MS = 5 * 60 * 1000;
const POLL_MS = 10 * 1000;

export async function flowScheduledPath(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const flow = `Compat_P70_Sched_${suffix}`;
  const prefix = `P70 Sched ${suffix} `;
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
        "compat/fixtures/plan-70/acceptance/P70_Scheduled_Path.flow-meta.xml",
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
    const query = `SELECT Subject FROM Task WHERE WhatId = '${made.id}'`;
    // The path is not immediate: nothing exists right after the save.
    assert.equal((await admin.query(query)).records.length, 0);
    const deadline = Date.now() + DEADLINE_MS;
    let tasks = await admin.query<{ Subject: string }>(query);
    while (tasks.records.length === 0 && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, POLL_MS));
      tasks = await admin.query<{ Subject: string }>(query);
    }
    assert.equal(tasks.records.length, 1, "scheduled path created no Task");
    assert.equal(tasks.records[0]?.Subject, `P70 scheduled ${name}`);
  }, wipe);
  passed("scheduled-path", "flows");
}
