# Plan 66 — Flow storage, versions and activation: sources and decisions

Status: 2026-12-15, Task 1 of
[Plan 66](../superpowers/plans/2026-12-14-plan-66-flow-storage-activation.md).
Design in the
[spec](../superpowers/specs/2026-12-14-plan-66-flow-storage-activation-design.md).
Later tasks add the decisions, deviations, tests and counts.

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

Release notes: the Flow-related release notes since Plan 62 have not been
reviewed yet; Task 1 leaves this open and the final record states the
result.

## Gaps (all `assumed` until observed)

| Gap | What SalesCompel does | What would settle it |
|---|---|---|
| G1 | A deploy of unchanged bytes is a no-op; changed bytes add a version. | Deploy the same flow twice, then changed, and query `FlowVersionView`. |
| G2 | `X-n` over an inactive version replaces it; n = latest + 1 creates it; a higher n is refused. | Deploy `X-n` for each case. |
| G3 | Id prefixes `300` (definition) and `301` (version). | Query both views' `DurableId`. |
| G4 | Only Modify All Data or View All Data reads the views. | Query them as a user without either. |
| G5 | `FlowVersionView.Status` is `Active` for the running version and `Draft` for every other; never `Obsolete`. | Query after activating a newer version. |
| G6 | The Tooling API `Flow` and `FlowDefinition` objects are not served (Q66-01). | Out of scope. |
| G7 | A destructive bare `X` deletes the flow when no version is active; a `FlowDefinition` delete removes only its file; a definition for a missing flow is stored and its activation refused. | Destructive deploys of each. |
| G8 | `IsActive`: the latest version runs. `IsOutOfDate`: a version runs and it is not the latest. | Query with an older version active. |

## Decisions for the maintainer

- Q66-01: only `FlowDefinitionView` and `FlowVersionView`; the Tooling objects stay out (Director, 2026-12-14).
- Q66-02: retrieve returns deployed `Flow` and `FlowDefinition` bytes unchanged, also when they say active and the flow does not run. The real state is in the app, the views and the dry run.
- Q66-03: an activation refused during a deploy is a Warning on the component, not a failure, so imports succeed.
- Q66-04: two stored `FlowDefinition` rows whose names differ only in case are one flow; the migration keeps the file deployed last and drops the older bytes, as a redeploy would. Stored `Flow` rows that differ only in case all move, numbered in deploy order (Director, 2026-12-15).

## Deviations from the spec

- The migration defines its own id helper (`sc_setup.flow_seed_id`), because `sc_setup.new_id` is dropped by migration 0007.
- `X-n` with n = latest + 1 creates version n, so a pre-44.0 package deploys to an empty org (G2).
- Every refusal is decided when the deploy is validated; a refused activation is a Warning after the stored notice, also in a check-only deploy.
- The active-version foreign key is `NOT DEFERRABLE`, `ON DELETE NO ACTION`.
- The dry run adds the support check's reasons in a step after classification.
- There is no compatibility page on `main` yet (Plan 50 is open); the entries for `Flow`, `FlowDefinition` and the two views live in this record.
- The support check names the flow's type as its first reason (element `processType`, name `processType/triggerType`) before the elements in document order, so a flow without elements is not activatable while its type is unsupported.
- Task 4's first commit also lists both types in describe and `ListMetadata` (planned for the second), so `TestDiscoveryRecordsRole` stays green at every commit; the second commit adds retrieve and generate.
- The upgrade test compares an upgraded tenant with one written through the `internal/flow` calls the deploy's apply step makes, in the deploy's order, rather than through a whole deploy job.
