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

export async function flowBeforeSave(
  c: GateContext,
  { admin, passed }: { admin: Connection; passed: Passed },
) {
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const flow = `Compat_P68_Fast_${suffix}`;
  const prefix = `P68 Fast ${suffix} `;
  const opportunities = admin.sobject("Opportunity");
  const wipe = async () => {
    await removeRunFlow(admin, flow);
    const rows = await admin.query(
      `SELECT Id FROM Opportunity WHERE Name LIKE '${prefix}%'`,
    );
    for (const row of rows.records) await opportunities.destroy(row.Id!);
  };
  const create = async (stage: string) => {
    const result = await opportunities.create({
      Name: prefix + stage,
      StageName: stage,
      CloseDate: "2027-01-01",
      Description: "Original description",
    });
    assert.ok(result.success);
    return result.id;
  };
  await wipe();
  await withReportCleanup(async () => {
    const xml = readFileSync(
      join(
        ROOT,
        "compat/fixtures/plan-68/acceptance/P68_Fast_Field_Update.flow-meta.xml",
      ),
      "utf8",
    );
    const deployed = await deployAndWait(
      admin,
      deployZip({ Flow: [flow] }, { [`flows/${flow}.flow`]: xml }),
    );
    assert.equal(deployed.success, true);
    const view = await admin.query<{ IsActive: boolean }>(
      `SELECT IsActive FROM FlowDefinitionView WHERE ApiName = '${flow}'`,
    );
    assert.equal(view.records[0]?.IsActive, true);
    const won = await create("Closed Won");
    assert.equal(
      (await opportunities.retrieve(won)).Description,
      "Won by flow",
    );
    const open = await create("Prospecting");
    assert.equal(
      (await opportunities.retrieve(open)).Description,
      "Original description",
    );
    assert.ok(
      (await opportunities.update({ Id: open, StageName: "Closed Won" }))
        .success,
    );
    assert.equal(
      (await opportunities.retrieve(open)).Description,
      "Won by flow",
    );
  }, wipe);
  passed("before-save", "flows");
}
