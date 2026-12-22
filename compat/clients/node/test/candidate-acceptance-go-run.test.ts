import test, { type TestContext } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  assessCoverage,
  newReport,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

import {
  binOf,
  goGates,
  goTimes,
  planBins,
  type GoGate,
} from "../src/candidate-acceptance-go-shards.ts";
import { runGoShard } from "../src/candidate-acceptance-go-run.ts";
import { goCoverageByPackage } from "../src/candidate-acceptance-go-coverage.ts";

const perf = ["TestSearchPerformance", "TestReportPerformance"];

test("Go gates partition the original required coverage", () => {
  const combined = goGates.flatMap((g) => requiredCoverage[g]).sort();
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
    "go/vet",
  ]);
});

test("wall-clock performance tests are optional: never required, skips allowed", () => {
  for (const id of perf) assert.ok(!requiredCoverage["go-1"].includes(id));
  const passed = requiredCoverage["go-1"].map((id) => ({
    id,
    outcome: "passed" as const,
  }));
  const base = {
    schemaVersion: 1 as const,
    runId: "b".repeat(24),
    suite: "go-1" as const,
    exitCode: 0,
    complete: true,
  };
  for (const outcome of ["skipped", "passed", "absent"] as const) {
    const result = assessCoverage("go-1", {
      ...base,
      tests: [
        ...passed,
        ...(outcome === "absent" ? [] : perf.map((id) => ({ id, outcome }))),
      ],
    });
    assert.equal(result.outcome, "passed", outcome);
  }
  assert.deepEqual(
    assessCoverage("go-1", {
      ...base,
      tests: [
        ...passed,
        ...perf.map((id) => ({ id, outcome: "skipped" as const })),
      ],
    }).coverage.allowedSkipped,
    perf,
  );
  assert.equal(
    assessCoverage("go-1", {
      ...base,
      tests: [...passed, { id: "UnexpectedSkip", outcome: "skipped" }],
    }).outcome,
    "failed",
  );
  assert.equal(
    assessCoverage("go-1", { ...base, tests: passed.slice(1) }).outcome,
    "failed",
  );
});

test("Go timeouts fit inside the runner and matrix job budgets", async () => {
  const { acceptanceBudgetMS, goCommandTimeout } =
    await import("../src/candidate-acceptance-go-run.ts");
  assert.equal(acceptanceBudgetMS("group", "go-1"), 110 * 60_000);
  assert.equal(goCommandTimeout("go-1"), 100 * 60_000);
  assert.equal(acceptanceBudgetMS("full"), 110 * 60_000);
  assert.equal(acceptanceBudgetMS("group", "api"), 35 * 60_000);
  assert.equal(acceptanceBudgetMS("candidate-only"), 35 * 60_000);
  assert.equal(goCommandTimeout("oauth"), undefined);
  const { readFile } = await import("node:fs/promises");
  const { parse } = await import("yaml");
  const { ROOT } = await import("../src/versions.ts");
  const workflow = parse(
    await readFile(ROOT + "/.github/workflows/platform.yml", "utf8"),
  );
  assert.equal(
    workflow.jobs.acceptance["timeout-minutes"],
    "${{ startsWith(matrix.group, 'go-') && 130 || 45 }}",
  );
});

// A Go gate names a top-level Go test without its package, and a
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
const listing: Record<string, string[]> = {
  [platform]: Array.from({ length: 400 }, (_, i) => `TestFake${i}`),
  [soql]: ["TestSoqlA", "TestSoqlÜber", "ExampleSoql", "FuzzSoql"],
  "salescompel/internal/brandnew": ["TestBrandNew"],
  "salescompel/internal/empty": [],
};
type Call = { argv: string[]; env?: NodeJS.ProcessEnv };

