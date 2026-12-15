// Plan 61 acceptance: a formula field through JSforce. Decisions:
// docs/compat/plan-61-formula-fields.md.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";

export const formulaFieldSteps = ["formula/jsforce-formula-field"];

type Row = Record<string, any>;

const base = "/services/data/v65.0/candidate/formulaFields";

/**
 * Creates two formula fields on Account, one reading the other, then reads
 * them through describe and SOQL, tries to write one, and deletes both.
 */
export async function formulaFieldFlows(
  c: GateContext,
  o: { passed: Passed; admin: Connection },
) {
  const conn = o.admin;
  const tag = "p61-" + c.runId;
  // Field names allow letters, digits and single underscores only.
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const length = `P61_Len_${suffix}__c`;
  const long = `P61_Long_${suffix}__c`;
  const cleanup: LeadFixtures = [];
  const fields: string[] = [];
  const post = (body: Row) =>
    conn.request<Row>({
      method: "POST",
      url: base,
      body: JSON.stringify(body),
      headers: { "content-type": "application/json" },
    });
  await withReportCleanup(
    async () => {
      const created = await post({
        object: "Account",
        name: length,
        label: "P61 name length",
        formula: "LEN(Name)",
        returnType: "Number",
        precision: 18,
        scale: 0,
      });
      fields.push(`Account.${length}`);
      assert.equal(created.calculated, true);
      await post({
        object: "Account",
        name: long,
        label: "P61 long name",
        formula: `${length} > ${tag.length + 6}`,
        returnType: "Checkbox",
      });
      fields.unshift(`Account.${long}`);
      const describe = await conn.sobject("Account").describe();
      const field = describe.fields.find((f) => f.name === length) as
        Row | undefined;
      assert.ok(field);
      assert.equal(field.calculated, true);
      assert.equal(field.calculatedFormula, "LEN(Name)");
      assert.equal(field.type, "double");
      assert.equal(field.createable, false);
      assert.equal(field.updateable, false);
      for (const name of [tag + " short", tag + " much longer"]) {
        const row = await conn.sobject("Account").create({ Name: name });
        assert.ok(row.success && row.id);
        cleanup.push(["Account", row.id]);
      }
      const rows = await conn.query<Row>(
        `SELECT Name, ${length}, ${long} FROM Account WHERE Name LIKE '${tag} %' AND ${length} > 0 ORDER BY ${length} DESC`,
      );
      assert.deepEqual(
        rows.records.map((r) => [r.Name, r[length], r[long]]),
        [
          [tag + " much longer", tag.length + 12, true],
          [tag + " short", tag.length + 6, false],
        ],
      );
      const filtered = await conn.query<Row>(
        `SELECT Name FROM Account WHERE Name LIKE '${tag} %' AND ${long} = true`,
      );
      assert.deepEqual(
        filtered.records.map((r) => r.Name),
        [tag + " much longer"],
      );
      await assert.rejects(
        conn.sobject("Account").update({ Id: cleanup[0]![1], [length]: 1 }),
        { errorCode: "INVALID_FIELD_FOR_INSERT_UPDATE" },
      );
      // The field another formula reads can't be deleted first.
      await assert.rejects(
        conn.request({ method: "DELETE", url: `${base}/Account.${length}` }),
        { errorCode: "FIELD_INTEGRITY_EXCEPTION" },
      );
      o.passed("jsforce-formula-field", "formula");
    },
    async () => {
      await removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      });
      for (const full of fields)
        await conn
          .request({ method: "DELETE", url: `${base}/${full}` })
          .catch((e: { errorCode?: string }) => {
            // A field that was never created must not hide the real failure.
            if (e.errorCode !== "NOT_FOUND") throw e;
          });
    },
  );
}
