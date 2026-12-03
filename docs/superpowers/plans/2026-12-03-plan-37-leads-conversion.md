# Plan 37 — Leads and Conversion Implementation Plan

**Goal:** Add Salesforce's Lead to SalesCompel, and convert a lead into an
Account, a Contact and (optionally) an Opportunity. The work covers:
- the Lead object and its read-only status list
- sharing for leads, including the Public Read/Write/Transfer default
- conversion as one transaction, with the documented field mapping
- conversion through a JSON route and through the app

**Brief:** [plan-37-leads-conversion](../../paths/plan-37-leads-conversion.md).
Issue #27. Size: Short, so there is no separate spec; the design is in this
file.

**Builds on:** [Plan 38](2026-12-02-plan-38-opportunities.md) (hooks, stages,
contact roles), Plan 34 (sharing), Plan 36 (app shell).

**Tech stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, Vue 3 / TypeScript,
vue-i18n, JSforce, simple-salesforce, Salesforce CLI. No new dependency.

## Design

### Objects

- **Lead** (prefix `00Q`, table `public.leads`), a standard owner-bearing
  object. Fields:
  - Name (compound of Salutation, FirstName, LastName), Company, Title
  - Email, Phone, MobilePhone, Fax, Website
  - Street, City, State, PostalCode, Country, and the compound Address
  - Status, LeadSource, Rating, Industry, AnnualRevenue, NumberOfEmployees
  - Description, OwnerId
  - system-written: IsConverted, ConvertedDate, ConvertedAccountId,
    ConvertedContactId, ConvertedOpportunityId
  - LastName, Company (255) and Status are required. The default Status is the
    picklist entry with `DefaultValue` set, because `applyDefaults` and
    `Validate` run before the hook.
- **LeadStatus**, a read-only setup object seeded per tenant: MasterLabel,
  ApiName, SortOrder, IsDefault, IsConverted. Built like OpportunityStage.
- **LeadShare**, built like OpportunityShare.
- **New fields on existing objects.** The documented mapping has targets
  SalesCompel does not have yet: `Contact.LeadSource`, `Contact.Fax`,
  `Account.Rating` and `Account.AccountSource`. They are added, because
  without them conversion would drop those values.

### Lead write rules

These live in a Lead hook in `internal/records`, so every API path gets them.

- Clients never write the five system-written conversion fields.
- An ordinary create or update cannot set a Status whose LeadStatus row has
  `IsConverted = true`. Salesforce documents that changing Status does not
  convert a lead.
- A converted lead is read-only: every update is refused, for every user. It
  stays readable and queryable. Salesforce's "View and Edit Converted Leads"
  permission is out of scope and recorded as a gap.

### Conversion

One Go function, `(*Tx).ConvertLead`, holds all the rules. Every entry point
calls it.

```go
type LeadConvert struct {
    LeadID, ConvertedStatus           string
    AccountID, ContactID              string
    OpportunityID, OpportunityName    string
    OwnerID                           string
    DoNotCreateOpportunity            bool
    OverwriteLeadSource               bool
}

type LeadConvertResult struct {
    LeadID, AccountID, ContactID, OpportunityID string
}

func (t *Tx) ConvertLead(ctx context.Context, in LeadConvert, now time.Time) (LeadConvertResult, error)
```

Steps, all inside one savepoint:

1. **Permissions.** The caller needs Convert Leads, Edit on Lead, and Create
   and Edit on Account and Contact, plus Opportunity unless
   `DoNotCreateOpportunity` is set. OpportunityContactRole needs no grant of its
   own here (step 7).
2. **Validate the arguments**, as documented. IDs are normalized to 18
   characters before they are compared.
   - LeadId and ConvertedStatus are required, and the status must be a
     LeadStatus row with `IsConverted = true`.
   - ContactId needs AccountId, and that contact must belong to that account.
   - OpportunityId needs AccountId too: a new account can have no existing
     opportunity.
   - OpportunityId and OpportunityName exclude each other, and neither may be
     given with `DoNotCreateOpportunity`.
   - `OverwriteLeadSource` needs ContactId.
   - OpportunityName is at most 80 characters.
