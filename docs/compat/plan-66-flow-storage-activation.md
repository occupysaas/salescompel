# Plan 66 — Flow storage, versions and activation: sources and decisions

Status: 2026-12-15, Task 10 of
[Plan 66](../superpowers/plans/2026-12-14-plan-66-flow-storage-activation.md).
Design in the
[spec](../superpowers/specs/2026-12-14-plan-66-flow-storage-activation-design.md).
The branch `plan-66-flow-storage-activation` holds Tasks 1–9; this record
adds the decisions, deviations, compatibility entries and tests.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is newly observed. Behavior
comes from public documentation (read in a browser on 2026-12-14) and from
one earlier observation recorded by Plan 47. No CLI, plugin or library
source was read.

- `documented`: stated by the public source named.
- `observed`: captured from an authorized org; the record that holds it is named.
- `assumed`: a SalesCompel choice. Each is a gap that says what would settle it.

## Sources

| Ref | Source (developer.salesforce.com, read 2026-12-14) | What it says, in our words | Mark |
|---|---|---|---|
| D1 | Metadata API Developer Guide, `Flow` type | Files sit in `flows/` with suffix `.flow`. From API 44.0 `fullName` carries no version number; `Name-3` addresses version 3 and a bare name the latest. `status` is `Active`, `Draft`, `Obsolete`, `InvalidDraft` or `UnderReview`; Draft and Obsolete show as Inactive. A deploy that changes an active flow creates a new active version (a production org needs the "deploy processes and flows as active" preference). Only an inactive version can be deleted. | documented |
| D2 | Metadata API Developer Guide, `FlowDefinition` type | Folder `flowDefinitions`, suffix `.flowDefinition`, `*` allowed in `package.xml`. Fields `activeVersionNumber`, `description`, `masterLabel` and a reserved `apiVersion`. From API 44.0 activation through it is discouraged in favor of `Flow.status`; when both are deployed, the definition's `activeVersionNumber` wins. | documented |
| D3 | Object Reference, `FlowDefinitionView` | API 46.0 and later; `describeSObjects()` and `query()` only. Fields include `DurableId`, `ApiName`, `Label`, `Description`, `ActiveVersionId`, `LatestVersionId`, `IsActive`, `IsOutOfDate`, `ProcessType`, `TriggerType`, `RecordTriggerType`, `TriggerObjectOrEventId`, `TriggerObjectOrEventLabel`, `TriggerOrder`, `VersionNumber`, `ApiVersion`, `NamespacePrefix`, `ManageableState`, `IsTemplate`, `Builder`, `InstalledPackageName`. | documented |
| D4 | Object Reference, `FlowVersionView` | API 46.0 and later; `describeSObjects()` and `query()` only. Fields include `DurableId`, `FlowDefinitionViewId`, `VersionNumber`, `Status` (the five values of D1), `Label`, `Description`, `ProcessType`, `RunInMode`, `ApiVersion`, `ApiVersionRuntime`. A query must filter on `DurableId` or `FlowDefinitionViewId`. | documented |
| O1 | [Plan 47 record](plan-47-connected-extraction.md), reference org | `FlowVersionView` describes as `retrieveable: false`. An unfiltered query fails with `MALFORMED_QUERY`, "a filter on a reified column is required". | observed |

Release-notes review, 2026-12-29: the Flow parts of the Salesforce release
notes for Spring '26, Summer '26, Winter '27 and Spring '27 (releases 260, 262,
264 and 266) were gone through in a browser. The Flow notes of earlier releases
were not reviewed; D1 to D4 were read on 2026-12-14 as they stood then.
Spring '27 is a preview, so its notes can still change.

- The Flow titles under Automation on the four contents pages were read.
- The "Metadata API", "New and Changed Objects" and "Tooling API New and
  Changed Objects" pages of each release were searched for "flow".
