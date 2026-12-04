import test from "node:test";
import assert from "node:assert/strict";
import { assertSearchRecords, searchSteps } from "../src/candidate-search.ts";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

test("search assertions reject hidden matches, duplicates and malformed envelopes", () => {
  const row = {
    Id: "001000000000001AAA",
    attributes: {
      type: "Account",
      url: "/services/data/v65.0/sobjects/Account/001000000000001AAA",
    },
  };
  assertSearchRecords({ searchRecords: [row] }, [row.Id]);
  assertSearchRecords({ searchRecords: [] }, []);
  for (const value of [
    null,
    [],
    {},
    { searchRecords: [row] },
    { searchRecords: [row, row] },
  ]) {
    assert.throws(() => assertSearchRecords(value, []));
  }
  assert.throws(() =>
    assertSearchRecords(
      {
        searchRecords: [
          { ...row, attributes: { type: "Contact", url: row.attributes.url } },
        ],
      },
      [row.Id],
    ),
  );
});

test("acceptance requires each search proof and refuses missing or skipped proof", () => {
  const complete = {
    schemaVersion: 1 as const,
    runId: "a".repeat(24),
    suite: "oauth" as const,
    complete: true,
    exitCode: 0,
    tests: requiredCoverage.oauth.map((id) => ({
      id,
      outcome: "passed" as const,
    })),
  };
  assert.equal(assessCoverage("oauth", complete).outcome, "passed");
  for (const id of searchSteps) {
    assert.ok(requiredCoverage.oauth.includes(id));
    for (const outcome of ["skipped", "failed"] as const) {
      assert.equal(
        assessCoverage("oauth", {
          ...complete,
          tests: complete.tests.map((t) =>
            t.id === id ? { ...t, outcome } : t,
          ),
        }).outcome,
        "failed",
      );
    }
    assert.equal(
      assessCoverage("oauth", {
        ...complete,
        tests: complete.tests.filter((t) => t.id !== id),
      }).outcome,
      "failed",
    );
  }
});

test("search restores the seeded Account default accepted by SetDefaultAccess", async () => {
  const { restoreSearchAccountDefault } =
    await import("../src/candidate-search-diagnostics.ts");
  const { readFile } = await import("node:fs/promises");
  const { ROOT } = await import("../src/versions.ts");
  const seed = await readFile(
    ROOT + "/internal/metadata/seed_sharing.go",
    "utf8",
  );
  const access = /AccessEdit\s*=\s*"([^"]+)"/.exec(seed)?.[1];
  assert.equal(access, "Edit");
  const admin = await readFile(
    ROOT + "/internal/platform/sharing_admin.go",
    "utf8",
  );
  assert.ok(admin.includes("metadata.AccessEdit: true"));
  const calls: string[] = [];
  await restoreSearchAccountDefault(async (value) => {
    calls.push(value);
  });
  assert.deepEqual(calls, [access]);
  const source = await readFile(
    ROOT + "/compat/clients/node/src/candidate-search.ts",
    "utf8",
  );
  assert.ok(source.includes("restoreSearchAccountDefault(setDefault)"));
  assert.ok(!source.includes('setDefault("ReadWrite")'));
});
