# Plan 30 — Record lifecycle Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Audit fields, a recycle bin with undelete, `queryAll`, `getUpdated`/`getDeleted`, 15/18-character IDs everywhere, `/limits` with `Sforce-Limit-Info`, and conditional headers, reachable through unmodified clients and a Recycle Bin page.

**Architecture:** Every record table gets a twin in schema `sc_bin` with the same columns plus bin columns. One DDL helper in `internal/metadata` changes both tables together. Delete in `internal/records` copies the record and its cascade set into the bin before the real `DELETE`; undelete moves rows back and reruns the invariants (search, campaign totals, quote sync, line items, shares). SOQL gains an `IncludeDeleted` option that reads `live UNION ALL bin`. New REST routes, a partner SOAP endpoint and response headers live in `internal/platform`.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5; Vue 3 web app; Node TypeScript acceptance harness; Playwright.

**Spec:** `docs/superpowers/specs/2026-12-08-plan-30-record-lifecycle-design.md`

## Global Constraints

- CLEAN_ROOM.md: behavior from Salesforce documentation and trial-org wire observation only; never read Salesforce CLI, plugin or SDR source.
- No org identifiers in committed files; no record values in logs, errors or evidence.
- Record objects are catalog objects whose physical schema is not `sc_setup`. Only they get audit fields, `IsDeleted` and a bin table.
- Bin table name: `sc_bin.<same table name as the live table>`. Bin columns: `deleted_date timestamptz NOT NULL`, `deleted_by_id varchar(18) NOT NULL`, `delete_root varchar(18) NOT NULL`, `restore_links jsonb`.
- Live tables gain `created_date`, `created_by_id`, `last_modified_date`, `last_modified_by_id`, `system_modstamp` (NOT NULL after backfill) and `is_deleted boolean NOT NULL DEFAULT false CHECK (is_deleted = false)`; bin rows hold `is_deleted = true`.
- Bin retention: 15 days. Older rows are invisible to `queryAll` and `getDeleted` and removed by purge.
- `Contact.AccountId` and `Opportunity.AccountId` become `Cascade` (maintainer decision 2026-12-08).
- API version paths stay `/services/data/v65.0/` and `/services/Soap/u/65.0`.
- Responses always use 18-character IDs; every ID input accepts 15 or 18 characters (suffix case-insensitive).
- Migration is forward-only and named `00NN_record_lifecycle.sql`; its number is taken at merge time (CONTRIBUTING.md "Migration numbers").
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Every commit `git commit -s`, trailer `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`, and `Refs #20`.
- No wall-clock assertions in tests. Acceptance, Playwright and the full Go suite run in CI only. Locally: the focused tests each task names, `go vet ./...`, `gofmt -l .`, web/Node type checks and build when touched, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`.
- Local database: container `sc-p30-pg` on port 55430 (memory "Local test database"); export `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` in the same command as `go test`.
- Web copy is localized in every catalog under `locales/`; modals follow `docs/ui-ux.md`.

## Review Focus

- **Delete then undelete an Account with Contacts, Opportunities, line items, contact roles, quotes and campaign members:** every campaign total, quote sync pair, line-item total, search entry and manual share equals its pre-delete value. Test in Task 6.
- **A unique value reused while the record is in the bin** (external ID or unique field taken by a new record): undelete of that id fails `DUPLICATE_VALUE` and nothing of that id is restored; other ids in the same call still succeed. Test in Task 6.
- **A field added, retyped or dropped after records are in the bin:** delete, undelete and `queryAll` keep working; the bin table has the same live columns. Test in Task 2 (drift) and Task 6 (undelete after a field add and a field drop).
- **`queryAll` paged past the first batch:** `nextRecordsUrl` is under `/queryAll/`, and page 2 still includes deleted rows. Test in Task 7.
- **A user without access to a deleted record:** it is absent from `queryAll`, `getDeleted`, the Recycle Bin list, and undelete returns the same error as for an unknown id. Test in Tasks 6–8.

---

### Task 1: Observation and records

**Files:**
- Create: `docs/compat/plan-30-record-lifecycle.md`, `openspec/changes/plan-30-record-lifecycle/{proposal.md,tasks.md,specs/records/spec.md}`
- Create: `internal/platform/testdata/lifecycle/` redacted bodies (names below)

**Interfaces:**
- Produces testdata used by Tasks 7–11: `updated.json`, `deleted.json`, `updated-range-error.json`, `limits.json`, `soap-undelete-request.xml`, `soap-undelete-response.xml`, `soap-undelete-fault.xml`, `soap-empty-response.xml`, `soap-getdeleted-response.xml`, `soap-getupdated-response.xml`, `precondition-failed.json`, `audit-field-not-writable.json`. Ids, names and hosts synthetic; shapes exact.
- Produces decisions D30-NN and gaps G30-NN that later tasks cite.

- [ ] **Step 1:** Review Salesforce release notes since v65.0 for the areas in scope. With the reference trial org (memory "Reference trial org", access-token sid), using records created for the purpose and deleted afterwards, observe: audit field describe flags and the error for writing one; Account delete with a Contact and an Opportunity (what cascades, which refusals block an Account delete); undelete of the Account (children and cleared lookups restored?), of a cascaded child alone, and of a record whose parent is deleted (error codes); whether manual shares return after undelete; `queryAll` with `IsDeleted`; `updated`/`deleted` shapes, `latestDateCovered` rounding, range limits and errors; SOAP `undelete`, `emptyRecycleBin`, `getDeleted`, `getUpdated` envelopes; `/limits` keys and `Sforce-Limit-Info` format; `ETag`, `If-Match`, `If-None-Match`, `If-Modified-Since`, `If-Unmodified-Since` on sObject rows and describe; whether rollup-style system changes move `LastModifiedDate`. Note which of JSforce, simple-salesforce and `sf` expose undelete, empty, updated, deleted, limits. Where the org can't show something, use the documentation and log a gap.
- [ ] **Step 2:** Write the compat record (Observation, Decisions, Gaps, Evidence) in the style of `docs/compat/plan-47-connected-extraction.md`, and the OpenSpec change with one requirement per spec section.
- [ ] **Step 3:** Save the testdata files. `grep -ri` them for the org domain, `00D`, the username and the instance host; expect no matches.
- [ ] **Step 4:** Commit `docs(compat): Plan 30 observation`.

### Task 2: Twin-table DDL helper, audit and IsDeleted catalog fields, Account cascade

**Files:**
- Create: `internal/metadata/bin_ddl.go`, `internal/metadata/audit_fields.go`, `internal/metadata/bin_ddl_test.go`
- Modify: `internal/metadata/admin_tx.go:81,155,270,308`, `internal/metadata/admin.go:99`, `internal/metadata/record_type_field.go:49`, `internal/metadata/seed.go:81`, `internal/metadata/seed_opportunity.go:34`, `internal/metadata/seed_opportunity_test.go:43`, every `seed_*.go` that builds a record object, `compat/schemafixture/main.go:157,179`
- Modify: any metadeploy path that alters record tables (grep `ALTER TABLE`/`DROP TABLE` under `internal/metadeploy`)

**Interfaces:**
- Produces in `internal/metadata`:
  - `func Recyclable(o Object) bool` — `o.Schema != "sc_setup"`.
  - `func BinTableSQL(o Object) string` — `pgx.Identifier{"sc_bin", o.Table}.Sanitize()`.
  - `func CreateRecordTable(ctx context.Context, tx pgx.Tx, o Object, columnsSQL string) error` — creates live table (with audit and `is_deleted` columns), its RLS, grants, and the bin table with bin columns, indexes `(tenant_id,deleted_date)` and `(tenant_id,delete_root)`, RLS and grants.
  - `func AlterRecordColumn(ctx context.Context, tx pgx.Tx, o Object, op ColumnOp) error` with `type ColumnOp struct{ Kind string /* add|drop|type|notnull */; Column, Type, Constraint string }` — applies to live (with constraint) and bin (type only, no constraint, never NOT NULL).
  - `func DropRecordTable(ctx context.Context, tx pgx.Tx, o Object) error`.
  - `func AuditFields() []Field` — `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById`, `SystemModstamp`, `IsDeleted`, not createable or updateable, filterable, sortable; the two user fields are lookups to User with relationship names `CreatedBy`/`LastModifiedBy`. Seed code appends them to every record object that lacks them.
  - Describe of a recyclable object reports `undeletable: true` and `replicateable: true` (add both to `Object` JSON); setup objects report false.

- [ ] **Step 1: Write the failing tests** in `bin_ddl_test.go` (database tests, skip without `TEST_DATABASE_URL`):
  - `TestBinTablesMatchLive`: seed a tenant, create a custom object, add a text, a number, a lookup and a master-detail field, change a field's length, drop one field, then for every `Recyclable` object assert the bin table's columns equal the live columns (name and type) plus the four bin columns, and that the bin table has no foreign keys or unique indexes.
  - `TestAuditFieldsOnEveryRecordObject`: every recyclable object in a seeded tenant has the six fields with `createable=false`, `updateable=false`; no `sc_setup` object gains them.
  - `TestDescribeLifecycleFlags`: Account and a custom object describe with `undeletable` and `replicateable` true; User with both false.
  - `TestAccountChildrenCascade`: `Contact.AccountId` and `Opportunity.AccountId` have `DeleteBehavior == "Cascade"` and their foreign keys are `ON DELETE CASCADE`.
- [ ] **Step 2:** Run `go test ./internal/metadata -run 'TestBinTablesMatchLive|TestAuditFieldsOnEveryRecordObject|TestDescribeLifecycleFlags|TestAccountChildrenCascade'`; expect FAIL.
- [ ] **Step 3:** Implement the helper and route every listed DDL site through it; update the schema fixture to drop the bin column/table too; change the two lookups; update `seed_opportunity_test.go` to expect `Cascade`.
- [ ] **Step 4:** Run the three tests plus `go test ./internal/metadata ./internal/metadeploy`; expect PASS.
- [ ] **Step 5:** Commit `feat(metadata): twin bin tables, audit fields and Account cascade`.

### Task 3: Migration for existing tenants

**Files:**
- Create: `internal/migration/migrations/00NN_record_lifecycle.sql` (use the next free number now; renumber at merge), `internal/migration/record_lifecycle_test.go`
- Modify: `internal/migration/migrate.go` (register the file)

**Interfaces:**
- Consumes: column and bin-table shapes from Task 2 (the SQL must produce exactly what `CreateRecordTable` produces, so `TestBinTablesMatchLive` passes on a migrated tenant).
- Produces: `sc_bin` schema and a bin table for every existing record table; audit and `is_deleted` columns, backfilled; catalog rows for the six fields per existing record object; the two Account lookups switched to `Cascade` in catalog JSON and foreign keys; `sc_setup.api_usage(tenant_id text, day date, requests bigint NOT NULL DEFAULT 0, PRIMARY KEY(tenant_id, day))` with RLS; tenant setting `daily_api_requests integer` on the org row with the documented default from Task 1.

- [ ] **Step 1: Write the failing test** `TestRecordLifecycleUpgrade`: migrate to the version before this one, seed a tenant with an Account, Contact, Opportunity, a custom object with one row, then migrate up and assert: every record table has a bin twin (reuse the Task 2 column comparison), backfilled audit timestamps equal and non-null, `created_by_id` equals the owner (or the first System Administrator for unowned objects), `is_deleted` false, the six catalog fields present, the two lookups `Cascade`, `api_usage` exists with RLS forced.
- [ ] **Step 2:** Run `go test ./internal/migration -run TestRecordLifecycleUpgrade`; expect FAIL.
- [ ] **Step 3:** Write the migration as a PL/pgSQL loop over `sc_catalog.objects` where `physical_schema <> 'sc_setup'`; reuse existing `created_date`/`created_by_id` columns where present (OpportunityHistory, CampaignMember and any others found).
- [ ] **Step 4:** Run the test and `go test ./internal/migration`; expect PASS.
- [ ] **Step 5:** Commit `feat(migration): record lifecycle storage`.

### Task 4: Audit values on the write path

**Files:**
- Create: `internal/records/audit.go`, `internal/records/audit_test.go`
- Modify: `internal/records/write.go` (`insertRecord`, `updateRecord`, `columns`), hooks that write rows directly (campaign totals, quote sync, line-item totals, opportunity history, lead convert)

**Interfaces:**
- Produces: `func stampCreate(p Principal, extra map[string]any, now time.Time)` and `func stampUpdate(p Principal, extra map[string]any, now time.Time)` used by insert/update; `func touchRows(ctx context.Context, db database, p Principal, object string, ids []string) error` for server-side writes (moves `system_modstamp`, and `last_modified_*` only if D30 from Task 1 says so). `now` is the transaction timestamp (`SELECT now()` once per transaction, cached on the `Tx`).

- [ ] **Step 1: Write the failing tests:** `TestAuditOnCreate` (all five set, user fields = principal user, three timestamps equal); `TestAuditOnUpdate` (`CreatedDate` unchanged, last-modified pair and modstamp moved); `TestAuditNotWritable` (client value for each of the five plus `IsDeleted` refused with the Task 1 error code and message, on create and update); `TestAuditOnSystemWrite` (adding a campaign member moves the Campaign's `SystemModstamp`).
- [ ] **Step 2:** Run `go test ./internal/records -run 'TestAudit'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run `go test ./internal/records ./internal/platform -run 'TestAudit|Write|Composite|Collections'`; expect PASS.
- [ ] **Step 5:** Commit `feat(records): server-set audit fields`.

