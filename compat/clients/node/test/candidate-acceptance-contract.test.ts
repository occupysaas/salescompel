import test from "node:test";
import assert from "node:assert/strict";
import { goGateOf } from "./go-gate-of.ts";
import {
  assessCoverage,
  aggregateReport,
  newReport,
  publishAcceptanceReport,
  validateAcceptanceReport,
  requiredCoverage,
  type ParsedResult,
} from "../src/candidate-acceptance-contract.ts";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
test("acceptance publication permits the exact new offline OpenAPI skip", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p23-report-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  let r = newReport("a".repeat(24), "full");
  const gate = assessCoverage("lab", {
    schemaVersion: 1,
    runId: r.runId,
    suite: "lab",
    complete: true,
    exitCode: 0,
    tests: [
      ...requiredCoverage.lab.map((id) => ({ id, outcome: "passed" as const })),
      { id: "candidate/openapi/traffic", outcome: "skipped" },
    ],
  });
  assert.equal(gate.outcome, "passed");
  r.gates[r.gates.findIndex((g) => g.id === "lab")] = gate;
  r = aggregateReport(r);
  const path = join(dir, "summary.json");
  await publishAcceptanceReport(path, r);
  const published = JSON.parse(await readFile(path, "utf8"));
  assert.deepEqual(
    published.gates.find((g: { id: string }) => g.id === "lab").coverage
      .allowedSkipped,
    ["candidate/openapi/traffic"],
  );
  gate.coverage.allowedSkipped = ["candidate/openapi/unknown"];
  assert.throws(() => validateAcceptanceReport(r), /RESULT/);
});
test("coverage requires the OpenAPI parent and database route measurement", () => {
  for (const [suite, id] of [
    ["jsforce", "candidate/openapi/traffic"],
    [goGateOf("TestHTTPServedOpenAPI"), "TestHTTPServedOpenAPI"],
    [goGateOf("TestCompositeAtomic"), "TestCompositeAtomic"],
    [goGateOf("TestHTTPCompositeAtomic"), "TestHTTPCompositeAtomic"],
    ["jsforce", "candidate/composite/atomic"],
    ["jsforce", "candidate/composite/partial"],
    ["jsforce", "candidate/collections/jsforce"],
    [goGateOf("TestCompositePartialSuccess"), "TestCompositePartialSuccess"],
    [goGateOf("TestCollectionsAllOrNone"), "TestCollectionsAllOrNone"],
    ["jsforce", "candidate/foundation/decisions"],
    ["jsforce", "candidate/composite/graph"],
    ["jsforce", "candidate/composite/tree"],
    ["cli", "cli/tree-files"],
    ["cli", "cli/tree-plan"],
    ["jsforce", "candidate/composite/batch"],
    [goGateOf("TestCompositeGraphLimits"), "TestCompositeGraphLimits"],
    [
      goGateOf("TestCompositeGraphIndependent"),
      "TestCompositeGraphIndependent",
    ],
    [
      goGateOf("TestCompositeGraphStorageFailure"),
      "TestCompositeGraphStorageFailure",
    ],
    [
      goGateOf("TestCompositeBatchHaltOnError"),
      "TestCompositeBatchHaltOnError",
    ],
    [
      goGateOf("TestCompositeBatchStorageFailure"),
      "TestCompositeBatchStorageFailure",
    ],
    [goGateOf("TestHTTPCompositeBatch"), "TestHTTPCompositeBatch"],
    [goGateOf("TestTreePlanning"), "TestTreePlanning"],
    [goGateOf("TestTreeNestedCreates"), "TestTreeNestedCreates"],
    [goGateOf("TestTreeFailureWritesNothing"), "TestTreeFailureWritesNothing"],
    [goGateOf("TestTreeHTTP"), "TestTreeHTTP"],
    [goGateOf("TestCompositeTreeOpenAPI"), "TestCompositeTreeOpenAPI"],
  ] as const) {
    const complete: ParsedResult = {
      schemaVersion: 1,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests: [...new Set([...requiredCoverage[suite], id])].map((id) => ({
        id,
        outcome: "passed",
      })),
    };
    assert.equal(assessCoverage(suite, complete).outcome, "passed");
    for (const tests of [
      complete.tests.filter((t) => t.id !== id),
      complete.tests.map((t) =>
        t.id === id ? { ...t, outcome: "skipped" as const } : t,
      ),
      complete.tests.map((t) =>
        t.id === id ? { ...t, id: "wrong-file::" + id } : t,
      ),
    ])
      assert.equal(
        assessCoverage(suite, { ...complete, tests }).outcome,
        "failed",
      );
  }
});
test("coverage refuses empty, skipped and incomplete required client results", () => {
  const base = {
    schemaVersion: 1 as const,
    runId: "a".repeat(24),
    suite: "jsforce" as const,
    complete: true,
    exitCode: 0,
    tests: [],
  };
  assert.equal(assessCoverage("jsforce", base).outcome, "failed");
  const tests = requiredCoverage.jsforce.map((id) => ({
    id,
    outcome: "passed" as const,
  }));
  assert.equal(assessCoverage("jsforce", { ...base, tests }).outcome, "passed");
  assert.equal(
    assessCoverage("jsforce", {
      ...base,
      tests: tests.map((x) => ({ ...x, outcome: "skipped" })),
    }).outcome,
    "failed",
  );
  assert.equal(
    assessCoverage("jsforce", { ...base, tests, complete: false }).outcome,
    "failed",
  );
});
test("scope, source and cleanup cannot forge full acceptance", () => {
  const r = newReport("a".repeat(24), "full");
  assert.equal(aggregateReport(r).acceptanceEligible, false);
  assert.throws(() =>
    validateAcceptanceReport({
      ...r,
      outcome: "passed",
      acceptanceEligible: true,
    }),
  );
  const subset = newReport("b".repeat(24), "candidate-only");
  assert.equal(aggregateReport(subset).acceptanceEligible, false);
});
test("publication is exclusive and rejects secret-bearing extra properties", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p15-contract-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const path = join(dir, "report.json"),
    r = newReport("a".repeat(24), "full");
  await assert.rejects(
    publishAcceptanceReport(path, {
      ...r,
      token: "secret",
    } as unknown as Parameters<typeof publishAcceptanceReport>[1]),
  );
  await publishAcceptanceReport(path, r);
  const saved = await readFile(path, "utf8");
  assert.ok(!saved.includes("secret"));
  await assert.rejects(publishAcceptanceReport(path, r));
  assert.equal(await readFile(path, "utf8"), saved);
});

