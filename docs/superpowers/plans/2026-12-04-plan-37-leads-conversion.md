# Plan 37 — Leads and conversion Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add Salesforce's Lead object, its read-only LeadStatus values, and one-lead conversion into Account, Contact and an optional Opportunity, through a candidate REST route and a Convert page.

**Architecture:**
- **Storage.** Lead joins the seeded standard objects and LeadStatus the read-only setup objects (the Plan 38 Opportunity/OpportunityStage pattern), with a forward-only migration for existing tenants and a new `PermissionsConvertLeads` system permission (the Plan 43 report-permission pattern).
- **Write rules.** A Lead hook in the `internal/records` hook registry validates `Status`, keeps the conversion fields system-written and makes converted leads immutable.
- **Conversion.** `records.(*Tx).ConvertLead` runs every step through the same `Tx` (`Create`/`Update`) in the request transaction, so permissions, field security, sharing, validation, hooks and history apply as for hand-made records.
- **Surface.** `POST /services/data/v65.0/candidate/leads/{id}/convert`, and in the web app a Leads tab, a status path and a Convert page.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, Vue 3 / TypeScript / Vite, vue-i18n, Playwright, JSforce, Salesforce CLI.

**Spec:** `docs/superpowers/specs/2026-12-04-plan-37-leads-conversion-design.md` (approved 2026-12-04). Brief: `docs/paths/plan-37-leads-conversion.md`. Issue #27.

## Global Constraints

