# Plan 66 — Flow storage, versions and activation: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit unless it says otherwise.

**Goal:** Flows deploy and retrieve with numbered versions, at most one version is active and only when the runtime can run it, a support check names every element it can't run, and the app, `FlowDefinitionView`, `FlowVersionView` and the dry run report the real state.

**Architecture:** Two new tables, `sc_catalog.flow_definitions` and `sc_catalog.flow_versions`, replace the opaque `Flow` and `FlowDefinition` rows of `sc_setup.metadata_components`. The new package `internal/flow` parses a version once, runs the support check against a registry that is empty until Plan 67, stores versions and owns the only `Activate` and `Deactivate`. `internal/metadeploy` gets appliers for both types; `internal/soql` and `internal/policy` serve the two read-only views; `internal/platform` serves `candidate/flows`; the web app gets Setup → Flows; the dry run uses the same check.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`), the Python probe (`compat/clients/python`).

**Spec:** [docs/superpowers/specs/2026-12-14-plan-66-flow-storage-activation-design.md](../specs/2026-12-14-plan-66-flow-storage-activation-design.md)

## Departures from the spec (decided while planning)

- **No `sc_setup.new_id` exists after 0007** (it is dropped there). The migration defines its own `sc_setup.flow_seed_id(p_prefix text)`, a copy of 0031's `email_seed_id`, and drops it at the end, as every seeding migration since 0007 does.
- **`X-n` with n = latest + 1 creates version n** (the spec only says a number above the latest is refused). Without this a pre-44.0 package (`X-1.flow`) could not deploy to an empty org. A number above latest + 1 is refused (G2). The upgrade test therefore uses an `X-1`/`X-2`/`X` set; the gap case (`B-2` without `B-1`) is covered by the migration test alone.
- **Refusals are decided in validate.** `apply.go` turns only an `*contract.APIError` on a deletion into a component failure; any other apply error fails the whole job. So validate decides every refusal and every activation outcome from `Snapshot.flowVersions`, and apply only writes. A refused activation is a second message after `info(c)`: `ProblemType: "Warning"`, naming the reason. It shows in check-only deploys as well, and `outcome()` stays "stored" because the Info message is present.
- **Names that differ only in case are one flow (Q66-04).** The migration numbers rows that share a number, or are both bare, in deploy order, and the latest bare spelling names the flow. Of two `FlowDefinition` rows that differ only in case, the one deployed last keeps its file and the older bytes are dropped, as a new deploy would replace them (Director, 2026-12-15).
- **The active-version foreign key is `NOT DEFERRABLE`, `ON DELETE NO ACTION`,** so deleting an active version fails at once.
- **The dry run's reasons come from a hook after `classify`** (`flowReasons`), not from `compileRules`, which batches formulas only.
- **The web modal fallback** (`web/src/app/modal-layers.ts:36`) is hard-wired to validation rules for every `/setup/` path; it gains a `/setup/flows` branch.
- **"The compatibility page entries" of the spec:** no such page exists on `main` yet (Plan 50 is open). The entries go into the Plan 66 record, and the record says so.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`). Behaviour comes from D1–D4 and O1 of the spec. The maintainer has authorized no org for this plan: Task 1 observes nothing live, and every Gn stays `assumed`.
- **Never active without running.** `flow_definitions.active_version` is the only source of "active". It is written only by `flow.Activate` and `flow.Deactivate`, never by the migration. A declared `<status>Active</status>` or `activeVersionNumber` never sets it.
- **Bytes are kept.** A deployed `.flow` or `.flowDefinition` file is stored and retrieved byte for byte; a version is never rewritten by a bare-name deploy; no migrated row is lost (except the older of two `FlowDefinition` files, Q66-04).
- **Read-only views.** `FlowDefinitionView` and `FlowVersionView` are never created, edited or deleted, by any path, also not with Modify All Data, and are not retrieveable by id. Only Modify All Data or View All Data reads them; anyone else gets `INVALID_TYPE`.
- No `t.Skip` in tests (except an unset DB URL), and no top-level `Test`/`Fuzz` name that already exists in another package: `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` prints nothing.
- Every commit `git commit -s`. No source file over 500 lines. Files already in `.filesize-allowlist` may not grow: new tests go into new files (`internal/soql/bind_test.go`, `compile_test.go`, `internal/platform/soql_test.go` and `compat/clients/node/test/candidate-openapi.test.ts` are at their limit). `internal/platform/http.go` gets the route in one line.
- Web work follows `docs/ui-ux.md`; UI text goes through `locales/messages/` in all five locales.
- The migration takes the next free number now (0032 on `upstream/main` `30f5dd0`) and is renamed at merge if `main` moved (`CONTRIBUTING.md`, "Migration numbers").
- Database tests run with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` set on a throwaway PostgreSQL 17, `go test -p 1`.
- Local checks only (`AGENTS.md`): focused Go tests, `go vet ./...`, `gofmt -l .`, web `npm test` and `npm run build`, Node `npm run typecheck`, `npm run format:check` and focused tests, `sh scripts/check-file-size.sh`, `scripts/check-dco.sh upstream/main HEAD`, and `scripts/check-migrations.sh upstream/main HEAD` after Task 2. No acceptance script or Playwright locally.
- Tasks that touch `internal/migration`, `internal/metadata`, `internal/policy`, `internal/soql`, `internal/records` or the privileges and HTTP files of `internal/platform` get an independent safety review of the staged diff before the commit.

## Review Focus

1. **A declared-active flow never shows active.** Deploy `<status>Active</status>` and a `FlowDefinition` with `activeVersionNumber` 1: the table, both views and the app say inactive, and the deploy succeeds with a Warning. Task 4: `TestDeployActiveFlowStaysInactive`.
2. **Modify All Data can't write the views.** REST, Composite, Collections and Bulk create, update and delete on `FlowDefinitionView` each fail. Task 5a: `TestFlowViewsRefuseWrites`.
3. **The required filter.** `SELECT Id FROM FlowVersionView` fails with `MALFORMED_QUERY`; `WHERE FlowDefinitionViewId = '…'` and `WHERE DurableId IN (…)` pass; a filter under `OR`, a semi-join without one and `COUNT()` without one fail. Task 5a: `TestFlowVersionViewNeedsFilter`.
4. **Migration completeness.** No `Flow` or `FlowDefinition` row stays in `metadata_components` and none is lost (except Q66-04): an `X`/`X-2` pair becomes versions 2 and 3 of `X`; an unparseable row, a `<Flow/>` without the namespace and non-UTF-8 bytes each move with null parsed fields. Task 2: `TestFlowStorageMigration`.
5. **The success path of `Activate`** exists and is tested with a test-only registry entry, so Plan 67 inherits it. Task 3: `TestActivateSupported`.

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-66-flow-storage-activation.md`
- Create: `openspec/changes/plan-66-flow-storage-activation/{proposal.md,tasks.md,specs/flow-storage/spec.md}`