3. **Lock the lead** (`FOR NO KEY UPDATE`), check the caller's Edit access, and refuse
   a lead that is already converted.
4. **Account.** Create one named after Company, or lock the given one, check
   Edit access and fill only its empty fields. Each empty part of an
   address is filled on its own, as documented.
5. **Contact.** The same, under that account. `OverwriteLeadSource` replaces
   LeadSource on an existing contact, and nothing else.
6. **Opportunity**, unless declined. Create one with the given name or
   Company, the first active stage, and CloseDate on the last day of the
   current calendar quarter in the organization's time zone. Or use the given
   one after checking Edit access and that it belongs to the account.
   Opportunity.Name holds 120 characters: a longer Company without a given name
   is refused with `STRING_TOO_LONG`, not cut, as documented since API 15.0.
7. **Contact role.** Link the contact to the opportunity, if no role links
   them yet. It is primary if the opportunity has no primary role. This is a
   system step, written like the stage history: it needs no permission on
   OpportunityContactRole.
8. **Mark the lead** converted: Status, IsConverted, ConvertedDate and the
   three IDs. This goes through `updateRecord` with system values, not through
   the Lead hook, which would refuse it.

**Links are system-written.** `Contact.AccountId` and `Opportunity.AccountId` are
under field-level security and the lookup check, so a caller could otherwise end
up with a failed conversion or unlinked records. Each link names a record that
the conversion created, or that it checked for Edit access and locked. A helper
runs `writeAccess` on the mapped values only and passes the links to
`hookCreateWith` as system values.

**Owner.** New records belong to `OwnerID`, or to the lead's owner. A lead without
an owner uses `defaultOwner`. An owner who is inactive or cannot read the target
object is refused by `checkOwner`, and the caller can retry with `OwnerID`.

### Conversion API

`POST /services/data/v65.0/candidate/leads/{leadId}/convert` takes the arguments
as JSON and converts one lead. It follows the existing `candidate/` routes, and
authentication, scope and API Enabled apply as on every data route.

Salesforce documents conversion only as the SOAP call `convertLead()`. The
[roadmap](../specs/2026-11-04-salescompel-first-release-roadmap-design.md) places
SOAP after the first release (§5, item 7), so this plan adds no SOAP endpoint.
Unmodified clients can therefore create, query and edit leads but cannot use
their own lead-conversion call. That is gap G37-01 on the compatibility page. A
later SOAP adapter calls the same Go function.

## Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D37-01 | How is conversion exposed? | A JSON candidate route. SOAP stays where the roadmap puts it, after the first release, and is recorded as G37-01. |
| D37-02 | Is there a Convert Leads permission? | Yes, `PermissionsConvertLeads` on Profile and PermissionSet, because the documentation requires it. Standard User and System Administrator get it. Custom profiles and permission sets get nothing on upgrade. Modify All Data does not imply it. |
| D37-03 | Which status list? | Open (default), Contacted, Qualified (converted) and Unqualified. Salesforce's default picklist page lists the labels; the flags are `assumed` until observed (G37-02). |
| D37-04 | Lead's organization-wide default? | `ReadEditTransfer` (Public Read/Write/Transfer), the value Plan 34 left for Lead. Operators can also choose None, Read and Edit. |
| D37-05 | Which values may the caller copy? | Object permissions and sharing are always enforced. A mapped value is copied only if the caller can read it on the lead and edit it on the target. Links, the contact role and the lead's converted fields are system-written. Marked `assumed`. |
| D37-06 | Can the caller use records they create for another owner? | Yes. The conversion writes the links itself, so the sharing checks need no exception. See Review Focus 1. |
| D37-07 | What if a converted record is deleted later? | The lead's reference becomes null (`SetNull`) and the lead stays converted. Marked `assumed`. |
| D37-08 | Is Salutation copied to the contact? | Yes. The documented table names only Person Account for it, so this is marked `assumed`. |
| D37-09 | Does the app know who holds Convert Leads? | No. The button follows Lead's describe flags and may show to a user the server then refuses, as Plan 38 accepted for the sales path (G38-08). The refusal is shown in the dialog. |

