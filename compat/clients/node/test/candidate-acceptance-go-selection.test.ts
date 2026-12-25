import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  validateAcceptanceReport,
  newReport,
  aggregateReport,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";
import { readSelection } from "../src/candidate-acceptance-selection.ts";
import { goGateOf } from "./go-gate-of.ts";

const platform = "salescompel/internal/platform";
const soql = "salescompel/internal/soql";
const skip = "^(TestA)$";

test("quarantine expressions are passed verbatim to Go and both browser commands", async () => {
  const { goTestArgs } = await import("../src/candidate-acceptance-go-run.ts");
  const { playwrightArgs } =
    await import("../src/candidate-acceptance-selection.ts");
  const re = "(record page > logs a call)";
  const selection = readSelection({
    SC_GO_PACKAGES: soql + " " + platform,
    SC_GO_SKIP: skip,
    SC_PLAYWRIGHT_SKIP: re,
  });
  assert.deepEqual(selection.goPackages, [soql, platform]);
  for (const blank of ["", "   ", " \t\n"]) {
    assert.deepEqual(
      readSelection({
        SC_GO_PACKAGES: blank,
        SC_GO_SKIP: blank,
        SC_PLAYWRIGHT_SKIP: blank,
      }),
      readSelection({}),
    );
    const blanked = readSelection({ SC_GO_PACKAGES: blank });
    assert.equal(blanked.goPackages, undefined);
    assert.deepEqual(
      goTestArgs([soql], ["TestA"], blanked.goSkip),
      goTestArgs([soql], ["TestA"]),
    );
    assert.deepEqual(playwrightArgs([], blanked.playwrightSkip), [
      "--prefix",
      "web",
      "run",
      "test:e2e",
    ]);
  }
  assert.deepEqual(goTestArgs([soql], ["TestA"], selection.goSkip).slice(-5), [
    "-skip",
    skip,
    "-run",
    "^(TestA)$",
    soql,
  ]);
  for (const files of [
    [],
    ["record-page.spec.ts", "form.spec.ts", "a11y.spec.ts", "homes.spec.ts"],
  ]) {
    const base = ["--prefix", "web", "run", "test:e2e"];
    assert.deepEqual(playwrightArgs(files, selection.playwrightSkip), [
      ...base,
      "--",
      ...files,
      "--grep-invert",
      re,
    ]);
    assert.deepEqual(playwrightArgs(files), [
      ...base,
      ...(files.length ? ["--", ...files] : []),
    ]);
  }
});

test("partial group coverage retains selected obligations and process failures", () => {
  const result = {
    schemaVersion: 1 as const,
    runId: "run",
    suite: "go-2" as const,
    complete: true,
    exitCode: 0,
    tests: [],
  };
  const selection = { goPackages: [soql], goShards: 1 };
  assert.equal(assessCoverage("go-2", result, selection).outcome, "passed");
  assert.equal(
    assessCoverage("go-2", { ...result, exitCode: 1 }, selection).outcome,
    "failed",
  );
  const first = {
    ...result,
    suite: "go-1" as const,
    tests: [{ id: "go/vet", outcome: "passed" as const }],
  };
  assert.equal(assessCoverage("go-1", first, selection).outcome, "passed");
  assert.equal(
    assessCoverage("go-1", first, {
      goPackages: ["salescompel/internal/migration"],
      goShards: 1,
    }).outcome,
    "failed",
  );
});

test("a selected Go package can finish with no test functions", async () => {
  const { parseGateEvents } =
    await import("../src/candidate-acceptance-results.ts");
  const events = JSON.stringify({ Package: soql, Action: "skip" });
  assert.deepEqual(parseGateEvents("go", events, "go-1", true), []);
  assert.throws(() => parseGateEvents("go", events, "go-1"), /RESULT/);
  assert.throws(
    () =>
      parseGateEvents(
        "go",
        JSON.stringify({ Package: soql, Action: "start" }),
        "go-1",
        true,
      ),
    /RESULT/,
  );
});

test("filtered group reports validate against their selection and preserve full coverage checks", () => {
  const name = requiredCoverage.preview[0];
  const selection = {
    goPackages: [soql],
    goShards: 1,
    playwrightSkip: name,
    goSkip: "^TestFreshMigration$",
  };
  const report = aggregateReport(
    newReport("a".repeat(24), "group", "go-1", selection),
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "go-1")?.coverage.expected,
    ["go/vet"],
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "go-2")?.coverage.expected,
    [],
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "preview")?.coverage.expected,
    requiredCoverage.preview.slice(1),
  );
  validateAcceptanceReport(report, selection);
  assert.throws(() => validateAcceptanceReport(report), /RESULT/);
  const unfilteredPackages = newReport("a".repeat(24), "group", "go-1", {
    goSkip: selection.goSkip,
  });
  const gate = goGateOf("TestFreshMigration");
  assert.deepEqual(
    unfilteredPackages.gates.find((g) => g.id === gate)?.coverage.expected,
    requiredCoverage[gate].filter((id) => id !== "TestFreshMigration"),
  );
});

test("the shard count is unset, or a number from 1 to 99", () => {
  for (const blank of [undefined, "", "  "])
    assert.equal(readSelection({ SC_GO_SHARDS: blank }).goShards, undefined);
  assert.equal(readSelection({ SC_GO_SHARDS: "1" }).goShards, 1);
  assert.equal(readSelection({ SC_GO_SHARDS: "99" }).goShards, 99);
  for (const bad of ["0", "100", "-1", "2.5", "two"])
    assert.throws(() => readSelection({ SC_GO_SHARDS: bad }), /PREREQUISITE/);
});

test("the slowest Go tests are named with their times", async () => {
  const { goSlowest } =
    await import("../src/candidate-acceptance-go-failures.ts");
  const line = (Test: string, Elapsed: number, Action = "pass") =>
    JSON.stringify({ Action, Package: "p", Test, Elapsed });
  assert.deepEqual(
    goSlowest(
      [line("TestA", 1), line("TestB", 9), line("TestB/sub", 8), "x"].join(
        "\n",
      ),
      1,
    ),
    ["Slow Go test: 9.0s p TestB"],
  );
});
