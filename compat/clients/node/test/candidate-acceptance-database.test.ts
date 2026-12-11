import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  requiredCoverage,
  type ParsedResult,
} from "../src/candidate-acceptance-contract.ts";

const perf = ["TestSearchPerformance", "TestReportPerformance"];

test("database gate runs only the race suite, with no timing opt-in", async () => {
  const { runDatabaseTests } =
    await import("../src/candidate-acceptance-database.ts");
  const calls: { argv: string[]; extra: NodeJS.ProcessEnv }[] = [];
  const loaded: string[] = [];
  const tests: ParsedResult["tests"] = [
    { id: "TestHTTPServedOpenAPI", outcome: "passed" },
  ];
  const result = await runDatabaseTests(
    async (executable, argv, gate, extra = {}) => {
      assert.equal(executable, "go");
      assert.equal(gate, "database");
      calls.push({ argv, extra });
      return {
        resultPath: "main",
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
        tests,
      };
    },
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
        "90m",
        "-json",
        "./...",
      ],
    ],
  );
  assert.deepEqual(calls[0].extra, {});
  assert.deepEqual(loaded, ["main"]);
  assert.deepEqual(result.tests, tests);
});

test("wall-clock performance tests are optional: never required, skips allowed", () => {
  for (const id of perf) assert.ok(!requiredCoverage.database.includes(id));
  const passed = requiredCoverage.database.map((id) => ({
    id,
    outcome: "passed" as const,
  }));
  const base = {
    schemaVersion: 1 as const,
    runId: "b".repeat(24),
    suite: "database" as const,
    exitCode: 0,
    complete: true,
  };
  for (const outcome of ["skipped", "passed", "absent"] as const) {
    const result = assessCoverage("database", {
      ...base,
      tests: [
        ...passed,
        ...(outcome === "absent" ? [] : perf.map((id) => ({ id, outcome }))),
      ],
    });
    assert.equal(result.outcome, "passed", outcome);
  }
  assert.deepEqual(
    assessCoverage("database", {
      ...base,
      tests: [
        ...passed,
        ...perf.map((id) => ({ id, outcome: "skipped" as const })),
      ],
    }).coverage.allowedSkipped,
    perf,
  );
  assert.equal(
    assessCoverage("database", {
      ...base,
      tests: [...passed, { id: "UnexpectedSkip", outcome: "skipped" }],
    }).outcome,
    "failed",
  );
  assert.equal(
    assessCoverage("database", { ...base, tests: passed.slice(1) }).outcome,
    "failed",
  );
});

test("database timeouts fit inside the runner and database matrix job budgets", async () => {
  const { acceptanceBudgetMS, databaseCommandTimeout } =
    await import("../src/candidate-acceptance-database.ts");
  assert.equal(acceptanceBudgetMS("group", "database"), 110 * 60_000);
  assert.equal(acceptanceBudgetMS("full"), 110 * 60_000);
  assert.equal(acceptanceBudgetMS("group", "api"), 35 * 60_000);
  assert.equal(acceptanceBudgetMS("candidate-only"), 35 * 60_000);
  assert.equal(databaseCommandTimeout("database"), 100 * 60_000);
  assert.equal(databaseCommandTimeout("oauth"), undefined);
  const { readFile } = await import("node:fs/promises");
  const { parse } = await import("yaml");
  const { ROOT } = await import("../src/versions.ts");
  const workflow = parse(
    await readFile(ROOT + "/.github/workflows/platform.yml", "utf8"),
  );
  assert.equal(
    workflow.jobs.acceptance["timeout-minutes"],
    "${{ matrix.group == 'database' && 130 || 45 }}",
  );
});

// The database gate names a top-level Go test without its package, and a
// repeated name voids the gate: every top-level test name must be unique.
test("top-level Go test names are unique across packages", async () => {
  const { readFile } = await import("node:fs/promises");
  const { execFileSync } = await import("node:child_process");
  const { ROOT } = await import("../src/versions.ts");
  const files = execFileSync("git", ["ls-files", "*_test.go"], {
    cwd: ROOT,
    encoding: "utf8",
  })
    .split("\n")
    .filter(Boolean);
  const where = new Map<string, string>();
  const repeats: string[] = [];
  for (const file of files) {
    const text = await readFile(ROOT + "/" + file, "utf8");
    for (const m of text.matchAll(/^func (Test\w+)\(t \*testing\.T\)/gm)) {
      const first = where.get(m[1]);
      if (first) repeats.push(`${m[1]}: ${first}, ${file}`);
      else where.set(m[1], file);
    }
  }
  assert.deepEqual(repeats, []);
});
