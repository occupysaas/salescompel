import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

const perf = ["TestSearchPerformance", "TestReportPerformance"];

test("race gates run exactly their packages with shared flags", async (t) => {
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
  for (const gate of ["database", "platform"] as const) {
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
      ...(gate === "database" ? [["list", "./..."]] : []),
      [
        "test",
        "-p",
        "1",
        "-race",
        "-count=1",
        "-timeout",
        "90m",
        "-json",
        ...(gate === "database" ? others : ["./internal/platform"]),
      ],
    ]);
  }
});

test("Go gates partition the original required coverage", () => {
  const combined = [
    ...requiredCoverage.database,
    ...requiredCoverage.platform,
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
  for (const id of perf) assert.ok(!requiredCoverage.platform.includes(id));
  const passed = requiredCoverage.platform.map((id) => ({
    id,
    outcome: "passed" as const,
  }));
  const base = {
    schemaVersion: 1 as const,
    runId: "b".repeat(24),
    suite: "platform" as const,
    exitCode: 0,
    complete: true,
  };
  for (const outcome of ["skipped", "passed", "absent"] as const) {
    const result = assessCoverage("platform", {
      ...base,
      tests: [
        ...passed,
        ...(outcome === "absent" ? [] : perf.map((id) => ({ id, outcome }))),
      ],
    });
    assert.equal(result.outcome, "passed", outcome);
  }
  assert.deepEqual(
    assessCoverage("platform", {
      ...base,
      tests: [
        ...passed,
        ...perf.map((id) => ({ id, outcome: "skipped" as const })),
      ],
    }).coverage.allowedSkipped,
    perf,
  );
  assert.equal(
    assessCoverage("platform", {
      ...base,
      tests: [...passed, { id: "UnexpectedSkip", outcome: "skipped" }],
    }).outcome,
    "failed",
  );
  assert.equal(
    assessCoverage("platform", { ...base, tests: passed.slice(1) }).outcome,
    "failed",
  );
});

test("database timeouts fit inside the runner and database matrix job budgets", async () => {
  const { acceptanceBudgetMS, databaseCommandTimeout } =
    await import("../src/candidate-acceptance-database.ts");
  assert.equal(acceptanceBudgetMS("group", "database"), 110 * 60_000);
  assert.equal(acceptanceBudgetMS("group", "platform"), 110 * 60_000);
  assert.equal(databaseCommandTimeout("platform"), 100 * 60_000);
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
    "${{ (matrix.group == 'database' || matrix.group == 'platform') && 130 || 45 }}",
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