test("coverage requires query metadata regressions", () => {
  for (const [suite, ids] of [
    ["cli", ["cli/query-contact", "cli/query-empty"]],
    [goGateOf("TestHTTPQueryColumns"), ["TestHTTPQueryColumns"]],
    [goGateOf("TestHTTPQueryColumnsPolicy"), ["TestHTTPQueryColumnsPolicy"]],
  ] as const) {
    const tests = [...new Set([...requiredCoverage[suite], ...ids])].map(
      (id) => ({ id, outcome: "passed" as const }),
    );
    const result = {
      schemaVersion: 1 as const,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests,
    };
    assert.equal(assessCoverage(suite, result).outcome, "passed");
    for (const id of ids) {
      for (const outcome of ["omitted", "failed", "skipped"] as const) {
        const changed = tests.flatMap<ParsedResult["tests"][number]>((t) =>
          t.id !== id ? [t] : outcome === "omitted" ? [] : [{ id, outcome }],
        );
        assert.equal(
          assessCoverage(suite, { ...result, tests: changed }).outcome,
          "failed",
          `${suite}/${id}/${outcome}`,
        );
      }
    }
  }
});

test("coverage requires the SOQL engine IDs and the restart list is unchanged", () => {
  const soql = [
    ["schema", "schema/soql-relationships"],
    ["schema", "schema/soql-children"],
    ["schema", "schema/soql-filters"],
    ["schema", "schema/soql-aggregates"],
    ["schema", "schema/soql-paging"],
    ["schema", "schema/soql-python"],
    ["cli", "cli/query-relationship"],
    ["cli", "cli/query-children"],
  ] as const;
  for (const [suite, id] of soql) {
    const tests = requiredCoverage[suite].map((name) => ({
      id: name,
      outcome: "passed" as const,
    }));
    const result = {
      schemaVersion: 1 as const,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests,
    };
    assert.ok(requiredCoverage[suite].includes(id), `${suite} missing ${id}`);
    assert.equal(assessCoverage(suite, result).outcome, "passed", id);
    for (const outcome of ["omitted", "failed", "skipped"] as const) {
      const changed = tests.flatMap<ParsedResult["tests"][number]>((t) =>
        t.id !== id ? [t] : outcome === "omitted" ? [] : [{ id, outcome }],
      );
      assert.equal(
        assessCoverage(suite, { ...result, tests: changed }).outcome,
        "failed",
        `${suite}/${id}/${outcome}`,
      );
    }
  }
  assert.deepEqual(requiredCoverage.restart, [
    "restart/schema",
    "restart/field-types",
    "restart/identity",
    "restart/values",
    "restart/policy",
    "restart/oauth-refresh",
  ]);
});

