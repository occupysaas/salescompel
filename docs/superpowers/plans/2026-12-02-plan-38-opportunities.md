# Plan 38 — Opportunities Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add Salesforce's Opportunity to SalesCompel. The work covers:
- fixed stages
- a sales path in the app
- contact roles
- system-written stage history
- sharing that enforces Plan 34's stored opportunity access levels

**Architecture:**
- **Storage.** Four objects join the seeded catalog: Opportunity, OpportunityStage (read-only setup object), OpportunityContactRole and OpportunityHistory. A forward-only migration adds them to existing tenants.
- **Write rules.** Opportunity-specific write rules live in a per-object hook registry in `internal/records`. The hooks run inside the write's transaction on every API path.
- **Sharing.** The SOQL sharing predicate gains Opportunity terms shaped like Plan 34's Contact terms.
- **Web app.** The Plan 36 record page gains a sales-path component and related lists.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, Vue 3 / TypeScript / Vite / Pinia, vue-i18n, Playwright, JSforce, simple-salesforce, Salesforce CLI.

**Spec:** `docs/superpowers/specs/2026-12-02-plan-38-opportunities-design.md` (approved 2026-12-02). Brief: `docs/paths/plan-38-opportunities.md`. Issue #28.

## Global Constraints

- **Migrations.** Forward-only with an upgrade test. The number is taken at merge time (CONTRIBUTING.md, "Migration numbers"); `00NN` below means the next free number, `0010` today.
- **RLS.** Every new table has RLS forced and a tenant policy, like `sc_setup.layouts` (migration 0009).
- **File size.** No source file over 500 lines (`sh scripts/check-file-size.sh`). `internal/records/write.go` is 468 lines, so new write logic goes in new files.
- **DCO.** Every commit uses `git commit -s`. The final trailer block holds `Refs #28` above `Signed-off-by`.
- **OpenAPI.** Objects and behaviour go in `api/candidate-openapi.yaml` with `x-source` provenance.
- **Localization.** UI strings go in every catalog in `locales/messages/`. Stage and picklist labels come from describe, never from the web code.
- **Acceptance.** It runs in CI only. Tasks run focused checks: Go unit tests for touched packages, `go vet ./...`, `gofmt -l .`, `npm --prefix web run typecheck && npm --prefix web run build`, `npm --prefix compat/clients/node test` and its typecheck, file size, and DCO. Never run `scripts/check-candidate-acceptance.sh` or Playwright locally.
- **Clean room.** Behaviour comes from Salesforce's public documentation, observed on the trial org per `CLEAN_ROOM.md` where possible. Values the spec leaves to Task 1 (stage table, picklist values, error codes, Opportunity's new-org OWD) come from Task 1's record, never from memory.
- **Plan 30.** Plan 30 (claimed) also edits the record write path. Whichever plan merges second rebases onto the other.

## Review Focus

1. **Hidden fields leaking through history.** A user without field-level read on `Opportunity.Amount` must not see `Amount` on `OpportunityHistory`, through SOQL, REST or the Stage History list. (Task 3)
2. **Probability and history on writes that don't change the stage.** An update that leaves `StageName` unchanged, or sets the same stage again, must not reset `Probability` and must not add a history row. A write that sets `StageName` and `Probability` together keeps the given probability. (Task 3)
3. **History must match committed records.** A failed record in a non-atomic Collections request, or a rolled-back Composite request, leaves no history row for it. (Task 3)
4. **Read access must not allow edits.** A user who reaches an opportunity only through `AccountShare.OpportunityAccessLevel = Read`:
   - can read it and its history;
   - can't change its stage over the API;
   - sees no path actions in the app;
   - can't add contact roles.

   (Tasks 4 and 6)
5. **Upgraded tenants keep their access.** An upgraded tenant's existing AccountShare rows and owner rules with no opportunity level grant no opportunity access, and its Account and Contact access is unchanged. (Tasks 2 and 4)

---

### Task 1: Observation and compatibility record

**Files:**
- Create: `docs/compat/plan-38-opportunities.md`
- Create: `openspec/changes/plan-38-opportunities/{proposal.md,design.md,tasks.md,specs/opportunities/spec.md}` (same layout as `openspec/changes/plan-36-application-shell/`)

