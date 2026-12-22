# Plan 78 — Person Accounts Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A tenant can turn on person accounts, and a person account is one Account, with a hidden Contact kept in step, on every API, in the app, the dry run, the load and the export.

**Architecture:** Person fields are real columns on `public.accounts`, listed in the catalog snapshot only when `sc_catalog.settings.person_accounts` is on (the multi-currency pattern, `internal/metadata/currency.go`). The Account record hook writes the hidden Contact in the same transaction; direct writes to a person Contact are refused. Everything that reads columns (SOQL, reports, formulas, flows, search) works unchanged.

**Tech Stack:** Go, PostgreSQL 17 (pgx), Vue 3 + TypeScript (`web/`), Node acceptance clients (`compat/clients/node`).

**Spec:** [docs/superpowers/specs/2026-12-21-plan-78-person-accounts-design.md](../specs/2026-12-21-plan-78-person-accounts-design.md). Decision numbers D78-xx below are the spec's.

## Global Constraints

- Branch `plan-78-person-accounts`; every commit `git commit -s`; code reaches `main` only by a PR that passes `gate`, saying `Closes #140`.
- Migration file `internal/migration/migrations/0043_person_accounts.sql`; renumber at merge to the next after `main`'s latest (CONTRIBUTING.md, "Migration numbers").
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- No wall-clock limits in tests (AGENTS.md, "Timing in tests"); no `t.Skip` outside DB-URL-unset guards; no top-level test name reused across packages.
- Enabling can't be undone; running it again changes nothing (D78-01).
- Until enabled, no person field, `IsPersonAccount`, `PersonContactId` or `IsPersonType` appears in describe, and every person-account path answers `FEATURENOTENABLED` (D78-01).
- `X__c` on Contact appears on Account as `X__pc` (D78-03).
- Dry-run reason code is exactly `person-accounts-disabled` (D78-14).
- UI work follows `docs/ui-ux.md`; every new string in all `locales/messages/` catalogs.
- CLEAN_ROOM.md: observe a scratch org through public APIs only.
- Local DB: a PostgreSQL 17 container `sc-p78-pg` on `127.0.0.1:55478` with roles `salescompel_owner`, `salescompel_records`, `salescompel_identity` and logins `rt_records`, `rt_identity`; tests run with `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` set. Full acceptance runs in CI only.

## Review Focus

1. **A write path that bypasses the Account hook** (Bulk upsert by external id, Composite Tree, flow Update Records, workflow field update, load) leaves the person Contact stale. Expect the Contact to match after every path → `TestPersonAccountEveryWritePath` (Task 7).
2. **Upsert by external id that creates a person account** must create the Contact once, and a second upsert must update it, not create another → `TestPersonAccountUpsertCreatesOneContact` (Task 5).
3. **A rolled-back Account write** (validation rule, trigger-stage error, all-or-none Collections failure) must leave no orphan Contact → `TestPersonAccountRollbackLeavesNoContact` (Task 5).
4. **Owner transfer of a person account** moves the Contact owner, and sharing recomputation respects the configured sharing model → `TestPersonAccountOwnerTransfer` (Task 5).
5. **A load where the person Contact row comes before its Account row, or has no Account row** is reported, not silently created as a business Contact → `TestLoadPersonContactWithoutAccount` (Task 11).

---

### Task 1: Observation and compatibility record

**Files:**
- Create: `docs/compat/plan-78-person-accounts.md`
- Create: `compat/fixtures/plan-78/` (captured JSON and CSV, redacted)

**Interfaces:**
- Produces: decisions D78-01 … D78-16 with status `observed`, `documented` or `assumed`, and gaps G78-xx, which later tasks cite.

