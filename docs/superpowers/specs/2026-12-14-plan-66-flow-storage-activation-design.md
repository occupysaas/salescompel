# Plan 66 — Flow storage, versions and activation: design

Issue [#114](https://github.com/occupysaas/salescompel/issues/114). Brief: [docs/paths/plan-66-flow-storage-activation.md](../../paths/plan-66-flow-storage-activation.md). Roadmap §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Short plan; needs nothing open. Plan 67 (Flow runtime) builds on it.

## Intent

Today a deployed flow is one opaque row in `sc_setup.metadata_components`: one per name, no versions and no status. The dry run calls an active one `flow-inactive`, and nothing else knows it exists. A Flow runtime needs more than that: real flow definitions with numbered versions, at most one active version per flow, and an activation step that refuses whatever the runtime can't run. Then an org never believes an unsupported flow is running.

Success looks like this. An admin deploys their org's flows with `sf project deploy start` and gets them back unchanged with `sf project retrieve start`. In the app they see every flow with its versions, which version their org had active, and, element by element, why SalesCompel can't run it yet. A client that queries `FlowDefinitionView` gets an honest `ActiveVersionId`: null until something really runs.

## Goals

1. `Flow` and `FlowDefinition` deploy and retrieve with versions. A retrieve returns each deployed file's bytes unchanged.
2. Every flow keeps numbered versions. At most one is active, and an active version is one the runtime runs.
3. A support check names each element of a version that the runtime can't run, with a reason. Until Plan 67 merges, the runtime supports nothing, so no version activates.
4. Activation and deactivation through Metadata API (`status`, `FlowDefinition.activeVersionNumber`) and through the app. An activation the check refuses leaves the flow inactive and says why.
5. A Flows page in Setup: the flows, their versions and real status, and why a version can't be activated.
6. `FlowDefinitionView` and `FlowVersionView`, read-only, through SOQL and describe.
7. The dry run names the check's reasons for each flow and covers `FlowDefinition`.

## Non-goals

- Running flows. That is Plan 67 onward.
- A visual flow builder. Flows are edited in Salesforce tools or as XML.
- The Tooling API `Flow` and `FlowDefinition` objects. SalesCompel has no Tooling query or sObject surface yet (only `SourceMember/describe`). This plan logs the gap (Director, 2026-12-14, "Views only").
- Paused interviews, flow tests (`FlowTest`), `FlowInterview`, `FlowVariableView` and other flow views.
- Managed-package flows, overrides (`overriddenFlow`) and templates beyond storing their bytes.

## Anti-goals

- A flow that shows as active anywhere SalesCompel itself reports state (the app, `FlowDefinitionView`, `FlowVersionView`, the dry run) without running.
- A deploy that loses a flow version or rewrites its XML.
- An import that fails because a flow is active in the source org. It must store the flow and report it.

## Public sources (Task 1 records each with its access date)

Read 2026-12-14 on developer.salesforce.com, in the browser (automated fetches are refused):

| Ref | Source | What it says (in our words) | Mark |
|---|---|---|---|
| D1 | Metadata API, `Flow` type | Files sit in the `flows` folder with suffix `.flow`. From API 44.0 `fullName` has no version number. `Name-3` addresses version 3, and a bare name means the latest version. `status` is `Active`, `Draft`, `Obsolete`, `InvalidDraft` or `UnderReview`; the UI shows Draft and Obsolete as Inactive. A deploy that changes an active flow creates a new active version; a production org needs the "deploy processes and flows as active" preference. A version can be deleted only if it isn't active. | documented |
| D2 | Metadata API, `FlowDefinition` type | Folder `flowDefinitions`, suffix `.flowDefinition`, `*` allowed in `package.xml`. Fields `activeVersionNumber`, `description`, `masterLabel`, plus a reserved `apiVersion`. From API 44.0, activating through it is discouraged in favour of `Flow.status`. If both are deployed, the definition's active version number wins over the flows' `status`. | documented |
| D3 | Object Reference, `FlowDefinitionView` | API 46.0+, `describeSObjects()` and `query()` only. Fields include `DurableId`, `ApiName`, `Label`, `Description`, `ActiveVersionId`, `LatestVersionId`, `IsActive`, `IsOutOfDate`, `ProcessType`, `TriggerType`, `RecordTriggerType`, `TriggerObjectOrEventId`, `TriggerObjectOrEventLabel`, `TriggerOrder`, `VersionNumber`, `ApiVersion`, `NamespacePrefix`, `ManageableState`, `IsTemplate`, `Builder`, `InstalledPackageName`. | documented |
| D4 | Object Reference, `FlowVersionView` | API 46.0+, `describeSObjects()` and `query()` only. Fields include `DurableId`, `FlowDefinitionViewId`, `VersionNumber`, `Status` (the five values above), `Label`, `Description`, `ProcessType`, `RunInMode`, `ApiVersion`, `ApiVersionRuntime`. A query must filter on `DurableId` or `FlowDefinitionViewId`. | documented |
| O1 | Plan 47 record, reference org | `FlowVersionView` is `retrieveable: false`. An unfiltered query fails with `MALFORMED_QUERY`, "a filter on a reified column is required". | observed |

Everything below that D1–D4 and O1 don't state is marked (Gn) and listed under "What Task 1 observes" as `assumed`. Choices that are SalesCompel's own, with no Salesforce counterpart, are marked *(our call)*.

## Design

### Storage *(our call)*

Two tables in `sc_catalog`, the schema Plan 62 used for `validation_rules`. Each has row-level security, a tenant-isolation test and `salescompel_records` SELECT, and both are added to the `catalog` matrix in `internal/platform/runtime_privileges.go` (safety-critical):

- `flow_definitions`: tenant, id (`DurableId`), `api_name` (unique per tenant, case-insensitive), label, description, `active_version` (null or a version number), and the bytes of a deployed `.flowDefinition` file (null when none was deployed).
- `flow_versions`: tenant, id (`DurableId`), definition id, `version_number` (1, 2, …, unique per definition), the deployed bytes and their sha256, and the **declared** status (the `<status>` in the XML, kept as deployed). Also fields parsed once at deploy: label, description, `processType`, `triggerType`, `recordTriggerType`, trigger object, `triggerOrder`, `runInMode` and `apiVersion`. Also who deployed the version and when.

"Active" lives only in `flow_definitions.active_version`. A declared status never makes a version active.

Ids come from `recordid.New` in Go and `sc_setup.new_id` in SQL. Definitions use prefix `300` and versions `301` (G3).

**Migration.** It moves today's `Flow` and `FlowDefinition` rows out of `metadata_components` with an XMLTABLE parse, as 0026 did for validation rules. Flow rows are grouped by base name: a row named `X-n` (pre-44.0 naming) becomes version *n* of `X`, and a bare `X` becomes the next number after those, or version 1. A row whose fields don't parse moves anyway, with null parsed fields. No `Flow` or `FlowDefinition` row stays behind. Every moved flow is inactive.

The migration takes its number at merge (`CONTRIBUTING.md`). An upgrade test shows that a tenant with stored flows, including an `X`/`X-2` pair and a row that doesn't parse, ends up equal to one that deploys the same files fresh.

### Metadata API wiring

- `Flow` (`flows`, `flow`) and `FlowDefinition` (`flowDefinitions`, `flowDefinition`) join `baseTypes` in `internal/metadeploy/describe.go`, so describe lists them once their rows leave `metadata_components`. `TestDiscoveryRecordsRole` keeps passing.
- `ListMetadata` (`list.go`) lists one `Flow` entry per definition, without a version number, and one `FlowDefinition` entry per stored definition file. `generate` (`generate.go`) and `buildRetrieve` (`retrieve.go`) gain a branch for both types.
- Ranks in `Components` (`engine.go`): `Flow` sorts before `FlowDefinition`, so a definition in the same deploy sees that deploy's versions. During validate, the Snapshot tracks the versions this deploy adds, as `ruleExists` does for rules.
- Neither type is written to `metadata_remainders`: the `op.xml` branch in `validate.go` skips them.
- A file that doesn't parse fails its component in `mdapi.Split`, as today. This plan doesn't change `Split`, so `InvalidDraft` is never produced.

### Deploy

All version numbering and activation happen in the apply step, inside `metadata.OwnerTx`, which locks the tenant's revision. Deploys are already serialized per tenant (`worker.go`).

- A `Flow` file named `X` whose bytes equal the latest version's is a no-op. Different bytes add version *n+1* (G1). Versions are never rewritten in place by a bare-name deploy.
- `X-n` replaces version *n*'s bytes if that version is not active. If it is active, the component fails with an error that names the version. A number above the latest is refused (G2).
- `<status>Active</status>` asks for activation (next section). Any other status leaves the active version alone.
- A `FlowDefinition` is stored as deployed. Its `activeVersionNumber` asks for activation of that version, or for deactivation when it is 0 or absent. When a deploy carries both, the definition wins (D2). A definition for a flow with no versions is stored, and its activation request is refused with "no such version" (G7).
- The deploy succeeds either way. A refused activation adds a message with `problemType` Warning to the component, naming the reason, so an import still succeeds *(our call, Q66-03)*.
- Destructive changes: `X-n` deletes an inactive version (D1); deleting the active version fails. A bare `X` deletes the whole flow when no version is active (G7). A `FlowDefinition` delete removes only its stored file and leaves the versions and the active version alone (G7).

### Retrieve

- `Flow` `X` returns the latest version's bytes at `flows/X.flow`. `X-n` resolves to version *n* and is served at `flows/X-n.flow`, unchanged.
- `FlowDefinition` `X` returns the deployed file unchanged. If none was deployed, it returns a generated file whose `activeVersionNumber` is the real active version, or 0 when none.
- Deployed bytes may say `Active` (a flow's `status`, a definition's `activeVersionNumber`) for a flow that doesn't run. Retrieve still returns them unchanged (Goal 1). Only SalesCompel's own reports carry the real state: the app, the views and the dry run. The maintainer should confirm this in the pull request (Q66-02).

### Support check (`internal/flow`, new package)

`flow.Check(xml []byte) Report` parses a version once. It returns `Supported bool` and a list of `{Element, Name, Reason}` in document order. "Element" is the XML element kind (`recordUpdates`, `screens`, `start`, …) and "Name" is its `<name>`.

- The runtime publishes what it supports through a registry: `flow.Supports(kind)`, plus a check on `processType` and `triggerType`. In this plan the registry is empty, so every element reports `runtime-missing`, "Flows don't run in SalesCompel yet". Plan 67 fills the registry; nothing else here changes.
- Activation always calls the check at that moment, so a stored version can become activatable once the runtime grows, without a redeploy.
- The check reads no records and runs nothing.

### Activation and deactivation

There is one pair of functions in `internal/flow`, used by deploy and by the app:

- `Activate(tx, definition, version)` checks the version. If it is supported, it sets `active_version`. If not, it changes nothing and returns the report.
- `Deactivate` clears `active_version`.

Both run in `metadata.OwnerTx`. A deploy calls them in its apply step. The app can't take the owner role in a request (the runtime login must not hold it), so `candidate/flows` queues a `flow-activation` job in `sc_setup.metadata_jobs` and the metadata worker runs `Activate` or `Deactivate` in `metadata.OwnerTx`; the request waits up to 30 seconds, as validation-rule saves do, and answers 503 on timeout (changed in Task 6, see the record, Q66-05). Until Plan 67 merges, `Activate` always refuses. Its success path is still covered by a test-only registry entry, so Plan 67 inherits a tested path.

REST for the app lives under `candidate/flows`. It goes into `api/candidate-openapi.yaml` with `x-source: candidate`, like `candidate/validationRules`, and with traffic validation. It is gated on `ModifyAllData`:

- `GET candidate/flows`: the definitions with their active and latest versions, and the latest version's process and trigger type.
- `GET candidate/flows/{apiName}`: one definition with all its versions, each version's real and declared status, and its check report.
- `POST candidate/flows/{apiName}/versions/{n}/activate`: 200 with the new state, or 409 `FLOW_NOT_SUPPORTED` with the report.
- `POST candidate/flows/{apiName}/deactivate`

This API doesn't serve the XML bytes; retrieve is the way to get them.

### SOQL: `FlowDefinitionView` and `FlowVersionView`

Both views are added to the catalog when it loads, as Plan 58 added `RecentlyViewed`, and are recognised by their own predicate, `metadata.IsFlowView`. They can't be setup objects: `IsSetupObject` is built from the seed list (`seed_setup.go`), and several exclusions key on `o.Schema == SetupSchema`, which a view over `sc_catalog` doesn't have. Every place `RecentlyViewed` needed has to exclude the views too, each with a test: the recycle bin (`bin_ddl.go`), `admin.go`, reconcile (`reconcile/reverse.go`), extract (`extract/objects.go`), load (`load/plan.go`), `policy/permissions.go`, and reports and validation rules wherever they ask `IsSetupObject`. Their source in `internal/soql` reads the two tables.

The touchpoints are in safety-critical packages (`internal/soql`, `internal/policy`, `internal/metadata`, `internal/records`), so they get a `risk-reviewer` pass:

- **Read only.** `ModifyAllData` grants full CRUD before any per-object check (`policy/permissions.go`). So the policy gets a branch for the two views ahead of that grant: read for `ModifyAllData` or `ViewAllData`, and never create, edit or delete. The record service refuses those writes as well, and a test covers each write path (REST, Composite, Collections, Bulk).
- **Describe** lists only the fields this plan can fill, from D3 and D4. The others are named as gaps in the record. The object is queryable and not createable, updateable or deletable. `metadata.Object` has no retrieveable flag, so describe gains one, used only by these two views.
- **Required filter.** This is a new bind-time check in `internal/soql`. A `FlowVersionView` query without a top-level equality or `IN` filter on `DurableId` or `FlowDefinitionViewId` fails with `MALFORMED_QUERY`, "a filter on a reified column is required" (D4, O1).
- **Who can read.** Only users with `ModifyAllData` or `ViewAllData` (G4), through that policy branch; `ManageUsers`, which reads setup objects, does not read these. Anyone else gets `INVALID_TYPE`, as for setup objects (D33-09).

The values:

- `FlowDefinitionView.ActiveVersionId` is the running version's id, or null. `LatestVersionId` is the highest version's id. `VersionNumber` is the latest version's number.
- `IsActive` is true when the latest version runs. `IsOutOfDate` is true when a version runs and it isn't the latest. This is our reading of D3's field descriptions (G8).
- `FlowVersionView.Status` is `Active` for the running version and `Draft` for every other version (G5). No `Obsolete`: SalesCompel doesn't record that a version once ran. The declared status stays only in the XML and the app.

### App: Setup → Flows

This is a new entry on the Setup home page (`SetupHome.vue`, which today chooses an object for validation rules) with its own route, `setup/flows`. The page follows `docs/ui-ux.md`, and its text goes through `locales/messages/` in every locale. The Marketing menu's `planned('flows')` stub is left alone.

- A list of flows shows the label, the API name, the type (process and trigger), the active version (or "None") and the latest version.
- A flow opens in a full-page modal with its versions. Each version shows its number, its **real status** (Active or Inactive), its declared status labelled "Declared in source", and who deployed it and when. The check's reasons are grouped by element.
- Activate is enabled only when the check passes, so it stays disabled until Plan 67; its tooltip and the panel give the reason. Deactivate shows when a version is active.

### Dry run

- `Flow` keeps `flow-inactive` (Blocker) for a declared-active flow and `flow-stored` (Warning) otherwise. The message now adds the support check's first reasons for that version, as Plan 62 did with `compileRules`.
- `FlowDefinition` gets a rule. `activeVersionNumber` > 0 gives `flow-inactive` (StoredNotEnforced, Blocker) for the named flow. Otherwise it gives `flow-stored` (StoredNotEnforced, Warning).
- `TestKnownTypesCovered` needs a fixture at `compat/fixtures/plan-44/types/FlowDefinition/`. `docs/migration/dry-run-codes.md` is updated to match.
- The codes don't change, so `internal/demand/map.json` doesn't either. The map's item 3 title ("escalation") is fixed only if this plan edits the map for another reason.

### Clients (acceptance)

- Node (`sf` and JSforce):
  - Deploy a flow twice with a change, deploy `X-1`, then retrieve `X` and `X-1` byte for byte.
  - Deploy an active flow plus a `FlowDefinition` and check for the warning.
  - Query `FlowDefinitionView` and `FlowVersionView` filtered, then `FlowVersionView` unfiltered to get the error.
- Python (simple-salesforce): the two queries and describe.
- Browser: the Flows page shows a deployed flow, its versions, its real and declared status, and the disabled Activate with its reason.

### Documentation

- `docs/compat/plan-66-flow-storage-activation.md`: the record, with D1–D4, O1, the gaps G1–G8, decisions and deviations.
- The compatibility page entries for `Flow`, `FlowDefinition` and the two views, each marked `documented`, `observed` or `assumed`.
- `docs/migration/dry-run-codes.md`, and the operator note on what "stored, not active" means for flows.

## What Task 1 observes

The reference trial org expires on 2027-01-03, and the maintainer has authorized no other org for this work. With no org, Task 1 reviews the Flow-related release notes since the last plan and records D1–D4 and O1 with dates. It also logs these gaps, each `assumed` until observed:

- G1: a deploy of unchanged bytes is a no-op, and a change adds a version.
- G2: deploying `X-n` over an inactive version replaces it, and a number above the latest is refused.
- G3: the `300`/`301` Id prefixes.
- G4: the permission needed to query the views.
- G5: `FlowVersionView.Status` values for superseded versions.
- G6: the Tooling `Flow` and `FlowDefinition` objects (out of scope).
- G7: destructive deletes of a bare `X` and of a `FlowDefinition`, and a definition for a missing flow.
- G8: what `IsActive` and `IsOutOfDate` mean exactly.

## Decisions for the maintainer (raised in the pull request)

- Q66-01: only `FlowDefinitionView` and `FlowVersionView`; Tooling objects stay out (Director's choice, 2026-12-14).
- Q66-02: retrieve returns deployed `Flow` and `FlowDefinition` bytes unchanged, even when they say active and the flow doesn't run. The real state is in the app, the views and the dry run.
- Q66-03: activation refusals during deploy are warnings, not failures, so imports succeed.

## Left to the builder

The column types, index names, the XML parse of the parsed fields, and how the modal paginates long version lists.