- **Base.** Branch `plan-37-leads-conversion` starts from `main` after Plan 43 merges (it uses Plan 43's strict JSON decoding `internal/jsonstrict` and permission pattern). Plan 30 (claimed) and Plan 40 (claimed) also touch `internal/records` and the record page; whichever merges second rebases.
- **Migrations.** Forward-only with an upgrade test; the number is taken at merge time (`00NN` = next free, `0015` after Plan 43). RLS forced with a tenant policy on every new table.
- **File size.** No source file over 500 lines (`sh scripts/check-file-size.sh`); conversion and Lead hook logic go in new files.
- **DCO.** `git commit -s`; the trailer block holds `Refs #27` above `Signed-off-by`.
- **OpenAPI.** Lead, LeadStatus and the convert route go in `api/candidate-openapi.yaml` with `x-source` provenance; the route is `x-source: candidate`, strict keys (`additionalProperties: false`), and covered by the OpenAPI traffic test.
- **Localization.** Every UI string in all five catalogs in `locales/messages/` (en_US, de, fr, pt_BR, iw; iw is RTL). Status and picklist labels come from describe, never the web code.
- **Acceptance.** CI only. Tasks run focused checks: Go tests for touched packages (one Go test process at a time), `go vet ./...`, `gofmt -l .`, `npm --prefix web test`, `npm --prefix web run build` (runs vue-tsc), `npm --prefix compat/clients/node run check`, file size, `sh scripts/check-dco.sh <base> HEAD`. Never run `scripts/check-candidate-acceptance.sh` or Playwright locally.
- **Clean room.** Values the spec leaves to Task 1 (status table, fields, picklists, profile defaults, OWD, error codes, mapping, Opportunity defaults) come from Task 1's record (D37 rows), never memory. Observation wins over the spec's stated defaults; differences are recorded (spec, "Settled during the builder check").
- **Errors.** Salesforce `[{errorCode, message}]` bodies; messages name labels, never record values or IDs of records the caller can't see.
- **Privacy.** No trial record IDs, org IDs or instance names in any committed file.

## Review Focus

1. **Conversion as a back door.** A user with Convert Leads but without Create on Contact (or Opportunity), or without field edit on a mapped field, gets the same result as creating by hand: refused for missing Create (whole conversion rolled back, no Account left behind), mapped field left empty for missing field edit. (Task 4)
2. **Half-converted leads.** A failure in any step (a validation error on the Contact, a required custom field on Opportunity) leaves no Account, Contact, Opportunity or contact role and the lead unconverted. (Task 4)
3. **Existing records the caller can't see.** A hidden or missing `accountId`/`contactId` returns `INVALID_CROSS_REFERENCE_KEY` with the same message for both, and a `contactId` on another account is refused, without revealing which. (Task 4)
4. **Converted leads stay converted.** Updates, deletes, a second conversion, and writes of `IsConverted`/`Converted*` through REST, Composite, Collections and the web app are all refused; a concurrent second conversion gets the converted-lead error. (Tasks 3 and 4)
5. **Sign-in return to a lead's Convert page.** A signed-out user following `#/r/Lead/<id>/convert` lands back on it after sign-in (the return allowlist in `internal/platform/session_http.go` rejected unknown routes until Plan 43). (Task 6)

---

### Task 1: Observation and compatibility record

**Files:**
- Create: `docs/compat/plan-37-leads-conversion.md`
- Create: `openspec/changes/plan-37-leads-conversion/{proposal.md,design.md,tasks.md,specs/leads/spec.md}` (layout of `openspec/changes/plan-38-opportunities/`)

**Interfaces:**
- Produces the D37/G37 record later tasks read, with these exact headings:
  - **D37-01 LeadStatus table:** ApiName, MasterLabel, SortOrder, IsDefault, IsConverted, active.
  - **D37-02 Lead fields:** API name, label, type, length/precision, required, createable, updateable — for every field the spec's Objects section lists.
  - **D37-03 Picklists:** Salutation, LeadSource, Industry, Rating.
  - **D37-04 Defaults:** Lead OWD in a new org; Lead object permissions and `PermissionsConvertLeads` for System Administrator, Standard User, Read Only, Minimum Access.
  - **D37-05 Error codes and messages:** updating or deleting a converted lead; converting a converted lead; a non-converted `convertedStatus`; missing Convert Leads; `contactId` without `accountId`; `contactId` on another account; hidden/missing `accountId`.
  - **D37-06 Field mapping:** Lead → Account, Contact, Opportunity, including which address fields map to billing/mailing, and `overwriteLeadSource`.
  - **D37-07 Opportunity defaults on conversion:** Name, StageName, CloseDate, contact role (Role and IsPrimary).
  - **D37-08 Field security on conversion:** what happens to a mapped field the converting user can't edit.
  - **G37-01** SOAP `convertLead` and Apex; **G37-02** bulk conversion; **G37-03** custom field mapping; **G37-04** duplicate matching; **G37-05** queues as owners; **G37-06** transfer access level; **G37-07** fiscal-quarter close date.

- [ ] **Step 1: Review Salesforce release notes** since Plan 38 for Lead, LeadStatus and lead conversion; record under "Changelog review".
- [ ] **Step 2: Observe or document each D37 item** on the trial org with unmodified clients (JSforce `conn.soap.convertLead` may be used to observe behaviour; the CLI; Setup screens), per `CLEAN_ROOM.md`. Mark rows `observed`, `documented` or `assumed` with a source. Captures with IDs stay in the private workspace. This task never blocks the plan.
- [ ] **Step 3: Write the openspec change** restating the spec and listing Tasks 2–8.
- [ ] **Step 4: Commit** — `git commit -s -m "docs: Plan 37 observation record and openspec change" -m "Refs #27"`.

### Task 2: Catalog, storage, permissions, layout and migration

**Files:**
- Create: `internal/metadata/seed_lead.go` (`LeadObjects() []Object`: Lead, prefix `00Q`, Searchable)
- Create: `internal/metadata/seed_lead_statuses.go` (`LeadStatuses() []LeadStatus` from D37-01; `SeedTenant` inserts them)
- Modify: `internal/metadata/seed.go` (`StandardObjects` appends Lead after the Opportunity objects; `seedProfiles` grants from D37-04)
- Modify: `internal/metadata/seed_setup.go` (`SetupObjects` appends LeadStatus)
- Modify: `internal/policy/permissions.go` (`SystemPerms.ConvertLeads`; LeadStatus readable by every API user, like OpportunityStage in `setupObjectAccess`), `internal/policy/load.go`
- Modify: `internal/layout/body.go`, `internal/layout/seed.go` (`DefaultBody("Lead")`, compact layout)
- Modify: the Plan 42 default list views seed (Lead: "All Open Leads" = `IsConverted = false`)
- Create: `internal/migration/migrations/00NN_leads.sql`; Modify: `internal/migration/migrate.go`
- Modify: `api/candidate-openapi.yaml`
- Test: `internal/metadata/seed_lead_test.go`, `internal/migration/leads_test.go`, `internal/platform/lead_catalog_test.go`, `internal/policy/permissions_test.go`

**Interfaces:**
- Consumes: D37-01–04.
- Produces: catalog objects `Lead` and `LeadStatus`; Lead fields per D37-02 with `IsConverted`, `ConvertedDate`, `ConvertedAccountId`, `ConvertedContactId`, `ConvertedOpportunityId` neither createable nor updateable; `Status` a picklist of every active status from `LeadStatuses()`, defaulting to the `IsDefault` one (Task 3 refuses converted values outside conversion); `type LeadStatus struct{ APIName, Label string; SortOrder int; IsDefault, IsConverted, IsActive bool }`; `policy.SystemPerms.ConvertLeads bool` (column `permissions_convert_leads`, describe/UserInfo/setup display like Plan 43's five).

- [ ] **Step 1: Write failing tests:**
  - `TestLeadSeed`: Lead's fields, types and flags equal D37-02; picklists equal D37-03; exactly one default and at least one converted status.
  - `TestLeadProfileDefaults` (platform): each seeded profile's Lead grants and ConvertLeads equal D37-04; LeadStatus readable by Minimum Access with API Enabled.
  - `TestLeadsUpgrade` (migration): a tenant created before the migration gains Lead, LeadStatus rows, grants, layouts, the list view and OWD; existing data and grants unchanged; re-running is a no-op; RLS forced on new tables.
  - `TestLeadCatalogQueries`: `SELECT ApiName, IsConverted FROM LeadStatus ORDER BY SortOrder` returns D37-01; describe of Lead marks the conversion fields read-only.
- [ ] **Step 2: Run them** — `go test -p 1 ./internal/metadata/ ./internal/migration/ ./internal/policy/ ./internal/platform/ -run 'Lead'` — FAIL.
- [ ] **Step 3: Implement** the seeds, permission, layout, list view and migration, following `seed_opportunity.go`, `seed_opportunity_stages.go`, migration `0011_opportunity_stages.sql` and Plan 43's `0014_reports_dashboards.sql` permission columns.
- [ ] **Step 4: Run the tests** — PASS; also `go vet ./...`, `gofmt -l .`.
- [ ] **Step 5: Commit** — `feat: Lead and LeadStatus catalog, Convert Leads permission`.

### Task 3: Lead write hook

**Files:**
- Create: `internal/records/lead.go` (`registerHook("Lead", …)`)
- Test: `internal/platform/lead_write_test.go`

**Interfaces:**
- Consumes: the hook registry (`internal/records/hooks.go`), Task 2's catalog.
- Produces: `func markConverted(ctx context.Context, db database, p Principal, leadID string, status string, accountID, contactID string, opportunityID *string) error` in `internal/records/lead.go`, the only writer of the conversion fields (used by Task 4).

- [ ] **Step 1: Write failing tests** (`TestLeadWrites`):
  - create without `Status` stores the default status; an inactive, unknown or converted `Status` on create or update is refused with D37-05's code;
  - writing any `IsConverted`/`Converted*` field is refused like other non-updateable fields;
  - after `markConverted`, update and delete of the lead are refused with D37-05's code — through `Tx`, REST PATCH/DELETE, Composite and Collections;
  - `Name` reads as FirstName + " " + LastName (or LastName alone).
- [ ] **Step 2: Run** — `go test -p 1 ./internal/platform/ -run TestLeadWrites` — FAIL.
- [ ] **Step 3: Implement** the hook and `markConverted` (it locks the lead row `FOR UPDATE`, refuses an already converted lead, and writes the fields directly).
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** — `feat: Lead write rules and converted leads`.

### Task 4: Conversion service

**Files:**
- Create: `internal/records/lead_convert.go`, `internal/records/lead_mapping.go` (the D37-06 table as data)
- Test: `internal/platform/lead_convert_test.go`, `internal/platform/lead_convert_access_test.go`

**Interfaces:**
- Consumes: Task 3's `markConverted`, `Tx.Create/Update`, `recordAccess`.
- Produces:
  ```go
  type ConvertRequest struct {
      LeadID, ConvertedStatus, AccountID, ContactID, OpportunityName, OwnerID string
      DoNotCreateOpportunity, OverwriteLeadSource bool
  }
  type ConvertResult struct {
      LeadID, AccountID, ContactID string
      OpportunityID *string
  }
  func (t *Tx) ConvertLead(ctx context.Context, req ConvertRequest) (ConvertResult, error)
  ```

- [ ] **Step 1: Write failing tests** (System Administrator and a Standard User peer, using the Plan 38 test helpers `sharingUser`, `setOWD`, `createAs`, `wantCode`):
  - `TestConvertNewRecords`: creates Account, Contact (on that account) and Opportunity with D37-06 mapping and D37-07 defaults, primary contact role, lead marked converted with the three IDs and `ConvertedDate` today; result IDs match.
  - `TestConvertExistingAccountAndContact` and `TestConvertDoNotCreateOpportunity` (`OpportunityID` nil, no opportunity row).
  - `TestConvertAccess`: missing ConvertLeads → D37-05 code; lead hidden → `NOT_FOUND`; lead read-only by sharing → `INSUFFICIENT_ACCESS_OR_READONLY`; hidden and missing `accountId` give identical `INVALID_CROSS_REFERENCE_KEY` errors; `contactId` without `accountId` and on another account refused (D37-05); missing Create on Contact refuses the whole conversion.
  - `TestConvertFieldSecurity`: a mapped field the user can't edit on Contact (e.g. `Title`) is empty on the new contact and the conversion succeeds; a lead field the user can't read is not copied.
  - `TestConvertRollsBack`: a failure on the Opportunity step (an administrator adds a required custom field to Opportunity that the mapping doesn't fill, through the schema admin API) leaves no Account/Contact/Opportunity/role rows and the lead unconverted.
  - `TestConvertTwice`: second conversion and a non-converted `ConvertedStatus` refused (D37-05); two concurrent conversions: exactly one succeeds.
- [ ] **Step 2: Run** — `go test -p 1 ./internal/platform/ -run TestConvert` — FAIL.
- [ ] **Step 3: Implement** `ConvertLead`: validate the request (status exists and is converted; contact needs account) before any write; check ConvertLeads and lead Edit (`requireAccess`); read the lead as the caller; for existing records check Read (account) / Edit (contact) via `recordAccess` and the contact's `AccountId`; build each new record's data from `lead_mapping.go`, dropping fields the caller can't edit (`p.Perms.Field`); `Create` Account, Contact, Opportunity and the contact role through `t`; update an existing contact's `LeadSource` only with `OverwriteLeadSource`; then `markConverted`. All in the caller's transaction; no savepoint swallowing.
- [ ] **Step 4: Run** — PASS; `go vet ./...`.
- [ ] **Step 5: Commit** — `feat: lead conversion service`.

### Task 5: Convert route and OpenAPI

**Files:**
- Create: `internal/platform/http_leads.go` (dispatch `candidate/leads/{id}/convert`, wired like `http_reports.go`)
- Modify: `api/candidate-openapi.yaml` (`LeadConvertRequest`, `LeadConvertResult`, the route), `compat/clients/node/src/candidate-openapi-*.ts` traffic inventory
- Test: `internal/platform/http_leads_test.go`, the OpenAPI traffic test

**Interfaces:**
- Consumes: `Tx.ConvertLead`, `internal/jsonstrict`.
- Produces: `POST /services/data/v65.0/candidate/leads/{id}/convert`, body `{"convertedStatus", "accountId", "contactId", "opportunityName", "doNotCreateOpportunity", "ownerId", "overwriteLeadSource"}` (only `convertedStatus` required), 200 `{"leadId","accountId","contactId","opportunityId"}` (`opportunityId` null when not created).

- [ ] **Step 1: Write failing tests** `TestHTTPLeadConvert`: 200 with the result; unknown or wrong-case key → 400 `JSON_PARSER_ERROR`; missing `convertedStatus` → 400; hidden lead → 404; GET → 405; unauthenticated → 401; errors use the `[{errorCode, message}]` shape.
- [ ] **Step 2: Run** — FAIL. **Step 3: Implement.** **Step 4: Run** — PASS, plus `npm --prefix compat/clients/node run check`.
- [ ] **Step 5: Commit** — `feat: candidate lead convert route`.

### Task 6: Web app

**Files:**
- Modify: `web/src/app/navigation.ts`, `web/src/app/routes.ts` (Leads tab opens the live list; route `r/Lead/:id/convert`)
- Modify: `internal/platform/session_http.go` (`sessionRoutes` accepts `#/r/<Object>/<id>/convert`) and its test
- Modify: `web/src/records/SalesPath.vue`, `web/src/records/path-state.ts` (Lead mode: steps from LeadStatus active non-converted values; no converted step; status change writes `Status`)
- Create: `web/src/records/LeadConvert.vue`, `web/src/records/lead-convert-state.ts`
- Modify: `web/src/records/RecordView.vue` (Convert button; converted-lead banner with links, no edit actions)
- Modify: every catalog in `locales/messages/` (keys under `lead.*`)
- Test: `web/test/lead-convert-state.test.ts`, `web/test/lead-path.test.ts`, `internal/platform/session_http_test.go`

**Interfaces:**
- Consumes: Task 5's route, describe, Plan 36's lookup field for existing account/contact. Convert visibility comes from describe (`createable` on Account, Contact and Opportunity) and the ConvertLeads permission exposed by Task 2 to the web app the way Plan 43 exposes report permissions (`candidate/analytics/permissions` gains `convertLeads`, or a sibling route — implementer's choice, documented in OpenAPI).
- Produces: `class LeadConvertState { load(leadId: string): Promise<void>; body(): LeadConvertRequest; submit(): Promise<LeadConvertResult> }`.

- [ ] **Step 1: Write failing tests:**
  - state: defaults (account name = Company, opportunity name = Company, status = the single converted status, owner = current user); "Don't create an opportunity" and missing Opportunity create send `doNotCreateOpportunity: true` and hide the section; choosing an existing contact requires an account; server errors are shown verbatim; a stale submit can't overwrite a newer result.
  - path: Lead path lists only active non-converted statuses in SortOrder, RTL mirrored, keyboard reachable.
  - render: Convert button absent for converted leads, without ConvertLeads, or without Create on Account or Contact; converted banner links to the three records; all selects and inputs have labels (`aria-label` on selects, as Plan 43's `analytics-select-labels.test.ts`).
  - session: `#/r/Lead/00Q000000000001AAA/convert` is an accepted return route; `#/r/Lead/x/convert/y` is not.
- [ ] **Step 2: Run** — `npm --prefix web test` and the session Go test — FAIL.
- [ ] **Step 3: Implement**, strings in all five catalogs.
- [ ] **Step 4: Run** — PASS; `npm --prefix web run build`.
- [ ] **Step 5: Commit** — `feat: Leads tab, status path and Convert page`.

### Task 7: Black-box acceptance

**Files:**
- Create: `compat/clients/node/src/candidate-leads.ts` (`leadFlows`, shape of `candidate-reports.ts`, labelled owner-aware cleanup)
- Modify: `compat/clients/node/src/candidate-oauth-worker.ts`, `candidate-acceptance-contract.ts` (`requiredCoverage.oauth`), `candidate-acceptance-browser-coverage.ts`
- Create: `web/test/leads.spec.ts`
- Test: `compat/clients/node/test/candidate-leads.test.ts` (helpers only)

- [ ] **Step 1: Write the flows:** as System Administrator and as a Standard User, create a lead, convert it through the route, then read Account, Contact, Opportunity, the contact role and the lead's conversion fields back through JSforce SOQL as the same user and compare exactly; a Read Only user's conversion is refused; updating the converted lead through JSforce fails with D37-05's code. Restore every setting changed in `finally`.
- [ ] **Step 2: Write the browser journey** "lead conversion journey": sign in at `#/r/Lead/<id>/convert`, keep defaults, convert, follow the link to the new opportunity, check its name and primary contact. Select options by value (`selectOption({ value })`), wait on responses registered before the action, no sleeps, no hard-coded IDs.
- [ ] **Step 3: Register** flows and journey in the coverage contracts and their unit tests.
- [ ] **Step 4: Run** `npm --prefix compat/clients/node run check`, `npm --prefix web run build` — PASS (flows themselves run in CI).
- [ ] **Step 5: Commit** — `test: lead conversion acceptance`.

### Task 8: Documentation and coordination

**Files:**
- Modify: `docs/compat/plan-37-leads-conversion.md` (implementation record, gaps G37-*, evidence IDs), `README.md` (Plan 37 paragraph like Plan 43's), `docs/compat/ui/navigation-inventory.md` (Leads tab live), `docs/paths/plan-41-campaigns.md` (Lead exists since Plan 37), `openspec/changes/plan-37-leads-conversion/tasks.md`

- [ ] **Step 1: Write the docs** from what shipped (check claims against code). **Step 2:** `npm --prefix compat/clients/node run check`, file size, DCO. **Step 3: Commit** — `docs: Plan 37 compatibility record and README`.