**Out of scope, each recorded as a gap:** queues as owners, assignment rules, SOAP,
person accounts, campaigns (Plan 41), moving activities (Plan 40), lead merge,
duplicate rules, custom field mapping, record types, notification emails,
unread leads, the Do Not Call and opt-out fields, MiddleName and Suffix.

## Global constraints

- **Migration.** Forward-only with an upgrade test. `00NN` is the next free
  number at merge time (CONTRIBUTING.md, "Migration numbers").
- **RLS.** Forced on every new table, with a tenant policy.
- **File size.** No source file over 500 lines. `internal/records/write.go` is
  at 480, so new write logic goes in new files.
- **DCO.** Every commit uses `git commit -s` and carries `Refs #27`.
- **Provenance.** Values marked for Task 1 come from its record, never from
  memory. Each is marked `observed`, `documented` or `assumed`.
- **Salesforce orgs.** None is used until the maintainer authorizes one. Until
  then the record relies on public documentation.
- **Local checks.** Focused Go tests, `go vet ./...`, `gofmt -l .`, the web and
  Node type checks and builds, file size, migrations and DCO. The acceptance
  script and Playwright run in CI only.
- **Existing assertions.** A test may change only where this plan makes its
  old value false. The commit message lists each one. None is removed or
  relaxed.

## Review focus

1. **The owner of a new record may not be the caller.** A caller can edit a lead
   owned by someone else. With Private defaults the new records belong to the
   lead's owner, and the caller cannot read them. Provisioned tokens meet the
   same problem. The conversion therefore writes the links itself, and only
   between records it created or checked. `checkLookups` and the contact-role
   checks stay as they are for every other writer. (Task 4)
2. **All or nothing.** If any step fails, no account, contact, opportunity,
   contact role or history row remains, and the lead is unchanged. (Task 4)
3. **Concurrent writers.** Of two conversions of one lead, exactly one succeeds.
   An ordinary update that waits behind a conversion must not change the
   converted lead. A conversion and a contact-role create on the same contact
   and opportunity must not deadlock. (Tasks 3 and 4)
4. **Filling empty fields must not overwrite.** An existing account or contact
   keeps every non-empty value, its name and its owner. (Task 4)
5. **Transfer is not delete.** `ReadEditTransfer` lets any user with Edit change
   a lead's owner. Deleting still needs owner-level access, and no other
   object's transfer rule changes. (Task 3)
6. **Upgraded tenants keep their access.** Only the seeded profiles gain Lead
   grants, the new fields and Convert Leads. (Task 2)

---

### Task 1: Compatibility record

**Files:**
- Create: `docs/compat/plan-37-leads-conversion.md`

**Produces** tables that later tasks read, under these headings:
- **Lead statuses:** label, API name, order, default, converted.
- **Lead fields:** API name, label, type, length, required, createable,
  updateable.
- **Picklists:** Rating, LeadSource, Industry, Salutation, AccountSource.
- **Field mapping:** lead field to Account, Contact and Opportunity fields, with
  both lengths, precision and picklist restriction, and what happens when a
  value does not fit.
- **Conversion defaults:** opportunity name, stage, close date, contact role
  and whether it is primary.
- **Errors:** code and message for an already converted lead, an invalid
  converted status, each bad argument combination, a missing permission,
  editing a converted lead, and setting a converted status directly.
- **Prefixes:** LeadStatus and LeadShare.
- **D37 decisions and G37 gaps.**

