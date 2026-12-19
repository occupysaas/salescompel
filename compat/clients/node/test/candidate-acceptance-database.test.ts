import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  validateAcceptanceReport,
  newReport,
  aggregateReport,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

import { platformGates } from "../src/candidate-acceptance-platform.ts";

const perf = ["TestSearchPerformance", "TestReportPerformance"];

test("the database gate runs exactly its packages with shared flags", async (t) => {
  const { runGoTests } =
    await import("../src/candidate-acceptance-database.ts");
  const { mkdtemp, writeFile, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const dir = await mkdtemp(join(tmpdir(), "go-packages-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const path = join(dir, "packages");
  const others = ["salescompel/cmd", "salescompel/internal/platform/sub"];
  await writeFile(
    path,
    [...others, "salescompel/internal/platform", ""].join("\n"),
  );
  for (const gate of ["database"] as const) {
    const calls: string[][] = [];
    await runGoTests(
      gate,
      async (exe, argv, id, extra) => {
        assert.equal(exe, "go");
        assert.equal(id, gate);
        assert.equal(extra, undefined);
        calls.push(argv);
        return {
          resultPath: argv[0] === "list" ? path : "main",
          bindingPath: "unused",
          exitCode: 0,
          complete: true,
          categories: [],
        };
      },
      async (kind, path, id) => {
        assert.equal(kind, "go");
        assert.equal(path, "main");
        assert.equal(id, gate);
        return {
          schemaVersion: 1,
          runId: "a".repeat(24),
          suite: gate,
          complete: true,
          exitCode: 0,
          tests: [],
        };
      },
    );
    assert.deepEqual(calls, [
      ["list", "./..."],
      [
        "test",
        "-p",
        "1",
        "-race",
        "-count=1",
        "-timeout",
        "90m",
        "-json",
        ...others,
      ],
    ]);
  }
});

test("Go gates partition the original required coverage", () => {
  const combined = [
    ...requiredCoverage.database,
    ...platformGates.flatMap((g) => requiredCoverage[g]),
  ].sort();
  assert.equal(new Set(combined).size, combined.length);
  assert.deepEqual(combined, [
    "TestCatalogConcurrentOpen",
    "TestCatalogConcurrentVisibility",
    "TestCatalogFreshV3",
    "TestCatalogRejectsUnknown",
    "TestCatalogRejectsUnsupportedEffectiveMetadata",
    "TestCatalogUpgradeOversizedRollback",
    "TestCatalogUpgradeV1",
    "TestCatalogV3PhysicalMismatch",
    "TestCollectionsAllOrNone",
    "TestCollectionsRetrieveChunks",
    "TestCollectionsUpsertLockOrder",
    "TestCompositeAtomic",
    "TestCompositeBatchHaltOnError",
    "TestCompositeBatchStorageFailure",
    "TestCompositeCollectionsOuterAllOrNone",
    "TestCompositeGraphIndependent",
    "TestCompositeGraphLimits",
    "TestCompositeGraphStorageFailure",
    "TestCompositePartialRecovery",
    "TestCompositePartialSuccess",
    "TestCompositeRefQueryScope",
    "TestCompositeRefReroute",
    "TestCompositeTreeOpenAPI",
    "TestConcurrentMigrate",
    "TestDynamicCompatKeyIsOrdinaryText",
    "TestDynamicRecords",
    "TestExecutionContextFailsClosed",
    "TestFreshMigration",
    "TestHTTPBoundary",
    "TestHTTPCompositeAtomic",
    "TestHTTPCompositeBatch",
    "TestHTTPCustomFieldLengths",
    "TestHTTPDynamicCatalog",
    "TestHTTPExternalIDPreservesEscapedSlashes",
    "TestHTTPOrdinaryExternalIDWrites",
    "TestHTTPQueryColumns",
    "TestHTTPQueryColumnsPolicy",
    "TestHTTPReadFieldsParam",
    "TestHTTPRejectsUndeliverablePathsAndListings",
    "TestHTTPServedOpenAPI",
    "TestHTTPUpsertBodyBoundaryControls",
    "TestHTTPUpsertBodyValidation",
    "TestLegacyAdoption",
    "TestLegacyOptionalAuthVersion",
    "TestMigrationHistory",
    "TestMigrationRejectsIdentityDrift",
    "TestMigrationRejectsLegacyPolicies",
    "TestMigrationRejectsPartialIdentity",
    "TestMigrationRejectsPolicyAtRLSInstall",
    "TestMigrationRejectsUnexplained",
    "TestMigrationResume",
    "TestOAuthRuntimeConfidentialIssuance",
    "TestRLSOmittedTenantPredicate",
    "TestRLSWithCheck",
    "TestRoleSeparation",
    "TestRuntimeLimitedConnections",
    "TestRuntimeRejectsAppSecurityColumnGrant",
    "TestRuntimeRejectsColumnSecretGrant",
    "TestRuntimeRejectsPrivilegedBuiltinRole",
    "TestRuntimeRejectsStartupRoleMask",
    "TestRuntimeRejectsUnexpectedIdentityGrant",
    "TestRuntimeRoleRejectsOwner",
    "TestSchemaAtomicDDL",
    "TestSchemaInputRules",
    "TestSchemaPrefixAllocation",
    "TestSharingHiddenEqualsMissing",
    "TestSharingMatrix",
    "TestSharingSOQLRoot",
    "TestStoreBlankNillableStringsAreNull",
    "TestStoreConcurrentUpdatesAndUpsert",
    "TestStoreIsolationAndPersistence",
    "TestStoreQueryPolicyAndRelationships",
    "TestStoreUpsertBodyValidation",
    "TestTenantCatalogNames",
    "TestTenantTxCleanup",
    "TestTreeFailureWritesNothing",
    "TestTreeHTTP",
    "TestTreeNestedCreates",
    "TestTreePlanning",
    "TestUnmigratedHead",
    "database/vet",
  ]);
});

test("wall-clock performance tests are optional: never required, skips allowed", () => {
  for (const id of perf)
    assert.ok(!requiredCoverage["platform-1"].includes(id));
  const passed = requiredCoverage["platform-1"].map((id) => ({
    id,
    outcome: "passed" as const,
  }));
  const base = {
    schemaVersion: 1 as const,
    runId: "b".repeat(24),
    suite: "platform-1" as const,
    exitCode: 0,
    complete: true,
  };
  for (const outcome of ["skipped", "passed", "absent"] as const) {
    const result = assessCoverage("platform-1", {
      ...base,
      tests: [
        ...passed,
        ...(outcome === "absent" ? [] : perf.map((id) => ({ id, outcome }))),
      ],
    });
    assert.equal(result.outcome, "passed", outcome);
  }
  assert.deepEqual(
    assessCoverage("platform-1", {
      ...base,
      tests: [
        ...passed,
        ...perf.map((id) => ({ id, outcome: "skipped" as const })),
      ],
    }).coverage.allowedSkipped,
    perf,
  );
  assert.equal(
    assessCoverage("platform-1", {
      ...base,
      tests: [...passed, { id: "UnexpectedSkip", outcome: "skipped" }],
    }).outcome,
    "failed",
  );
  assert.equal(
    assessCoverage("platform-1", { ...base, tests: passed.slice(1) }).outcome,
    "failed",
  );
});

test("database timeouts fit inside the runner and database matrix job budgets", async () => {
  const { acceptanceBudgetMS, databaseCommandTimeout } =
    await import("../src/candidate-acceptance-database.ts");
  assert.equal(acceptanceBudgetMS("group", "database"), 110 * 60_000);
  assert.equal(acceptanceBudgetMS("group", "platform-1"), 110 * 60_000);
  assert.equal(databaseCommandTimeout("platform-1"), 100 * 60_000);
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
    "${{ (matrix.group == 'database' || startsWith(matrix.group, 'platform-')) && 130 || 45 }}",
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

const platform = "salescompel/internal/platform";
const soql = "salescompel/internal/soql";
const skip = "^(TestA)$";

for (const [gate, selected, expected] of [
  ["database", soql + " " + platform, [soql]],
  ["database", platform, []],
  ["platform-1", soql, []],
] as const) {
  test(gate + " runs its selected packages from " + selected, async () => {
    const { runGoTests } =
      await import("../src/candidate-acceptance-database.ts");
    const calls: string[][] = [];
    const result = await runGoTests(
      gate,
      async (_, args) => {
        calls.push(args);
        assert.equal(args[0], "test");
        return {
          resultPath: "main",
          bindingPath: "",
          categories: [],
          complete: true,
          exitCode: 0,
        };
      },
      async () => ({
        schemaVersion: 1,
        runId: "run",
        suite: gate,
        complete: true,
        exitCode: 0,
        tests: [],
      }),
      { goPackages: selected.split(" "), goSkip: skip, runId: "run" },
    );
    assert.deepEqual(
      calls,
      expected.length
        ? [
            [
              "test",
              "-p",
              "1",
              "-race",
              "-count=1",
              "-timeout",
              "90m",
              "-json",
              "-skip",
              skip,
              ...expected,
            ],
          ]
        : [],
    );
    assert.equal(result.runId, "run");
    assert.equal(result.exitCode, 0);
    assert.equal(result.complete, true);
  });
}

test("unselected database discovery still requires coverage", async () => {
  const { runGoTests } =
    await import("../src/candidate-acceptance-database.ts");
  await assert.rejects(
    runGoTests(
      "database",
      async () => ({
        resultPath: "/dev/null",
        bindingPath: "",
        categories: [],
        complete: true,
        exitCode: 0,
      }),
      assert.fail,
    ),
    /^Error: COVERAGE$/,
  );
});

test("quarantine expressions are passed verbatim to Go and both browser commands", async () => {
  const { databaseTestArgs } =
    await import("../src/candidate-acceptance-database.ts");
  const { readSelection, playwrightArgs } =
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
      databaseTestArgs([soql], blanked.goSkip),
      databaseTestArgs([soql]),
    );
    assert.deepEqual(playwrightArgs([], blanked.playwrightSkip), [
      "--prefix",
      "web",
      "run",
      "test:e2e",
    ]);
  }
  assert.deepEqual(databaseTestArgs([soql], selection.goSkip).slice(-3), [
    "-skip",
    skip,
    soql,
  ]);
  for (const files of [
    [],
    ["record-page.spec.ts", "form.spec.ts", "a11y.spec.ts"],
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
    suite: "platform-1" as const,
    complete: true,
    exitCode: 0,
    tests: [],
  };
  const selection = { goPackages: [soql] };
  assert.equal(
    assessCoverage("platform-1", result, selection).outcome,
    "passed",
  );
  assert.equal(
    assessCoverage("platform-1", { ...result, exitCode: 1 }, selection).outcome,
    "failed",
  );
  const db = {
    ...result,
    suite: "database" as const,
    tests: [{ id: "database/vet", outcome: "passed" as const }],
  };
  assert.equal(assessCoverage("database", db, selection).outcome, "passed");
  assert.equal(
    assessCoverage("database", db, {
      goPackages: ["salescompel/internal/migration"],
    }).outcome,
    "failed",
  );
});

test("a selected Go package can finish with no test functions", async () => {
  const { parseGateEvents } =
    await import("../src/candidate-acceptance-results.ts");
  const events = JSON.stringify({ Package: soql, Action: "skip" });
  assert.deepEqual(parseGateEvents("go", events, "database", true), []);
  assert.throws(() => parseGateEvents("go", events, "database"), /RESULT/);
  assert.throws(
    () =>
      parseGateEvents(
        "go",
        JSON.stringify({ Package: soql, Action: "start" }),
        "database",
        true,
      ),
    /RESULT/,
  );
});

test("filtered group reports validate against their selection and preserve full coverage checks", () => {
  const name = requiredCoverage.preview[0];
  const selection = {
    goPackages: [soql],
    playwrightSkip: name,
    goSkip: "^TestFreshMigration$",
  };
  const report = aggregateReport(
    newReport("a".repeat(24), "group", "database", selection),
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "database")?.coverage.expected,
    ["database/vet"],
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "platform-1")?.coverage.expected,
    [],
  );
  assert.deepEqual(
    report.gates.find((g) => g.id === "preview")?.coverage.expected,
    requiredCoverage.preview.slice(1),
  );
  validateAcceptanceReport(report, selection);
  assert.throws(() => validateAcceptanceReport(report), /RESULT/);
  const unfilteredPackages = newReport("a".repeat(24), "group", "database", {
    goSkip: selection.goSkip,
  });
  assert.deepEqual(
    unfilteredPackages.gates.find((g) => g.id === "database")?.coverage
      .expected,
    requiredCoverage.database.filter((id) => id !== "TestFreshMigration"),
  );
});