- Twelve single notes were opened. Six are in the table below; the other six
  add no row. The run-time changes in API 68.0 (Winter '27) point to the first
  note of N1 and to a change in how screen visibility rules evaluate formulas,
  which was not assessed against the
  [Plan 72 record](plan-72-screen-flows.md). Edit history and flow tags
  (Winter '27), the visual version comparison (Summer '26), version run
  analytics (Spring '26) and the layout of the automation settings page
  (Spring '27) are features of Salesforce's own flow tools.
- Every other note was judged by its title only, as outside this record, also
  some that name versions, deploys or run-time behavior. What those mean for
  the runtime records (Plans 67 to 72, 86 and 87) was not assessed.

| Ref | Release note | What it says, in our words | Effect here |
|---|---|---|---|
| N1 | Winter '27, [user context enforced](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_builder_user_context_264.htm&release=264&type=5), [Metadata API](https://help.salesforce.com/s/articleView?id=release-notes.rn_api_meta.htm&release=264&type=5) and [Tooling API objects](https://help.salesforce.com/s/articleView?id=release-notes.rn_api_tooling_new_and_changed_objects.htm&release=264&type=5) | `Flow.runInMode` and `FlowVersionView.RunInMode` gain the value `UserMode`, for screen and autolaunched flows that run on API 68.0 or later: the flow keeps the running user's access whatever started it. A flow in the older user context takes over a caller's system access. | New gap G10. The second part is a public source for a child's `DefaultMode` taking its parent's mode, which the [Plan 71 record](plan-71-subflows-actions.md) (D71-02a) marks as not observed. |
| N2 | Spring '27 (preview), [bulk version cleanup](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_version_cleanup.htm&release=266&type=5) and [force delete](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_version_force_delete.htm&release=266&type=5) | A flow with 50 versions refuses further saves and deploys until versions are deleted. A version that saved interviews still use can't be deleted; new in this release, a user with an extra permission can force it, which abandons them. | New gaps G11 and G12. |
| N3 | Spring '27 (preview), [deploy as active](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_deploy_as_active.htm&release=266&type=5) | A deploy can choose whether its flows arrive as drafts or active. Version numbers that differ between orgs no longer fail a deploy. The choice comes with the deployment, through the CLI or the Metadata API; the note doesn't name the API option. | None yet. Read it again once released: it bears on G2 (a higher n is refused here) and on D1's activation by `status`. SalesCompel ignores deploy options it doesn't know, so a deploy that asks for drafts that way would still activate by `status`. |
| N4 | Spring '27 (preview), [activation actions](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_activate_deactivate_flow_actions.htm&release=266&type=5) | Two new flow actions activate and deactivate another flow. | None: a flow action the runtime doesn't know keeps the flow inactive. |
| N5 | Spring '26, [run-time changes in API 66.0](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_versioned_updates.htm&release=260&type=5) | A before-save flow now respects that a field can't be set on insert, and one that sets a field that isn't editable fails with an error. | None on storage. Not assessed against D68-01b and G68-03 of the [Plan 68 record](plan-68-before-save-flows.md), whose check looks at updateable only. |

On the API pages, the only changes to the fields this record reports are new
values: N1's `UserMode`, and `Activation`, `MarketingCloudEvent` and
`MarketingCloudList` for the start element's `triggerType`, which name flow
types that SalesCompel stores and doesn't run. `FlowDefinition`,
`FlowDefinitionView`, the file layout and the five `status` values don't appear.
The other flow entries there are elements, fields and values inside a flow
(start, action, condition, screen, wait, collection filter and Get Records; the
two start fields that Spring '27 removes, `relatedRecordObject` and
`relatedRecordPrimaryField`, are not reported here), flow tests, value maps,
flow settings, and objects SalesCompel doesn't serve
(`FlowRecord` and its versions, orchestration work items, test results).
A deploy keeps such a flow's bytes, and the support check decides whether it can
run.

## Gaps (all `assumed` until observed, except where a source is named)

| Gap | What SalesCompel does | What would settle it |
|---|---|---|
| G1 | A deploy of unchanged bytes is a no-op; changed bytes add a version. | Deploy the same flow twice, then changed, and query `FlowVersionView`. |
| G2 | `X-n` over an inactive version replaces it; n = latest + 1 creates it; a higher n is refused. | Deploy `X-n` for each case. |
| G3 | Id prefixes `300` (definition) and `301` (version). | Query both views' `DurableId`. |
| G4 | Only Modify All Data or View All Data reads the views. | Query them as a user without either. |
| G5 | `FlowVersionView.Status` is `Active` for the running version and `Draft` for every other; never `Obsolete`. | Query after activating a newer version. |
| G6 | The Tooling API `Flow` and `FlowDefinition` objects are not served (Q66-01). | Out of scope. |
| G7 | A destructive bare `X` deletes every version when none is active, and the flow with them unless a `FlowDefinition` file is stored; a `FlowDefinition` delete removes only its file, and the flow too when it has no versions; a definition for a missing flow is stored and its activation refused. | Destructive deploys of each. |
| G8 | `IsActive`: the latest version runs. `IsOutOfDate`: a version runs and it is not the latest. | Query with an older version active. |
| G9 | Version numbers can be reused: delete `X-n` (the latest version), then deploy bare `X`, and the new version is n again (latest + 1 of what is stored). Salesforce is not known to reuse a version number. | Delete the latest version, deploy again and query `FlowVersionView.VersionNumber`. |
| G10 | `runInMode` `UserMode` (N1, documented) is stored and reported, but the support check refuses it, so the flow stays inactive. | Support it: the flow never takes over its caller's access. |
| G11 | The number of versions per flow has no limit; Salesforce stops at 50 (N2, documented). | Refuse a deploy that would store a 51st version of a flow, if the maintainer wants the limit. |
| G12 | A destructive `X-n` deletes an inactive version that saved screen-flow runs (paused or in progress) still use, and those runs can't go on or be resumed. A bare `X`, or an `X-n` that deletes the flow's only remaining version, removes the flow and its runs with it. If the flow has a stored `FlowDefinition` file, the flow stays and so do its runs: the paused and the resumed ones stay listed, but none can go on or be resumed. Deleting that file from a flow without versions then removes the flow and those runs. An `X-n` deploy that replaces such a version (G2) changes the flow under its runs. Salesforce refuses to delete such a version unless it is forced (N2, documented). `TestScreenResumeUnavailable` (`internal/flow/interviews`) shows the delete in the store and the refused resume; that a run in progress can't go on, the replace, the removed or kept flow, the file delete and the deploy itself are by reading the code, without a test that has a saved run. | Refuse the delete and the replace while a run uses the version, as for waiting scheduled actions. |

Fields of D3 and D4 that describe does not list, because nothing fills them
yet: `TriggerObjectOrEventId`, `TriggerObjectOrEventLabel`,
`NamespacePrefix`, `ManageableState`, `IsTemplate`, `Builder` and
`InstalledPackageName` on `FlowDefinitionView`; `ApiVersionRuntime` on
`FlowVersionView`.

## Compatibility entries

There is no compatibility page for metadata types on `main` yet (Plan 50 is
open), so the entries live here. `docs/compatibility.md` lists flows under
"Stored, not enforced" and links this record.

### `Flow`

| Behavior | Mark |
|---|---|
| Deploys from `flows/*.flow`; a bare name addresses the latest version, `X-n` version n. | documented (D1) |
| Unchanged bytes change nothing; changed bytes add the next version; a version is never rewritten by a bare-name deploy. | assumed (G1) |
| `X-n` replaces an inactive version n, creates n = latest + 1, and fails the component for a higher n or for new bytes on an active n. The active n's own bytes change nothing and succeed. | assumed (G2); "only inactive" follows D1 |
| The reported fields (`label`, `description`, `processType`, `status`, `runInMode`, `apiVersion`, `triggerOrder`, and `triggerType`, `recordTriggerType` and `object` of `start`) are read from the first element of each name, with all the text inside it; an empty element counts as absent. `triggerOrder` counts only as 1 to 9 digits between white space. The migration reads stored files the same way, for UTF-8 files without another declared encoding and without entities from a DTD (the migration parses such files, a deploy reports no fields for them). | assumed (our call) |
| `<status>Active</status>` asks for activation; the support check refuses it, so the flow stays inactive and the component gets a Warning. The deploy succeeds. | assumed (Q66-03); differs from D1, where the deployed version becomes active |
| Retrieve of `X` or `X-n` returns the deployed bytes unchanged, also when they say `Active`. | assumed (Q66-02) |
| A destructive `X-n` deletes an inactive version; the active one is refused. | documented (D1), except versions that saved runs use (G12) |
| A destructive bare `X` deletes every version when none is active, and the flow with them unless a `FlowDefinition` file is stored. | assumed (G7) |
| `listMetadata` names one entry per flow, without a version number. | assumed (spec) |

### `FlowDefinition`

| Behavior | Mark |
|---|---|
| Deploys from `flowDefinitions/*.flowDefinition`; `*` in `package.xml`. | documented (D2) |
| When one deploy carries a flow and its definition, `activeVersionNumber` wins over the flow's `status`; the Warning lands on the `FlowDefinition` component. | documented (D2); where the Warning lands is assumed |
| `activeVersionNumber` 0 or absent deactivates. | assumed; settled by deploying a definition with 0 |
| A definition for a flow without that version is stored; its activation is refused with "no such version". | assumed (G7) |
| A definition whose `activeVersionNumber` is not a number fails the component. One already stored before the upgrade is kept, with its `masterLabel` and `description`. | assumed (our call) |
| A destructive `FlowDefinition` removes only the stored file; a flow without versions goes with it. | assumed (G7) |
| Retrieve returns the deployed file unchanged; without one, a generated file whose `activeVersionNumber` is the real active version, or 0. | assumed (Q66-02 for the bytes; the generated file is our call) |

### `FlowDefinitionView`

| Behavior | Mark |
|---|---|
| Describe and query only; never created, updated, deleted or retrieved by id, on any path, also with Modify All Data. | documented (D3) |
| Fields `DurableId`, `ApiName`, `Label`, `Description`, `ActiveVersionId`, `LatestVersionId`, `IsActive`, `IsOutOfDate`, `ProcessType`, `TriggerType`, `RecordTriggerType`, `TriggerOrder`, `VersionNumber`, `ApiVersion`. | documented (D3), a subset |
| `ActiveVersionId` is null until a version really runs; with the empty registry of this plan it is always null. | assumed (our call, spec Anti-goals) |
| `IsActive` and `IsOutOfDate` as in G8. | assumed (G8) |
| Ids start with `300`. | assumed (G3) |
| `Label` and `Description` are the `FlowDefinition` file's, else the latest version's; Setup → Flows shows the same label. | assumed (our call) |
| Only Modify All Data or View All Data reads it; anyone else gets `INVALID_TYPE`. | assumed (G4) |

### `FlowVersionView`

| Behavior | Mark |
|---|---|
| Describe and query only; fields `DurableId`, `FlowDefinitionViewId`, `VersionNumber`, `Status`, `Label`, `Description`, `ProcessType`, `RunInMode`, `ApiVersion`. | documented (D4), a subset |
| A query needs a top-level `=` or `IN` filter on `DurableId` or `FlowDefinitionViewId`, else `MALFORMED_QUERY`, "a filter on a reified column is required". | documented (D4), observed (O1) |
| Describes as `retrieveable: false`. | observed (O1) |
| `Status` is `Active` for the running version and `Draft` for every other. | assumed (G5) |
| Ids start with `301`; readers as for `FlowDefinitionView`. | assumed (G3, G4) |

## Operator note: stored, not active

Flows are stored, not run. SalesCompel keeps every deployed flow version and
`FlowDefinition` file, but no version is active until a flow runtime can run
it, and none can before Plan 67. A flow that was active in the source org
arrives inactive; its deploy succeeds with a Warning that names why.

Retrieve returns the deployed bytes unchanged, so a retrieved file may still
say `<status>Active</status>` or carry an `activeVersionNumber` (Q66-02).
That is the source org's declaration, not SalesCompel's state. The real
state is in Setup → Flows, in `FlowDefinitionView` and `FlowVersionView`,
and in the import dry run (`flow-inactive`, `flow-stored`).

Activate and Deactivate in Setup → Flows need the metadata worker running
([Deployment](../deployment.md#metadata-worker)); without it the request
answers 503 after 30 seconds and changes nothing.

## Decisions for the maintainer

- Q66-01: only `FlowDefinitionView` and `FlowVersionView`; the Tooling objects stay out (Director, 2026-12-14).
- Q66-02: retrieve returns deployed `Flow` and `FlowDefinition` bytes unchanged, also when they say active and the flow does not run. The real state is in the app, the views and the dry run.
- Q66-03: an activation refused during a deploy is a Warning on the component, not a failure, so imports succeed.
- Q66-04: two stored `FlowDefinition` rows whose names differ only in case are one flow; the migration keeps the file deployed last and drops the older bytes, as a redeploy would. Stored `Flow` rows that differ only in case all move, numbered in deploy order (Director, 2026-12-15).
- Q66-05 (a deviation to confirm): activation from the app runs as a metadata worker job, not in the request (see Deviations).

## Deviations from the spec

- The migration is `0033_flow_storage.sql`, not 0032: `main` took 0032 before the merge, so it was renumbered (`CONTRIBUTING.md`, "Migration numbers").
- The migration defines its own id helper (`sc_setup.flow_seed_id`) and drops it at the end, because `sc_setup.new_id` is dropped by migration 0007.
- `X-n` with n = latest + 1 creates version n, so a pre-44.0 package deploys to an empty org (G2). A higher n is refused. The upgrade test therefore uses an `X-1`/`X-2`/`X` set; the gap case (`B-2` without `B-1`) is in the migration test only.
- Every refusal and activation outcome is decided when the deploy is validated, because apply turns only an API error on a deletion into a component failure. A refused activation is a Warning after the stored notice, also in a check-only deploy, and the outcome stays "stored".
- Names that differ only in case are one flow (Q66-04): the migration numbers such rows in deploy order, and the latest bare spelling names the flow.
- The active-version foreign key is `NOT DEFERRABLE`, `ON DELETE NO ACTION`, so deleting an active version fails at once.
- Q66-05: the spec had the app's Activate and Deactivate run in `metadata.OwnerTx` in the request. The runtime login is refused at start if it holds the owner role (`checkedPool`, `internal/platform/runtime.go`), so the request can't take it. Instead `candidate/flows` checks the request read-only, queues a `flow-activation` job in `sc_setup.metadata_jobs` (migration 0033 widens the `kind` check), and the metadata worker runs `flow.Activate` or `flow.Deactivate` in `metadata.OwnerTx`. The request waits up to 30 seconds, as validation rule saves do, and answers 503 `SERVER_UNAVAILABLE` on timeout.
- `candidate/flows` list and detail also return the latest version's `processType` and `triggerType`; the list shows the type.
- The app drops the two views from its object catalog in one place (`web/src/app/catalog.ts`) rather than in Home, SetupHome and the report builder each, so `/o/FlowDefinitionView` shows not found.
- The web modal fallback for `/setup/` paths pointed at validation rules; it gained a `/setup/flows` branch.
- The support check names the flow's type as its first reason (element `processType`, name `processType/triggerType`) before the elements in document order, so a flow without elements is not activatable while its type is unsupported.
- The dry run adds the support check's reasons in a step after classification (`flowReasons`), not in `compileRules`. It reads the flow's bytes through `metadeploy.CheckResult.Files` and names up to three reasons, then how many more.
- Task 4's first commit also lists both types in describe and `ListMetadata` (planned for the second), so `TestDiscoveryRecordsRole` stays green at every commit; the second commit adds retrieve and generate.
- The upgrade test compares an upgraded tenant with one written through the `internal/flow` calls the deploy's apply step makes, in the deploy's order, rather than through a whole deploy job.
- The recycle-bin table test lists the two views as not recyclable.

## Tests

Go (database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and
`TEST_IDENTITY_URL` on a throwaway PostgreSQL 17):

- `internal/migration`: `TestFlowStorageMigration`, `TestFlowStorageIsolation`, `TestFlowStorageActiveVersionKey`, `TestFlowStorageJobKind`, `TestFlowStorageCaseCollisions`, `TestFlowStorageUpgradeEqualsFresh`.
- `internal/flow`: `TestParse`, `TestParseRefuses`, `TestParseDefinitionFile`, `TestParseAsMigration`, `TestCheckEmptyRegistry`, `TestCheckPartlyRegistered`, `TestCheckUnparseable`, `TestCompileRunInMode`, `TestAddVersion`, `TestDefinitionType`, `TestPutVersion`, `TestDeleteVersionsAndFiles`, `TestDefinitionFallsBackToLatestVersion`, `TestActivateRefused`, `TestActivateUserModeRefused`, `TestActivateSupported`.
- `internal/metadeploy`: `TestDeployFlowVersions`, `TestDeployFlowOrder`, `TestDeployActiveFlowStaysInactive`, `TestDeployFlowDefinitionWins`, `TestDeployDefinitionWithoutFlow`, `TestDeployReplaceActiveVersionFails`, `TestDestructiveFlow`, `TestFlowNotInRemainders`, `TestRetrieveFlowBytes`, `TestRetrieveFlowDefinitionActive`, `TestListFlows`, `TestDescribeListsFlowTypes`, `TestDeployNoLookupToFlowViews`, `TestDeployNoGrantsOnFlowViews`, `TestFlowActivationJobRefused`, `TestFlowActivationJobActivates`, `TestFlowActivationJobDeactivates`, `TestFlowActivationJobNotFound`, `TestFlowActivationNotADeploy`, `TestFlowActivationResultKindFilter`, `TestFlowActivationTenantIsolation`, `TestFlowActivationInterrupted`, `TestFlowActivationNegativeVersion`.
- `internal/metadata`: `TestFlowViewObjects`, `TestFlowViewsExcluded`, `TestNoLookupToFlowViews`.
- `internal/soql`: `TestFlowVersionViewNeedsFilter`, `TestFlowViewSources`. `internal/policy`: `TestFlowViewPolicy`. `internal/records`: `TestNoGrantsOnFlowViews`.
- Exclusions: `TestFlowViewsNotExtracted` (extract), `TestFlowViewsNoBuiltinListViews` (listviews), `TestPlanSkipsFlowViews` (load), `TestFlowViewsNotMissingFromExport` (reconcile), `TestFlowViewsNotReportable` (reports), `TestFlowViewsNotIndexed` (search), `TestFlowViewRuleDeferred` (validation: stored, with the message "Validation rules on flow views never run: nothing writes these objects."), `TestFormulaFieldEndpoints` (platform: no formula fields on the views, `INVALID_TYPE`).
- `internal/platform`: `TestFlowViewValues`, `TestFlowViewsReaders`, `TestFlowViewsTenantIsolation`, `TestFlowViewsRefuseWrites`, `TestFlowViewsNotRetrieveable`, `TestFlowViewsDescribe`, `TestFlowViewsNoSharingSettings`, `TestFlowViewsChangesEmpty`, `TestFlowViewsRecordBinUnaffected`, `TestCandidateFlowsList`, `TestCandidateFlowDetail`, `TestCandidateFlowActivateRefused`, `TestCandidateFlowActivateSupported`, `TestCandidateFlowActivateTimeout`, `TestCandidateFlowActivateJobFailed`, `TestCandidateFlowDeactivate`, `TestCandidateFlowsNeedModifyAll`, `TestCandidateFlowNotFound`, `TestOpenAPIDescribesFlows`, `TestDryRunFlows`.
- `internal/dryrun`: `TestFlowItemNamesReasons`, `TestFlowDefinitionRules`, and `TestKnownTypesCovered` with the fixture `compat/fixtures/plan-44/types/FlowDefinition/`.

Clients and browser:

- Node acceptance steps (`compat/clients/node/src/candidate-flow-steps.ts`, fixtures in `compat/fixtures/plan-66/`): `flows/versions-roundtrip`, `flows/active-warning`, `flows/views`. Unit tests in `test/candidate-flow-steps.test.ts`; the describe contract in `test/flow-views-openapi.test.ts` ("flow views describe globally within the candidate contract"); the `candidate/flows` operations in `test/candidate-openapi-inventory-plan66.ts`.
- Python probe: `probe.py --flow-views` queries `FlowDefinitionView` by API name and `FlowVersionView` filtered on `FlowDefinitionViewId`, and describes both views.
- Playwright (CI only): "flows page journey en_US" in `web/test/flows.spec.ts`.
- Web unit tests in `web/test/flows.test.ts`: the client calls the flow endpoints with encoded names; the list shows label, API name, type, the active version or None, and the latest; a failed list load; reasons grouped by element; the full-page detail modal; Activate disabled with its reason; Deactivate only with an active version; a refused activation shows the report; other failures and successes; 20 versions at a time with Show more; the modal falls back to the flows list. `web/test/catalog-flow-views.test.ts`: the object catalog drops both views.

Acceptance and Playwright run in CI only; this record claims no result for them.
