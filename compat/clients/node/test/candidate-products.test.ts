// Offline checks of the product proofs: their coverage and assertions.
import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";
import { recordFixtureEvent } from "../src/candidate-acceptance-fixtures.ts";
import {
  assertFields,
  assertProductDescribe,
  productEvent,
  productObjects,
  productSteps,
} from "../src/candidate-products.ts";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

const steps = [
  "products/jsforce-describe",
  "products/jsforce-prices",
  "products/jsforce-line-items",
  "products/python-amount",
  "products/cli-create",
  "products/refusals",
];

for (const [suite, ids] of [
  ["oauth", steps],
  ["connected-browser", ["product journey en_US", "product journey iw"]],
] as const)
  test(`product proofs are mandatory in ${suite} and cannot be skipped`, () => {
    const base = {
      schemaVersion: 1 as const,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests: requiredCoverage[suite].map((id) => ({
        id,
        outcome: "passed" as const,
      })),
    };
    assert.equal(assessCoverage(suite, base).outcome, "passed");
    for (const id of ids)
      for (const tests of [
        base.tests.filter((t) => t.id !== id),
        base.tests.map((t) =>
          t.id === id ? { ...t, outcome: "skipped" as const } : t,
        ),
      ])
        assert.equal(
          assessCoverage(suite, { ...base, tests }).outcome,
          "failed",
          id,
        );
  });

test("product steps are exactly the mandatory ones, in order", () => {
  assert.deepEqual(productSteps, steps);
});

test("field comparison is strict and ignores other fields", () => {
  const row = { Amount: 162, IsActive: true, Name: "p39" };
  assertFields(row, { Amount: 162, IsActive: true });
  for (const expected of [{ Amount: "162" }, { IsActive: 1 }, { Other: null }])
    assert.throws(() => assertFields(row, expected), assert.AssertionError);
});

test("describe needs every field and who may set it", () => {
  assert.deepEqual(productObjects, [
    "Product2",
    "Pricebook2",
    "PricebookEntry",
    "OpportunityLineItem",
    "Opportunity",
  ]);
  const flag = (name: string, createable: boolean, updateable: boolean) => ({
    name,
    createable,
    updateable,
  });
  const entry = [
    flag("UnitPrice", true, true),
    flag("IsActive", true, true),
    flag("UseStandardPrice", true, true),
    flag("Pricebook2Id", true, false),
    flag("Product2Id", true, false),
    flag("Name", false, false),
    flag("ProductCode", false, false),
  ];
  assertProductDescribe("PricebookEntry", { fields: entry });
  for (const f of entry) {
    const others = entry.filter((e) => e !== f);
    for (const fields of [
      others,
      [...others, { ...f, createable: !f.createable }],
      [...others, { ...f, updateable: !f.updateable }],
    ])
      assert.throws(
        () => assertProductDescribe("PricebookEntry", { fields }),
        assert.AssertionError,
        f.name,
      );
  }
});

test("products and price books can be journaled, their children cannot", async () => {
  const dir = await mkdtemp(join(tmpdir(), "p39-fixtures-"));
  const fixtureJournal = join(dir, "journal");
  const c = { runId: "a".repeat(24), fixtureJournal };
  try {
    await writeFile(fixtureJournal, "", { mode: 0o600 });
    for (const object of ["Product2", "Pricebook2"])
      await recordFixtureEvent(
        fixtureJournal,
        productEvent(c, object, object, "p39"),
      );
    for (const object of ["PricebookEntry", "OpportunityLineItem"])
      await assert.rejects(
        recordFixtureEvent(
          fixtureJournal,
          productEvent(c, object, object, "p39"),
        ),
      );
    const lines = (await readFile(fixtureJournal, "utf8")).trim().split("\n");
    assert.equal(lines.length, 2);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