// Runs one gate over fake packages. Each run reports a pass for every test
// its -run pattern matches, except the dropped and failed ones.
async function shard(
  t: TestContext,
  gate: GoGate,
  options: {
    goPackages?: string[];
    goShards?: number;
    goSkip?: string;
    drop?: string;
    fail?: string;
  } = {},
) {
  const dir = await mkdtemp(join(tmpdir(), "go-shard-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const calls: Call[] = [];
  let files = 0;
  let running = 0;
  let most = 0;
  const result = await runGoShard(
    gate,
    async (exe, argv, id, env) => {
      assert.equal(exe, "go");
      assert.equal(id, gate);
      calls.push({ argv, env });
      const packages = argv.filter((a) => a.startsWith("salescompel/"));
      let text = Object.keys(listing).join("\n") + "\n";
      if (argv.includes("-list"))
        text = packages
          .map((pkg) =>
            listing[pkg].length
              ? [...listing[pkg], `ok  \t${pkg}\t0.1s`, ""].join("\n")
              : `?   \t${pkg}\t[no test files]\n`,
          )
          .join("");
      let exitCode = 0;
      if (argv.includes("-run")) {
        most = Math.max(most, ++running);
        await new Promise((resolve) => setTimeout(resolve, 20));
        running--;
        const pattern = new RegExp(argv[argv.indexOf("-run") + 1]);
        const skip = options.goSkip && new RegExp(options.goSkip);
        const ran = packages
          .flatMap((pkg) => listing[pkg])
          .filter((n) => pattern.test(n) && !(skip && skip.test(n)))
          .filter((n) => n !== options.drop);
        if (options.fail && ran.includes(options.fail)) exitCode = 1;
        text = JSON.stringify(ran);
      }
      const resultPath = join(dir, String(files++));
      await writeFile(resultPath, text);
      return {
        resultPath,
        bindingPath: "",
        categories: [],
        complete: true,
        exitCode,
      };
    },
    async (_, path) => {
      const ran: string[] = JSON.parse(await readFile(path, "utf8"));
      const failed = ran.includes(options.fail ?? "");
      return {
        schemaVersion: 1,
        runId: "run",
        suite: gate,
        complete: true,
        exitCode: failed ? 1 : 0,
        tests: ran.map((id) => ({
          id,
          outcome: id === options.fail ? "failed" : "passed",
        })),
      };
    },
    [{ LANE: "0" }, { LANE: "1" }],
    { ...options, runId: "run" },
  );
  return { calls, most, result, ran: result.tests.map((x) => x.id) };
}
const runs = (calls: Call[]) => calls.filter((c) => c.argv.includes("-run"));
const everything = Object.values(listing).flat().sort();

test("the Go gates together run every listed test exactly once", async (t) => {
  const ran: string[] = [];
  for (const gate of goGates) ran.push(...(await shard(t, gate)).ran);
  assert.deepEqual(ran.sort(), everything);
});

test("a gate runs its two bins at once, each on its own database", async (t) => {
  const { calls, most } = await shard(t, "go-1");
  assert.equal(most, 2);
  const lanes = runs(calls);
  assert.deepEqual(lanes.map((c) => c.env?.LANE).sort(), ["0", "1"]);
  const plan = planBins(goTimes.tests, goTimes.shards);
  for (const { argv, env } of lanes) {
    assert.deepEqual(argv.slice(0, 8), [
      "test",
      "-p",
      "1",
      "-race",
      "-count=1",
      "-timeout",
      "90m",
      "-json",
    ]);
    const pattern = new RegExp(argv[argv.indexOf("-run") + 1]);
    for (const name of listing[platform])
      assert.equal(
        pattern.test(name),
        binOf(plan, platform, name) === Number(env?.LANE),
        name,
      );
  }
});

test("a listed test that reports nothing fails the gate", async (t) => {
  const { ran } = await shard(t, "go-1");
  const drop = ran.find((n) => n.startsWith("TestFake"))!;
  await assert.rejects(shard(t, "go-1", { drop }), /^Error: COVERAGE$/);
});

test("a quarantined test may report nothing", async (t) => {
  const { ran } = await shard(t, "go-1");
  const name = ran.find((n) => n.startsWith("TestFake"))!;
  const goSkip = `^(${name})$`;
  const { calls, ran: rest } = await shard(t, "go-1", { goSkip });
  assert.ok(!rest.includes(name));
  for (const { argv } of runs(calls))
    assert.equal(argv[argv.indexOf("-skip") + 1], goSkip);
});

test("a failure in one lane fails the gate and keeps the other's results", async (t) => {
  const plan = planBins(goTimes.tests, goTimes.shards);
  const fail = listing[platform].find((n) => binOf(plan, platform, n) === 1)!;
  const { result } = await shard(t, "go-1", { fail });
  assert.equal(result.exitCode, 1);
  assert.equal(result.tests.find((x) => x.id === fail)?.outcome, "failed");
  assert.ok(
    result.tests.some(
      (x) => x.outcome === "passed" && binOf(plan, platform, x.id) === 0,
    ),
  );
});

test("an unreadable lane fails the gate after the other lane is read", async () => {
  const read: string[] = [];
  const dir = await mkdtemp(join(tmpdir(), "go-unreadable-"));
  try {
    const list = join(dir, "list");
    const names = Array.from({ length: 400 }, (_, i) => `TestFake${i}`);
    await writeFile(list, [...names, `ok  \t${platform}\t0.1s`, ""].join("\n"));
    await assert.rejects(
      runGoShard(
        "go-1",
        async (_, argv, __, env) => ({
          resultPath: argv.includes("-run") ? String(env?.LANE) : list,
          bindingPath: "",
          categories: [],
          complete: true,
          exitCode: 0,
        }),
        async (_, path) => {
          read.push(path);
          throw new Error(path === "0" ? "RESULT" : "OTHER");
        },
        [{ LANE: "0" }, { LANE: "1" }],
        { goPackages: [platform], runId: "run" },
      ),
      /^Error: RESULT$/,
    );
    assert.deepEqual(read, ["0", "1"]);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("a selection runs only its packages, over its own number of shards", async (t) => {
  const { calls, ran } = await shard(t, "go-1", {
    goPackages: [soql],
    goShards: 1,
  });
  assert.deepEqual(ran.sort(), [...listing[soql]].sort());
  assert.ok(calls.every((c) => c.argv[0] === "test"));
  assert.ok(calls.every((c) => !c.argv.includes(platform)));
});

test("a selection with no tests passes, and a full run without any fails", async (t) => {
  const { result } = await shard(t, "go-1", {
    goPackages: ["salescompel/internal/empty"],
    goShards: 1,
  });
  assert.deepEqual(result.tests, []);
  assert.equal(result.exitCode, 0);
  const none = async () => ({
    resultPath: "/dev/null",
    bindingPath: "",
    categories: [],
    complete: true,
    exitCode: 0,
  });
  await assert.rejects(
    runGoShard("go-1", none, () => Promise.reject(), [{}, {}]),
    /^Error: COVERAGE$/,
  );
});

test("a selection requires its own packages' coverage in its own shards", () => {
  const selection = {
    goPackages: ["salescompel/internal/migration"],
    goShards: 1,
  };
  const report = newReport("c".repeat(24), "group", "go-1", selection);
  const expected = (id: string) =>
    report.gates.find((g) => g.id === id)!.coverage.expected;
  assert.deepEqual(
    [...expected("go-1")].sort(),
    [...goCoverageByPackage["salescompel/internal/migration"], "go/vet"].sort(),
  );
  for (const gate of goGates.slice(1)) assert.deepEqual(expected(gate), []);
});
