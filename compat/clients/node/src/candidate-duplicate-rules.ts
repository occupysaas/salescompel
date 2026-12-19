// Plan 77 acceptance: the standard account duplicate rule through JSforce and
// REST. Decisions: docs/compat/plan-77-duplicate-rules.md.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";

export const duplicateRuleSteps = ["duplicates/jsforce-duplicate-rule"];

type Row = Record<string, any>;

/**
 * Creates an account, then a second one with the same name and phone: the
 * standard rule alerts, the API refuses the save and names the first record,
 * and the Duplicate Rule Header's allowSave lets it through.
 */
export async function duplicateRuleFlows(
  c: GateContext,
  o: { passed: Passed; admin: Connection },
) {
  const conn = o.admin;
  const name = `P77 ${c.runId} Sporting Company`;
  // A phone number no other run uses, so only this run's records match.
  const digits = BigInt(
    "0x" + createHash("sha256").update(c.runId).digest("hex"),
  )
    .toString()
    .slice(0, 10);
  const phone = `(${digits.slice(0, 3)}) ${digits.slice(3, 6)}-${digits.slice(6)}`;
  const cleanup: LeadFixtures = [];
  const post = (headers: Record<string, string>) =>
    fetch(`${conn.instanceUrl}/services/data/v65.0/sobjects/Account`, {
      method: "POST",
      headers: {
        authorization: `Bearer ${conn.accessToken}`,
        "content-type": "application/json",
        ...headers,
      },
      body: JSON.stringify({ Name: name + " Inc", Phone: digits }),
    });
  await withReportCleanup(
    async () => {
      const first = await conn
        .sobject("Account")
        .create({ Name: name, Phone: phone });
      assert.ok(first.success && first.id);
      cleanup.push(["Account", first.id]);
      await assert.rejects(
        conn.sobject("Account").create({ Name: name, Phone: phone }),
        { errorCode: "DUPLICATES_DETECTED" },
      );
      const refused = await post({});
      assert.equal(refused.status, 400);
      const [error] = (await refused.json()) as Row[];
      assert.equal(error!.errorCode, "DUPLICATES_DETECTED");
      const result = error!.duplicateResult as Row;
      assert.equal(result.allowSave, true);
      assert.equal(result.duplicateRule, "Standard_Account_Duplicate_Rule");
      assert.equal(result.duplicateRuleEntityType, "Account");
      assert.equal(error!.message, result.errorMessage);
      assert.deepEqual(
        result.matchResults.map((m: Row) => [
          m.entityType,
          m.success,
          m.matchRecords.map((r: Row) => r.record.Id),
        ]),
        [["Account", true, [first.id]]],
      );
      const allowed = await post({
        "Sforce-Duplicate-Rule-Header": "allowSave=true",
      });
      assert.equal(allowed.status, 201);
      const second = (await allowed.json()) as Row;
      cleanup.push(["Account", second.id]);
      // The standard rule only reports on edit, so an edit saves.
      const edited = await conn
        .sobject("Account")
        .update({ Id: second.id, Phone: phone });
      assert.ok(edited.success);
      o.passed("jsforce-duplicate-rule", "duplicates");
    },
    async () => {
      await removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      });
    },
  );
}