Sources read so far:
- [convertLead()](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-convertlead.html)
- [LeadConvertResult](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-convertlead-leadconvertresult.html)
- [Lead](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html)
- [LeadStatus](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-leadstatus.html)
- [Lead Conversion Field Mapping](https://help.salesforce.com/s/articleView?language=en_US&id=sales.lead_conversion_mapping.htm&type=5)

- [x] Review the Salesforce release notes since Plan 38 for Lead changes.
- [x] Fill in each table. Where no public source answers, choose a value, mark
  it `assumed` and add a G37 gap that says what would settle it.
- [x] List the questions an authorized org would answer, so one session can
  settle them all.
- [x] Check file size. Commit: `docs: Plan 37 compatibility record`.

### Task 2: Catalog, storage, permissions, layout and migration

**Files:**
- Create: `internal/metadata/seed_lead.go`, `internal/metadata/seed_lead_statuses.go`
- Modify: `internal/metadata/seed.go` (`StandardObjects`, `SeedTenant`,
  `seedProfiles`, and the four new Account and Contact fields)
- Modify: `internal/metadata/seed_setup.go` (LeadStatus, `PermissionsConvertLeads`)
- Modify: `internal/metadata/seed_sharing.go` (`ShareParent("LeadShare")`, the
  LeadShare object, `AccessReadEditTransfer`)
- Modify: `internal/policy/permissions.go` (`SystemPerms.ConvertLeads`, LeadStatus
  readable by API-enabled users), `internal/policy/load.go`
- Modify: `internal/layout/body.go`, `internal/layout/seed.go`
- Modify: `internal/platform/runtime_privileges.go` (`leads`, the status table and
  the `lead_shares` view; the server refuses to start on any difference)
- Create: `internal/migration/migrations/00NN_leads.sql`
- Modify: `internal/migration/migrate.go` (`manifest()`)
- Modify: `api/candidate-openapi.yaml`
- Test: `internal/metadata/seed_lead_test.go`, `internal/migration/leads_test.go`,
  `internal/platform/lead_catalog_test.go`, `internal/layout/lead_test.go`
- Extend the existing exact lists: `internal/metadata/seed_setup_test.go`,
  `internal/migration/users_permissions_test.go` and its helpers
  (`expectedGrants`), `internal/platform/access_matrix_test.go`,
  `internal/platform/roles_test.go`,
  `compat/clients/node/test/candidate-openapi-inventory.ts` and
  `compat/clients/node/src/candidate-openapi-operations.ts`

This task lands as two commits: first Lead, LeadStatus and LeadShare, then the
Convert Leads permission and the four target fields.

**Watch for:**
- One public list gives LeadStatus the prefix `01J`, which OpportunityStage
  already uses here. `sc_catalog.objects` has `UNIQUE(tenant_id,prefix)`, and
  `Snapshot.ObjectByPrefix` expects one object per prefix. Give LeadStatus
  `01L` (G37-08). Don't loosen the constraint.
- The `address()` helper builds names and columns from a prefix, and Lead's
  address has none. Build those fields so the columns are `street`, `city` and
  so on.
- `sc_sharing.object_settings.internal_access` has a CHECK that does not allow
  `ReadEditTransfer`. The migration replaces it with one that does.
  `seedSharing` and the migration both insert Lead's row, because
  `policy.Access` falls back to Edit without one.
- `UNIQUE`, RLS and runtime grants must match what `opportunities` has.
- The three Converted lookups use `ON DELETE SET NULL` on their own column
  only, never on `tenant_id`.

- [x] Write failing tests:
  - `TestLeadCatalogShape`: names, prefixes, lengths, required fields, and the
    five system-written fields neither createable nor updateable.
  - `TestLeadStatusesMatchRecord`: equal to the Task 1 table, with exactly one
    default and at least one converted status.
  - `TestLeadSeededGrants`: Standard User has full Lead access, Read Only reads,
    Minimum Access has nothing. Convert Leads is on for Standard User and System
    Administrator only.
  - `TestLeadDefaultLayout`.
- [x] Implement the catalog, seeds, grants and layout.
- [x] Write the migration, following `0010_opportunities.sql`. Layout changes
  apply only where the stored body still equals its old default.
- [x] Write the upgrade tests:
  - `TestMigrationLeadsUpgrade`: an upgraded tenant equals a new one.
  - `TestMigrationLeadsKeepsAccess`: custom profiles, permission sets, shares
    and organization-wide defaults are unchanged (Review Focus 6).
  - `TestMigrationLeadsRLS`: a second tenant sees nothing.
- [x] Describe the objects and new fields in the OpenAPI file with `x-source`.
- [x] Run the focused checks, including the Node OpenAPI tests. Commits:
  `feat: add Lead, lead statuses and lead shares`, then
  `feat: add Convert Leads and the lead mapping fields`.

### Task 3: Lead write rules and sharing

**Files:**
- Create: `internal/records/lead.go` (hook)
- Modify: `internal/records/sharing_write.go` (`checkUpdate`: transfer rule)
- Modify: `internal/records/setup_write_shares.go` (LeadShare shape)
- Modify: `internal/soql/sharing.go` (`ReadEditTransfer`)
- Modify: `internal/policy/sharing.go` (default and share-object availability)
- Modify: `internal/platform/sharing_admin.go`, `cmd/salescompel/sharing.go`
  (the new default, accepted for Lead only)
- Test: `internal/platform/lead_write_test.go`, `internal/platform/lead_sharing_test.go`,
  `internal/soql/sharing_test.go`, `cmd/salescompel/sharing_test.go`

- [x] Write failing tests for the write rules, over REST, Composite,
  Collections and upsert where each applies:
  - create without Status gets the default
  - a converted Status is refused on create and on update
  - each system-written field is refused
  - a converted lead refuses every update and stays queryable (set the state
    with SQL, since conversion arrives in Task 4)
- [x] Write failing sharing tests, including Review Focus 5:
  - each default at Read, Edit, Transfer and Delete
  - ownership, hierarchy, LeadShare and owner rules under Private
  - `ReadEditTransfer` refused for Account, Contact and Opportunity
- [x] The hook locks the lead `FOR NO KEY UPDATE` before it checks IsConverted.
- [x] Implement. An organization-wide default the code does not know must keep
  granting nothing.
- [x] Run the focused checks. Commit: `feat: enforce lead write rules and sharing`.

### Task 4: Conversion

**Files:**
- Create: `internal/records/lead_convert.go` (arguments, steps, result)
- Create: `internal/records/lead_convert_map.go` (the mapping table and close date)
- Modify: `internal/records/hooks.go` (`hookCreateWith`, `insertSystemRecord`,
  `storedRow`)
- Modify: `internal/platform/scoped.go` (`ConvertLead`)
- Test: `internal/records/lead_convert_map_test.go`,
  `internal/platform/lead_convert_test.go`,
  `internal/platform/lead_convert_access_test.go`,
  `internal/platform/lead_convert_race_test.go`

**Rules for the code:**
- New records go through the link helper and `hookCreate`, existing ones through
  `update`, so permissions, hooks, stage rules and history run.
- System values reach a new record only through `hookCreateWith` or
  `insertSystemRecord`, and only `lead_convert.go` calls them. The lead's own
  conversion fields go through `updateRecord`.
- The lead and an existing account and contact are locked `FOR NO KEY UPDATE`:
  the foreign keys of other writers, also of custom lookups to Lead, take
  `KEY SHARE` on them, which a plain `FOR UPDATE` would block and could turn into
  a deadlock.

- [x] Write failing tests:
  - new account, contact and opportunity: every row of the mapping table
  - existing account and contact: only empty fields filled (Review Focus 4)
  - `OverwriteLeadSource` with and without ContactId
  - no opportunity, a named opportunity, an existing opportunity
  - close date for a day in each quarter, the last day of a quarter, and a time
    zone in which the date differs from UTC
  - contact role and opportunity history are written once
  - each invalid argument combination, with the error from Task 1
  - a user missing each required permission in turn
  - a hidden lead, account, contact or opportunity answers like an unknown ID
  - a lead owned by another user under Private defaults converts, and a
    caller-supplied hidden account is still refused (Review Focus 1)
  - a failure at each step leaves nothing behind (Review Focus 2)
  - a new contact with an existing opportunity, and a provisioned token, under
    Private defaults (Review Focus 1)
  - a caller without Edit on AccountId, and one without any grant on
    OpportunityContactRole, still gets linked records
  - an inactive lead owner, a lead without an owner, and a given OwnerId
  - a Company over 120 characters with and without an opportunity name
  - a partly filled address on an existing account: empty parts filled, the rest
    unchanged
  - two conversions at once; an update against a conversion; a contact-role
    create against a conversion (Review Focus 3)
  - another tenant's IDs are unknown
- [x] Implement.
- [x] Run the focused checks. Commit: `feat: convert leads into accounts, contacts and opportunities`.

### Task 5: Conversion route

**Files:**
- Create: `internal/platform/http_lead_convert.go`
- Modify: `internal/platform/http.go` (routing only)
- Modify: `api/candidate-openapi.yaml`,
  `compat/clients/node/test/candidate-openapi-inventory.ts`,
  `compat/clients/node/src/candidate-openapi-operations.ts`
- Test: `internal/platform/http_lead_convert_test.go`

- [x] Write failing tests: success with each argument, each error from Task 1,
  wrong method, unknown or mistyped argument, missing scope, API Enabled off, and
  a hidden lead answering like an unknown one.
- [x] Implement, and describe the route in the OpenAPI file with `x-source`.
- [x] Run the focused checks. Commit: `feat: add the lead conversion route`.

### Task 6: Web app

**Files:**
- Create: `web/src/records/ConvertLeadDialog.vue`, `web/src/records/convert-state.ts`
- Modify: `web/src/records/RecordView.vue`, `web/src/records/record-state.ts`
- Modify: `web/src/records/columns.ts` (`listQuery` gains a filter) and
  `web/src/records/list-state.ts` (the Leads list hides converted leads)
- Modify: every catalog in `locales/messages/` (`de`, `en_US`, `fr`, `iw`, `pt_BR`)
- Test: `web/test/convert-lead.test.ts`, `web/test/record-state.test.ts`,
  `web/test/object-list.test.ts`, `web/test/columns.test.ts`,
  `internal/platform/lead_app_test.go` (the app's requests against the server)

The Leads tab goes live by itself once describe lists Lead
(`web/src/app/navigation.ts`). `web/test/app.spec.ts` uses Leads as its example
of a planned item, so that check moves to an item that is still planned and
keeps every assertion.

- [x] Write failing tests:
  - Convert shows only on an unconverted lead whose describe allows editing
    (D37-09)
  - the dialog offers a new or existing account and contact, an opportunity
    name or none, and the converted statuses read from LeadStatus
  - an error keeps the dialog open with the entered values
  - success opens the new account and announces it
  - a converted lead shows no Edit or Convert action
  - keyboard use, focus return and right-to-left layout
- [x] Implement, reusing the close-stage dialog's and lookup field's patterns.
- [x] Run the web tests and build. Commit: `feat: convert leads in the app`.

### Task 7: Client acceptance, browser journey and docs

**Files:**
- Create: `compat/clients/node/src/candidate-leads.ts`,
  `compat/clients/node/test/candidate-leads.test.ts`,
  `compat/clients/node/test/candidate-lead-fixtures.test.ts`,
  `web/test/leads.spec.ts`
- Modify: `compat/clients/node/src/candidate-oauth-worker.ts`,
  `candidate-acceptance-contract.ts`, `candidate-acceptance-fixtures.ts`,
  `candidate-acceptance-browser-coverage.ts`,
  and the Python probe in `compat/clients/python/probe.py`
- Modify, to share Plan 38's and Plan 34's helpers:
  `candidate-opportunities.ts`, `candidate-opportunity-cli.ts`,
  `candidate-opportunity-diagnostics.ts`, `candidate-sharing.ts`
- Modify: `web/test/helpers/candidate-fixtures.ts`,
  `web/test/helpers/app-session.ts`, `web/playwright.config.ts`,
  `web/tsconfig.json`
- Modify: `docs/compat/plan-37-leads-conversion.md`,
  `docs/compat/ui/navigation-inventory.md`, `docs/paths/plan-41-campaigns.md`
  (Lead exists), the OpenSpec `tasks.md`

- [x] `candidate-oauth-worker.ts` was at 490 of 500 lines. The lead steps add two
  lines, so it isn't split here: CONTRIBUTING.md asks for a split in its own pull
  request.
- [x] Client steps: describe, create, query LeadStatus, convert through the
  client's generic request call, query the results, refused edits of a converted lead, and conversion by role.
- [x] Browser journey in English and Hebrew: create a lead, convert it, open the
  account, contact and opportunity, and check the lead is read-only.
- [x] Finish the record: what is enforced, the remaining gaps, and the evidence.
  Nothing that only runs in CI is recorded as passed before CI has run it.
- [x] Run all local checks and the final review. Commit:
  `test: add lead acceptance steps and finish Plan 37 docs`.

## Done when

- Tasks 1–7 are committed and the local checks pass.
- The finished branch is pushed, CI is green, and the pull request says
  `Closes #27`, follows the clean-room checklist and links the record.