- [ ] **Step 1:** Create a scratch org with feature `PersonAccounts` from a Developer Edition Dev Hub. If none can be had, write "no org; documentation only" at the top of the record and mark every row below `assumed` or `documented`.
- [ ] **Step 2:** Capture the six observations in the spec's "Task 1" list. Store each response under `compat/fixtures/plan-78/` with ids and names replaced.
- [ ] **Step 3:** Fill the record: sources table (public URLs read, date), decisions table D78-01 … D78-16 with status, and gaps G78-01 onward (one per "Not in this plan" item, plus G77-14 carried over).
- [ ] **Step 4:** Where an observation contradicts the spec (for example Contact automation runs for the person Contact, or SOQL on Contact hides person contacts), change the spec's line and the affected task's test here, before any code.
- [ ] **Step 5:** Commit: `docs(plan-78): observation and compatibility record`.

### Task 2: Migration and upgrade test

**Files:**
- Create: `internal/migration/migrations/0043_person_accounts.sql`
- Create: `internal/migration/person_accounts_test.go`

**Interfaces:**
- Produces columns: `sc_catalog.settings.person_accounts boolean NOT NULL DEFAULT false`; on `public.accounts` and its bin table: `is_person_account boolean NOT NULL DEFAULT false`, `person_contact_id varchar(18)`, `first_name`, `last_name`, `salutation`, `person_email`, `person_mobile_phone`, `person_home_phone`, `person_other_phone`, `person_birthdate date`, `person_title`, `person_department`, `person_lead_source`, `person_has_opted_out_of_email boolean`, `person_do_not_call boolean`, `person_mailing_street`, `_city`, `_state`, `_postal_code`, `_country`; on `public.contacts` and its bin table: `is_person_account boolean NOT NULL DEFAULT false`; on `sc_setup.record_types`: `is_person_type boolean NOT NULL DEFAULT false`. Unique index `ux_accounts_person_contact` on `(tenant_id, person_contact_id) WHERE person_contact_id IS NOT NULL`; check `ck_accounts_person` `(is_person_account) = (person_contact_id IS NOT NULL)`. Text lengths match the Contact columns they mirror.

- [ ] **Step 1: Write the failing test** `TestPersonAccountsMigration`: after migrating, every column above exists with its type and default, the index and check exist, and `settings.person_accounts` is false for a tenant provisioned before and after the migration. Extend the oldest-tenant comparison so `TestOldestTenantMatchesNewTenant` still passes.
- [ ] **Step 2:** Run `go test ./internal/migration -run 'TestPersonAccountsMigration|TestOldestTenantMatchesNewTenant' -p 1`. Expected: FAIL (columns missing).
- [ ] **Step 3:** Write the migration (forward only; grants to `salescompel_records` as the neighbouring migrations do).
- [ ] **Step 4:** Run the same command. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): person accounts migration`.

### Task 3: Catalog snapshot

**Files:**
- Create: `internal/metadata/person_accounts.go`
- Modify: `internal/metadata/catalog.go` (read `s.person_accounts` with `multi_currency`; call `loadPersonAccounts`)
- Modify: `internal/metadata/model.go` (`Snapshot.PersonAccounts bool`)
- Test: `internal/metadata/person_accounts_test.go`

**Interfaces:**
- Produces: `Snapshot.PersonAccounts bool`; `func loadPersonAccounts(s *Snapshot)`; `func PersonFieldMap(s Snapshot) []PersonField` where `type PersonField struct{ Account, Contact string }` lists every Account person field and the Contact field it mirrors, including `X__pc` → `X__c`; `const PersonRecordTypeName = "PersonAccount"`.

Field map (Account → Contact): `FirstName→FirstName`, `LastName→LastName`, `Salutation→Salutation`, `PersonEmail→Email`, `PersonMobilePhone→MobilePhone`, `PersonHomePhone→HomePhone`, `PersonOtherPhone→OtherPhone`, `PersonBirthdate→Birthdate`, `PersonTitle→Title`, `PersonDepartment→Department`, `PersonLeadSource→LeadSource`, `PersonHasOptedOutOfEmail→HasOptedOutOfEmail`, `PersonDoNotCall→DoNotCall`, `PersonMailingAddress` (compound, five parts) `→MailingAddress`. Include a pair only when the Contact field exists in the snapshot.

- [ ] **Step 1: Write the failing tests.** `TestSnapshotWithoutPersonAccounts`: Account has no `IsPersonAccount`, `PersonContactId` or person field; Contact has no `IsPersonAccount`; RecordType has no `IsPersonType`. `TestSnapshotWithPersonAccounts`: with the flag set, those fields exist; `IsPersonAccount` and `PersonContactId` are not createable or updateable; `PersonContactId` references Contact; Account `Name` remains createable and updateable for business records (D78-03); a Contact custom field `Tier__c` yields Account `Tier__pc` with column `<contact column>_pc`; `PersonFieldMap` returns `{Tier__pc, Tier__c}` among the pairs.
- [ ] **Step 2:** Run `go test ./internal/metadata -run TestSnapshot.*PersonAccounts -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement `loadPersonAccounts` after `loadCurrencies`, adding fields to the in-memory snapshot only (the stored catalog never holds them, as for currency).
- [ ] **Step 4:** Run the tests. Expected: PASS. Also `go test ./internal/metadata -p 1`.
- [ ] **Step 5:** Commit: `feat(plan-78): person fields in the catalog snapshot`.