**Interfaces:**
- Produces: the D38/G38 record that Tasks 2–7 read values from. The tables below are required, with these exact headings so later briefs can cite them:
  - **D38-01 Stage table.** Each stage has: API name, label, sort order, DefaultProbability, IsClosed, IsWon, ForecastCategoryName.
  - **D38-02 Opportunity fields.** Each field has: API name, label, type, length/precision, required, createable, updateable.
  - **D38-03 Picklists.** Values for Type, LeadSource and OpportunityContactRole.Role.
  - **D38-04 Opportunity new-org OWD.** If the documentation or the org doesn't settle it, record `Edit` as `assumed`, per the spec.
  - **D38-05 Error codes.** Codes and messages for: an unknown or inactive stage, writing IsClosed/IsWon/ForecastCategoryName, writing OpportunityHistory, and deleting an Account that has opportunities.
  - **D38-06 History semantics.** Which fields are tracked, whether a row is written on create, and how the row values are recorded.
  - **D38-07 AccountShare.** Whether OpportunityAccessLevel is required on insert.
  - **G38-01 Editable stages.** Gap pointing at Plan 35.
  - **G38-02 Account delete does not cascade.** Gap pointing at Plan 30.

- [ ] **Step 1: Review Salesforce release notes** since the last plan for Opportunity, OpportunityContactRole, OpportunityHistory and Path changes. Record anything relevant under "Changelog review".
- [ ] **Step 2: Observe or document each D38 item.**
  - Use the trial org through unmodified clients (JSforce, the CLI) and Setup screens, following `CLEAN_ROOM.md`.
  - Mark each row `observed`, `documented` or `assumed`, with a source link.
  - Where the org isn't available, use the documentation and log the gap.
  - This task never blocks the plan.
- [ ] **Step 3: Write the openspec change.** It restates the spec's goals and lists Tasks 2–7.
- [ ] **Step 4: Commit.**

```bash
git add docs/compat/plan-38-opportunities.md openspec/changes/plan-38-opportunities
git commit -s -m "docs: Plan 38 observation record and openspec change" -m "Refs #28"
```

### Task 2: Catalog, storage, permissions, layout and migration

**Files:**
- Create: `internal/metadata/seed_opportunity.go` (object definitions; keeps `seed.go` small)
- Modify: `internal/metadata/seed.go` (`StandardObjects` appends Opportunity, OpportunityContactRole and OpportunityHistory after Contact)
- Modify: `internal/metadata/seed_setup.go` (`SetupObjects` appends OpportunityStage)
- Modify: `internal/metadata/seed.go` (`seedProfiles` grants)
- Create: `internal/metadata/seed_opportunity_stages.go` (stage rows; `SeedTenant` inserts them)
- Modify: `internal/layout/body.go` (`DefaultBody("Opportunity")`)
- Modify: `internal/layout/seed.go` (seeded object list)
- Create: `internal/migration/migrations/00NN_opportunities.sql`
- Modify: `internal/migration/migrate.go` (`manifest()`)
- Modify: `api/candidate-openapi.yaml`
- Test: `internal/metadata/seed_opportunity_test.go`, `internal/migration/opportunities_test.go`, `internal/platform/opportunity_catalog_test.go`

**Interfaces:**
- Consumes: Task 1's D38-01, D38-02, D38-03 and D38-04.
- Produces:
  - **`metadata.OpportunityObjects() []Object`:** Opportunity (prefix `006`, table `public.opportunities`), OpportunityContactRole (prefix `00K`, table `public.opportunity_contact_roles`) and OpportunityHistory (prefix `008`, table `public.opportunity_history`).
  - **`metadata.OpportunityStages() []Stage`**, with `type Stage struct { APIName, Label string; SortOrder, DefaultProbability int; IsClosed, IsWon bool; ForecastCategoryName string }`.
  - **OpportunityStage**, a setup object (prefix `01J`, table `sc_setup.opportunity_stages`) with API access query-only: `Createable`, `Updateable` and `Deletable` false.
  - **`sc_sharing.owner_rules.opportunity_access_level`**, `varchar(40) NOT NULL DEFAULT 'None' CHECK IN ('None','Read','Edit')`.

**Field rules from the spec:**
- **Opportunity:**
  - Name, CloseDate and StageName are required.
  - StageName is a restricted picklist whose values are the D38-01 API names in sort order.
  - AccountId is an optional Lookup to Account with `RelationshipName` `Account`, child relationship `Opportunities` and `DeleteBehavior` `"Restrict"`.
  - IsClosed, IsWon and ForecastCategoryName have `Createable: false, Updateable: false`.
  - Amount is Currency, precision 18 scale 2. Probability is Percent, precision 3 scale 0.
  - It has the standard `OwnerField()`.