### Task 5: Delete into the bin

**Files:**
- Create: `internal/records/bin.go`, `internal/records/bin_test.go`, `internal/records/bin_reads_test.go`
- Modify: `internal/records/write.go:242-300` (`deleteRecord`, `removeRecord`), `internal/records/sharing_write.go:205` (`dropShares`), `internal/records/hooks.go` (Account `PrepareDelete`)

**Interfaces:**
- Produces in `internal/records`:
  - `type binSet map[string][]string` (object name → ids, root included).
  - `func cascadeSet(ctx context.Context, db database, p Principal, object, id string) (binSet, error)` — set-based, recursive through `Cascade` lookups.
  - `func restoreLinks(ctx context.Context, db database, p Principal, set binSet) ([]Link, error)` with `type Link struct{ Object, ID, Field string }` — rows whose `SetNull` lookup points into the set.
  - `func moveToBin(ctx context.Context, db database, p Principal, root string, set binSet, links []Link) error` — `INSERT … SELECT` deepest first with `is_deleted=true`, then copies the set's `sc_sharing.shares` rows into `sc_bin.shares` (same columns + `delete_root`) when Task 1 says manual shares are restored.
  - `func purgeBin(ctx context.Context, db database, tenant string, limit int) error` — deletes bin rows older than 15 days, at most `limit` roots per call; called from `deleteRecord` with `limit` 100.
