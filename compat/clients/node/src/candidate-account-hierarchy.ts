// Plan 57 acceptance: an account hierarchy through JSforce. Decisions:
// docs/compat/plan-57-account-hierarchy.md.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";

export const accountHierarchySteps = ["accounts/jsforce-hierarchy"];

type Row = Record<string, any>;

/** Creates a three-level hierarchy, reads it both ways and tries to close a cycle. */
export async function accountHierarchyFlows(
  c: GateContext,
  o: { passed: Passed; admin: Connection },
) {
  const conn = o.admin;
  const tag = "p57-" + c.runId;
  const cleanup: LeadFixtures = [];
  const create = async (name: string, parent?: string) => {
    const row = await conn
      .sobject("Account")
      .create(parent ? { Name: name, ParentId: parent } : { Name: name });
    assert.ok(row.success && row.id);
    cleanup.push(["Account", row.id]);
    return row.id;
  };
  await withReportCleanup(
    async () => {
      const describe = await conn.sobject("Account").describe();
      const field = describe.fields.find((f) => f.name === "ParentId");
      assert.ok(field);
      assert.equal(field.type, "reference");
      assert.equal(field.relationshipName, "Parent");
      assert.deepEqual(field.referenceTo, ["Account"]);
      assert.ok(
        describe.childRelationships.some(
          (r) =>
            r.relationshipName === "ChildAccounts" &&
            r.childSObject === "Account" &&
            r.field === "ParentId",
        ),
      );
      const top = await create(tag + " top");
      const middle = await create(tag + " middle", top);
      await create(tag + " leaf b", middle);
      await create(tag + " leaf a", middle);
      const up = await conn.query<Row>(
        `SELECT Name, Parent.Name, Parent.Parent.Name FROM Account WHERE ParentId = '${middle}' ORDER BY Name`,
      );
      assert.equal(up.records.length, 2);
      assert.equal(up.records[0]!.Name, tag + " leaf a");
      assert.equal(up.records[0]!.Parent.Name, tag + " middle");
      assert.equal(up.records[0]!.Parent.Parent.Name, tag + " top");
      const down = await conn.query<Row>(
        `SELECT Name, (SELECT Name FROM ChildAccounts ORDER BY Name) FROM Account WHERE Id = '${middle}'`,
      );
      assert.deepEqual(
        down.records[0]!.ChildAccounts.records.map((r: Row) => r.Name),
        [tag + " leaf a", tag + " leaf b"],
      );
      for (const parent of [top, middle])
        await assert.rejects(
          conn.sobject("Account").update({ Id: top, ParentId: parent }),
          { errorCode: "CIRCULAR_DEPENDENCY" },
        );
      o.passed("jsforce-hierarchy", "accounts");
    },
    () =>
      removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      }),
  );
}
