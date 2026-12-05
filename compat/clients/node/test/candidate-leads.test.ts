import assert from "node:assert/strict";
import test from "node:test";
import {
  requiredCoverage,
  assessCoverage,
} from "../src/candidate-acceptance-contract.ts";
import { assertLeadRow } from "../src/candidate-leads.ts";

test("SOQL read-back requires exactly one row and exact field values", () => {
  const expected = { IsPrimary: true, Role: null };
  const row = { ...expected, attributes: {} };
  assertLeadRow([row], expected);
  for (const rows of [
    [],
    [row, row],
    [{ IsPrimary: "true", Role: null }],
    [{ IsPrimary: true }],
  ])
    assert.throws(() => assertLeadRow(rows, expected));
});

for (const [suite, ids] of [
  ["oauth", ["leads/admin", "leads/standard", "leads/read-only"]],
  ["connected-browser", ["lead conversion journey"]],
] as const)
  test(suite + " requires every lead conversion proof", () => {
    const tests = requiredCoverage[suite].map((id) => ({
      id,
      outcome: "passed" as const,
    }));
    const complete = {
      schemaVersion: 1 as const,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests,
    };
    assert.equal(assessCoverage(suite, complete).outcome, "passed");
    for (const id of ids) {
      assert.ok(requiredCoverage[suite].includes(id));
      assert.equal(
        assessCoverage(suite, {
          ...complete,
          tests: tests.filter((t) => t.id !== id),
        }).outcome,
        "failed",
      );
      for (const outcome of ["skipped", "failed"] as const)
        assert.equal(
          assessCoverage(suite, {
            ...complete,
            tests: tests.map((t) => (t.id === id ? { id, outcome } : t)),
          }).outcome,
          "failed",
        );
    }
  });

test("cleanup attempts every fixture in dependency order and labels failures", async () => {
  const { removeLeadFixtures } =
    await import("../src/candidate-leads-cleanup.ts");
  const calls: string[] = [];
  await assert.rejects(
    removeLeadFixtures(
      [
        ["Account", "a"],
        ["Opportunity", "o"],
      ],
      "standard",
      async (object, id) => {
        calls.push(id);
        throw new Error(object);
      },
    ),
    (e: AggregateError) => {
      assert.deepEqual(
        e.errors.map((f) => f.message),
        [
          "Lead cleanup: standard Opportunity",
          "Lead cleanup: standard Account",
        ],
      );
      return true;
    },
  );
  assert.deepEqual(calls, ["o", "a"]);
});