- Account gets a `PrepareDelete` hook that collects, before the cascade, the campaigns, quotes and opportunities affected through its Contacts and Opportunities, and afterwards runs `recountCampaigns`, `stopQuoteSync` and line-item cleanups exactly as deleting each one alone would.

- [ ] **Step 1: Write the failing tests:**
  - `TestDeleteMovesToBin`: delete a custom record with a master-detail child and a `SetNull` lookup pointing at it; live rows gone, bin has both with `delete_root` = parent id, `restore_links` names the lookup.
  - `TestDeleteAccountCascades`: Account with 2 Contacts (one a campaign member) and an Opportunity with a line item, a contact role and a synced quote: delete succeeds; all rows in the bin; campaign totals and quote sync match deleting each child alone.
  - `TestDeleteRefusalsUnchanged`: Restrict lookups and existing delete refusals still refuse, and nothing reaches the bin.
  - `TestPurgeBin`: rows with `deleted_date` 16 days ago are removed, 14 days ago kept.
  - `TestDeletedInvisible` (`bin_reads_test.go`): for every recyclable seeded object, create and delete one record, then assert it is absent from SOQL by id and by `IsDeleted = true`, SOSL, list-view reads, a tabular report run, recent items, and the parent's related child subquery.
- [ ] **Step 2:** Run `go test ./internal/records -run 'TestDelete|TestPurgeBin|TestDeletedInvisible'`; expect FAIL.
- [ ] **Step 3:** Implement; `deleteRecord` keeps its checks and hook order, calls `cascadeSet`, `restoreLinks`, `moveToBin` before `removeRecord`, then the existing search, shares and after-hooks, then `purgeBin`.
- [ ] **Step 4:** Run the tests and `go test ./internal/records ./internal/search ./internal/reports ./internal/listviews`; expect PASS.
- [ ] **Step 5:** Commit `feat(records): delete into the recycle bin`.