test("acceptance publication permits the exact new offline Composite skip", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p23-report-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  let r = newReport("a".repeat(24), "full");
  const gate = assessCoverage("lab", {
    schemaVersion: 1,
    runId: r.runId,
    suite: "lab",
    complete: true,
    exitCode: 0,
    tests: [
      ...requiredCoverage.lab.map((id) => ({ id, outcome: "passed" as const })),
      { id: "candidate/composite/atomic", outcome: "skipped" },
    ],
  });
  assert.equal(gate.outcome, "passed");
  r.gates[r.gates.findIndex((g) => g.id === "lab")] = gate;
  r = aggregateReport(r);
  const path = join(dir, "summary.json");
  await publishAcceptanceReport(path, r);
  const published = JSON.parse(await readFile(path, "utf8"));
  assert.deepEqual(
    published.gates.find((g: { id: string }) => g.id === "lab").coverage
      .allowedSkipped,
    ["candidate/composite/atomic"],
  );
  gate.coverage.allowedSkipped = ["candidate/composite/unknown"];
  assert.throws(() => validateAcceptanceReport(r), /RESULT/);
});

test("acceptance publication permits only the exact offline foundation skip", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p25-report-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  let r = newReport("a".repeat(24), "full");
  const gate = assessCoverage("lab", {
    schemaVersion: 1,
    runId: r.runId,
    suite: "lab",
    complete: true,
    exitCode: 0,
    tests: [
      ...requiredCoverage.lab.map((id) => ({ id, outcome: "passed" as const })),
      { id: "candidate/foundation/decisions", outcome: "skipped" },
    ],
  });
  assert.equal(gate.outcome, "passed");
  r.gates[r.gates.findIndex((g) => g.id === "lab")] = gate;
  r = aggregateReport(r);
  await publishAcceptanceReport(join(dir, "summary.json"), r);
  gate.coverage.allowedSkipped = ["candidate/foundation/unknown"];
  assert.throws(() => validateAcceptanceReport(r), /RESULT/);
});