- **OpportunityContactRole:**
  - OpportunityId is a required Lookup with `DeleteBehavior` `"Cascade"` and child relationship `OpportunityContactRoles`.
  - ContactId is a required Lookup with `DeleteBehavior` `"Cascade"` and child relationship `OpportunityContactRoles`.
  - Role is a picklist with D38-03 values. IsPrimary is a Checkbox, default false.
  - It has no OwnerId.
- **OpportunityHistory:**
  - OpportunityId is a Lookup with `DeleteBehavior` `"Cascade"` and child relationship `OpportunityHistories`.
  - StageName, Amount, Probability, CloseDate and ForecastCategory have the same types as on Opportunity. CreatedById is a Lookup to User. CreatedDate is a DateTime.
  - Every field is non-createable and non-updateable. The object's `Createable`, `Updateable` and `Deletable` are false.
  - It has no OwnerId.

- [ ] **Step 1: Write failing tests.**
  - **`TestOpportunityCatalogShape`** in `internal/metadata/seed_opportunity_test.go`:
    - names, prefixes and tables as listed above;
    - StageName picklist values equal `OpportunityStages()` API names in order;
    - IsClosed, IsWon, ForecastCategoryName and every OpportunityHistory field have `Createable == false && Updateable == false`;
    - `Opportunity.AccountId.Options.DeleteBehavior == "Restrict"`.
  - **`TestOpportunityStagesMatchRecord`** asserts `OpportunityStages()` equals the D38-01 rows, copied as a literal from Task 1's table.
  - **`TestOpportunitySeededGrants`** in `internal/platform/opportunity_catalog_test.go`, for a new tenant:
    - Standard User has Create/Read/Edit/Delete on Opportunity and OpportunityContactRole, plus Read and Edit on every `metadata.Permissionable` field.
    - Read Only has Read only.
    - Minimum Access has nothing.
    - No profile has a permission row for OpportunityHistory or OpportunityStage.
  - **`TestOpportunityDefaultLayout`** asserts `layout.DefaultBody("Opportunity")` has:
    - detail sections `"Opportunity Information"` (Name, AccountId, OwnerId, CloseDate, StageName, Probability, Amount, Type, LeadSource, NextStep) and `"Description Information"` (Description);
    - related lists `OpportunityContactRoles` and `OpportunityHistories`.
- [ ] **Step 2: Run them.** `go test ./internal/metadata/ ./internal/layout/ ./internal/platform/ -run 'Opportunity'`. Expected: FAIL (undefined `OpportunityObjects`).
- [ ] **Step 3: Implement the catalog code:**
  - `OpportunityObjects`, `OpportunityStages` and the OpportunityStage setup object;
  - stage-row seeding in `SeedTenant`;
  - grants in `seedProfiles`, following its `access` rule;
  - `DefaultBody("Opportunity")`, and `"Opportunity"` added to `internal/layout/seed.go`'s object list.
  - Add Account's related list `Opportunities` and Contact's related list `OpportunityContactRoles` to their `DefaultBody`.
- [ ] **Step 4: Write the migration** `00NN_opportunities.sql`. For every existing tenant it:
  - creates the four tables with tenant RLS forced, and the runtime grants matching `accounts`/`contacts` (history: SELECT and INSERT only for the records role; stages: SELECT only);
  - adds the foreign keys: `opportunities.account_id` RESTRICT; role and history `opportunity_id` CASCADE; `opportunity_contact_roles.contact_id` CASCADE;
  - inserts the four objects' catalog rows and fields, with definitions byte-identical to `EncodeDefinition` of the Go seed (follow migration 0008's per-tenant `md5('object:'||tid||…)` id pattern);
  - inserts stage rows;
  - inserts seeded-profile grants, only for the four seeded profiles, matched by name and owning permission set;
  - inserts the Opportunity layout row and adds the two new related lists to the seeded Account and Contact layouts, only where those layout bodies still equal their old default;
  - adds `owner_rules.opportunity_access_level`.
  - Then register it in `manifest()`.
- [ ] **Step 5: Write the upgrade tests** in `internal/migration/opportunities_test.go`, following `layouts_test.go`'s `layoutUpgrade` pattern:
  - **`TestMigrationOpportunitiesUpgrade`.** A tenant created before 00NN, then upgraded, has catalog objects, fields (definitions compared as JSON), stage rows, grants and layouts equal to a tenant seeded by `metadata.SeedTenant` after the upgrade.
  - **`TestMigrationOpportunitiesKeepsAccess`** (Review Focus 5):
    - A pre-00NN AccountShare with `opportunity_access_level` NULL is unchanged.
    - A pre-00NN owner rule now has `opportunity_access_level = 'None'`.
    - A custom permission set created before the upgrade has no Opportunity rows.
  - **`TestMigrationOpportunitiesRLS`:** both tables have RLS forced; the records login (`recordsPool`) sees only its tenant's rows; history isn't UPDATE- or DELETE-able by the records role.
