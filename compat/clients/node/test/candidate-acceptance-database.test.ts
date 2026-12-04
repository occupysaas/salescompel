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
            ? [
                { id: "TestSearchPerformance", outcome: "skipped" },
                { id: "TestReportPerformance", outcome: "skipped" },
              ]
            : [
                { id: "TestSearchPerformance", outcome: "passed" },
                { id: "TestReportPerformance", outcome: "passed" },
              ],
      };
    },
    { readOutput: async () => "" },
  );
  assert.deepEqual(
    calls.map((c) => c.argv),
    [
      [
        "test",
        "-p",
        "1",
        "-race",
        "-count=1",
        "-timeout",
        "30m",
        "-json",
        "./...",
      ],
      [
        "test",
        "-p",
        "1",
        "-count=1",
        "-timeout",
        "30m",
        "-json",
        "-run",
        "^(TestSearchPerformance|TestReportPerformance)$",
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
    { id: "TestReportPerformance/race", outcome: "skipped" },
    { id: "TestSearchPerformance", outcome: "passed" },
    { id: "TestReportPerformance", outcome: "passed" },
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
    "report-missing",
    "report-skipped",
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
                ...(failure === "report-missing"
                  ? []
                  : [
                      {
                        id: "TestReportPerformance",
                        outcome:
                          failure === "report-skipped" ? "skipped" : "passed",
                      },
                    ]),
              ]
            : [
                ...requiredCoverage.database
                  .filter(
                    (id) =>
                      ![
                        "TestSearchPerformance",
                        "TestReportPerformance",
                      ].includes(id),
                  )
                  .map((id) => ({ id, outcome: "passed" as const })),
                { id: "TestSearchPerformance", outcome: "skipped" },
                { id: "TestReportPerformance", outcome: "skipped" },
              ],
        } as ParsedResult;
      },
      { readOutput: async () => "" },
    );
    assert.ok(requiredCoverage.database.includes("TestSearchPerformance"));
    assert.ok(requiredCoverage.database.includes("TestReportPerformance"));
    assert.equal(
      assessCoverage("database", result).outcome,
      failure === "none" ? "passed" : "failed",
      failure,
    );
    if (failure === "none") {
      assert.deepEqual(
        assessCoverage("database", result).coverage.allowedSkipped,
        ["TestSearchPerformance/race", "TestReportPerformance/race"],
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

test("database timing output reaches CI stderr even when the timing proof fails", async () => {
  const { runDatabaseTests } =
    await import("../src/candidate-acceptance-database.ts");
  const messages: string[] = [];
  let call = 0;
  const output =
    [
      {
        Action: "output",
        Test: "TestSearchPerformance",
        Output: "    search_perf_test.go:105: ORDER BY=false: p95=250ms\n",
      },
      {
        Action: "output",
        Test: "TestSearchPerformance",
        Output: "    search_perf_test.go:105: ORDER BY=true: p95=350ms\n",
      },
      {
        Action: "output",
        Test: "TestReportPerformance",
        Output: "    report_perf_test.go:50: p95=500ms\n",
      },
      {
        Action: "output",
        Test: "OtherTest",
        Output: "private-data p95=do-not-print\n",
      },
      {
        Action: "output",
        Test: "TestSearchPerformance",
        Output: "unrelated diagnostic\n",
      },
    ]
      .map((e) => JSON.stringify(e))
      .join("\n") + "\nnull\nnot-json\n";
  const result = await runDatabaseTests(
    async () => ({
      resultPath: String(++call),
      bindingPath: "unused",
      exitCode: call === 2 ? 1 : 0,
      complete: true,
      categories: [],
    }),
    async (_kind, path) => ({
      schemaVersion: 1,
      runId: "a".repeat(24),
      suite: "database",
      exitCode: path === "2" ? 1 : 0,
      complete: true,
      tests: [
        {
          id: "TestSearchPerformance",
          outcome: path === "2" ? "failed" : "skipped",
        },
      ],
    }),
    {
      readOutput: async (path) => {
        assert.equal(path, "2");
        return output;
      },
      report: (line) => messages.push(line),
    },
  );
  assert.deepEqual(messages, [
    "    search_perf_test.go:105: ORDER BY=false: p95=250ms",
    "    search_perf_test.go:105: ORDER BY=true: p95=350ms",
    "    report_perf_test.go:50: p95=500ms",
  ]);
  assert.equal(result.exitCode, 1);
});

test("database timeouts fit inside the runner and database matrix job budgets", async () => {
  const { acceptanceBudgetMS, databaseCommandTimeout } =
    await import("../src/candidate-acceptance-database.ts");
  assert.equal(acceptanceBudgetMS("group", "database"), 45 * 60_000);
  assert.equal(acceptanceBudgetMS("full"), 45 * 60_000);
  assert.equal(acceptanceBudgetMS("group", "api"), 20 * 60_000);
  assert.equal(acceptanceBudgetMS("candidate-only"), 20 * 60_000);
  assert.equal(databaseCommandTimeout("database"), 35 * 60_000);
  assert.equal(databaseCommandTimeout("oauth"), undefined);
  const { readFile } = await import("node:fs/promises");
  const { parse } = await import("yaml");
  const { ROOT } = await import("../src/versions.ts");
  const workflow = parse(
    await readFile(ROOT + "/.github/workflows/platform.yml", "utf8"),
  );
  assert.equal(
    workflow.jobs.acceptance["timeout-minutes"],
    "${{ matrix.group == 'database' && 45 || 20 }}",
  );
});