test("OAuth acceptance requires every client and policy proof before restart", async () => {
  const { gateIDs } = await import("../src/candidate-acceptance-contract.ts");
  assert.equal(gateIDs[gateIDs.indexOf("cli") + 1], "oauth");
  assert.equal(gateIDs[gateIDs.indexOf("cli") + 2], "data");
  assert.equal(gateIDs[gateIDs.indexOf("cli") + 3], "schema");
  assert.equal(gateIDs[gateIDs.indexOf("cli") + 4], "restart");
  const ids = [
    "oauth/provision",
    "oauth/sf-web",
    "oauth/sf-display-connected",
    "oauth/sf-refresh",
    "oauth/sf-jwt",
    "oauth/sf-jwt-unlisted",
    "oauth/jsforce-web-pkce",
    "oauth/jsforce-refresh",
    "oauth/jsforce-jwt",
    "oauth/jsforce-client-credentials",
    "oauth/jsforce-revoke",
    "oauth/python-session",
    "oauth/restricted-denied",
    "oauth/tenant-isolation",
    "oauth/http-contract",
    "oauth/browser-page",
    "permissions/cli-assign-permset",
    "permissions/jsforce-permset",
    "permissions/python-readonly",
    "permissions/timezone-today",
    "sharing/jsforce-private-share",
    "sharing/jsforce-transfer",
    "sharing/python-hierarchy",
    "layouts/jsforce-seeded",
    "layouts/jsforce-profile-assignment",
    "opportunities/jsforce-describe",
    "opportunities/jsforce-path",
    "opportunities/jsforce-contact-roles",
    "opportunities/python-history",
    "opportunities/cli-create",
    "opportunities/history-refused",
    "opportunities/jsforce-account-share",
    "opportunities/python-hierarchy",
    "products/jsforce-describe",
    "products/jsforce-prices",
    "products/jsforce-line-items",
    "products/python-amount",
    "products/cli-create",
    "products/refusals",
    "campaigns/jsforce-members",
    "campaigns/cli-attribution",
    "campaigns/python-totals",
    "activities/jsforce-activities",
    "email/jsforce-email",
    "email-template/deploy-retrieve",
    "email-template/visibility",
    "email-template/send",
    "email-template/attachments",
    "email-template/fls",
    "email-deliverability/level",
    "email-deliverability/bounce",
    "list-email/send",
    "quotes/jsforce-lines",
    "quotes/cli-sync",
    "quotes/python-mirror",
    "metadata/cli-deploy",
    "metadata/cli-retrieve",
    "metadata/cli-failed-deploy",
    "metadata/cli-dry-run",
    "metadata/rest-deploy",
    "metadata/jsforce",
    "metadata/python-record-type",
    "validation-rules/enforced",
    "rollup-summary/calculated",
    "flows/versions-roundtrip",
    "flows/active-warning",
    "flows/views",
    "flows/run-autolaunched",
    "flows/before-save",
    "flows/after-save",
    "flows/custom-error",
    "flows/scheduled-path",
    "flows/subflow-email",
    "flows/failure-log",
    "flows/screen-run",
    "order/master-rule",
    "assignment/deploy-retrieve",
    "assignment/rest-header",
    "assignment/bulk-rule-id",
    "assignment/queue-warning",
    "workflow/rule",
    "process/rule",
    "credentials/deploy",
    "credentials/retrieve",
    "credentials/dry-run",
    "credentials/python-hidden",
    "external-services/deploy",
    "external-services/retrieve",
    "external-services/flow-callout",
    "external-services/dry-run",
    ...["deploy", "wsdl", "delivered", "retry", "retrieve", "delete"].map(
      (id) => "outbound-messages/" + id,
    ),
    "import/dry-run-fixtures",
    "import/dry-run-read-only",
    "import/extract-salescompel",
    "import/extract-read-only",
    "import/load-clean",
    "import/load-crash",
    "import/load-rerun",
    "import/load-refusals",
    "import/files-rest",
    "import/reconcile-clean",
    "import/export-roundtrip",
    "import/export-refusals",
    "records/lifecycle-jsforce",
    "records/lifecycle-simple-salesforce",
    "records/lifecycle-sf-cli",
    "records/limits-and-conditional",
    "bulk/ingest-sf-cli",
    "bulk/export-sf-cli",
    "bulk/jsforce",
    "bulk/simple-salesforce",
    "bulk/failures-and-abort",
    "bulk/standalone-worker",
    "accounts/jsforce-hierarchy",
    "formula/jsforce-formula-field",
    "formula/default-values",
    "duplicates/jsforce-duplicate-rule",
    "accounts/person-accounts",
    "ui-api/object-info",
    "ui-api/write",
    "ui-api/lists",
    "ui-api/traffic",
    "ui-api/lists-traffic",
    "limits/daily-allowance-jsforce",
    "limits/auth-throttle",
    "limits/user-throttle",
    "search/admin",
    "search/restricted",
    "search/security",
    "leads/admin",
    "leads/standard",
    "leads/read-only",
    "reports/admin",
    "reports/restricted",
    "reports/folders",
    "reports/broken-filter",
  ];
  const base: ParsedResult = {
    schemaVersion: 1,
    runId: "a".repeat(24),
    suite: "oauth",
    complete: true,
    exitCode: 0,
    tests: ids.map((id) => ({ id, outcome: "passed" })),
  };
  // Every step is required by exactly one of the two gates.
  for (const gate of ["oauth", "data"] as const) {
    const other = gate === "oauth" ? "data" : "oauth";
    const mine = ids.filter((id) => !requiredCoverage[other].includes(id));
    assert.deepEqual([...requiredCoverage[gate]].sort(), [...mine].sort());
    const tests = base.tests.filter((t) => mine.includes(t.id));
    const outcome = (changed: ParsedResult["tests"]) =>
      assessCoverage(gate, { ...base, suite: gate, tests: changed }).outcome;
    assert.equal(outcome(tests), "passed");
    for (const id of mine) {
      assert.equal(outcome(tests.filter((t) => t.id !== id)), "failed", id);
      assert.equal(
        outcome(
          tests.map((t) => (t.id === id ? { ...t, outcome: "skipped" } : t)),
        ),
        "failed",
        id,
      );
    }
  }
  const restart: ParsedResult = {
    ...base,
    suite: "restart",
    tests: [
      "restart/identity",
      "restart/values",
      "restart/policy",
      "restart/oauth-refresh",
      "restart/schema",
      "restart/field-types",
    ].map((id) => ({ id, outcome: "passed" })),
  };
  assert.equal(assessCoverage("restart", restart).outcome, "passed");
  assert.equal(
    assessCoverage("restart", { ...restart, tests: restart.tests.slice(0, -1) })
      .outcome,
    "failed",
  );
  const report = newReport("a".repeat(24), "full");
  report.evidence.push({ gate: "oauth", sha256: "a".repeat(64) });
  validateAcceptanceReport(report);
});