- [ ] **Step 6: Update the OpenAPI file.** Add the four objects to `api/candidate-openapi.yaml` wherever Account and Contact are enumerated (describe, sobject schemas, the layouts example), with `x-source` links from D38-02. Run `go test ./internal/platform/ -run TestHTTPServedOpenAPI`.
- [ ] **Step 7: Run the focused checks.** `go test ./internal/metadata/ ./internal/layout/ ./internal/migration/ ./internal/platform/`, `go vet ./...`, `gofmt -l .` and file size. Expected: PASS.
- [ ] **Step 8: Commit.** `git commit -s -m "feat: add Opportunity, stages, contact roles and history to the catalog" -m "Refs #28"`

### Task 3: Write hooks: stage rules, history and the single primary

**Files:**
- Create: `internal/records/hooks.go` (registry)
- Create: `internal/records/opportunity.go` (Opportunity and contact-role hooks)
- Modify: `internal/records/write.go`, only to call the registry from `create` and `update`, after `ownerOnCreate` / `checkUpdate` and around `insertRecord` / `updateRecord`
- Modify: `internal/policy/permissions.go` (OpportunityHistory access)
- Test: `internal/platform/opportunity_write_test.go`, `internal/platform/opportunity_history_test.go`

**Interfaces:**
- Consumes: Task 2's `metadata.OpportunityStages()`, object names and field names.
- Produces:
  - `type Hook struct { Before func(ctx context.Context, db database, p Principal, op string, id string, data map[string]any) error; After func(ctx context.Context, db database, p Principal, op string, id string, before, data map[string]any) error }`
  - `func registerHook(object string, h Hook)`
  - `op` is `"create"` or `"update"`. `before` is the row's tracked values before an update, read inside the transaction, or nil on create.
  - Task 4 relies on hooks running after the access checks and before commit.

**Rules from the spec:**
- **Opportunity Before:**
  - If `StageName` is present, look it up in the tenant's `sc_setup.opportunity_stages`. An unknown or inactive stage gives the D38-05 error. Otherwise set `IsClosed`, `IsWon` and `ForecastCategoryName` in `data`.
  - If the stage differs from the stored stage (on create, always) and `Probability` isn't in the caller's data, set `Probability` to `DefaultProbability`.
  - Callers' attempts to write IsClosed, IsWon or ForecastCategoryName are refused earlier by `Validate`, since they're non-updateable. The hook sets them after `Validate` through the `extra` column map, so they bypass the createable check.
- **Opportunity After:**
  - On create, or when any of StageName, Amount, Probability, CloseDate or ForecastCategoryName differs between `before` and the row as written, insert one `opportunity_history` row.
  - The row holds the row's current values for those five fields, `created_by_id` = the principal's user ID and `created_date = now()`, in the same transaction.
- **OpportunityContactRole After:** when the written row has `IsPrimary = true`, run `UPDATE … SET is_primary=false WHERE tenant_id=$1 AND opportunity_id=$2 AND id<>$3`.
- **OpportunityHistory access** (`policy.Permissions.Object`):
  - Read equals `Object("Opportunity").Read`. Create, Edit and Delete are false.
  - Field read for its tracked fields equals `FieldRead("Opportunity", <same-named Opportunity field>)`. `ForecastCategory` maps to `ForecastCategoryName`.

- [ ] **Step 1: Write failing tests** in `internal/platform/opportunity_write_test.go`, using the existing store and test helpers from `sharing_write_test.go`:
  - **`TestOpportunityStageDefaults`:**
    - Create with `StageName` = first D38-01 stage and no Probability: Probability equals that stage's DefaultProbability; IsClosed and IsWon are false.
    - Update to the closed-won stage: IsClosed and IsWon are true, and Probability equals its default.
  - **`TestOpportunityProbabilityKept`** (Review Focus 2):
    - Update with StageName and Probability 35 keeps 35.
    - Update with only Amount keeps the earlier Probability.
    - Update with the same StageName keeps a manually set Probability.
  - **`TestOpportunityDerivedFieldsReadOnly`:** creating with `IsWon: true` returns the D38-05 code. Writing `ForecastCategoryName` returns `INVALID_FIELD_FOR_INSERT_UPDATE`.
  - **`TestOpportunityUnknownStage`:** StageName `"Nope"` returns the D38-05 code, and no row is written.
  - **`TestOpportunityAccountRestrictDelete`:** deleting an Account that has an opportunity returns the D38-05 code. Deleting the opportunity first, then the Account, succeeds.
  - **`TestOpportunityContactRolePrimary`:**
    - Two roles on one opportunity. Setting the second to primary clears the first.
    - A role on another opportunity is untouched.
    - Deleting the Contact deletes its roles.