### Task 4: Turning it on, and `__pc` columns

**Files:**
- Create: `internal/metadata/person_accounts_enable.go`
- Modify: `internal/metadata/admin_tx.go` (`createFieldTx`, `DeleteFieldTx`: for Contact, add or drop the `_pc` column on accounts and its bin table when the setting is on)
- Create: `cmd/salescompel/person_accounts.go`; modify `cmd/salescompel/main.go` (`case "person-accounts"`)
- Modify: `internal/platform/store.go` (`func (s *Store) EnablePersonAccounts(ctx context.Context, tenant string) error`)
- Test: `internal/metadata/person_accounts_enable_test.go`, `cmd/salescompel/person_accounts_test.go`

**Interfaces:**
- Produces: `func EnablePersonAccounts(ctx context.Context, p *pgxpool.Pool, tenant string) error`, `func EnablePersonAccountsTx(ctx context.Context, tx pgx.Tx, tenant string) error`; error `ErrContactSharingNotParent` with message `Person accounts require Contact sharing controlled by parent or both Account and Contact private.`; usage text `usage: salescompel person-accounts enable --tenant TENANT`.

- [ ] **Step 1: Write the failing tests.** `TestEnablePersonAccounts`: with Contact `ControlledByParent`, enable sets the flag, creates active Account record types `PersonAccount` (`is_person_type` true) and `Business_Account` (only if Account had none), makes both visible to the System Administrator profile with Business as default, adds `_pc` columns for existing Contact custom fields, and bumps the catalog revision. `TestEnablePersonAccountsTwice`: second call changes nothing (same record type ids, same revision). `TestEnablePersonAccountsPrivatePair`: both private succeeds. `TestEnablePersonAccountsNeedsParentSharing`: Account public and Contact private, or Contact `Read` → `ErrContactSharingNotParent`, nothing changed. `TestContactCustomFieldAddsPC`: after enabling, creating Contact `Tier__c` adds the accounts column and Account `Tier__pc`; deleting it drops both. `TestPersonAccountsCommandUsage`: wrong args return the usage text.
- [ ] **Step 2:** Run `go test ./internal/metadata ./cmd/salescompel -run 'PersonAccounts|ContactCustomFieldAddsPC' -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement, modelled on `EnableMultiCurrencyTx` (lock the settings row `FOR UPDATE`, return early when already on).
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): enable person accounts`.

### Task 5: Account hook and the person Contact

**Files:**
- Create: `internal/records/person_account.go`, `internal/records/person_account_contact.go`
- Modify: `internal/records/bin_cascade.go:136` (register the composed Account hook from `person_account.go` instead)
- Modify: `internal/records/campaign_people.go:11-15` (compose the Contact hook with `personContactGuard`)
- Test: `internal/records/person_account_test.go`

