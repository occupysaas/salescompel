import {
  binOf,
  binsOf,
  goTimes,
  planBins,
  type GoGate,
} from "./candidate-acceptance-go-shards.ts";

/** The Go tests each package must always report. */
export const goCoverageByPackage = {
  "salescompel/internal/migration": [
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
  ],
  "salescompel/internal/metadata": [
    "TestSchemaInputRules",
    "TestTenantCatalogNames",
    "TestSchemaAtomicDDL",
    "TestCatalogRejectsUnsupportedEffectiveMetadata",
    "TestSchemaPrefixAllocation",
    "TestCatalogConcurrentVisibility",
  ],
  "salescompel/internal/records": ["TestTenantTxCleanup"],
  "salescompel/internal/policy": ["TestExecutionContextFailsClosed"],
  "salescompel/internal/platform": [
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
    "TestCompositeGraphLimits",
    "TestCompositeGraphIndependent",
    "TestCompositeGraphStorageFailure",
    "TestCompositeBatchHaltOnError",
    "TestCompositeBatchStorageFailure",
    "TestHTTPCompositeBatch",
    "TestTreePlanning",
    "TestTreeNestedCreates",
    "TestTreeFailureWritesNothing",
    "TestTreeHTTP",
    "TestCompositeTreeOpenAPI",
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
    "TestSharingMatrix",
    "TestSharingHiddenEqualsMissing",
    "TestSharingSOQLRoot",
  ],
};

/** The required coverage one Go gate reports, for a selection or the full suite. */
export function goCoverage(
  gate: GoGate,
  selection: { goPackages?: string[]; goShards?: number } = {},
): string[] {
  const { goPackages, goShards = goTimes.shards } = selection;
  const plan = planBins(goTimes.tests, goShards, goPackages);
  const bins = binsOf(gate);
  const names = Object.entries(goCoverageByPackage)
    .filter(([pkg]) => !goPackages || goPackages.includes(pkg))
    .flatMap(([pkg, tests]) =>
      tests.filter((name) => bins.includes(binOf(plan, pkg, name))),
    );
  return gate === "go-1" ? [...names, "go/vet"] : names;
}