- [ ] **Step 2: Write failing tests** in `internal/platform/opportunity_history_test.go`:
  - **`TestOpportunityHistoryRows`:**
    - Create writes 1 row.
    - Changing NextStep writes none (Review Focus 2).
    - Changing Amount writes 1 row with the new Amount and the current Stage.
    - Each row's CreatedById is the writing user.
  - **`TestOpportunityHistoryRefusesWrites`:** REST create, update and delete on OpportunityHistory each return the D38-05 code.
  - **`TestOpportunityHistoryAtomicity`** (Review Focus 3):
    - A Collections create with `allOrNone=false`, one valid and one invalid opportunity, writes exactly 1 history row.
    - An atomic Composite request that creates an opportunity and then fails leaves 0 history rows.
  - **`TestOpportunityHistoryFieldSecurity`** (Review Focus 1). With a permission set lacking read on `Opportunity.Amount`:
    - `SELECT Amount FROM OpportunityHistory` returns `INVALID_FIELD`;
    - `SELECT StageName FROM OpportunityHistory` succeeds;
    - a REST read of a history row omits Amount.
  - **`TestOpportunityDeleteCascades`:** deleting an opportunity removes its roles and history and drops its manual shares (`sc_sharing.shares` has no rows for its id). No history row is written for the delete.
- [ ] **Step 3: Run them.** `go test ./internal/platform/ -run 'Opportunity'`. Expected: FAIL.
- [ ] **Step 4: Implement the registry, the hooks, the `write.go` call sites and the policy rule.** `create` and `update` look up `hooks[o.Name]`. Before-hooks may add to an `extra` map passed to `insertRecord` / `updateRecord`. `update` reads `before` with `SELECT … FOR UPDATE` only when an After hook is registered.
- [ ] **Step 5: Run the focused checks.** `go test ./internal/records/ ./internal/policy/ ./internal/platform/`, `go vet ./...`, `gofmt -l .` and file size. Expected: PASS.
- [ ] **Step 6: Commit.** `git commit -s -m "feat: opportunity stage rules, history and primary contact role" -m "Refs #28"`

### Task 4: Sharing for opportunities