**Interfaces:**
- Consumes: `metadata.PersonFieldMap`, `Snapshot.PersonAccounts`.
- Produces: `func accountBefore(ctx, db, p, op, id, data, extra) error` (runs `accountTree.before`, then `personAccountBefore`); `func accountAfter(ctx, db, p, op, id, before, data) error` (writes the Contact); `func personContactGuard(ctx, db, p, op, id, data, extra) error`; `func isPersonRecordType(ctx, db, p, id string) (bool, error)`; context key `personMirrorKey{}` that lets `accountAfter`'s Contact write past the guard.

Rules: kind comes from `RecordTypeId` (a person type → person); `IsPersonAccount` and `PersonContactId` are never caller-written; on a person account `Name` is refused and generated from first, middle, last and suffix where present, excluding salutation; a business account with any person field → `INVALID_FIELD_FOR_INSERT_UPDATE` naming the field; changing `RecordTypeId` between kinds → refused (error text from Task 1); the Contact gets mapped fields, `AccountId`, `OwnerId`, `CurrencyIsoCode` (when multi-currency), `IsPersonAccount` true, and is written without Contact automation; a business Contact's `AccountId` can't be a person account; tenant without the setting → `FEATURENOTENABLED` for any person record type.

- [ ] **Step 1: Write the failing tests** (database tests in `internal/records`): `TestPersonAccountCreateMakesContact` (one Contact, fields equal, `PersonContactId` set, both `IsPersonAccount`); `TestPersonAccountUpdateMirrors` (change `PersonEmail` and `Tier__pc` → Contact `Email`, `Tier__c`); `TestPersonAccountNameNotWritable` (reject explicit Name, generate Ada Smith for Dr. Ada Smith, allow business Name writes); `TestBusinessAccountRefusesPersonFields`; `TestPersonAccountKindChangeRefused`; `TestPersonContactDirectWriteRefused` (update and create through the record service); `TestBusinessContactCannotJoinPersonAccount`; `TestPersonAccountUpsertCreatesOneContact` (Review Focus 2); `TestPersonAccountRollbackLeavesNoContact` (Review Focus 3: a validation rule fails the Account after the hook → no Contact row); `TestPersonAccountOwnerTransfer` (Review Focus 4, verify both owners and sharing under ControlledByParent and under both private); `TestPersonAccountNotEnabled`.
- [ ] **Step 2:** Run `go test ./internal/records -run 'PersonAccount|PersonContact|BusinessAccount|BusinessContact' -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement. Keep each file under 500 lines.
- [ ] **Step 4:** Run the tests, then `go test ./internal/records -p 1`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): the Account writes its person Contact`.

### Task 6: Delete and undelete

**Files:**
- Modify: `internal/records/person_account.go` (`BeforeDelete` on Contact refuses a person Contact unless the Account cascade removes it)
- Test: `internal/records/person_account_bin_test.go`

**Interfaces:**
- Consumes: Task 5's hooks and the existing cascade (`bin_cascade.go`).

- [ ] **Step 1: Write the failing tests.** `TestPersonAccountDeleteTakesContact` (both in the bin); `TestPersonContactDeleteRefused` (error from Task 1); `TestPersonAccountUndeleteRestoresContact` (both live, `PersonContactId` unchanged); `TestPersonAccountEmptyBin` (both purged).
- [ ] **Step 2:** Run `go test ./internal/records -run 'PersonAccount.*(Delete|Undelete|EmptyBin)|PersonContactDelete' -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): delete and undelete person accounts`.

### Task 7: Every write path, references and reads

**Files:**
- Test: `internal/platform/person_accounts_test.go` (split by path if over 500 lines)
- Modify: `internal/records/search_sync.go` (index a person Contact only as its Account, per Task 1)

**Interfaces:**
- Consumes: `Store.EnablePersonAccounts`; the existing REST, Composite, Collections, Composite Tree, Bulk API 2.0, flow and workflow test helpers in `internal/platform`.

