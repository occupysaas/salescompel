import test from "node:test";
import assert from "node:assert/strict";
import { baseEnvironment } from "../src/candidate-acceptance-preflight.ts";
import {
  assessCoverage,
  requiredCoverage,
  type ParsedResult,
} from "../src/candidate-acceptance-contract.ts";

test("database runs performance separately without race and with a command-only opt-in", async () => {
  const { runDatabaseTests } =
    await import("../src/candidate-acceptance-database.ts");
  const calls: { argv: string[]; env: NodeJS.ProcessEnv }[] = [];
  const loaded: string[] = [];
  const base: NodeJS.ProcessEnv = baseEnvironment({
    ...process.env,
    SEARCH_PERF: "1",
  });
  const result = await runDatabaseTests(
    async (executable, argv, gate, extra = {}) => {
      assert.equal(executable, "go");
      assert.equal(gate, "database");
      calls.push({ argv, env: { ...base, ...extra } });
      return {
        resultPath: String(calls.length),
        bindingPath: "unused",
        exitCode: 0,
        complete: true,
        categories: [],
      };
    },
    async (kind, path, gate) => {
      assert.equal(kind, "go");
      assert.equal(gate, "database");
      loaded.push(path);
      return {
        schemaVersion: 1,
        runId: "a".repeat(24),
        suite: "database",
        exitCode: 0,
        complete: true,
        tests:
          path === "1"
            ? [{ id: "TestSearchPerformance", outcome: "skipped" }]
            : [{ id: "TestSearchPerformance", outcome: "passed" }],
      };
    },
  );
  assert.deepEqual(
    calls.map((c) => c.argv),
    [
      ["test", "-p", "1", "-race", "-count=1", "-json", "./..."],
      [
        "test",
        "-p",
        "1",
        "-count=1",
        "-json",
        "-run",
        "^TestSearchPerformance$",
        "./internal/platform/",
      ],
    ],
  );
  assert.equal(calls[0].env.SEARCH_PERF, undefined);
  assert.equal(calls[1].env.SEARCH_PERF, "1");
  assert.equal(base.SEARCH_PERF, undefined);
  assert.deepEqual(loaded, ["1", "2"]);
  assert.deepEqual(result.tests, [
    { id: "TestSearchPerformance/race", outcome: "skipped" },
    { id: "TestSearchPerformance", outcome: "passed" },
  ]);
});

test("database gate requires the non-race proof and allows only the explicit race skip", async () => {
  const { runDatabaseTests } =
    await import("../src/candidate-acceptance-database.ts");
  for (const failure of [
    "none",
    "race",
    "performance",
    "skipped",
    "incomplete",
  ] as const) {
    let command = 0;
    const result = await runDatabaseTests(
      async () => ({
        resultPath: String(++command),
        bindingPath: "unused",
        exitCode: 0,
        complete: true,
        categories: [],
      }),
      async (_kind, path) => {
        const perf = path === "2";
        return {
          schemaVersion: 1,
          runId: "b".repeat(24),
          suite: "database",
          exitCode:
            (failure === "performance" && perf) || (failure === "race" && !perf)
              ? 1
              : 0,
          complete: !(perf && failure === "incomplete"),
          tests: perf
            ? [
                {
                  id: "TestSearchPerformance",
                  outcome:
                    failure === "performance"
                      ? "failed"
                      : failure === "skipped"
                        ? "skipped"
                        : "passed",
                },
              ]
            : [
                ...requiredCoverage.database
                  .filter((id) => id !== "TestSearchPerformance")
                  .map((id) => ({ id, outcome: "passed" as const })),
                { id: "TestSearchPerformance", outcome: "skipped" },
              ],
        } as ParsedResult;
      },
    );
    assert.ok(requiredCoverage.database.includes("TestSearchPerformance"));
    assert.equal(
      assessCoverage("database", result).outcome,
      failure === "none" ? "passed" : "failed",
      failure,
    );
    if (failure === "none") {
      assert.deepEqual(
        assessCoverage("database", result).coverage.allowedSkipped,
        ["TestSearchPerformance/race"],
      );
      assert.equal(
        assessCoverage("database", {
          ...result,
          tests: result.tests.filter((t) => t.id !== "TestSearchPerformance"),
        }).outcome,
        "failed",
      );
      assert.equal(
        assessCoverage("database", {
          ...result,
          tests: [
            ...result.tests,
            { id: "UnexpectedSkip", outcome: "skipped" },
          ],
        }).outcome,
        "failed",
      );
    }
  }
});