### Task 6: Undelete and empty

**Files:**
- Create: `internal/records/undelete.go`, `internal/records/undelete_test.go`, `internal/records/undelete_hooks_test.go`
- Modify: `internal/records/hooks.go` (add `Undelete` to `Hook`), `internal/records/service.go`, each file that registers a delete hook (campaign_totals.go, quote*.go, line_item*.go, product.go, pricebook_entry.go, opportunity.go, campaign_status.go)

**Interfaces:**
- Produces:
  - `type BinResult struct{ ID string; Success bool; Err *contract.Problem }`.
  - `func (t *Tx) Undelete(ctx context.Context, ids []string) ([]BinResult, error)` — per id under a savepoint; one result per input id in input order; ids may be 15 or 18 characters.
  - `func (t *Tx) EmptyRecycleBin(ctx context.Context, ids []string) ([]BinResult, error)`.
  - `func (t *Tx) BinRoots(ctx context.Context, limit int, after string) ([]BinRoot, string, error)` with `type BinRoot struct{ ID, Object, Name string; DeletedDate time.Time; DeletedByID string }` — roots the user may restore, newest first, keyset paging.
  - `Hook.Undelete func(ctx context.Context, db database, p Principal, set map[string][]string) error` — runs after rows are live again.
- Access rule: the user may restore or empty a root when they have object Delete permission and would have owner-level access to the row were it live (sharing closure on the bin row's `owner_id`), or Modify All Data. Otherwise the id is answered like an unknown id (Task 1 error).

- [ ] **Step 1: Write the failing tests:**
  - `TestUndeleteRoundTrip`: the Task 5 Account scenario, undeleted: every row back, `restore_links` set back where still null, campaign totals, quote sync, line-item totals, search entries and (per D30) manual shares equal to before delete; `CreatedDate` unchanged, `SystemModstamp` moved.
  - `TestUndeleteRefusals`: cascaded child id alone; record whose non-cascade parent is deleted; unique external ID reused (`DUPLICATE_VALUE`); user without access; id never deleted. Each gets the Task 1 code; a mixed call returns per-id results and restores the good ids.
  - `TestUndeleteAfterSchemaChange`: delete, add a field, drop another field, undelete; row restored with the new field null.
  - `TestEmptyRecycleBin`: emptied roots and their cascaded rows leave the bin; not restorable afterwards.
  - `TestBinRootsVisibility`: owner sees own roots; a Modify All user sees all; another Standard User sees none.
  - `TestEveryDeleteHookHasUndelete` (`undelete_hooks_test.go`): for each registered hook with `BeforeDelete`, `AfterDelete` or `PrepareDelete`, `Undelete` is non-nil.
- [ ] **Step 2:** Run `go test ./internal/records -run 'TestUndelete|TestEmptyRecycleBin|TestBinRoots|TestEveryDeleteHook'`; expect FAIL.
- [ ] **Step 3:** Implement: validate, move rows back top-down with the live column list (catalog columns plus `tenant_id`, `id`, `owner_id` and the audit columns; `is_deleted=false`), apply links, reindex search for the set (Plan 42 helpers), run `Undelete` hooks, bump modstamp.
- [ ] **Step 4:** Run the tests and `go test ./internal/records ./internal/search`; expect PASS.
- [ ] **Step 5:** Commit `feat(records): undelete and empty recycle bin`.

### Task 7: queryAll

**Files:**
- Create: `internal/soql/source_deleted.go`, `internal/soql/source_deleted_test.go`, `internal/platform/http_queryall_test.go`
- Modify: `internal/soql/execute.go:25` (Options), `internal/soql/source.go`, `internal/soql/paging.go` (`locatorPlan`, `pageRows`), `internal/soql/compile.go:124,272`, `internal/platform/http.go` (route), the query handler file (`serveQuery`)

**Interfaces:**
- Produces: `soql.Options.IncludeDeleted bool`; `locatorPlan.IncludeDeleted bool` so `QueryMore` keeps it; base-object source becomes `(SELECT <cols>, false FROM live UNION ALL SELECT <cols>, true FROM bin WHERE deleted_date > now() - interval '15 days')` with `<cols>` the catalog columns plus `tenant_id`, `id`, `owner_id`. Parent paths and child subqueries read live tables only (gap G30 recorded).
- REST: `GET /services/data/v65.0/queryAll?q=` and `GET …/queryAll/{locator}`; `nextRecordsUrl` uses `/queryAll/`.

- [ ] **Step 1: Write the failing tests:** `TestQueryAllIncludesDeleted` (deleted row returned with `IsDeleted` true; `WHERE IsDeleted = true` returns only it; plain `query` never returns it); `TestQueryAllPaging` (batch size 2 over 3 live + 3 deleted rows: two `nextRecordsUrl` under `/queryAll/`, all six ids once); `TestQueryAllSharing` (another user's private deleted record hidden); `TestQueryAllAggregate` (`SELECT COUNT() … WHERE IsDeleted = true`); `TestQueryAllExpiredBin` (a 16-day-old bin row not returned).
- [ ] **Step 2:** Run `go test ./internal/soql ./internal/platform -run 'QueryAll'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests plus `go test ./internal/soql`; expect PASS.
- [ ] **Step 5:** Commit `feat(soql): queryAll over live and deleted rows`.

### Task 8: getUpdated, getDeleted and the partner SOAP endpoint

**Files:**
- Create: `internal/platform/http_lifecycle.go`, `internal/platform/http_lifecycle_test.go`, `internal/platform/http_soap_partner.go`, `internal/platform/http_soap_partner_test.go`, `internal/records/changes.go`
- Modify: `internal/platform/http.go` (routes `sobjects/{Object}/updated`, `sobjects/{Object}/deleted`, `/services/Soap/u/65.0`)

**Interfaces:**
- Produces in `internal/records`: `func (t *Tx) Updated(ctx context.Context, object string, start, end time.Time) ([]string, time.Time, error)` and `func (t *Tx) Deleted(ctx context.Context, object string, start, end time.Time) ([]DeletedRecord, time.Time, time.Time, error)` with `type DeletedRecord struct{ ID string; DeletedDate time.Time }` (returns records, earliestDateAvailable, latestDateCovered). Range validation and rounding per Task 1 testdata.
- SOAP: `undelete`, `emptyRecycleBin`, `getDeleted`, `getUpdated` with envelopes matching `testdata/lifecycle/soap-*.xml`; any other operation → SOAP fault naming it unsupported; session via `http_soap_session.go`.

- [ ] **Step 1: Write the failing tests:** REST shapes equal the testdata shapes (keys and types); range errors match `updated-range-error.json`; only visible records listed; SOAP undelete of two ids (one good, one child id) returns per-id results matching `soap-undelete-response.xml`; an unsupported operation returns a fault; a request without a session is refused before the body is read.
- [ ] **Step 2:** Run `go test ./internal/platform ./internal/records -run 'Updated|Deleted|SoapPartner'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests; expect PASS.
- [ ] **Step 5:** Commit `feat(platform): getUpdated, getDeleted and partner SOAP undelete`.

### Task 9: 15- and 18-character IDs everywhere

**Files:**
- Create: `internal/platform/ids_lifecycle_test.go`
- Modify: whichever input paths the test shows failing

**Interfaces:**
- Consumes: `recordid.Normalize`.

- [ ] **Step 1: Write the failing test** `TestIDFormsEverywhere`, table-driven over: REST read/update/delete path ids, lookup values in create and update bodies, Composite `@{ref}` results used as ids, Collections `ids=`, SOQL `Id = '…'` and `IN (…)` and lookup filters, SOSL `WHERE Id`, list-view filter values, undelete/emptyRecycleBin ids (REST-side helpers and SOAP), `getDeleted` results. Each case is run with the 15-character form and with the 18-character form with an uppercase-swapped suffix; responses must carry the canonical 18-character id.
- [ ] **Step 2:** Run `go test ./internal/platform -run TestIDFormsEverywhere`; expect FAIL on any path that doesn't normalize.
- [ ] **Step 3:** Fix each failing path with `recordid.Normalize`.
- [ ] **Step 4:** Run the test; expect PASS.
- [ ] **Step 5:** Commit `fix(platform): accept 15- and 18-character ids everywhere`.

### Task 10: /limits and Sforce-Limit-Info

**Files:**
- Create: `internal/platform/http_limits.go`, `internal/platform/http_limits_test.go`, `internal/platform/api_usage.go`
- Modify: `internal/platform/http.go` (count after auth for `/services/data/` and `/services/Soap/`; header on REST responses; route `limits`), `cmd/salescompel/admin.go` (`org set --daily-api-requests N`)

**Interfaces:**
- Produces: `func countRequest(ctx context.Context, s *Store, tenant string) (used int64, max int64, err error)` — one upsert into `sc_setup.api_usage` per authenticated request; failure to count never fails the request (logged without values). Header `Sforce-Limit-Info: api-usage=<used>/<max>`. `GET /limits` returns the Task 1 key set with `DailyApiRequests.Max`/`Remaining` real and the rest documented defaults.

- [ ] **Step 1: Write the failing tests:** three requests raise `Remaining` by three; header present on JSON success and error responses; tenants counted separately; `org set --daily-api-requests` changes `Max`; `/limits` keys equal `limits.json` keys.
- [ ] **Step 2:** Run `go test ./internal/platform ./cmd/salescompel -run 'Limits|DailyApi'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests; expect PASS.
- [ ] **Step 5:** Commit `feat(platform): /limits and Sforce-Limit-Info`.

### Task 11: Conditional request headers

**Files:**
- Create: `internal/platform/http_conditional.go`, `internal/platform/http_conditional_test.go`
- Modify: `internal/platform/http_sobject_read.go:27` (`serveRecord`), the update/delete record handlers and the external-ID handlers in `internal/platform/externalid.go`

**Interfaces:**
- Produces: `func recordETag(id string, modstamp time.Time) string`; `func checkPreconditions(r *http.Request, etag string, modstamp time.Time, read bool) (status int)` returning 0, 304 or 412. `GET` responses set `ETag` and `Last-Modified`. 412 body equals `precondition-failed.json`. The modstamp check for `PATCH`/`DELETE` happens inside the write transaction after the row lock.

- [ ] **Step 1: Write the failing test** `TestConditionalMatrix` (plus describe `If-Modified-Since` → 304 if Task 1 shows the tested clients send it): for GET, PATCH and DELETE on a record and by external ID, each of `If-None-Match` (match/no match, `*`), `If-Match` (match/no match), `If-Modified-Since` (before/after), `If-Unmodified-Since` (before/after) gives the expected status; a 412 leaves the record unchanged.
- [ ] **Step 2:** Run `go test ./internal/platform -run TestConditionalMatrix`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the test; expect PASS.
- [ ] **Step 5:** Commit `feat(platform): conditional request headers on records`.

### Task 12: Purge command, candidate recycle-bin endpoints and the Recycle Bin page

**Files:**
- Create: `cmd/salescompel/recyclebin.go`, `cmd/salescompel/recyclebin_test.go`, `internal/platform/http_recyclebin.go`, `internal/platform/http_recyclebin_test.go`, `web/src/records/RecycleBin.vue`, `web/src/records/recycle-bin-state.ts`, `web/src/records/recycle-bin-state.test.ts`
- Modify: `web/src/router.ts`, the user menu component, `web/src/records/DeleteDialog.vue`, every catalog in `locales/`

**Interfaces:**
- Consumes: `Tx.BinRoots`, `Tx.Undelete`, `Tx.EmptyRecycleBin`, `purgeBin`.
- Produces: `salescompel recyclebin purge` (all tenants, batches of 1,000 roots, prints counts only); `GET /services/data/v65.0/candidate/recyclebin?after=` → `{"records":[{id,object,name,deletedDate,deletedById}],"next":…}`; `POST …/candidate/recyclebin/undelete` and `…/empty` with `{"ids":[…]}` → `{"results":[{id,success,errors}]}`.

- [ ] **Step 1: Write the failing tests:** Go tests for the three endpoints (visibility, per-id results) and the purge command (age rule, counts output contains no names); a state test for the page (list, restore success removes the row, a failure shows the localized message for its code, empty asks for confirmation).
- [ ] **Step 2:** Run `go test ./internal/platform ./cmd/salescompel -run 'RecycleBin'` and the web unit test; expect FAIL.
- [ ] **Step 3:** Implement the endpoints, the command, the page (under the user menu; confirmation modal for Empty per `docs/ui-ux.md`) and the DeleteDialog line "The record goes to the Recycle Bin and can be restored for 15 days." in every catalog.
- [ ] **Step 4:** Run the tests, `npm run typecheck` and `npm run build` in `web/`; expect PASS.
- [ ] **Step 5:** Commit `feat(web): Recycle Bin page and purge command`.

### Task 13: OpenAPI and acceptance

**Files:**
- Modify: `api/candidate-openapi.yaml`, its traffic validation test, `compat/clients/node/src/` (new `candidate-lifecycle.ts`, registered in `candidate-acceptance-groups.ts`), the Python and `sf` client steps the harness uses, the Playwright suite (Recycle Bin journey), the coverage list the acceptance parser checks

**Interfaces:**
- Acceptance step names: `records/lifecycle-jsforce`, `records/lifecycle-simple-salesforce`, `records/lifecycle-sf-cli`, `records/limits-and-conditional`, browser `recycle-bin`.

- [ ] **Step 1:** Add `/queryAll`, `/queryAll/{locator}`, `/sobjects/{sObject}/updated`, `/sobjects/{sObject}/deleted`, `/limits`, the three candidate recycle-bin operations, and the `ETag`/conditional headers and `Sforce-Limit-Info` header with `x-source` provenance; run the OpenAPI tests (`go test ./api ./internal/platform -run OpenAPI`).
- [ ] **Step 2:** Write the acceptance steps: JSforce create Account + Contact → delete Account → `conn.queryAll` finds both with `IsDeleted` → `sobject('Account').deleted(start,end)` lists it → raw SOAP `undelete` → `conn.query` finds both; simple-salesforce `query_all(include_deleted=True)`, `Account.updated()`, `Account.deleted()`; `sf data query --all-rows`; `/limits` via `conn.request` and `conn.limitInfo`; conditional GET/PATCH via raw HTTP. Failure notes print only step names, status codes and error codes.
- [ ] **Step 3:** Write the Playwright journey: delete a record, open Recycle Bin, restore, see the record; in each catalog language.
- [ ] **Step 4:** Run the Node type check and `go vet ./...`; do not run the acceptance or Playwright suites locally.
- [ ] **Step 5:** Commit `test(acceptance): record lifecycle journeys`.

### Task 14: Documentation and records

**Files:**
- Modify: `docs/compat/plan-30-record-lifecycle.md` (decisions, gaps, evidence placeholders for CI), `openspec/changes/plan-30-record-lifecycle/`, `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md` (Plan 30 implementation record), `docs/paths/README.md` (Plan 30 landed; Plan 32 unblocked once merged), the operator docs for `recyclebin purge` and `org set --daily-api-requests`, the compatibility page's gap list

- [ ] **Step 1:** Write the records; name every gap (parent paths in `queryAll`, storage-based bin capacity, limit enforcement, audit fields on create, any Task 1 refusal not reproduced).
- [ ] **Step 2:** Run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, `gofmt -l .`, `go vet ./...`; expect clean.
- [ ] **Step 3:** Commit `docs(lifecycle): Plan 30 records`.