- [ ] **Step 1: Write the failing tests.** `TestPersonAccountEveryWritePath` (Review Focus 1): create then update a person account through REST, Composite, Collections (all-or-none and partial), Composite Tree, Bulk ingest insert and upsert, an active after-save flow's Update Records and a workflow field update; after each, the Contact matches the Account. `TestPersonAccountReferences`: a CampaignMember, an OpportunityContactRole and a Task with `WhoId` take `PersonContactId` and read back. `TestPersonAccountReads`: SOQL on Account returns person fields and filters on `PersonEmail`; SOQL on Contact returns the person Contact with `IsPersonAccount` true (or not, per Task 1); describe matches Task 3; SOSL for the person's email returns the Account once; a report on Accounts with a `PersonEmail` column and filter returns the person account.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'TestPersonAccount' -p 1`. Expected: FAIL on the search assertion and any path the hook misses.
- [ ] **Step 3:** Fix what fails in the record service or `search_sync.go`, not in the tests.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `test(plan-78): person accounts on every write path`.

### Task 8: Lead conversion

**Files:**
- Modify: `internal/records/lead_convert.go` (choose the person path), `internal/records/lead_mapping.go` (Lead → person field mapping)
- Modify: Lead `Company` required check (where it lives in `internal/records/lead.go`): optional when the setting is on, per Task 1
- Test: `internal/records/lead_convert_person_test.go`

**Interfaces:**
- Consumes: Task 5 (creating a person Account creates its Contact).
- Produces: the conversion result's `ContactID` is the person Contact id.

- [ ] **Step 1: Write the failing tests.** `TestConvertLeadToPersonAccount` (blank `Company`: new person account with the Lead's name, email, phones, address and mapped custom fields; `ConvertedContactId` = `PersonContactId`; campaign members and activities moved to it); `TestConvertLeadWithCompanyStaysBusiness`; `TestConvertLeadIntoExistingPersonAccount` (attaches, no new Contact); `TestConvertLeadPersonWithoutSetting` (setting off: blank `Company` refused as today).
- [ ] **Step 2:** Run `go test ./internal/records -run 'TestConvertLead.*Person|TestConvertLeadWithCompanyStaysBusiness' -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests and `go test ./internal/records -run TestConvertLead -p 1`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): convert leads into person accounts`.

### Task 9: Dry run

**Files:**
- Modify: `internal/dryrun/codes.go` (code and message), `internal/dryrun/data.go` (count and block), `docs/migration/dry-run-codes.md`
- Modify: `internal/demand/map.json` (`"person-accounts-disabled": "4"` under `codes`)
- Test: `internal/dryrun/person_accounts_test.go`, fixtures under `internal/dryrun/testdata/person-accounts/`

**Interfaces:**
- Produces: code `person-accounts-disabled`, severity Blocker, message `The export has person accounts, and person accounts are not turned on. Run: salescompel person-accounts enable --tenant <tenant>`.

- [ ] **Step 1: Write the failing tests.** `TestDryRunPersonAccountsDisabled` (Account CSV with `IsPersonAccount` true, target without the setting → one blocker item with the count); `TestDryRunPersonAccountsEnabled` (same bundle, setting on → no blocker, person accounts counted, `__pc` columns resolve to fields); the existing test that every code is classified in `map.json` passes.
- [ ] **Step 2:** Run `go test ./internal/dryrun ./internal/demand -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): person accounts in the dry run`.

### Task 10: Load, export and reconciliation

**Files:**
- Modify: `internal/load/records.go` (`objectLoad.row`: skip person Contact rows), `internal/load/idmap.go` (bind a skipped Contact's source id to the new `PersonContactId` with `IDMap.Bind`), `internal/load/plan.go` (Account before Contact, already true; assert it)
- Modify: `internal/reconcile` (count person accounts on both objects)
- Test: `internal/load/person_accounts_test.go`

**Interfaces:**
- Consumes: `IDMap.Bind(ctx, tx, sourceID, "Contact", targetID)`; Task 5.
- Produces: load report outcome `person-contact-merged` per skipped Contact row, and warning `person-contact-differs` when its values differ from the Account's.

- [ ] **Step 1: Write the failing tests.** `TestLoadPersonAccounts`: a bundle with two person accounts, their Contact rows, a Task with `WhoId` on one, a CampaignMember on the other → two person accounts, two Contacts (not four), references resolved. `TestLoadPersonContactDiffers`: Contact row email differs → warning, Account value wins. `TestLoadPersonContactWithoutAccount` (Review Focus 5): Contact row with `IsPersonAccount` true and an `AccountId` not in the bundle → row reported failed with a clear reason, not created. `TestExportPersonAccountsRoundTrip`: export then reload into a fresh tenant gives the same rows and reconciliation counts.
- [ ] **Step 2:** Run `go test ./internal/load ./internal/reconcile -run 'Person' -p 1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests and `go test ./internal/load -p 1`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(plan-78): load and export person accounts`.

### Task 11: The app

**Files:**
- Modify: `web/src/records/RecordForm.vue` and the form state it uses (person layout when the chosen record type is a person type), `web/src/records/RecordView.vue` (person fields; a person Contact id opens its Account), the Contacts list cell (indicator), the who-pickers in the activity and email dialogs (offer person accounts, send `PersonContactId`)
- Modify: `web/src/records/record-type.ts` (`isPersonType(info): boolean` from describe)
- Modify: every `locales/messages/*` catalog
- Test: `web/test/person-accounts.test.ts` (unit), `web/test/person-accounts.spec.ts` (Playwright)

**Interfaces:**
- Consumes: describe's `recordTypeInfos` and Task 3's fields.

- [ ] **Step 1: Write the failing tests.** Unit: Contacts list includes a marked person Contact linking to its Account and Contacts Recently Viewed excludes it. `isPersonType` true for `PersonAccount`; the form for a person type shows `FirstName`, `LastName`, `PersonEmail`, `PersonMobilePhone`, `PersonBirthdate`, `PersonMailingAddress` and not `Name`. Playwright `person account: create from the Accounts tab and log a call`: New → Person Account → fill name and email → save → page shows the name → Log a Call → the activity shows on the Account.
- [ ] **Step 2:** Run `npm --prefix web test` and `npm --prefix web run typecheck`. Expected: FAIL.
- [ ] **Step 3:** Implement, following `docs/ui-ux.md`.
- [ ] **Step 4:** Run the unit tests, `npm --prefix web run typecheck` and `npm --prefix web run build`. Expected: PASS. Playwright runs in CI.
- [ ] **Step 5:** Commit: `feat(plan-78): person accounts in the app`.

### Task 12: Black-box clients, docs and close-out

**Files:**
- Modify: `compat/clients/node/src/` (a person-accounts step: jsforce create, query, update; `sf data` import and export), `compat/clients/python/probe.py` (simple-salesforce create and query)
- Modify: `api/candidate-openapi.yaml` (person fields in the Account and Contact schemas with `x-source`)
- Modify: `docs/compat/plan-78-person-accounts.md` (tests table, final decisions and gaps), `docs/compatibility.md`, `docs/migration/` load guide, `docs/paths/README.md` (status paragraph)
- Create: `openspec/changes/plan-78-person-accounts/`

- [ ] **Step 1:** Add the client steps; run `npm --prefix compat/clients/node run check`. Expected: PASS (offline lab check).
- [ ] **Step 2:** Update the docs and the OpenSpec change.
- [ ] **Step 3:** Local checks: `gofmt -l .` (empty), `go vet ./...`, `sh scripts/check-file-size.sh`, `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` (empty), web typecheck and build.
- [ ] **Step 4:** Commit: `docs(plan-78): acceptance, compatibility and close-out`.
- [ ] **Step 5:** Push and open the PR (`Closes #140`); add `full-ci` (it touches the write path everywhere).