- [ ] **Step 1:** Write the record: sources D1–D4 and O1 with their access date (2026-12-14), the Flow-related release notes reviewed since Plan 62, gaps G1–G8 (each `assumed`), decisions Q66-01..03, and a "Deviations" section holding the departures above; later tasks add to it.
- [ ] **Step 2:** Write the OpenSpec change: one requirement per spec goal (1–7), with scenarios taken from the Review Focus. Run `openspec validate plan-66-flow-storage-activation --strict` if the CLI is installed; otherwise say so in the commit.
- [ ] **Step 3:** Commit: `docs(plan-66): record and OpenSpec change`.

### Task 2: Tables, privileges and the migration

**Files:**
- Create: `internal/migration/migrations/0032_flow_storage.sql`, test `internal/migration/flow_storage_test.go`
- Modify: `internal/migration/migrate.go` (manifest `{32, "flow storage"}`), `internal/platform/runtime_privileges.go` (`catalog` map at `:31` gets `flow_definitions`, `flow_versions`), `compat/schemafixture/main.go` (`tenant-counts` counts both tables, so the dry-run "writes nothing" proof covers them)

**Schema:**
- `sc_catalog.flow_definitions(tenant_id text REFERENCES public.tenants(id) ON DELETE CASCADE, id text, api_name text, label text, description text, active_version int NULL, definition_file bytea NULL, definition_sha256 text NULL, created_at timestamptz, PRIMARY KEY (tenant_id, id))`, unique index on `(tenant_id, lower(api_name COLLATE "C"))`.
- `sc_catalog.flow_versions(tenant_id text REFERENCES public.tenants(id) ON DELETE CASCADE, id, definition_id, version_number int CHECK (version_number > 0), content bytea NOT NULL, sha256 text NOT NULL, declared_status text NULL, label, description, process_type, trigger_type, record_trigger_type, trigger_object, trigger_order int, run_in_mode, api_version text, deployed_by text, deployed_at timestamptz, PRIMARY KEY (tenant_id, id), UNIQUE (tenant_id, definition_id, version_number), FOREIGN KEY (tenant_id, definition_id) REFERENCES flow_definitions ON DELETE CASCADE)`.
- `flow_definitions` gets `FOREIGN KEY (tenant_id, id, active_version) REFERENCES flow_versions (tenant_id, definition_id, version_number) NOT DEFERRABLE ON DELETE NO ACTION`.
- Both: owner `salescompel_owner`, RLS enabled and forced, one `tenant_isolation` policy with the exact expression of `runtime_privileges.go:20`, `GRANT SELECT TO salescompel_records`.