**Files:**
- Modify: `internal/soql/sharing.go` (Opportunity terms; generalize `accountOwnerChild`; extend `implicitParent`). If it passes 500 lines, move the account-child helpers to a new file `internal/soql/sharing_account.go`.
- Modify: `internal/policy/sharing.go` (`ControllingField` covers OpportunityContactRole and OpportunityHistory by `OpportunityId`; `Access` returns ControlledByParent for them)
- Modify: `internal/metadata/seed_sharing.go` (`ShareParent("OpportunityShare")`; OpportunityShare object, prefix `00t`, table `opportunity_shares`, defined and stored exactly as ContactShare is)
- Modify: `internal/records/setup_write_shares.go` (OpportunityShare shape `{"OpportunityId", "OpportunityAccessLevel", nil}`; D38-07 rule for AccountShare's OpportunityAccessLevel)
- Modify: `internal/platform/sharing_admin.go` (`SharingRule.OpportunityAccess`; `SetDefaultAccess` accepts Opportunity with None, Read or Edit)
- Modify: `cmd/salescompel/sharing.go` (`--opportunity-access` flag)
- Modify: `internal/records/opportunity.go` (contact-role write check)
- Modify: the migration from Task 2 (`opportunity_shares`, and the new-tenant OWD row per D38-04), or `internal/metadata/seed_sharing.go` for new tenants. Keep both equal; the upgrade test covers it.
- Test: `internal/platform/opportunity_sharing_test.go`, `cmd/salescompel/sharing_test.go`

**Interfaces:**
- Consumes: Task 2's tables and `owner_rules.opportunity_access_level`, Task 3's hook registry, and Task 1's D38-04 and D38-07.
- Produces: `func (s *sharer) accountChild(alias string, child metadata.Object, roleColumn, shareColumn, ruleColumn string, level Level) []string`. It replaces `accountOwnerChild`, and Contact and Opportunity both call it. Columns:
  - Contact: `contact_access_for_account_owner`, `contact_access_level`, `contact_access_level`.
  - Opportunity: `opportunity_access_for_account_owner`, `opportunity_access_level`, `opportunity_access_level`.

**Rules from the spec:**
- **Clause.** With an Opportunity OWD of None or Read, the clause is Plan 34's `terms` plus `accountChild` (Read/Edit only; Delete stays owner-level).
  - A NULL share or rule level never matches, because `levels()` lists only Read and Edit.
  - A role set to None gives nothing. No role, or no setting, gives Read.
- **`implicitParent`.** It also admits an Account when the user reaches one of its opportunities through `terms` at Read. View All on Opportunity doesn't count, which matches the Contact rule.
- **Contact roles.** Create, update and delete need Edit on the opportunity (sharing clause at `LevelEdit`) and Read on the contact.
  - A contact the user can't read is reported as the lookup error `checkLookups` gives for a missing record.
- **OpportunityShare.** It is offered only while the Opportunity OWD is None or Read (`WithShareObjects` already applies this through `ShareParent`).

- [ ] **Step 1: Write failing tests** in `internal/platform/opportunity_sharing_test.go`, using `sharing_matrix_test.go`'s fixtures (users in a role hierarchy, groups) with Opportunity OWD None:
  - **`TestOpportunityPrivateOwnerAndHierarchy`:** the owner and the owner's manager read and edit it. A peer doesn't see it in SOQL, REST, a relationship query from Account (`SELECT (SELECT Id FROM Opportunities) FROM Account`) or an aggregate count.
  - **`TestOpportunityAccountOwnerRoleLevel`:** the account owner's role `OpportunityAccessForAccountOwner` set to `Edit`, `Read` and `None` gives edit, read-only and no access to another user's opportunity on that account.
  - **`TestOpportunityAccountShareLevel`** (Review Focus 4). An AccountShare with `OpportunityAccessLevel: "Read"`:
    - the grantee reads the opportunity and its history;
    - updating StageName returns `INSUFFICIENT_ACCESS_OR_READONLY`;
    - creating a contact role for it is refused;
    - with `"None"` it is invisible.
  - **`TestOpportunityOwnerRuleLevel`:** an Account owner rule with `--opportunity-access Edit` lets the target group edit. A rule added before the upgrade (column `'None'`) gives nothing.
  - **`TestOpportunityNullShareLevel`** (Review Focus 5): an AccountShare row inserted with `opportunity_access_level` NULL gives no opportunity access.
  - **`TestOpportunityImplicitAccountRead`:** with Account OWD None, a user who owns an opportunity on someone else's account can read that Account but not edit it.
  - **`TestOpportunityShareObject`:** with OWD None, inserting an OpportunityShare at Read grants read. With OWD Edit, the OpportunityShare object isn't describable.
  - **`TestOpportunityChildrenFollowParent`:** OpportunityContactRole and OpportunityHistory rows are visible exactly when their opportunity is, in SOQL and REST.
  - **`TestOpportunityContactRoleNeedsContactRead`:** a role pointing at a contact the user can't read gets the missing-record lookup error.
  - **`TestOpportunityDefaultOWD`:** a new tenant's Opportunity OWD equals D38-04, and `sharing set-default --object Opportunity --access ControlledByParent` is refused.
- [ ] **Step 2: Add `TestSharingRuleOpportunityAccess`** to `cmd/salescompel/sharing_test.go`. `rule add --object Account --opportunity-access Read` stores it, and `rule list` prints it.
- [ ] **Step 3: Run them.** `go test ./internal/platform/ ./cmd/salescompel/ -run 'Opportunity'`. Expected: FAIL.
- [ ] **Step 4: Implement the rules and wiring above.** Keep Contact's behaviour identical: the existing `sharing_*_test.go` tests must pass unchanged.
- [ ] **Step 5: Run the focused checks.** `go test ./internal/soql/ ./internal/policy/ ./internal/records/ ./internal/platform/ ./cmd/salescompel/ ./internal/migration/`, `go vet ./...`, `gofmt -l .` and file size. Expected: PASS.
- [ ] **Step 6: Update `api/candidate-openapi.yaml`** for OpportunityShare and the rule field. Update `docs/compat/plan-34-sharing.md` G34-12 to "closed by Plan 38".
- [ ] **Step 7: Commit.** `git commit -s -m "feat: enforce opportunity sharing" -m "Refs #28"`

### Task 5: Web app: sales path, close dialog, related lists and tab

**Files:**
- Create: `web/src/records/SalesPath.vue`, `web/src/records/path-state.ts`, `web/src/records/CloseStageDialog.vue`
- Modify: `web/src/records/RecordView.vue` (render `SalesPath` above the layout sections when the object is `Opportunity`)
- Modify: `web/src/app/navigation.ts` / `web/src/app/routes.ts` (the Opportunities tab opens the real object list, not the placeholder)
- Modify: every catalog in `locales/messages/` (keys under `path.*`)
- Test: `web/src/records/path-state.test.ts`, `web/src/records/SalesPath.test.ts`

**Interfaces:**
- Consumes:
  - describe and SOQL through the existing `web/src/records/metadata.ts` and `api.ts`;
  - OpportunityStage rows: `SELECT ApiName, MasterLabel, SortOrder, IsClosed, IsWon FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder`;
  - the record update used by `RecordForm.vue`.
- Produces:
  - `pathSteps(stages: Stage[], current: string): Step[]`, with `type Step = { apiName: string; label: string; state: 'complete' | 'current' | 'open' | 'closed' }`. All closed stages collapse into one `closed` step labelled by `path.closed`, or by the current closed stage's label when the record is closed.
  - `nextStage(stages: Stage[], current: string): string | null`: the next open, non-closed stage.

**Rules from the spec:**
- **Actions:**
  - "Mark Stage as Complete" (`path.markComplete`) sets `nextStage`.
  - Selecting another open step shows "Mark as Current Stage" (`path.markCurrent`).
  - Selecting the closed step opens `CloseStageDialog`. It offers the won and the lost closed stages from the data, labelled from describe, and saves the chosen one.
- **No actions without edit.** Actions are hidden when the user can't edit the record (record-access response) or lacks field edit on StageName (describe `updateable`). Review Focus 4.
- **Saving.** Saves go through the normal update. Errors show through `errors.ts` like form errors. After a save, the record and its related lists reload.
- **Accessibility:**
  - The path is an ordered list.
  - The current step has `aria-current="step"`.
  - Steps are buttons reachable by Tab and moved between with arrow keys.
  - The dialog traps focus and closes with Escape, like `DeleteDialog.vue`.
  - Right-to-left locales reverse visual order through the existing `direction.ts`.
- **Related lists.** Contact Roles, Stage History, Account → Opportunities and Contact → Opportunity Contact Roles come from the layouts seeded in Task 2. They need no new component, only that `RelatedList.vue` handles a read-only object (no New button when describe says not createable).

- [ ] **Step 1: Write failing tests:**
  - **`path-state.test.ts`:**
    - `pathSteps` with the D38-01 stages and current = third open stage gives two `complete`, one `current`, the rest `open`, and one `closed` step last.
    - A record at closed-lost gives every open step `complete` and the closed step labelled with the lost stage.
    - `nextStage` from the last open stage is `null`.
  - **`SalesPath.test.ts`:**
    - "Mark Stage as Complete" calls update with the next stage.
    - Selecting the closed step opens the dialog, and choosing Won saves the won stage.
    - With `canEdit=false` no buttons render.
    - Arrow keys move focus.
    - `RelatedList` shows no New button for OpportunityHistory.
- [ ] **Step 2: Run them.** `npm --prefix web test -- path-state SalesPath`. Expected: FAIL.
- [ ] **Step 3: Implement the components, `RecordView` wiring, the tab route and the locale keys** (`path.markComplete`, `path.markCurrent`, `path.closed`, `path.closeTitle`, `path.closeWon`, `path.closeLost`, `path.save`, `path.cancel`, `path.label`) in every catalog.
- [ ] **Step 4: Run the focused checks.** `npm --prefix web test`, `npm --prefix web run typecheck`, `npm --prefix web run build` and file size. Expected: PASS.
- [ ] **Step 5: Commit.** `git commit -s -m "feat: opportunity sales path and related lists in the app" -m "Refs #28"`

### Task 6: Black-box acceptance steps

**Files:**
- Create: `compat/clients/node/src/candidate-opportunities.ts` (`opportunitySteps`, `opportunityFlows`, same shape as `candidate-layouts.ts`)
- Modify: `compat/clients/node/src/candidate-oauth-worker.ts` (call `opportunityFlows(c, { ...flows, passed })` after `layoutFlows`)
- Modify: `compat/clients/node/src/candidate-acceptance-contract.ts` (`requiredCoverage.oauth` gains the step IDs)
- Modify: `compat/clients/python/probe.py` (the history read used by `opportunities/python-history`)
- Create: `web/test/opportunities.spec.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-browser-coverage.ts` (`connectedBrowserCoverage` gains the journey names)
- Test: `compat/clients/node/test/candidate-opportunities.test.ts` (assertion helpers only)

**Interfaces:**
- Consumes: Tasks 2–5 behaviour, the oauth worker's two users and operator command (`o.command`), and Task 1's D38 values.
- Produces: step IDs, exactly:
  - `opportunities/jsforce-describe`
  - `opportunities/jsforce-path`
  - `opportunities/jsforce-contact-roles`
  - `opportunities/python-history`
  - `opportunities/cli-create`
  - `opportunities/history-refused`
  - `opportunities/jsforce-account-share`
  - `opportunities/python-hierarchy`

  Browser coverage names, exactly:
  - `opportunity journey en_US`
  - `opportunity journey iw`
  - `opportunity read-only path`

**What each step proves:**
- **`opportunities/jsforce-describe`:** `describe("Opportunity")` has the D38-02 fields. IsClosed, IsWon and ForecastCategoryName aren't createable. StageName picklist values equal D38-01 in order. `OpportunityStage` is queryable and not createable.
- **`opportunities/jsforce-path`:** create at the first stage, then step through two stages, then close won. Probability follows the defaults, and IsWon is true at the end.
- **`opportunities/jsforce-contact-roles`:** add two roles, switch the primary, and confirm one primary remains.
- **`opportunities/python-history`:** simple-salesforce queries `OpportunityHistory` for the opportunity and gets one row per stage change plus the create row, newest first by CreatedDate.
- **`opportunities/cli-create`:** `sf data create record -s Opportunity`, then `sf data query`, round-trips.
- **`opportunities/history-refused`:** a JSforce create on OpportunityHistory gets the D38-05 code.
- **`opportunities/jsforce-account-share`:**
  - The operator sets the Opportunity OWD to None.
  - The second user can't see the first user's opportunity.
  - An AccountShare with `OpportunityAccessLevel: "Read"` makes it readable but not updatable.
  - Restore the OWD.
- **`opportunities/python-hierarchy`:** the manager reads the subordinate's private opportunity.
- **Browser journeys** (connected-browser, following `web/test/records.spec.ts`):
  - **`opportunity journey <locale>`:**
    - create an opportunity on an account;
    - use Mark Stage as Complete twice, then close Won through the dialog;
    - Stage History shows the rows;
    - add a contact role and mark it primary;
    - axe has no violations.
  - **`opportunity read-only path`:** the read-only user sees the path with no actions.
- **Cleanup:** every fixture is journaled through the existing fixture helpers, so the cleanup gate removes it.

- [ ] **Step 1: Write the assertion-helper unit tests** in `candidate-opportunities.test.ts`, for example `assertStageOrder` and `assertHistoryRows`, with fixed sample responses. Run `npm --prefix compat/clients/node test -- candidate-opportunities`. Expected: FAIL.
- [ ] **Step 2: Implement `candidate-opportunities.ts`, the worker call, the coverage IDs, the probe addition, the Playwright spec and the browser coverage names.**
- [ ] **Step 3: Run the focused checks.** Run `npm --prefix compat/clients/node test` and its typecheck, `npm --prefix web run typecheck`, and file size. Expected: PASS. The contract tests confirm the new IDs are registered.
- [ ] **Step 4: Commit.** `git commit -s -m "test: opportunity acceptance steps and browser journey" -m "Refs #28"`

### Task 7: Documentation and coordination

**Files:**
- Modify: `docs/compat/plan-38-opportunities.md` (implementation record: what is enforced, the gaps G38-01/G38-02 and any new ones, the evidence step IDs)
- Modify: `docs/compat/ui/navigation-inventory.md` (Opportunities tab is live)
- Modify: `docs/paths/plan-32-bulk-api.md` (under "Decisions needed" or "Code areas": "Bulk writes must go through `internal/records` `create`/`update` so Plan 38's hooks (stage rules, history) run.")
- Modify: `docs/paths/plan-37-leads-conversion.md` ("Opportunity exists since Plan 38. Conversion creates it through the records service.")
- Modify: `openspec/changes/plan-38-opportunities/tasks.md` (tick completed tasks)

- [ ] **Step 1: Write the docs above.** Every D38 row says observed, documented or assumed, and nothing claims compatibility beyond the evidence.
- [ ] **Step 2: Run** `sh scripts/check-file-size.sh` and `sh scripts/check-dco.sh origin/main HEAD`. Expected: ok.
- [ ] **Step 3: Commit.** `git commit -s -m "docs: Plan 38 compatibility record and coordination notes" -m "Refs #28"`

After Task 7, the branch is pushed as `plan-38-opportunities`. CI runs the full acceptance. The pull request says `Closes #28`.
