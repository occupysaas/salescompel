import test from "node:test";
import assert from "node:assert/strict";
import {
  assertPipeline,
  reportsCleanup,
  reportsSteps,
} from "../src/candidate-reports-assertions.ts";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

test("pipeline compares every stage, count, exact sum, total and Metric", () => {
  const result = {
    groups: [{ key: ["Qualify"], count: 2, measures: ["9007199254740993.10"] }],
    total: { count: 2, measures: ["9007199254740993.10"] },
  };
  const rows = [
    { StageName: "Qualify", expr0: 2, expr1: "9007199254740993.1" },
  ];
  const total = { expr0: 2, expr1: "9007199254740993.100" };
  const metric = { status: "ok", value: "9007199254740993.10" };
  assertPipeline(result, rows, total, metric);
  for (const changed of [
    [],
    [...rows, ...rows],
    [{ ...rows[0], expr0: 1 }],
    [{ ...rows[0], expr1: "9007199254740993.11" }],
    [{ ...rows[0], StageName: "Closed" }],
  ]) {
    assert.throws(() => assertPipeline(result, changed, total, metric));
  }
  assert.throws(() =>
    assertPipeline(result, rows, { ...total, expr0: 1 }, metric),
  );
  assert.throws(() =>
    assertPipeline(result, rows, total, { ...metric, value: "1" }),
  );
  assert.throws(() =>
    assertPipeline(result, rows, total, { ...metric, status: "noAccess" }),
  );
  assertPipeline(
    { groups: [], total: { count: 0, measures: [null] } },
    [],
    { expr0: 0, expr1: null },
    { status: "ok", value: null },
  );
});

test("cleanup attempts every restore and emits only fixed labels", async () => {
  const calls: string[] = [],
    messages: string[] = [];
  const secret = new Error("secret API body");
  await assert.rejects(
    reportsCleanup(
      [
        [
          "resources",
          async () => {
            calls.push("resources");
            throw secret;
          },
        ],
        [
          "opportunity-default",
          async () => {
            calls.push("Opportunity:Edit");
            throw secret;
          },
        ],
        [
          "account-default",
          async () => {
            calls.push("Account:Edit");
          },
        ],
      ],
      (m) => messages.push(m),
    ),
    AggregateError,
  );
  assert.deepEqual(calls, ["resources", "Opportunity:Edit", "Account:Edit"]);
  assert.deepEqual(messages, [
    "Reports cleanup failed: resources",
    "Reports cleanup failed: opportunity-default",
  ]);
});

test("API coverage requires every report proof, including failure and skip controls", () => {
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
  for (const id of reportsSteps) {
    assert.ok(requiredCoverage.oauth.includes(id));
    assert.equal(
      assessCoverage("oauth", {
        ...complete,
        tests: complete.tests.filter((t) => t.id !== id),
      }).outcome,
      "failed",
    );
    for (const outcome of ["failed", "skipped"] as const)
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
});

test("browser coverage refuses a missing, skipped or failed report journey", () => {
  const id = "report builder and dashboard journey";
  const complete = {
    schemaVersion: 1 as const,
    runId: "a".repeat(24),
    suite: "connected-browser" as const,
    complete: true,
    exitCode: 0,
    tests: requiredCoverage["connected-browser"].map((id) => ({
      id,
      outcome: "passed" as const,
    })),
  };
  assert.ok(requiredCoverage["connected-browser"].includes(id));
  assert.equal(assessCoverage("connected-browser", complete).outcome, "passed");
  assert.equal(
    assessCoverage("connected-browser", {
      ...complete,
      tests: complete.tests.filter((t) => t.id !== id),
    }).outcome,
    "failed",
  );
  for (const outcome of ["failed", "skipped"] as const)
    assert.equal(
      assessCoverage("connected-browser", {
        ...complete,
        tests: complete.tests.map((t) => (t.id === id ? { ...t, outcome } : t)),
      }).outcome,
      "failed",
    );
});

test("report cleanup uses each resource owner and preserves the original failure first", async () => {
  const { resourceDeletes, withReportCleanup } =
    await import("../src/candidate-reports-assertions.ts");
  const original = new Error("failed private report proof");
  const cleanupFailure = new Error("failed private report deletion");
  const calls: string[] = [];
  const owners = new Map([
    ["public", "admin"],
    ["private", "standard"],
  ]);
  const cleanup = () =>
    reportsCleanup(
      resourceDeletes(owners, async (owner, path) => {
        calls.push(owner + "/" + path);
        if (path === "private") throw cleanupFailure;
      }),
      () => {},
    );
  await assert.rejects(
    withReportCleanup(async () => {
      throw original;
    }, cleanup),
    (error: AggregateError) => {
      assert.deepEqual(error.errors, [original, cleanupFailure]);
      assert.equal(error.cause, original);
      return true;
    },
  );
  assert.deepEqual(calls, ["standard/private", "admin/public"]);
  await assert.rejects(
    withReportCleanup(
      async () => {
        throw original;
      },
      async () => {},
    ),
    (e) => e === original,
  );
  await assert.rejects(
    withReportCleanup(async () => {}, cleanup),
    (e: AggregateError) =>
      e.errors.length === 1 && e.errors[0] === cleanupFailure,
  );
});