- [ ] **Step 1: Failing tests** in `flow_storage_test.go` (pattern: `validation_rules_test.go`, `up(ctx, p, manifest()[:31])`, then seed, then `Up`):
  - `TestFlowStorageMigration`: seed for one tenant `Flow` rows `A` (parses, `<status>Active</status>`), `B` and `B-2` (both parse), `C` (not XML), `D` (`<Flow/>` without the namespace), `E` (non-UTF-8 bytes), `b-3` (other case than `B`); and `FlowDefinition` rows `A` (`activeVersionNumber` 1) and `Z` (no flow). After `Up`:
    - `A` has version 1 with its parsed `processType` and declared status `Active`.
    - `B-2` is version 2, `b-3` version 3, and `B` version 4 of one flow `B`.
    - `C`, `D` and `E` are version 1 of their flows, with null parsed fields and their exact bytes.
    - `A`'s and `Z`'s definition files are stored; `Z` has no versions.
    - Every `active_version` is null; `metadata_components` holds no `Flow` or `FlowDefinition` row; a second tenant's rows moved under its own tenant.
  - `TestFlowStorageIsolation`: as `salescompel_records` with tenant T1, a select sees only T1's rows, and an insert fails with SQLSTATE 42501.
- [ ] **Step 2:** `go test -p 1 ./internal/migration -run 'FlowStorage' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Write the migration as one `DO $$` loop per tenant (as 0026), ids from `sc_setup.flow_seed_id` (`300` definitions, `301` versions):
  - Group rows by `lower(base name)`, where `X-n` has base `X` and number n. Order `X-n` rows by n, then the bare `X` as max(n) + 1 (or 1).
  - Insert each version unconditionally from the row's bytes, sha256, `modified_by` and `modified_at`.
  - Fill the parsed fields with a separate `UPDATE … FROM XMLTABLE` matched on `local-name()` (with or without the namespace), inside a `BEGIN … EXCEPTION WHEN others THEN NULL` block, so a row that doesn't parse keeps null fields and the migration goes on.
  - Store each `FlowDefinition` row's bytes on its definition, creating a definition without versions when no flow has that name.
  - Delete the moved rows; drop the helper.
- [ ] **Step 4:** Add both tables to the `catalog` map and to `tenant-counts`. Run the migration tests and `go test ./internal/platform -run 'RuntimeTables|Privilege' -count=1`. Expected: PASS.
- [ ] **Step 5:** Safety review of the staged diff; commit: `migration: flow definitions and versions`; then `scripts/check-migrations.sh upstream/main HEAD`.

### Task 3: `internal/flow` — parse, check, store, activate

**Files:**
- Create: `internal/flow/{parse.go,check.go,registry.go,store.go,activate.go,export_test.go}` and tests

**Interfaces:**
- `type Parsed struct{ Label, Description, ProcessType, TriggerType, RecordTriggerType, TriggerObject, RunInMode, APIVersion, Status string; TriggerOrder *int; Elements []Element }`, `type Element struct{ Kind, Name string }`; `func Parse(xml []byte) (Parsed, error)`.
- `type Reason struct{ Element, Name, Code, Message string }`, `type Report struct{ Supported bool; Reasons []Reason }`; `func Check(xml []byte) Report`. An unparseable version gives one reason with code `unparseable`.
- `registry.go`: `func Supports(kind string) bool`, `func SupportsType(processType, triggerType string) bool`, both false for every input in this plan; `func Register(kind string)` and `func RegisterType(processType, triggerType string)` for Plan 67. `export_test.go`: `registerForTest(t, kinds…)`, undone with `t.Cleanup`.
- `store.go` (all take `pgx.Tx`; the tenant comes from the tx's scope): `Definition` and `Version` structs; `Get(ctx, tx, apiName) (Definition, []Version, bool, error)`; `List(ctx, tx) ([]Definition, error)`; `AddVersion(ctx, tx, apiName string, content []byte, by string) (n int, changed bool, err error)` (no-op when the bytes equal the latest; creates the definition on its first version); `PutVersion(ctx, tx, apiName string, n int, content []byte, by string) error` (creates n = latest + 1 or replaces an inactive n; anything else is a programming error, because validate decides first); `DeleteVersion`, `DeleteFlow`, `PutDefinitionFile`, `DeleteDefinitionFile`.
- `activate.go`: `Activate(ctx, tx, apiName string, n int) (Report, error)` (no change and the report when unsupported; `ErrNoSuchVersion`); `Deactivate(ctx, tx, apiName string) error`.

- [ ] **Step 1: Failing tests.**
  - `TestParse`: a record-triggered flow fixture gives its process, trigger and object fields, and its elements in document order; a file without `<status>` gives `""`; a `<Flow/>` without the namespace parses.
  - `TestCheckEmptyRegistry`: every element gives `runtime-missing`, "Flows don't run in SalesCompel yet", in document order; `Supported` is false.
  - `TestCheckUnparseable`.
  - `TestAddVersion`: same bytes → `changed=false`, n unchanged; new bytes → n + 1; the first deploy creates the definition.
  - `TestPutVersion`: n = latest + 1 creates; an inactive n is replaced.
  - `TestActivateRefused`: with the empty registry, `active_version` stays null and the report comes back.
  - `TestActivateSupported`: with `registerForTest` for every element kind and the type, `Activate` sets `active_version`; `Deactivate` clears it; deleting the active version fails with a foreign key violation.
- [ ] **Step 2:** `go test ./internal/flow -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement. Parse with `encoding/xml` token streaming, matching on local names; the element kinds are the direct children of `<Flow>` that carry a `<name>`, plus `start`.
- [ ] **Step 4:** Run again. Expected: PASS. Commit: `flow: parse, support check, versions and activation`.

