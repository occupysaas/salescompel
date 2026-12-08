import { scopeGates } from "./candidate-acceptance-groups.ts";
import {
  gateIDs,
  type GateID,
  type Scope,
  type GroupID,
} from "./candidate-acceptance-ids.ts";
import {
  connectedBrowserCoverage,
  previewBrowserCoverage,
} from "./candidate-acceptance-browser-coverage.ts";
import { readFileSync } from "node:fs";
import { open, link, unlink, realpath, lstat } from "node:fs/promises";
import { resolve, dirname, join } from "node:path";
import { randomBytes } from "node:crypto";
import { Ajv } from "ajv";
import { ROOT } from "./versions.ts";
import { metadataSteps } from "./candidate-metadata-steps.ts";
import { dryRunSteps } from "./candidate-dry-run.ts";
import { extractSteps } from "./candidate-extract.ts";
export {
  gateIDs,
  type GateID,
  type Scope,
} from "./candidate-acceptance-ids.ts";
export { scopeGates } from "./candidate-acceptance-groups.ts";
export type Outcome = "passed" | "failed" | "blocked";
export interface ParsedResult {
  schemaVersion: 1;
  runId: string;
  suite: GateID;
  complete: boolean;
  exitCode: number | null;
  tests: { id: string; outcome: "passed" | "failed" | "skipped" }[];
}
export const candidateNames = [
  "candidate/openapi/traffic",
  "candidate/composite/atomic",
  "candidate/composite/partial",
  "candidate/collections/jsforce",
  "candidate/foundation/decisions",
  "candidate/jsforce/core",
  "candidate/jsforce/policy",
  "candidate/jsforce/isolation",
];
export const requiredCoverage: Record<GateID, readonly string[]> = {
  bindings: ["bindings/source", "bindings/tools", "bindings/artifacts"],
  database: [
    "TestHTTPServedOpenAPI",
    "TestCompositeAtomic",
    "TestHTTPCompositeAtomic",
    "TestCompositePartialSuccess",
    "TestCompositePartialRecovery",
    "TestCompositeRefReroute",
    "TestCompositeRefQueryScope",
    "TestCompositeCollectionsOuterAllOrNone",
    "TestCollectionsAllOrNone",
    "TestCollectionsUpsertLockOrder",
    "TestCollectionsRetrieveChunks",
    "TestHTTPReadFieldsParam",
    "TestCatalogFreshV3",
    "TestCatalogUpgradeV1",
    "TestCatalogUpgradeOversizedRollback",
    "TestCatalogRejectsUnknown",
    "TestCatalogV3PhysicalMismatch",
    "TestCatalogConcurrentOpen",
    "TestHTTPBoundary",
    "TestHTTPQueryColumns",
    "TestHTTPQueryColumnsPolicy",
    "TestHTTPExternalIDPreservesEscapedSlashes",
    "TestHTTPRejectsUndeliverablePathsAndListings",
    "TestHTTPCustomFieldLengths",
    "TestHTTPUpsertBodyValidation",
    "TestHTTPUpsertBodyBoundaryControls",
    "TestHTTPOrdinaryExternalIDWrites",
    "TestStoreIsolationAndPersistence",
    "TestStoreQueryPolicyAndRelationships",
    "TestStoreConcurrentUpdatesAndUpsert",
    "TestStoreBlankNillableStringsAreNull",
    "TestStoreUpsertBodyValidation",
    "TestFreshMigration",
    "TestMigrationHistory",
    "TestUnmigratedHead",
    "TestMigrationRejectsUnexplained",
    "TestMigrationRejectsIdentityDrift",
    "TestLegacyAdoption",
    "TestConcurrentMigrate",
    "TestMigrationResume",
    "TestMigrationRejectsLegacyPolicies",
    "TestMigrationRejectsPolicyAtRLSInstall",
    "TestMigrationRejectsPartialIdentity",
    "TestLegacyOptionalAuthVersion",
    "TestSchemaInputRules",
    "TestTenantCatalogNames",
    "TestSchemaAtomicDDL",
    "TestCatalogRejectsUnsupportedEffectiveMetadata",
    "TestSchemaPrefixAllocation",
    "TestCatalogConcurrentVisibility",
    "TestRuntimeRoleRejectsOwner",
    "TestRoleSeparation",
    "TestRuntimeLimitedConnections",
    "TestRLSWithCheck",
    "TestRLSOmittedTenantPredicate",
    "TestRuntimeRejectsUnexpectedIdentityGrant",
    "TestRuntimeRejectsStartupRoleMask",
    "TestRuntimeRejectsColumnSecretGrant",
    "TestRuntimeRejectsPrivilegedBuiltinRole",
    "TestOAuthRuntimeConfidentialIssuance",
    "TestRuntimeRejectsAppSecurityColumnGrant",
    "TestDynamicRecords",
    "TestDynamicCompatKeyIsOrdinaryText",
    "TestHTTPDynamicCatalog",
    "TestTenantTxCleanup",
    "TestExecutionContextFailsClosed",
    "TestSharingMatrix",
    "TestSharingHiddenEqualsMissing",
    "TestSharingSOQLRoot",
    "database/vet",
  ],
  lab: [
    "core.test.ts::configuration blocks missing credentials/version/ack and unsafe endpoint",
    "preflight.test.ts::repository validates offline with explicit observation coverage",
    "candidate-acceptance-contract.test.ts::coverage refuses empty, skipped and incomplete required client results",
  ],
  web: [
    "i18n.test.ts::language selection preserves aliases, variants and fallback",
    "preferences.test.ts::only latest async locale selection commits, even when promises resolve backwards",
    "preferences.test.ts::preferences accept valid values and survive unavailable storage",
    "navigation.test.ts::live destinations follow the queryable catalog without changing the inventory",
    "navigation.test.ts::custom objects are sorted by plural label and nonqueryable objects stay unavailable",
    "web/build",
  ],
  jsforce: candidateNames,
  python: [
    "python/relationship",
    "python/update",
    "python/denied",
    "python/cleanup",
  ],
  cli: [
    "cli/login",
    "cli/create",
    "cli/read",
    "cli/update",
    "cli/query",
    "cli/query-contact",
    "cli/query-empty",
    "cli/query-relationship",
    "cli/query-children",
    "cli/delete",
    "cli/absence",
  ],
  oauth: [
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
    "quotes/jsforce-lines",
    "quotes/cli-sync",
    "quotes/python-mirror",
    ...metadataSteps,
    ...dryRunSteps,
    ...extractSteps,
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
  ],
  schema: [
    "schema/provision",
    "schema/jsforce-discover",
    "schema/jsforce-describe",
    "schema/jsforce-crud",
    "schema/jsforce-query",
    "schema/account-field",
    "schema/tenant-isolation",
    "schema/composite-rollback",
    "schema/http-contract",
    "schema/field-types-describe",
    "schema/field-types-crud",
    "schema/field-types-errors",
    "schema/field-types-relationships",
    "schema/field-types-composite",
    "schema/field-types-standard",
    "schema/field-types-python",
    "schema/soql-relationships",
    "schema/soql-children",
    "schema/soql-filters",
    "schema/soql-aggregates",
    "schema/soql-paging",
    "schema/soql-python",
  ],
  restart: [
    "restart/schema",
    "restart/field-types",
    "restart/identity",
    "restart/values",
    "restart/policy",
    "restart/oauth-refresh",
  ],
  "connected-browser": connectedBrowserCoverage,
  preview: previewBrowserCoverage,
  cleanup: ["cleanup/records", "cleanup/processes"],
};
export const categories = [
  "PREREQUISITE",
  "SOURCE",
  "COVERAGE",
  "RESULT",
  "PROCESS",
  "TIMEOUT",
  "SIGNAL",
  "FIXTURES",
  "CLEANUP",
  "PUBLICATION",
  "ASSERTION",
] as const;
export interface GateResult {
  id: GateID;
  outcome: Outcome | "not-run";
  coverage: {
    expected: string[];
    observedRequired: string[];
    passed: number;
    failed: number;
    skipped: number;
    allowedSkipped: string[];
  };
  categories: string[];
  startedAt: string | null;
  finishedAt: string | null;
}
export interface Bindings {
  revision: string;
  source: string;
  clean: boolean;
  locks: Record<string, string>;
  tools: Record<string, string>;
  binary: string;
  assets: string;
}
export interface AcceptanceReport {
  schemaVersion: 1;
  kind: "candidate-acceptance";
  runId: string;
  scope: Scope;
  group?: GroupID;
  groups?: { group: GroupID; runId: string; outcome: Outcome }[];
  outcome: Outcome;
  acceptanceEligible: boolean;
  startedAt: string;
  finishedAt: string;
  bindings: Bindings;
  gates: GateResult[];
  cleanup: {
    verified: boolean;
    records: number;
    unknownIntents: number;
    retainedPrincipals: boolean;
    processesStopped: boolean;
  };
  evidence: { gate: GateID; sha256: string }[];
}
export function assessCoverage(id: GateID, r: ParsedResult): GateResult {
  const expected = [...requiredCoverage[id]],
    allowed =
      id === "lab"
        ? candidateNames
        : id === "database"
          ? ["TestSearchPerformance", "TestReportPerformance"]
          : [],
    seen = new Set<string>();
  let valid =
    r.complete && r.exitCode === 0 && r.suite === id && r.tests.length > 0;
  for (const t of r.tests) {
    if (seen.has(t.id) || !["passed", "failed", "skipped"].includes(t.outcome))
      valid = false;
    seen.add(t.id);
    if (
      t.outcome === "failed" ||
      (t.outcome === "skipped" && !allowed.includes(t.id))
    )
      valid = false;
  }
  const observed = expected.filter((name) =>
    r.tests.some((t) => t.id === name && t.outcome === "passed"),
  );
  valid &&= observed.length === expected.length;
  return {
    id,
    outcome: valid ? "passed" : "failed",
    coverage: {
      expected,
      observedRequired: observed,
      passed: r.tests.filter((t) => t.outcome === "passed").length,
      failed: r.tests.filter((t) => t.outcome === "failed").length,
      skipped: r.tests.filter((t) => t.outcome === "skipped").length,
      allowedSkipped: r.tests
        .filter((t) => t.outcome === "skipped" && allowed.includes(t.id))
        .map((t) => t.id),
    },
    categories: valid ? [] : ["COVERAGE"],
    startedAt: null,
    finishedAt: null,
  };
}
export function newReport(
  runId: string,
  scope: Scope,
  group?: GroupID,
): AcceptanceReport {
  const now = new Date().toISOString();
  return {
    schemaVersion: 1,
    kind: "candidate-acceptance",
    runId,
    scope,
    ...(group ? { group } : {}),
    outcome: "blocked",
    acceptanceEligible: false,
    startedAt: now,
    finishedAt: now,
    bindings: {
      revision: "",
      source: "",
      clean: false,
      locks: {},
      tools: {},
      binary: "",
      assets: "",
    },
    gates: gateIDs.map((id) => ({
      id,
      outcome: "not-run",
      coverage: {
        expected: [...requiredCoverage[id]],
        observedRequired: [],
        passed: 0,
        failed: 0,
        skipped: 0,
        allowedSkipped: [],
      },
      categories: [],
      startedAt: null,
      finishedAt: null,
    })),
    cleanup: {
      verified: false,
      records: 0,
      unknownIntents: 0,
      retainedPrincipals: true,
      processesStopped: false,
    },
    evidence: [],
  };
}
export function aggregateReport(r: AcceptanceReport): AcceptanceReport {
  const ids = scopeGates(r.scope, r.group);
  const required = r.gates.filter((g) => ids.includes(g.id));
  const all =
    required.length === ids.length &&
    required.every((g) => g.outcome === "passed") &&
    r.cleanup.verified &&
    r.cleanup.processesStopped &&
    r.cleanup.unknownIntents === 0;
  const eligible =
    all &&
    r.scope === "full" &&
    r.bindings.clean &&
    [r.bindings.source, r.bindings.binary, r.bindings.assets].every((x) =>
      /^[a-f0-9]{64}$/.test(x),
    ) &&
    /^[a-f0-9]{40,64}$/.test(r.bindings.revision);
  return {
    ...r,
    outcome: all
      ? (r.scope === "full" && !eligible) ||
        (r.scope === "group" && !r.bindings.clean)
        ? "blocked"
        : "passed"
      : required.some((g) => g.outcome === "failed")
        ? "failed"
        : "blocked",
    acceptanceEligible: eligible,
  };
}
const validator = new Ajv({ allErrors: true }).compile(
  JSON.parse(
    readFileSync(
      resolve(ROOT, "compat/schemas/candidate-acceptance.schema.json"),
      "utf8",
    ),
  ),
);
export function validateAcceptanceReport(
  v: unknown,
): asserts v is AcceptanceReport {
  if (!validator(v)) throw new Error("RESULT");
  const r = v as AcceptanceReport,
    a = aggregateReport(r);
  if (
    a.outcome !== r.outcome ||
    a.acceptanceEligible !== r.acceptanceEligible ||
    r.gates.length !== gateIDs.length ||
    new Set(r.gates.map((g) => g.id)).size !== gateIDs.length
  )
    throw new Error("RESULT");
  for (const g of r.gates) {
    if (
      JSON.stringify(g.coverage.expected) !==
        JSON.stringify(requiredCoverage[g.id]) ||
      g.coverage.observedRequired.some(
        (x) => !requiredCoverage[g.id].includes(x),
      )
    )
      throw new Error("RESULT");
    if (
      g.outcome === "passed" &&
      (g.coverage.observedRequired.length !== g.coverage.expected.length ||
        g.coverage.failed ||
        g.coverage.skipped !== g.coverage.allowedSkipped.length)
    )
      throw new Error("RESULT");
  }
  for (const value of [r.startedAt, r.finishedAt])
    if (new Date(value).toISOString() !== value) throw new Error("RESULT");
  if (Date.parse(r.finishedAt) < Date.parse(r.startedAt))
    throw new Error("RESULT");
}
export async function publishAcceptanceReport(
  path: string,
  r: AcceptanceReport,
) {
  validateAcceptanceReport(r);
  const dir = dirname(resolve(path));
  if ((await realpath(dir)) !== dir) throw new Error("PUBLICATION");
  const tmp = join(dir, ".acceptance-" + randomBytes(8).toString("hex"));
  const f = await open(tmp, "wx", 0o600);
  try {
    await f.writeFile(JSON.stringify(r, null, 2) + "\n");
    await f.sync();
  } finally {
    await f.close();
  }
  try {
    await link(tmp, resolve(path));
    const d = await open(dir, "r");
    try {
      await d.sync();
    } finally {
      await d.close();
    }
  } finally {
    await unlink(tmp);
  }
}
