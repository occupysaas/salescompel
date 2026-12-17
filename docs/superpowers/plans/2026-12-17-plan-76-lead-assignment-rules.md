# Plan 76 — Lead assignment rules: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** A Lead `AssignmentRules` file deploys, retrieves and activates; one active rule per object runs at step 8 of the order of execution (after the after triggers) and sets the Lead's owner from the first matching entry; the `Sforce-Auto-Assign` REST header, the Bulk API 2.0 `assignmentRuleId` and the app's "Assign using active assignment rule" checkbox choose whether it runs; a rule that can't run (a queue assignee, an unknown user, criteria SalesCompel can't evaluate) is stored inactive and says why, in the deploy result, Setup and the dry run.

**Architecture:** The container file stays in `sc_setup.metadata_components`, byte for byte, as every stored type does today. Two new setup tables hold the parsed, runnable form: `sc_setup.assignment_rules` (also the source of the read-only `AssignmentRule` setup object, prefix `01Q`) and `sc_setup.assignment_rule_entries`. The new package `internal/assignment` parses the file, parses boolean filters, stores rules and loads the active rule. `internal/metadeploy` owns the support check, deploy, destructive changes and retrieve (which writes each rule's real `<active>` state into the stored bytes). `internal/records` runs the `assignment-rules` stage that Plan 65 left empty and changes the owner through a system-mode resave of the same record. `internal/platform` reads the header and serves `candidate/assignmentRules`; `internal/bulk` validates and applies `assignmentRuleId`; the web app gets Setup → Assignment rules and the Lead form checkbox; the dry run reports what runs.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client (`compat/clients/node`), the Python probe (`compat/clients/python`). No new dependency.

**Spec:** none. Plan 76 is a Short plan (roadmap §1, "Design depth"), planned from Task 1's reading of public documentation. ·
**Record:** `docs/compat/plan-76-lead-assignment-rules.md` (Task 1) ·
**Brief:** [plan-76-lead-assignment-rules.md](../../paths/plan-76-lead-assignment-rules.md) ·
**Issue:** [#124](https://github.com/occupysaas/salescompel/issues/124) · **Builds on:** Plan 65 ([record](../../compat/plan-65-order-of-execution.md)), Plan 66's activation pattern ([record](../../compat/plan-66-flow-storage-activation.md)).

## Sources (Task 1, read 2026-12-17; no authorized org, so nothing is `observed` here)

| Ref | Source (developer.salesforce.com and Salesforce Help) | Used for |
|---|---|---|
| S1 | Metadata API Developer Guide (API 68.0), `AssignmentRules` | Container `<Object>.assignmentRules` in `assignmentRules/`; `AssignmentRule` (`fullName`, `active`, `ruleEntry`); `RuleEntry` (`assignedTo`, `assignedToType` User or Queue, `booleanFilter`, `criteriaItems`, `formula`, not both, `template`, `notifyCcRecipients`); Case-only fields. |
| S2 | REST API Developer Guide, "Assignment Rule Header" | `Sforce-Auto-Assign` on create and update of Account, Case, Lead: `TRUE`, `FALSE` (any case) or an `AssignmentRule` ID; absent means `TRUE`; applies to indirect writes too. |
| S3 | Help, "Guidelines for Assignment Rules" and "Set Up Assignment Rules" | One active rule per object; entries in order, first match wins; criteria (up to 25 items) or a formula; assignee a user (active, with Read on Lead) or a queue; "Do Not Reassign Owner"; a notification only with a template. |
| S4 | Object Reference, `AssignmentRule` | Read-only (describe, query, retrieve); `Active`, `Name`, `SobjectType` (Case, Lead). Clients query it for the header's ID; Bulk accepts it on create and upsert. |
| S5 | Apex Developer Guide, "Triggers and Order of Execution" (Plan 65's S1) | Assignment rules are step 8, after the after triggers. |
| O1 | [Plan 32 record](../../compat/plan-32-bulk-api.md), reference org | An invalid `assignmentRuleId` on a Bulk job is `400 INVALIDJOB "InvalidJob : Invalid assignment rule id: ..."` (observed then; G32-03). |

Still open from Task 1, and closed in Task 1 step 2 below: the Layout metadata fields of the checkbox (expected `showRunAssignmentRulesCheckbox` and `runAssignmentRulesDefault`), whether `RuleEntry` has a field for "Do Not Reassign Owner" (S1's field list has none), and the `01Q` key prefix (Plan 32's fixtures use it).

## Decisions made while planning

Each is recorded in Task 1 as a D76 row with its mark. `documented` names its source; `assumed` gives the reason.

- **D76-01 Lead only.** Only `Lead.assignmentRules` is parsed and can run. Every other object's file (Case) stays stored exactly as today. documented (brief, roadmap item 14).
- **D76-02 Storage.** The file's bytes stay in `sc_setup.metadata_components`; the parsed rules go to the new tables. Retrieve returns the stored bytes with each rule's `<active>` set to its real state, so a retrieve never shows a rule active that does not run. Bytes are unchanged when the states agree. assumed (Plan 66's "never active without running").
- **D76-03 The file is the whole set.** Deploying `Lead.assignmentRules` replaces Lead's rules: a rule missing from the file is removed, a rule whose name matches (any case) keeps its ID, so header and Bulk IDs survive a redeploy. assumed (S1 is silent).
- **D76-04 One active rule per object**, enforced by a partial unique index. A file that declares two active rules fails as a component ("Only one assignment rule can be active for Lead."). Activating one in Setup deactivates the other. documented (S3); message assumed.
- **D76-05 Never active without running.** A declared-active rule becomes active only when the support check passes. Otherwise it is stored inactive, and the deploy adds a `Warning` naming each reason (Plan 66 pattern). Reasons: `queue-unsupported`, `user-not-found`, `user-inactive`, `user-cannot-read`, `criteria-unsupported`, `formula-invalid`, `boolean-filter-invalid`. assumed.
- **D76-06 First matching entry wins**; evaluation stops there. documented (S3).
- **D76-07 No matching entry keeps the owner.** The record keeps its owner on an API or app create and update. assumed: S3 covers only Web-to-Lead and import defaults, which SalesCompel lacks.
- **D76-08 The owner change is a resave.** After the after triggers (stage `assignment-rules`), a matching entry with a different owner resaves the Lead in system mode with only `OwnerId`, using `maskAssignmentResave`. That mask runs before and after update triggers and hooks, `validate` without custom rules, `save` and `sharing`. Manual shares go on a reassignment, as in an owner transfer. The resave never runs `assignment-rules` again and counts against no limit (D65-03).
  - **Principal and stamps.** Only the resave's transfer check (`checkUpdate` in `initializeWrite`) runs with the caller's principal plus Modify All Data, as `Automation.caller(ModeSystem)` builds it (`systemPrincipal`), so record access can't refuse it. Its stages then run as the caller, so neither field checks nor the automation of its trigger stages get Modify All Data (Task 5 review); `OwnerId` is not under field-level security. `checkOwner` still applies. `LastModifiedById` stays the running user.
  - **Not a re-entry.** The resave does not count as an after-save entry: `EnteredAfterSave` stays 1. Otherwise Plans 68–69 would take the outer save's own after-save flows for a recursion.
  - **The outer save sees the new owner.** Its later stages (workflow, processes, after-save flows, roll-ups, sharing) read `OwnerId` from its own `data`/`extra`, which the stage updates after the resave.
  - **Marks.** The step is documented (S5); that update triggers fire again, that custom rules are skipped as on a workflow resave, and the stamps are assumed.
- **D76-09 The header.** It is read once per request on every REST-family write: sObject create, update and upsert, Composite, Collections, Tree, Graph and Batch. Absent or `TRUE` runs the active rule. `FALSE` runs none. Any other value is an `AssignmentRule` ID, active or not, applied on create and update. An ID that names no Lead rule of the tenant fails each Lead write with 400 `INVALID_CROSS_REFERENCE_KEY`, "Invalid assignment rule ID". Non-Lead objects ignore the header. The values and the default are documented (S2). The ID on update, the inactive-rule case and the error are assumed.
- **D76-10 Bulk API 2.0.** `assignmentRuleId` is validated at job creation (O1's error, also for a non-Lead job) and kept in the job's `options`. It applies to the rows of Lead `insert` and `upsert` jobs. No ID means no assignment. Mark: create and upsert are documented (S4); the rest is assumed.
- **D76-11 No assignment** in data load (`p.Load`), lead conversion, the other system writes or a master save. assumed (load replays the source org's owners; the masks of D65-12 exclude the stage).
- **D76-12 The app.** The Lead create and edit forms show the checkbox when an active Lead rule exists and the user's Lead layout does not hide it. It starts at the layout's default, or unchecked when the layout has none. The app sends `Sforce-Auto-Assign: FALSE` on every write, and `TRUE` from a form whose box is checked. The layout fields are documented once Task 1 confirms them; the fallback is assumed.
- **D76-13 Assignees.** `assignedTo` is a username (S1's sample) or a `005` ID, resolved without regard to case at activation and at evaluation. An assignee who is no longer an active Lead reader at evaluation fails the write with `INVALID_CROSS_REFERENCE_KEY` on `OwnerId` (`checkOwner`). assumed (fail closed).
- **D76-14 Criteria behave like list-view filters**, through the roll-up filter builder (`internal/records/rollup_filter.go`, pinned to list views by `TestRollupFilterMatchesListView`). Formula entries run in the formula engine's validation context (`ISNEW`, `ISCHANGED`, `PRIORVALUE`). Criteria and formulas are documented (S3); the value semantics are assumed.
- **D76-15 Emails** (`template`, `notifyCcRecipients`) are stored and never sent; they give a `Warning` on deploy and a note in Setup and the dry run (Director: gap until Plan 79).
- **D76-16 Upgrades never activate.** Migration 0034 parses each tenant's stored Lead file into the tables with every rule inactive and its declared state kept. assumed (Plan 66 precedent: only activation activates).
- **D76-17 Permissions (a deviation, with its reason).** S3 maps viewing rules to "View Setup and Configuration" and changing them to "Customize Application"; SalesCompel has neither permission. Two existing precedents settle the mapping:
  - **Setup's endpoints** (list, detail, activate, deactivate) need Modify All Data, as `candidate/flows` (`http_flows.go:124-127`) and `candidate/validationRules` (`http_validation_rules.go:66-69`) do. Their detail shows assignees and formulas, which is setup data, and activation changes behaviour. View All Data alone gets 403.
  - **SOQL, describe and REST reads of the `AssignmentRule` object** follow the setup-object rule (`policy/permissions.go:135-145`: Modify All Data, View All Data or Manage Users; `INVALID_TYPE` otherwise). The object holds only name, state and object, and clients need it for the header's ID (S4).
  - **Why this is a deviation.** Salesforce gates both on View Setup; SalesCompel's view is wider for SOQL (Manage Users) and narrower for Setup (View All Data is refused). Recorded as such.
  - **Checkbox endpoint.** It needs Lead create or edit.
  - **Mark.** assumed.
- **D76-18 `AssignmentRule` sObject.** A read-only setup object over `sc_setup.assignment_rules`: `Id`, `Name`, `Active`, `SobjectType`. documented (S4); prefix per Task 1.
- **D76-19 Indirect writes.** An `Automation.Save` (Plan 65) inherits the request's choice. documented (S2, "indirect"). G65-11's recursion skip stays with Plans 68–69 for the other stages.

## Decisions for the Director

1. **A rule editor in the app.** The brief asks for deploy, retrieve and activation; Setup here lists, shows, activates and deactivates, but cannot create or edit entries. Salesforce builds rules in its UI (S4). Recommendation: a later item, not this plan.
2. **Guarding assignees.** S3 says a user's Read on Lead can't be revoked while a rule assigns to them. Enforcing that changes user and permission-set writes (`internal/policy`, setup writes, safety-critical), beyond the brief. This plan fails the Lead write instead (D76-13, G76-12). Recommendation: keep it a gap.
3. **The dry-run fixture's expectation.** `compat/fixtures/plan-44/types/AssignmentRules/expected.json` expects a `Blocker` for a Lead rule without entries. Once such a rule runs (Task 10), the honest outcome is the applied `Info` item. Changing the expectation is a changed assertion and needs the Director's word. Recommendation: change it, and keep a `Blocker` covered by the queue test.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only; no org is authorized, so no claim is `observed` except O1.
- **Never active without running** (D76-05). `assignment_rules.active` is written only by `assignment.SetActive`, called from deploy (after the check) and the Setup endpoints; never by the migration.
- Every record write, the owner resave included, goes through the `internal/records` pipeline. Rule tables are metadata, written only in `metadata.OwnerTx` (deploy worker, Setup endpoints), each write bumping `sc_setup.revisions`.
- Same access on every path: the header on every REST-family write, `assignmentRuleId` in Bulk; `AssignmentRule` read-only on REST, Composite, Collections, Bulk and SOQL.
- No source file over 500 lines (`sh scripts/check-file-size.sh`). `internal/platform/http.go` is 490 lines and gets five: one context line (Task 6) and one four-line route block like `http.go:332-335` (Task 8), ending at 495. Allowlisted files may not grow: new Node OpenAPI tests go in new files (`test/candidate-openapi.test.ts` is at its limit). New code goes into the new files named per task.
- No test compares elapsed time to a limit (AGENTS.md, "Timing in tests"). No `t.Skip` except for an unset database URL. No new top-level test name that exists in another package: `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` prints nothing.
- UI text through `locales/messages/{en_US,de,fr,iw,pt_BR}.json`; web work follows `docs/ui-ux.md`.
- The migration takes the next free number now (0034 on `upstream/main` `093e7270`) and is renumbered at merge if `main` moved (`CONTRIBUTING.md`, "Migration numbers").
- Database tests run with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on this plan's throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- Checks before every commit (`CLAUDE.local.md`, "Checks"): `gofmt -l .` prints nothing, `go vet ./...`, the task's focused tests (`go test -p 2 ./internal/<pkg> -run <Pattern> -count=1`), `sh scripts/check-file-size.sh`; for `web/`: `npm test` and `npm run build`; for `compat/clients/node/`: `npm run typecheck`, `npm run format:check` and the focused test (`node --import tsx --test test/<file>.test.ts`). After each commit `scripts/check-dco.sh upstream/main HEAD`; after Task 2 also `scripts/check-migrations.sh upstream/main HEAD`. Before the push `npm --prefix compat/clients/node run check` (AGENTS.md). No acceptance script and no Playwright locally.
- Tasks touching `internal/migration`, `internal/metadata`, `internal/records`, `internal/policy`, `internal/soql` or the HTTP, session and privilege files of `internal/platform` get a `risk-reviewer` pass with no must-fix on the saved staged diff before the commit.
- Every commit `git commit -s`, with the session's attribution lines.

## Review Focus

1. **A rule that can't run never shows active.** Deploy an active rule with a Queue entry: deploy succeeds with a `Warning` naming `queue-unsupported` and entry 2; the table, `SELECT Active FROM AssignmentRule`, Setup and a retrieve (`<active>false</active>`) all say inactive. Task 4: `TestDeployAssignmentQueueStaysInactive`; Task 8: `TestCandidateAssignmentRuleActivateRefused`.
2. **REST versus the app.** A REST create without the header assigns; the app's create with the box unchecked, and its Sales Path `PATCH`, do not. Task 6: `TestRESTCreateLeadAssigns`; Task 9: the `api()` header test.
3. **The resave's rights.** A creator without transfer rights still gets the lead assigned; an inactive assignee fails the write and stores nothing. Task 5: `TestAssignmentResaveSkipsAccess`, `TestAssignmentInactiveAssigneeFails`.
4. **Tenant isolation.** T2's active rule never runs for T1, and T2's rule ID in T1's header is invalid. Task 5: `TestAssignmentTenantIsolation`; Task 6: `TestRESTInvalidAssignmentRuleID`.
5. **Bulk across chunks.** 401 Lead rows with `assignmentRuleId` are all assigned; an invalid ID is O1's error. Task 7: `TestBulkAssignmentRuleID`.
6. **Upgrade.** A stored Lead file is parsed inactive, a Case file is untouched, and the `AssignmentRule` catalog rows equal a new tenant's. Task 2: `TestAssignmentRulesMigration`; Task 4: `TestAssignmentRulesUpgradeEqualsFresh`.

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-76-lead-assignment-rules.md`
- Create: `openspec/changes/plan-76-lead-assignment-rules/{proposal.md,tasks.md,specs/assignment-rules/spec.md}` (the layout of `openspec/changes/plan-66-flow-storage-activation/`)

- [ ] **Step 1: Release notes.** In a browser (page text only, `CLEAN_ROOM.md`), read the release notes since Plan 62 for "assignment rule" (Sales Cloud, Platform, API). Record each relevant item, or "none found", with the release.
- [ ] **Step 2: Close the open reads.** (a) Metadata API `Layout` type: the checkbox fields. If the names differ from `showRunAssignmentRulesCheckbox` / `runAssignmentRulesDefault`, Task 8 uses the documented names. (b) `RuleEntry`: is there a field for "Do Not Reassign Owner"? If none, G76-05 stands; if one exists, add it to Task 3's `Entry`, Task 2's table and Task 5's update rule as a `documented` change. (c) The `AssignmentRule` key prefix. (d) Re-read S2 for update and for an invalid value. (e) Bulk API 2.0 "Create a Job", `assignmentRuleId`. Update the D76 marks where a read settles one.
- [ ] **Step 3: The record:** sources S1–S5 and O1 with access dates; D76-01…19 from "Decisions made while planning"; the gaps below; "Decisions for the Director"; a "Tests" section that later tasks fill.

| ID | Gap |
|---|---|
| G76-01 | Queue assignees (Director): a rule with a Queue entry can't activate; a rule named by ID whose matching entry is a queue fails the write. |
| G76-02 | No notification email (`template`) until Plan 79; `notifyCcRecipients` unused (no Web-to-Lead). |
| G76-03 | SOAP `AssignmentRuleHeader`: the partner endpoint serves only `undelete`, `emptyRecycleBin`, `getDeleted` and `getUpdated` (`internal/platform/http_soap_partner.go`); no SOAP create or update exists (roadmap item 7). |
| G76-04 | Case rules and escalation (roadmap item 14); the header on Account (territory rules) is ignored. |
| G76-05 | "Do Not Reassign Owner" is not supported (no metadata field found); a matching entry reassigns on update. |
| G76-06 | The single-rule member type `AssignmentRule <Object>.<rule>` is not deployed or retrieved; only the container is. |
| G76-07 | `Sforce-Auto-Assign` in a Composite subrequest's `httpHeaders` stays unsupported, as every subrequest header is today. |
| G76-08 | Criteria the list-view filter forms don't cover (other objects' fields, `$User`, relative dates, multi-select picklists, `valueField`) refuse activation. |
| G76-09 | No Web-to-Lead, Data Import Wizard or default lead owner. |
| G76-10 | No rule editor in the app (Decisions for the Director, 1). |
| G76-11 | Nothing observed: no authorized org. |
| G76-12 | An assignee can be deactivated or lose Lead read while assigned; the write fails instead (Decisions for the Director, 2). |
| G76-13 | Layout checkbox flags exist only for layouts deployed after this plan; others use D76-12's fallback. |

- [ ] **Step 4:** The OpenSpec change: one requirement each for storage and activation, evaluation, the header and Bulk, the app, and the dry run, with scenarios taken from the Review Focus. Run `openspec validate plan-76-lead-assignment-rules --strict` if the CLI is installed; otherwise say so in the commit.
- [ ] **Step 5:** Commit `docs(plan-76): record and OpenSpec change`; then `scripts/check-dco.sh upstream/main HEAD`.

### Task 2: Tables, the `AssignmentRule` object and the migration

**Files:**
- Create: `internal/migration/migrations/0034_assignment_rules.sql`, `internal/migration/assignment_rules_test.go`, `internal/metadata/seed_assignment_rules.go` (`assignmentRuleObject()`), `internal/migration/testdata/assignment_rules/{Lead.assignmentRules,Case.assignmentRules}`
- Modify: `internal/migration/migrate.go` (manifest `{34, "assignment rules"}`, as 33), `internal/metadata/seed_setup.go` (append `assignmentRuleObject()` next to `leadStatusObject()`), `internal/platform/runtime_privileges.go` (both tables join `setupTables` at `:34`, so `runtimeTablesSafe` requires RLS, force and the closed policy, and the SELECT-only branch for `salescompel_records` at `:78`, beside `layouts` and `lead_statuses`; without that branch `setupTables` expects SELECT, INSERT, UPDATE and DELETE at `:87-90`), `compat/schemafixture/main.go` (`tenant-counts` counts both tables), `internal/metadata/seed_setup_test.go` (`TestSetupObjectsMatchSpec`: `"AssignmentRule": {"01Q", false, false, false}`), `internal/load/plan.go:39` (`skipObjects` gets `AssignmentRule`: rules move as metadata, so an `AssignmentRule.csv` is never a Records step), `internal/extract/objects.go:35` (`skipNames`), `internal/reconcile/reverse.go:126` (`neverExported`), as Plan 66 did for the flow views

**Schema:**
- `sc_setup.assignment_rules(tenant_id text REFERENCES public.tenants(id) ON DELETE CASCADE, id varchar(18) CHECK (length(id)=18 AND left(id,3)='01Q'), sobject_type text NOT NULL, name varchar(120) NOT NULL, position int NOT NULL, active boolean NOT NULL DEFAULT false, declared_active boolean NOT NULL DEFAULT false, modified_by text, modified_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tenant_id, id))`; unique index `(tenant_id, lower(sobject_type), lower(name))`; partial unique index `(tenant_id, lower(sobject_type)) WHERE active`.
- `sc_setup.assignment_rule_entries(tenant_id, rule_id varchar(18), sort_order int CHECK (sort_order > 0), assigned_to text, assigned_to_type text NOT NULL CHECK (assigned_to_type IN ('User','Queue')), boolean_filter text, criteria jsonb NOT NULL DEFAULT '[]', formula text, template text, notify_cc_recipients text, PRIMARY KEY (tenant_id, rule_id, sort_order), FOREIGN KEY (tenant_id, rule_id) REFERENCES sc_setup.assignment_rules ON DELETE CASCADE)`. `criteria` is `[{"field","operation","value","valueField"}]` in file order.
- Both: owner `salescompel_owner`, RLS enabled and forced, one `tenant_isolation` policy with the exact expression of `runtime_privileges.go:20`, `GRANT SELECT TO salescompel_records`.
- `AssignmentRule` (`Table: "assignment_rules"`, `Prefix: "01Q"`, not createable, updateable or deletable): `Id`, `Name` (`name`), `Active` (`active`, Checkbox), `SobjectType` (`sobject_type`, Text). Per tenant the migration inserts the same `sc_catalog.objects` and `sc_catalog.fields` rows a new tenant gets, as 0015 does for `LeadStatus`.
- Stored files: per tenant, the `metadata_components` row of type `AssignmentRules` named `Lead` (any case) is parsed with `XMLTABLE` on `local-name()` (with or without the namespace), as 0033 parses flows. Each rule becomes a row with `active=false`, `declared_active` from `<active>`, `position` in file order; each `ruleEntry` an entry in file order, `assignedToType` absent meaning `User`. A file that does not parse leaves no rows (inside `BEGIN … EXCEPTION WHEN others`). The file stays where it is. IDs come from `sc_setup.assignment_seed_id('01Q')`, a copy of 0033's helper, dropped at the end.

- [ ] **Step 1: Failing tests** (pattern: `flow_storage_test.go`, `up(ctx, p, manifest()[:33])`, seed, `Up`):
  - `TestAssignmentRulesMigration`: tenant T1 has a stored `Lead` file. `R1` is declared active, with two entries: criteria `Lead.LeadSource equals Web,Phone`, `Lead.Country equals US`, `booleanFilter` `1 AND 2`, a template; and a catch-all to a username. `R2` is inactive, with a formula entry and a Queue entry. T1 also has a stored `Case` file. T2 has `Lead` bytes that are not XML. After `Up`: T1 has `R1` and `R2` at positions 0 and 1, both `active=false`, `declared_active` true and false; the entries are in order with the expected `criteria` JSON, filter, formula, template and types. The `Case` and `Lead` rows of `metadata_components` are byte-identical. T2 has no rule rows.
  - `TestAssignmentRulesIsolation`: as `salescompel_records` with tenant T1, a select on each table sees only T1's rows; an insert fails with SQLSTATE 42501.
  - `TestAssignmentRuleObjectUpgrade`: the `AssignmentRule` object and field rows of an upgraded tenant equal those of a tenant seeded after `Up`, ignoring nothing but tenant ids (as `TestLeadsUpgrade` checks `LeadStatus`).
  - `TestAssignmentRulesOneActive`: a second `active=true` row for Lead fails with 23505.
  - `TestLoadPlanSkipsAssignmentRule` (`internal/load`), `TestExtractSkipsAssignmentRule` (`internal/extract`), and `TestReconcileSkipsAssignmentRule` (`internal/reconcile`): the object is never a Records step, never extracted and never compared.
- [ ] **Step 2:** `go test -p 2 ./internal/migration -run 'AssignmentRule' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement the migration, the object and the privilege and fixture entries.
- [ ] **Step 4:** Step 2 passes, and so do `go test -p 2 ./internal/platform -run 'RuntimeTables|Privilege' -count=1` `go test -p 2 ./internal/metadata -run 'Seed|Setup' -count=1` (with `TestSetupObjectsMatchSpec`), and the three skip tests in `./internal/load`, `./internal/extract` and `./internal/reconcile`.
- [ ] **Step 5:** Checks; `risk-reviewer` on the staged diff (migration, metadata, platform privileges); commit `migration: assignment rule tables and the AssignmentRule object`; then `scripts/check-migrations.sh upstream/main HEAD`.

### Task 3: `internal/assignment` — parse, boolean filters, storage

**Files:**
- Create: `internal/assignment/{parse.go,filter.go,store.go,active.go,rewrite.go}`, tests `parse_test.go`, `filter_test.go`, `rewrite_test.go`, `store_test.go` (database), `testdata/Lead.assignmentRules`

**Interfaces** (the package imports `metadata`, `formula` (for `Querier`), `recordid` and pgx only; never `records` or `rollup`: `records` imports this package and `rollup` imports `records`, so either would be a cycle):
- `type Criterion struct{ Field, Operation, Value, ValueField string }`
- `type Entry struct{ Order int; AssignedTo, AssignedToType, BooleanFilter, Formula, Template, NotifyCcRecipients string; Criteria []Criterion }`
- `type Rule struct{ ID, Object, Name string; Position int; Active, DeclaredActive bool; Entries []Entry }`
- `func Parse(object string, xml []byte) ([]Rule, error)`: namespace optional; refuses a rule without `fullName`, duplicate names (any case), an entry with both `formula` and `criteriaItems` (S1), and two declared-active rules (`ErrTwoActive`, D76-04). Unknown elements are ignored; the bytes are kept elsewhere.
- `type Expr` with `func ParseBooleanFilter(s string, n int) (Expr, error)` (numbers 1…n, `AND`, `OR`, `NOT`, parentheses, any case; empty means all items joined by AND) and `func (e Expr) Eval(v []bool) bool`.
- `store.go` (all take `pgx.Tx`; the tenant from the tx's scope): `Replace(ctx, tx, object string, rules []Rule, by string) ([]Rule, error)` (D76-03: same name keeps its ID, every rule written inactive), `List(ctx, q, object)`, `Get(ctx, q, id) (Rule, bool, error)`, `SetActive(ctx, tx, id string, on bool) error` (deactivates the object's other rule first), `DeleteObject(ctx, tx, object) error`. Each write bumps `sc_setup.revisions`.
- `active.go`: `Active(ctx, q formula.Querier, snap *metadata.Snapshot, object string) (*Rule, error)`, with the signature and rule of `validation.Active` (`internal/validation/cache.go`): rows are read through the caller's transaction every time, and only the parsed boolean filters are cached per tenant, object and `snap.Revision`.
- `rewrite.go`: `func RewriteActive(xml []byte, active map[string]bool) []byte`: sets each `<assignmentRule>`'s `<active>` text to the state of its `fullName` (any case), inserting `<active>true</active>` after `<fullName>` when the element is absent and the rule is active; returns the input slice unchanged when every state matches.

- [ ] **Step 1: Failing tests:**
  - `TestParseAssignmentRules`: the testdata file gives the expected `[]Rule` (positions, entries in order, criteria, filter, formula, template, `assignedToType` defaulted to `User`); the same file without the namespace parses equal.
  - `TestParseAssignmentRefusals`: formula with criteria, two active, duplicate names in other case, missing `fullName`; each returns an error naming the rule.
  - `TestBooleanFilter`: `1 AND (2 OR 3)` over all eight inputs; `""` with n=3 is AND; `NOT 1`; `1 OR 4` with n=3, `1 AND`, `(1` are errors.
  - `TestRewriteActive`: same states give `bytes.Equal` output; true→false flips only that rule's element; an absent element is inserted when active; comments and whitespace elsewhere are kept.
  - Database: `TestAssignmentReplaceKeepsIDs` (redeploy `r1` as `R1` keeps its ID; a dropped rule and its entries are gone), `TestAssignmentSetActiveSwitches`, `TestAssignmentActiveFollowsRevision` (a `SetActive` in another transaction is seen after its revision), `TestAssignmentStoreIsolation`.
- [ ] **Step 2:** `go test -p 2 ./internal/assignment -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement; parse with `encoding/xml` token streaming on local names (as `internal/flow/parse.go`).
- [ ] **Step 4:** Step 2 passes. Checks. Commit `assignment: parse, boolean filters and storage`.

### Task 4: Metadata API — check, deploy, destructive, retrieve, describe

**Files:**
- Create: `internal/metadeploy/assignment_rules.go` (applier), `internal/metadeploy/assignment_check.go`, `internal/metadeploy/assignment_retrieve.go`, tests `assignment_deploy_test.go`, `assignment_retrieve_test.go`; `internal/migration/assignment_rules_upgrade_test.go`
- Modify: `engine.go` (`RegisterApplier("AssignmentRules", …)` in `init`), `validate.go:128` (no `op.xml` remainder for `AssignmentRules`, as for `Flow`), `destructive.go` (case before the fallback), `generate.go` (an `AssignmentRules` branch before the `metadata_components` read at `:35`), `describe.go` (`baseTypes`: `"AssignmentRules": {"assignmentRules", "assignmentRules"}`)

**Interfaces:**
- `type AssignmentReason struct{ Rule string; Entry int; Code, Message string }`; `type AssignmentReport struct{ Runs bool; Reasons, Warnings []AssignmentReason }` (slices never nil).
- `func CheckAssignmentRule(ctx context.Context, q policy.Querier, snap *metadata.Snapshot, r assignment.Rule, users bool) AssignmentReport`. `q` is used only when `users` is true and may be nil otherwise (the dry run has no transaction: `dryrun/metadata.go:94` passes file bytes). Per entry: `queue-unsupported`; with `users`, `user-not-found`, `user-inactive`, `user-cannot-read`. The user check is `SELECT id, is_active FROM sc_setup.users WHERE tenant_id=$1 AND (id=$2 OR username_canonical=lower($2))`, then `policy.LoadPermissions(ctx, q, snap.Tenant, id)` and `.Object("Lead").Read`. That is the rule of `records.checkOwner` (`owner.go:66`), which is unexported, so it is written out here; `TestCheckAssignmentMatchesCheckOwner` pins the two to the same answers for an active reader, an inactive user and a user without Lead read. `criteria-unsupported` with `rollup.CheckFilters`' message (fields as `rollup.FieldRef("Lead", …)`); `formula-invalid` with the first `formula.Compile` problem (`Type: TBool`, `Context: ContextValidation`, object `Lead`); `boolean-filter-invalid`. Warnings: `email-not-sent` (template), `cc-not-used`. `users=false` is for the dry run (Task 10).

**Behaviour:** validate decides; apply only writes, inside `metadata.OwnerTx`.
- Object other than Lead: today's `stored` path, unchanged.
- Lead: a `Parse` error is `failure(c, …)`. Otherwise the check runs for the declared-active rule. If it passes, the deploy activates that rule and leaves every other Lead rule inactive. If it fails, every rule is stored inactive, with the `Info` message and a `Warning`: "Assignment rule R was stored inactive: entry 2 assigns to a queue (queue-unsupported); …". A file with no declared-active rule leaves Lead with none active. Warnings are added after the activation outcome. Apply runs `storeBytes`, then `assignment.Replace`, then `SetActive`.
- Destructive `AssignmentRules Lead`: refused as a component failure while a rule is active ("Cannot delete the active assignment rule R."; assumed); otherwise the bytes and rows go.
- Retrieve `AssignmentRules Lead`: the stored bytes through `assignment.RewriteActive` with the table's states.

- [ ] **Step 1: Failing tests** (pattern: the ValidationRule and Flow deploy tests; a test user with Lead read, a second inactive one):
  - `TestDeployAssignmentRulesActivates`: an active rule with a criteria entry and a catch-all, both to the test user's username: success, no `Warning`, rule active, entries stored.
  - `TestDeployAssignmentQueueStaysInactive` (Review Focus 1): `Warning` with `queue-unsupported` and the entry number; `success` true; a check-only deploy shows the same `Warning`; nothing active.
  - `TestDeployAssignmentUserReasons`: an unknown username, the inactive user and a user without Lead read each give their code.
  - `TestDeployAssignmentCriteriaReasons`: a multi-select criterion, a `valueField` criterion, `Owner.Name`, a formula on an unknown field and `1 OR 5` each give their code.
  - `TestDeployAssignmentTemplateWarns`: active and a `Warning` `email-not-sent`.
  - `TestDeployAssignmentTwoActiveFails`: component failure; nothing stored.
  - `TestDeployAssignmentReplaces`: a second deploy without `R2` removes it; `R1` keeps its ID; declaring `R1` inactive deactivates it.
  - `TestDeployCaseAssignmentRulesStored`: the `Case` file stays `Info` stored, no rows.
  - `TestDestructiveAssignmentRules`: refused while active; removed when inactive.
  - `TestRetrieveAssignmentRulesBytes`: bytes equal the deployed file when the states agree; after `SetActive` turns the rule off, only its `<active>` text differs; after a refused activation the retrieve says `false`.
  - `TestDescribeListsAssignmentRules`; `TestDiscoveryRecordsRole` still passes.
  - `TestCheckAssignmentMatchesCheckOwner` (above); `TestCheckAssignmentWithoutUsers`: `users=false` with a nil querier gives only the structural reasons.
- [ ] **Step 2:** `go test -p 2 ./internal/metadeploy -run 'Assignment' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Add `TestAssignmentRulesUpgradeEqualsFresh`. A tenant upgraded from a stored Lead file with every rule declared inactive must equal a tenant that deploys the same file fresh: same rules, positions and entries, ignoring IDs and timestamps. With a declared-active rule, the upgraded tenant has it inactive with `declared_active` true, while the fresh deploy activates it (D76-16). Run `./internal/metadeploy` and `./internal/migration` focused. Expected: PASS.
- [ ] **Step 5:** Checks; `risk-reviewer` (the migration test); commit `metadeploy: deploy, check and retrieve Lead assignment rules`.

### Task 5: The `assignment-rules` stage

**Files:**
- Create: `internal/records/assignment.go` (choice, stage, resave), `internal/records/assignment_eval.go` (criteria SQL, formula evaluation), tests `assignment_test.go`, `assignment_eval_test.go`
- Modify: `internal/records/pipeline.go` (`case StageAssignmentRules:` runs `s.assign`, then `s.runSlots`; `maskAssignmentResave` next to the other masks; a `saveState` field `resave bool` that skips `unit(s.ctx).entered(s.id)` at `:207-208`)

**Interfaces:**
- `type AutoAssignMode int` with `AutoAssignNone` (zero), `AutoAssignActive`, `AutoAssignRule`; `type AutoAssign struct{ Mode AutoAssignMode; RuleID string }`; `func WithAutoAssign(ctx context.Context, a AutoAssign) context.Context`; unexported `autoAssign(ctx) AutoAssign`. Nothing set means `AutoAssignNone`: only callers that choose to run rules set it (Tasks 6, 7 and 9).
- `maskAssignmentResave = stagesMask(StageBeforeTriggers, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageAfterTriggers, StageSharing)`, rules off.
- `errInvalidAssignmentRule`: 400 `INVALID_CROSS_REFERENCE_KEY`, "Invalid assignment rule ID".

**Behaviour** of `s.assign`: it runs when the op is create or update, the object is Lead, `s.mask[StageSave]` (never in a master save), `!s.p.Load` and the choice is not None.
- `AutoAssignActive` loads `assignment.Active`; `AutoAssignRule` loads `assignment.Get` after `recordid.Normalize("01Q", …)`, and a bad or foreign ID or a non-Lead rule is `errInvalidAssignmentRule`.
- Criteria entries are decided in one query over the saved row: `SELECT <p1>, <p2>, … FROM <table(p,"Lead")> WHERE tenant_id=$1 AND id=$2`. Each `pN` is built from `rollupPredicate` per item and combined by the entry's boolean filter. Formula entries go through `formula.EvalAll` with `WriteRow{New: current, Old: s.before or s.slotOld, IsNew: create}`.
- The first true entry wins. A Queue entry fails the write (G76-01; reachable only through an ID-named inactive rule). Otherwise resolve the user (D76-13). If that user already owns the Lead, nothing happens. Else resave the record:
  - **The save.** `newSaveState(…, "update", "Lead", id, {"OwnerId": user}, maskAssignmentResave)` with `mode = ModeSystem` and `resave = true`.
  - **Its principal.** `initializeWrite` (the transfer check) runs with the caller's principal plus Modify All Data, built as `Automation.caller(ModeSystem)` does (`systemPrincipal`, factored out of `automation.go`); the stages then run with the caller's own principal, so trigger automation and field checks in the resave have only the caller's rights. `checkOwner` still runs on the new owner. The audit stamps keep the running user as `LastModifiedById` (D76-08).
  - **Transfer.** On update, `transfer` is set to `afterTransfer` (`sharing_write.go:141`) for the old and new owner.
  - **The outer save.** After the resave succeeds, `s.assign` sets the outer state's `s.data["OwnerId"]` to the new owner and deletes the `OwnerId` column from `s.extra`. The outer save's later stages and slot rows (`slotRow.New`, `slots.go:79-95`) then read the new owner.
  - **No re-entry.** `resave` keeps `EnteredAfterSave` at 1 (D76-08).

- [ ] **Step 1: Failing tests** (Lead fixtures from `lead_test.go`; users A and B with Lead read):
  - `TestAssignmentAssignsOnCreate`: entries [LeadSource equals Web → A; catch-all → B]; with `AutoAssignActive`, Web → A, Phone → B.
  - `TestAssignmentFirstMatchWins`, `TestAssignmentNoMatchKeepsOwner` (D76-07), `TestAssignmentNoneKeepsOwner` (no choice set).
  - `TestAssignmentNamedRule`: an inactive rule named by its 15- and 18-character ID runs; T2's rule ID, a malformed ID and `005…` give `INVALID_CROSS_REFERENCE_KEY`; nothing stored.
  - `TestAssignmentOnUpdate`: an update reassigns; a formula entry `ISCHANGED(Status)` fires only when `Status` changes.
  - `TestAssignmentCriteriaOperations`: table over equals with a comma list, notEqual, contains, startsWith, greaterThan on `NumberOfEmployees`, picklist equals, checkbox, blank value, `1 OR (2 AND 3)`.
  - `TestAssignmentStageOrder`: a recording slot on `after-triggers` sees the old owner; slots on `workflow-rules` and `after-save-flows` of the outer save see the new one through `New("OwnerId")`; `stageObserved` records the resave's stages exactly as `maskAssignmentResave`, with no second `assignment-rules`; `EnteredAfterSave(id)` is 1 after the create.
  - `TestAssignmentResaveSkipsAccess` (Review Focus 3): a creator who may create Leads but not transfer them; the lead goes to A.
  - `TestAssignmentInactiveAssigneeFails` (Review Focus 3): A deactivated after activation; the create fails `INVALID_CROSS_REFERENCE_KEY` with `fields` `["OwnerId"]`; nothing stored.
  - `TestAssignmentReassignRemovesManualShares`.
  - `TestAssignmentSkipsLoadConvertAndMasterSave`: `p.Load` create, lead conversion and a master-save mask leave owners unchanged.
  - `TestAssignmentCountsNoLimits`: the unit's query and DML counters are unchanged, and `EnteredAfterSave` stays 1 on an update that reassigns.
  - `TestAssignmentResavePrincipal`: a creator whose permission set grants Lead create but not edit still gets the lead assigned, and `LastModifiedById` is the creator. If `metadata.Permissionable` (`seed.go:203`) puts `Lead.OwnerId` under field-level security (check `OwnerField()`, `seed_sharing.go:42`), the same test also removes the creator's edit on `OwnerId`.
  - `TestAssignmentTenantIsolation` (Review Focus 4).
  - `TestAutoAssignReachesAutomationSave`: a test slot's `Automation.Save` creating a Lead under `AutoAssignActive` assigns it (D76-19).
- [ ] **Step 2:** `go test -p 2 ./internal/records -run 'Assignment|AutoAssign' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes, and `go test -p 2 ./internal/records -count=1` passes unchanged.
- [ ] **Step 5:** Checks; `risk-reviewer`; commit `records: run the active Lead assignment rule after the after triggers`.

### Task 6: The header and the `AssignmentRule` object on the API

**Files:**
- Create: `internal/platform/http_auto_assign.go` (`autoAssignHeader(r *http.Request) records.AutoAssign`), tests `internal/platform/auto_assign_test.go`, `internal/platform/assignment_rule_object_test.go`
- Modify: `internal/platform/http.go` (one line after `p.Catalog = &catalog`: `ctx = records.WithAutoAssign(ctx, autoAssignHeader(r))`), `api/candidate-openapi.yaml` (below), `compat/clients/node/src/candidate-openapi-operations.ts` (`AssignmentRule` beside `LeadStatus` at `:396`), `compat/clients/node/test/candidate-openapi-inventory.ts` (`AssignmentRule` in the object list at `:359` and in the read-only list at `:383`, beside `LeadStatus`)
- OpenAPI: a `SforceAutoAssign` header parameter (`x-source: documented`, S2) referenced on sObject create, update and upsert, Composite, Collections, Tree, Graph and Batch; `sobjects/AssignmentRule/describe` and `sobjects/AssignmentRule/{recordId}`; schemas `AssignmentRuleAttributes`, `AssignmentRuleRead`, `AssignmentRuleProjection`; `AssignmentRule` in the object-name patterns at `:15438` and `:15984`.
- Size: `candidate-openapi-inventory.ts` is 491 lines and not allowlisted. The two additions bring it to about 492–496 after `prettier`. If `prettier --write` puts it over 500, a move-only commit comes first, `test: move the read-only sObject inventory to its own file`: the list starting at `:340` moves to `test/candidate-openapi-inventory-sobjects.ts` and is imported back unchanged, and the focused contract test passes before and after. Then this task's change.

- [ ] **Step 1: Failing tests:**
  - `TestAutoAssignHeaderParse`: absent and `true`/`TRUE` → Active; `False` → None; a 15-character `01Q` ID → Rule with the 18-character form; `x` → Rule (refused at the first Lead write).
  - `TestRESTCreateLeadAssigns` (Review Focus 2), `TestRESTCreateLeadHeaderFalse`, `TestRESTCreateLeadHeaderRuleID` (the ID from `SELECT Id FROM AssignmentRule WHERE Name = 'R2'`), `TestRESTPatchLeadReassigns`.
  - `TestRESTInvalidAssignmentRuleID` (Review Focus 4): T2's ID in T1's header gives 400 `INVALID_CROSS_REFERENCE_KEY`; an Account create with the same header succeeds.
  - `TestAutoAssignEveryRESTPath`: Composite (`allOrNone` both), Collections (both), Tree, Graph, Batch and upsert by external ID; absent assigns, `FALSE` does not.
  - `TestAssignmentRuleObjectReadOnly`: describe (queryable, not createable, updateable or deletable); `SELECT Id, Name, Active, SobjectType FROM AssignmentRule` for Modify All Data, View All Data and Manage Users; a standard user gets `INVALID_TYPE`; create, update and delete through REST, Composite and Collections fail even with Modify All Data; T2's rules never appear.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'AutoAssign|RESTCreateLead|RESTPatchLead|RESTInvalidAssignment|AssignmentRuleObject' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement. `wc -l internal/platform/http.go` is 491.
- [ ] **Step 4:** Step 2 passes; the Node OpenAPI contract, inventory and traffic tests pass (`node --import tsx --test` on the touched test files).
- [ ] **Step 5:** Checks; `risk-reviewer` (`http.go`, platform); commit `platform: Sforce-Auto-Assign and the AssignmentRule object`.

### Task 7: Bulk API 2.0 `assignmentRuleId`

**Files:**
- Create: test `internal/bulk/assignment_test.go`
- Modify: `internal/bulk/validate.go` (the check in `validateIngest`, with the existing `invalidJob`), `internal/bulk/job.go` (the G32-03 comment; the ID goes into `Options`), `internal/bulk/state.go` / `service.go` where `Options` is written and read, `internal/bulk/ingest.go` (`runChunk` sets `records.WithAutoAssign(ctx, AutoAssignRule)` for Lead `insert` and `upsert`; the file is 443 lines, so the few new lines go into a helper in a new `internal/bulk/assignment.go` if it would pass 480), `internal/platform/http_bulk_body.go` only if the ID must reach `Options` there

- [ ] **Step 1: Failing tests:**
  - `TestBulkAssignmentRuleID` (Review Focus 5): a Lead insert job of 401 rows with a valid ID assigns every row across the 200-row chunks; an upsert job assigns; an update job and a job without the ID keep the owners.
  - `TestBulkAssignmentRuleIDInvalid`: an unknown ID, T2's ID and an ID on an Account job each give 400 `INVALIDJOB` "InvalidJob : Invalid assignment rule id: <value>" (O1).
  - `TestBulkRefusesAssignmentRuleWrites`: Bulk insert, update and delete jobs on `AssignmentRule` are refused (the Bulk half of `TestAssignmentRuleObjectReadOnly`).
- [ ] **Step 2:** `go test -p 2 ./internal/bulk -run 'AssignmentRule' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes, and `go test -p 2 ./internal/bulk -count=1` passes unchanged.
- [ ] **Step 5:** Checks; commit `bulk: validate and apply assignmentRuleId`.

### Task 8: `candidate/assignmentRules` and the layout checkbox flags

**Files:**
- Create: `internal/platform/http_assignment_rules.go`, test `http_assignment_rules_test.go`; `compat/clients/node/src/candidate-openapi-assignment-rules.ts`, `compat/clients/node/test/candidate-openapi-inventory-plan76.ts`, `internal/metadeploy/layout_assignment_test.go`
- Modify: `internal/platform/http.go` (one four-line route block beside `candidate/flows`, as `:332-335`; the file ends at 495 lines), `internal/layout/body.go` (`AssignmentCheckbox *AssignmentCheckbox` with `json:"assignmentCheckbox,omitempty"`, `type AssignmentCheckbox struct{ Show, Default bool }`), `internal/metadeploy/layouts.go` (read the two elements named in Task 1), `api/candidate-openapi.yaml` (five operations, `x-source: candidate`; schemas `CandidateAssignmentRule`, `CandidateAssignmentRuleDetail`, `CandidateAssignmentReport`, `CandidateAssignmentCheckbox`), `compat/clients/node/src/candidate-openapi-shell.ts`, `web/src/api.ts` (an `assignmentReport` on `ApiError` from a 409, as `flowReport`)

**Routes** (reads in `s.withinTx` read-only; writes in `metadata.OwnerTx` with `BumpRevisionTx`):
- `GET candidate/assignmentRules`: `[{id, object, name, active, declaredActive, entries}]` for Lead. Modify All Data.
- `GET candidate/assignmentRules/{id}`: the rule, its entries (`order`, `assignedTo`, `assignedToName`, `assignedToType`, `criteria`, `booleanFilter`, `formula`, `template`) and `CheckAssignmentRule` with `users=true` computed at read time.
- `POST candidate/assignmentRules/{id}/activate`: 200 with the detail; 409 `ASSIGNMENT_RULE_NOT_SUPPORTED` with `{errorCode, message, report}` and nothing changed.
- `POST candidate/assignmentRules/{id}/deactivate`: 200.
- `GET candidate/assignmentRules/checkbox`: `{show, default}` for the user's Lead layout. Users without Lead create or edit get `show` false. `show` = an active Lead rule exists and the layout's `Show` is true or absent; `default` = the layout's `Default`, else false (D76-12).

- [ ] **Step 1: Failing tests:** `TestCandidateAssignmentRulesList`, `TestCandidateAssignmentRuleDetail`, `TestCandidateAssignmentRuleActivateRefused` (Review Focus 1), `TestCandidateAssignmentRuleActivateSwitches` (`R2` on turns `R1` off; `SELECT Active FROM AssignmentRule` agrees; the next REST create uses `R2`), `TestCandidateAssignmentRuleDeactivate`, `TestCandidateAssignmentRulesNeedModifyAll` (403 with View All Data only), unknown ID 404, `TestCandidateAssignmentCheckbox` (no active rule; active rule with a layout without flags; `Show` false; `Default` true), `TestLayoutAssignmentCheckboxFlags` (metadeploy: a Lead layout with both elements stores them in the body; its retrieve bytes are unchanged); the Node contract and traffic tests cover the five operations.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'CandidateAssignment' -count=1`, `go test -p 2 ./internal/metadeploy -run 'LayoutAssignment|Layout' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 and the Node tests pass; `go test -p 2 ./internal/layout -count=1` passes.
- [ ] **Step 5:** Checks; `risk-reviewer` (`http.go`); commit `platform: candidate/assignmentRules and the layout checkbox`.

### Task 9: Setup → Assignment rules and the Lead form checkbox

**Files:**
- Create: `web/src/setup/{AssignmentRules.vue,AssignmentRuleDetail.vue,assignment-rules-api.ts,assignment-rule-state.ts}`, `web/src/records/AssignCheckbox.vue`, tests `web/test/assignment-rules.test.ts`, `web/test/assign-checkbox.test.ts`
- Modify: `web/src/setup/SetupHome.vue` (entry), `web/src/app/routes.ts`, `web/src/router.ts`, `web/src/app/modal-layers.ts` (fallback `/setup/assignment-rules`), `web/src/api.ts` (an optional `headers` argument; every non-GET sends `Sforce-Auto-Assign: FALSE` unless given), `web/src/records/form-state.ts` (`assign` flag; `TRUE` when set), `web/src/records/RecordForm.vue` (the checkbox for Lead), `locales/messages/{en_US,de,fr,iw,pt_BR}.json`

**Behaviour** (`docs/ui-ux.md`):
- The list shows name, active, declared state and the number of entries.
- The detail opens in a full-page modal that closes only from its X, Escape or a footer action. It shows the entries in order: the criteria as text (field, operation, value, filter logic) or the formula, the assignee's name and type, and "Notification email stored, not sent" where a template is set. Reasons are grouped by entry.
- Activate is disabled when the report says it can't run, with the reasons as its description (`aria-describedby`). A 409 shows the report. Deactivate shows only for the active rule.
- The Lead create and edit forms show "Assign using active assignment rule" when `checkbox.show`, starting at `checkbox.default`. Other objects never show it.
- Lead save in `form-state.ts` (around `:122`) passes the header.

- [ ] **Step 1: Failing unit tests:** list and detail rendering; the modal's closing rules; Activate disabled with its description; 409 shows the report; Deactivate; `api()` sends `FALSE` on POST, PATCH and DELETE and nothing on GET; the Lead form sends `TRUE` only when checked; no box when `show` is false or for Account; every new key in all five locales.
- [ ] **Step 2:** `npm test` in `web/`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm test` and `npm run build` in `web/`. Expected: PASS.
- [ ] **Step 5:** Checks; commit `web: Setup assignment rules and the Lead assign checkbox`.

### Task 10: Dry run

**Files:**
- Create: `internal/dryrun/assignment.go` (`assignmentReasons`), test `internal/dryrun/assignment_test.go`; fixtures `compat/fixtures/plan-44/types/AssignmentRules-queue/` if the fixture loader accepts a second directory per type, else a case in `assignment_test.go`
- Modify: `internal/dryrun/metadata.go` (after `v.classify`, for `AssignmentRules`, as `flowReasons` at `:94`), `internal/dryrun/codes.go` (`assignment-users-missing`, `assignment-email-not-sent`), `internal/demand/map.json` (both new codes are warnings, so they join the `ignored` list beside `flow-stored`; `TestMapCoversEveryCode` is in `ci/core-tests.txt`), `docs/migration/dry-run-codes.md`, `compat/fixtures/plan-44/types/AssignmentRules/expected.json` (only after the Director's word, below)

**Behaviour:** the `Lead` file runs through `metadeploy.CheckAssignmentRule` with `users=false`; user reasons are decided separately against the target, because the load creates users later.
- Active rule that runs: the applied `Supported`/`Info` item, plus a `Warning` `assignment-email-not-sent` when an entry has a template.
- Active rule refused for other reasons: `StoredNotEnforced`/`Blocker` `automation-inactive`, with the first three reasons and "and N more".
- Refused only because users are missing in the target: `Warning` `assignment-users-missing`, "Activate it in Setup after the users are loaded."
- Case files: unchanged (`activeSplit` at `rules.go:159` still covers them).
- The existing fixture (`Lead`, one active rule without entries) now runs, so its `expected.json` would change from a `Blocker` (`automation-inactive`) to the applied `Info` item. That is a changed test expectation toward less severity: the planner puts it to the Director before Task 10's commit (Decisions for the Director, 3) and does not change it without that word. Meanwhile the queue case is covered by `TestDryRunAssignmentQueueBlocker`.
- `internal/dryrun/rules_test.go:50` (a Lead file whose rule has no `fullName`, built by `stored()` without `metadeploy.Check`) keeps its expectation, `automation-stored`/`Warning`. `assignmentReasons` leaves an item unchanged when `assignment.Parse` refuses the file; the real deploy reports such a file as `metadata-invalid` through `Check`. `TestDryRunAssignmentUnparsedUnchanged` pins this.

- [ ] **Step 1: Failing tests:** `TestDryRunAssignmentRuleRuns`, `TestDryRunAssignmentQueueBlocker` (message names `queue`), `TestDryRunAssignmentUsersMissing`, `TestDryRunAssignmentTemplateWarning`, `TestDryRunCaseAssignmentUnchanged`, `TestDryRunAssignmentUnparsedUnchanged`; `TestKnownTypesCovered`; `go test -p 2 ./internal/demand -run TestMapCoversEveryCode -count=1`.
- [ ] **Step 2:** `go test -p 2 ./internal/dryrun -run 'Assignment|KnownTypes' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 2 ./internal/dryrun ./internal/demand -count=1`. Expected: PASS.
- [ ] **Step 5:** Checks; commit `dryrun: report Lead assignment rules by what runs`.

### Task 11: Client and browser coverage

**Files:**
- Create: `compat/clients/node/src/candidate-assignment-steps.ts`, `compat/clients/node/test/candidate-assignment-steps.test.ts`, `compat/fixtures/plan-76/{package.xml,assignmentRules/Lead.assignmentRules,queue/assignmentRules/Lead.assignmentRules}` (assignee placeholders filled per run), `web/test/assignment-rules.spec.ts` (Playwright, CI only)
- Modify: `compat/clients/node/src/candidate-metadata.ts` (run the steps after `flowFlows` at `:266`), `compat/clients/node/test/candidate-acceptance-contract.test.ts` (step names), `compat/clients/node/src/candidate-acceptance-browser-coverage.ts` ("assignment rules journey en_US"), `compat/clients/python/probe.py`

- [ ] **Step 1:** Node steps, each with names unique to the run and a second active user created as `candidate-permissions.ts` creates users:
  - `assignment/deploy-retrieve`: `sf` deploys the rule active to the second user's username; retrieve is byte for byte; `SELECT Name, Active FROM AssignmentRule` shows it active.
  - `assignment/rest-header`: JSforce creates a matching Lead (owner: the second user); with `Sforce-Auto-Assign: FALSE` (owner: the running user); with the rule's ID (assigned).
  - `assignment/bulk-rule-id`: JSforce Bulk 2.0 inserts three Leads with `assignmentRuleId` (all assigned); an invalid ID gives 400 `INVALIDJOB`.
  - `assignment/queue-warning`: the queue file deploys with the `Warning` and stays inactive.
  - Cleanup: deploy the file with every rule inactive, delete it destructively, delete the Leads.
- [ ] **Step 2:** Python probe: simple-salesforce creates a Lead with `headers={"Sforce-Auto-Assign": "FALSE"}` and reads its owner.
- [ ] **Step 3:** Playwright journey: Setup → Assignment rules shows the active rule and its entries. A Lead created with the box checked shows the assignee as owner.
- [ ] **Step 4:** Node `npm run typecheck`, `npm run format:check`, `node --import tsx --test test/candidate-assignment-steps.test.ts` and the contract test. Commit `compat: assignment rule acceptance steps and browser journey`.

### Task 12: Documentation and final review

**Files:** `docs/compat/plan-76-lead-assignment-rules.md` (final decisions, deviations met while building, the test list, the operator note "a deployed active rule may be stored inactive: read the Warning, load the users, then activate in Setup"), `docs/compat/plan-32-bulk-api.md` (G32-03 closed for Lead by Plan 76), `docs/compatibility.md` ("Stored, not enforced": queue assignment and emails; "Gaps you're likely to hit": the REST default `TRUE` also on update, G76-05; "What works": Lead assignment rules), `docs/paths/README.md` (Plan 76 status line), `openspec/changes/plan-76-lead-assignment-rules/tasks.md` (ticked)

- [ ] **Step 1:** Update the docs. `docs/compatibility.md` says plainly: once a Lead rule is active, every REST create and update without `Sforce-Auto-Assign: FALSE` may change the owner (S2).
- [ ] **Step 2:** Whole-branch review by strong models, split by area (migration, assignment and metadeploy; records and platform; web, clients and docs); fold in the must-fix items.
- [ ] **Step 3:** Every check of the Global Constraints, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-76): record, compatibility page and paths`. Then push `plan-76-lead-assignment-rules` to the fork; the pull request says `Closes #124`, and CI runs the acceptance.