### Task 4: Metadata API — deploy, retrieve, list, destructive

Two commits: 4a deploy and destructive, 4b retrieve, list and describe.

**Files:**
- Create: `internal/metadeploy/flow.go`, `flow_destructive.go`, `flow_retrieve.go`, tests `flow_deploy_test.go`, `flow_retrieve_test.go`, `internal/migration/flow_storage_upgrade_test.go`
- Modify: `engine.go` (ranks Flow 7, FlowDefinition 8, the rest 9; within the Flow rank, each base name's `X-n` by numeric n, then the bare `X`; `Snapshot.flowVersions`, the latest and active version per flow, updated by earlier operations in this deploy), `validate.go:120` (exclude both types from `op.xml`), `destructive.go` (cases before the fallback at `:117`), `describe.go` (`baseTypes`), `list.go` (unions over the new tables, as `:18` does for rules), `generate.go` (branches before the `metadata_components` read at `:35`)

- [ ] **Step 1 (4a): Failing tests** (pattern: the ValidationRule deploy tests):
  - `TestDeployFlowVersions`: deploy `X` twice with different bytes → versions 1, 2; again unchanged → still 2, the component not changed; deploy `X-1` → version 1 replaced; `X-3` → version 3 created; `X-5` → component failure naming the version.
  - `TestDeployFlowOrder`: one package with `X-10`, `X-2` … `X-9` and `X-1` to an empty org creates versions 1–10 in order.
  - `TestDeployActiveFlowStaysInactive` (Review Focus 1): a second message `ProblemType` `Warning` naming the reason; the deploy `success` is true; a check-only deploy shows the same Warning.
  - `TestDeployFlowDefinitionWins`: `X` with `<status>Draft</status>` plus a definition with `activeVersionNumber` 1 asks for activation of 1 (refused, Warning); with `activeVersionNumber` 0 it deactivates.
  - `TestDeployDefinitionWithoutFlow`: stored, Warning "no such version".
  - `TestDeployReplaceActiveVersionFails` (made active through `registerForTest`): component failure naming the version, nothing changed.
  - `TestDestructiveFlow`: inactive `X-1` deleted; active refused as a component failure; bare `X` deletes all versions when none is active, else refused; a `FlowDefinition` delete removes only the file.
  - `TestFlowNotInRemainders`.
- [ ] **Step 2 (4a):** `go test -p 1 ./internal/metadeploy -run 'Flow' -count=1`. Expected: FAIL.
- [ ] **Step 3 (4a):** Implement. Validate decides every refusal and activation outcome from `Snapshot.flowVersions` and `flow.Check`, and returns `failure(c, …)` or `info(c)` plus the Warning; apply only writes, inside `metadata.OwnerTx`. A definition runs after the flows (rank 8) and wins (D2).
- [ ] **Step 4 (4a):** Add `TestFlowStorageUpgradeEqualsFresh` in `internal/migration/flow_storage_upgrade_test.go`: a tenant upgraded from stored `X-1`, `X-2`, `X` and one that deploys the same files fresh end equal, ignoring ids and timestamps. Run `./internal/metadeploy` and `./internal/migration`. Expected: PASS. Safety review (migration test). Commit: `metadeploy: deploy Flow and FlowDefinition with versions`.
- [ ] **Step 5 (4b): Failing tests:**
  - `TestRetrieveFlowBytes`: `X` → the latest at `flows/X.flow`, `X-1` → `flows/X-1.flow`, both byte for byte; a `FlowDefinition` deployed in the same package as its flows comes back byte for byte; without one, a generated file with `activeVersionNumber` 0; `X-9` of a missing version gives a retrieve warning.
  - `TestListFlows`, `TestDescribeListsFlowTypes`; `TestDiscoveryRecordsRole` still passes.
- [ ] **Step 6 (4b):** Implement, run `./internal/metadeploy`. Expected: PASS. Commit: `metadeploy: retrieve and list flows`.

### Task 5a: The views, their source, the policy and the required filter

**Files:**
- Create: `internal/metadata/flow_views.go` (`FlowDefinitionViewObject`, `FlowVersionViewObject`, `IsFlowView`, `addFlowViews(s *Snapshot)`, the field lists), `internal/soql/source_flow_views.go`, `internal/soql/flow_filter.go`, and new test files in each package
- Modify: `metadata/catalog.go:107` (call `addFlowViews`), `metadata/model.go` (`Object.Retrieveable *bool`, json `retrieveable,omitempty`, false for both views; describe emits it), `policy/permissions.go`, `soql/source_views.go:20`, `soql/bind.go` (`queryObj`: the required filter after the WHERE bind), `api/candidate-openapi.yaml` (add `FlowDefinitionView|FlowVersionView` to the `ObjectDescribe` and `childSObject` name patterns; an optional `retrieveable: boolean` on `ObjectDescribe`)

`addFlowViews` sets `Prefix: ""`; `Queryable` true; `Searchable`, `Replicateable`, `Undeletable`, `Createable`, `Updateable` and `Deletable` false; no child relationships. `FlowDefinitionViewId` is an Id-kind field with no relationship name. The existing `writeAccess` check (`records/write.go:396`) then refuses every write before any Modify All Data check, so `internal/records` needs no change.

The policy branch goes after `SystemWrittenObject` and before the Modify All Data grant at `permissions.go:79`: `if metadata.IsFlowView(object) { r := ModifyAllData || ViewAllData; return ObjectAccess{Read: r, ViewAll: r} }`. `FieldRead` returns true for the views.

- [ ] **Step 1: Failing tests.**
  - `TestFlowViewValues`: with versions 1 and 2 and none active: `ActiveVersionId` null, `LatestVersionId` = v2, `VersionNumber` 2, `IsActive` false, `IsOutOfDate` false; every `FlowVersionView.Status` is `Draft`. With v1 active (test registry): `ActiveVersionId` = v1, `IsActive` false, `IsOutOfDate` true; v1 `Active`, v2 `Draft`.
  - `TestFlowVersionViewNeedsFilter` (Review Focus 3).
  - `TestFlowViewsReaders`: Modify All Data and View All Data read; Manage Users alone and a standard user get `INVALID_TYPE`.
  - `TestFlowViewsRefuseWrites` (Review Focus 2): REST, Composite, Collections and Bulk, each create, update and delete.
  - `TestFlowViewsNotRetrieveable`: `GET sobjects/FlowVersionView/{id}` and a Collections retrieve are refused.
  - `TestFlowViewsDescribe`: queryable true; createable, updateable, deletable false; `retrieveable` false; only the planned fields; describe global passes the OpenAPI traffic validation (Node contract test in a new file).
  - `TestFlowViewsTenantIsolation`: T2's flows never appear for T1.
- [ ] **Step 2:** Run the focused tests of `metadata`, `policy`, `soql` and `platform`. Expected: FAIL.
- [ ] **Step 3:** Implement. The required filter is a top-level conjunct `DurableId = …`, `DurableId IN (…)`, `FlowDefinitionViewId = …` or `FlowDefinitionViewId IN (…)`; it applies in every `queryObj`, so semi-joins are covered.
- [ ] **Step 4:** Run the whole touched packages (`-p 1`). Expected: PASS. Safety review. Commit: `soql: read-only FlowDefinitionView and FlowVersionView`.

### Task 5b: Keep the views out of everything else

**Files:**
- Modify, each by `IsFlowView` next to the existing `RecentlyViewed` test: `metadata/bin_ddl.go:47` (`Recyclable`), `metadata/view_dates.go:48` (`HasViewDates`), `metadata/admin.go:174` (`schemaFixed`), `reconcile/reverse.go:134`, `extract/objects.go:33`, `load/plan.go:38`, `reports/fields.go:26`, `reports/validate.go:16`, `validation/compile.go:20`, `platform/sharing_admin.go:49` (`recordObject`), and `listviews/builtin.go:15` if it does not already skip non-recyclable objects
- Create: `internal/metadata/flow_views_excluded_test.go` and focused tests in the other packages (new files)

- [ ] **Step 1: Failing test** `TestFlowViewsExcluded` (with siblings per package): not recyclable, no view dates, schema fixed, not in reconcile, extract, load, reports or validation-rule objects, no sharing, no list views, not in search backfill, getUpdated/getDeleted refused, `ObjectByPrefix("300")` and `("301")` find nothing.
- [ ] **Step 2–3:** Implement.
- [ ] **Step 4:** Run the touched packages. Expected: PASS. Safety review. Commit: `metadata: keep flow views out of bin, reports, load and sharing`.

### Task 6: `candidate/flows` REST and the contract

**Files:**
- Create: `internal/platform/http_flows.go`, test `http_flows_test.go`
- Modify: `internal/platform/http.go:328` (one route line), `api/candidate-openapi.yaml` (four operations, `x-source: candidate`, schemas `CandidateFlow`, `CandidateFlowDetail`, `CandidateFlowReport`), `web/src/api.ts:106` (error path for `candidate/flows`)
- Create: `compat/clients/node/src/candidate-openapi-flows.ts`, `compat/clients/node/test/candidate-openapi-inventory-plan66.ts`; modify `candidate-openapi-operations.ts`, `candidate-openapi-shell.ts`

- [ ] **Step 1: Failing tests:** `TestCandidateFlowsList`, `TestCandidateFlowDetail` (versions, real and declared status, report), `TestCandidateFlowActivateRefused` (409 `FLOW_NOT_SUPPORTED` with the report; nothing changed), `TestCandidateFlowActivateSupported` (test registry, 200), `TestCandidateFlowDeactivate`, `TestCandidateFlowsNeedModifyAll` (403 with View All Data only), unknown flow 404, unknown version 404; the OpenAPI contract and traffic tests cover the four operations.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement; reads in `s.withinTx` read-only, writes in `metadata.OwnerTx` and `BumpRevisionTx`.
- [ ] **Step 4:** Run the focused platform tests and the Node contract and inventory tests. Expected: PASS. Safety review. Commit: `platform: candidate/flows`.

### Task 7: Setup → Flows in the app

**Files:**
- Create: `web/src/setup/{Flows.vue,FlowDetail.vue,flows-api.ts,flow-state.ts}`, test `web/test/flows.test.ts`
- Modify: `web/src/setup/SetupHome.vue` (an entry for Flows; the views left out of its object list), `web/src/app/Home.vue` and `web/src/analytics/ReportBuilder.vue` (leave the views out of their object lists), `web/src/app/routes.ts`, `web/src/router.ts`, `web/src/app/modal-layers.ts:36`, `locales/messages/{en_US,de,fr,iw,pt_BR}.json`

- [ ] **Step 1: Failing unit tests:**
  - The list shows label, API name, type, the active version or "None", and the latest.
  - The detail opens in a full-page modal that closes only from its X, Escape or a footer action. It lists each version with its real and declared status, deployer and time, and the reasons grouped by element.
  - Activate is disabled, with the reason as its description (`aria-describedby`). Deactivate shows only with an active version. A 409 shows the report.
  - The fallback of `/setup/flows/X` is `/setup/flows`. The views are absent from Home, SetupHome and the report builder.
- [ ] **Step 2–3:** Implement; a long version list shows 20 at a time, with "Show more".
- [ ] **Step 4:** `npm test` and `npm run build` in `web/`. Expected: PASS. Commit: `web: Setup flows page`.

### Task 8: Dry run

**Files:**
- Modify: `internal/dryrun/rules.go` (two `FlowDefinition` rules, `When` on `activeVersionNumber > 0`), `internal/dryrun/metadata.go` (`flowReasons` after `classify`, calling `flow.Check` on the component's file bytes from the archive), `docs/migration/dry-run-codes.md`
- Create: `compat/fixtures/plan-44/types/FlowDefinition/{expected.json,metadata/package.xml,metadata/flowDefinitions/X.flowDefinition}`, test `internal/dryrun/flow_test.go`

- [ ] **Step 1: Failing tests:** `TestFlowItemNamesReasons` (the message carries the first three reasons); `TestFlowDefinitionRules` (> 0 gives Blocker `flow-inactive`, else Warning `flow-stored`); `TestKnownTypesCovered` with the new fixture; the outcome of both types stays "stored".
- [ ] **Step 2–4:** Implement and run `./internal/dryrun`. Expected: PASS. Commit: `dryrun: flow reasons and FlowDefinition`.

### Task 9: Client and browser coverage

**Files:**
- Create: `compat/clients/node/src/candidate-flow-steps.ts`, test `candidate-flow-steps.test.ts`; fixtures under `compat/fixtures/plan-66/`
- Modify: `candidate-metadata.ts` (wire the steps), `candidate-acceptance-oauth-steps.ts`, `test/candidate-acceptance-contract.test.ts` (step names), `src/candidate-acceptance-browser-coverage.ts` ("flows page journey en_US"), `compat/clients/python/probe.py`
- Create: `web/test/flows.spec.ts` (Playwright, runs in CI only)

- [ ] **Step 1:** Node steps from the spec's "Clients" section, each with a flow name unique to the run, so a rerun against a kept tenant does not shift version numbers:
  - `flows/versions-roundtrip`: `sf` deploys `X` twice and then `X-1`, and retrieves `X` and `X-1` byte for byte.
  - `flows/active-warning`: JSforce deploys an active flow plus a definition and gets the Warning; the flow stays inactive.
  - `flows/views`: the filtered queries pass, and the unfiltered one fails with `MALFORMED_QUERY`.
- [ ] **Step 2:** Python: the two filtered queries and describe of both views.
- [ ] **Step 3:** Playwright journey: the page shows the deployed flow, its versions, real and declared status, and the disabled Activate with its reason.
- [ ] **Step 4:** Node `typecheck`, `format:check` and the focused unit tests. Commit: `compat: flow acceptance steps and browser journey`.

### Task 10: Documentation and final review

**Files:** `docs/compat/plan-66-flow-storage-activation.md` (decisions, deviations, test list, the entries for `Flow`, `FlowDefinition` and the two views each marked `documented`, `observed` or `assumed`, the operator note "stored, not active"), `docs/paths/README.md` line for Plan 66, OpenSpec tasks ticked.

- [ ] **Step 1:** Update the docs.
- [ ] **Step 2:** Whole-branch review by strong models, split by area (migration, flow and metadeploy; soql, policy, metadata and platform; web, clients and docs); fold in the must-fix items.
- [ ] **Step 3:** All local checks of the Global Constraints. Commit: `docs(plan-66): record and final review`.
