# Plan 41 — Campaigns Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Campaigns with members and member statuses, eight exact campaign
totals, and primary-campaign attribution on opportunities (including lead
conversion), through every API path and the app.

**Architecture:** Three new catalog objects and one Opportunity field, seeded
for new tenants and migrated for existing ones. Rules live in per-object
hooks in `internal/records` (the Plan 38/39 pattern). Totals are stored
columns recomputed by one function in the same transaction as every write
that changes them. Members follow two parents' access.

**Tech Stack:** Go 1.25, PostgreSQL 17 with forced RLS, pgx v5, Vue 3 /
TypeScript, vue-i18n, JSforce, simple-salesforce, Salesforce CLI. No new
dependency.

**Spec:** [Plan 41 design](../specs/2026-12-06-plan-41-campaigns-design.md)
(approved 2026-12-06). Every observed value, error code and message comes
from its "Reference review" section, copied verbatim. Issue #31.

**Builds on:** Plan 37 (Lead, conversion), Plan 38 (Opportunity, hooks),
Plan 39 (delete hooks, `extra`, lock order, ownerless child access), Plan 42
(search, list views), Plan 33/34 (permissions, sharing).

## Global Constraints

- **Migration:** `internal/migration/migrations/00NN_campaigns.sql`, forward
  only, with an upgrade test. `00NN` is the next free number at merge time
  (today 0017).
- **RLS:** forced on every new table, tenant policy, isolation test.
- **File size:** no source file over 500 lines (`sh scripts/check-file-size.sh`).
  New logic goes in new files.
- **DCO:** `git commit -s`, message carries `Refs #31`.
- **Provenance:** literal values (fields, defaults, codes, messages) come from
  the spec's Reference review; each row on the compat page is `observed`,
  `documented` or `assumed`.
- **Local checks per task:** focused `go test` for touched packages, `go vet
  ./...`, `gofmt -l .`, web/Node type checks and build, file size, DCO. Full
  `go test ./...` before the push. Acceptance script and Playwright: CI only.
- **Existing assertions:** change one only where this plan makes it false;
  list each in the commit message.
- **Lock order** (extends Plan 39): lead/contact → opportunity → member rows
  (by id) → status rows → campaign. `recountCampaigns` locks campaigns last,
  in id order.

## Decisions (beyond the spec)

| ID | Question | Decision |
| --- | --- | --- |
| D41-01 | Marketing User | Not required (spec). `assumed`, G41-01. |
| D41-02 | Totals | Stored, recomputed by `recountCampaigns` (spec). |
| D41-03 | Member person fields | Stored copies, refreshed by Lead/Contact hooks (spec). |
| D41-04 | Conversion | Member rows gain ContactId; opportunity gets latest readable member campaign (spec). |
| D41-05 | Member access | Two parents (spec). |
| D41-06 | Status matching | Exact label match; anything else becomes the default. `assumed` (the probe used a clearly unknown label). |
| D41-07 | Search and list views | Campaign searchable (Name) with list views; members and statuses not, like contact roles. |
| D41-08 | Related list without name column (members, statuses) | Open link per row, as D39-11. |

## Review Focus

1. **Totals never drift** under concurrent member creates on one campaign,
   a member status change racing an opportunity Amount change, and a lead
   conversion racing a member delete. After all commit, every total equals
   a fresh count. (Task 4, Task 5)
2. **A member never reveals a hidden person:** a user who can read the
   campaign but not the lead gets no row in `CampaignMembers` subqueries,
   `COUNT()` on CampaignMember, the related list, or a filter on the copied
   `Email`. (Task 2, Task 4)
3. **Deleting a lead or contact** (members removed by cascade, no hook)
   updates the totals. (Task 4)
4. **Converting a lead whose contact is already in the campaign** succeeds,
   leaves one contact member and keeps the lead's row with LeadId only.
   (Task 5)
5. **Upgraded tenant equals a new one** for catalog, grants and seeded
   layouts; an edited Opportunity layout is kept; custom profiles and
   permission sets gain nothing. (Task 2)

---

### Task 1: Compatibility record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-41-campaigns.md`,
  `openspec/changes/plan-41-campaigns/` (proposal, tasks, `specs/campaigns/spec.md`)
- Modify: `docs/compat/sources.yaml`, `docs/paths/plan-30-record-lifecycle.md`
  (note: delete/undelete of members, campaigns, opportunities, leads and
  contacts must call `recountCampaigns`), `docs/paths/plan-40-activities-notes.md`
  (note: Campaign may be a `WhatId` target)

- [ ] **Step 1:** Write the compat page from the spec's Reference review
      (no identifiers), the decision table above, and gaps G41-01…G41-06 from
      the spec plus G41-07 (an account rename does not refresh contact
      members' CompanyOrAccount).
- [ ] **Step 2:** Write the OpenSpec change with one requirement per observed
      rule.
- [ ] **Step 3:** `npx openspec validate plan-41-campaigns` (or the repo's
      existing validate script) passes.
- [ ] **Step 4:** Commit `docs: Plan 41 compatibility record and OpenSpec change`.

### Task 2: Catalog, storage, migration, permissions, access, layouts

**Files:**
- Create: `internal/metadata/seed_campaign.go`,
  `internal/migration/migrations/00NN_campaigns.sql`,
  `internal/platform/campaign_upgrade_test.go`,
  `internal/platform/campaign_access_test.go`
- Modify: `internal/metadata/seed.go`, `seed_opportunity.go`,
  `seed_sharing.go`; `internal/migration/migrate.go`;
  `internal/policy/sharing.go`, `permissions.go`; `internal/soql/sharing.go`;
  `internal/records/sharing_write.go`; `internal/platform/runtime_privileges.go`,
  `sharing_admin.go`; `internal/layout/seed.go`, `body.go`; `web/src/app/navigation.ts`
  (`campaigns` live under Sales and Marketing)

**Interfaces:**
- Produces: `metadata.CampaignObjects() []Object` returning Campaign (`701`,
  `public.campaigns`, owner-bearing, searchable), CampaignMemberStatus
  (`01Y`, `public.campaign_member_statuses`), CampaignMember (`00v`,
  `public.campaign_members`); `Opportunity.CampaignId` (label "Campaign ID",
  relationship `Campaign`, child `Opportunities`, SetNull).
- Produces: hidden columns read by later tasks — none beyond catalog fields.

Fields, types, picklists and defaults exactly as the spec's Reference review
lists them (Campaign Type default `Advertisement`, Status default `Planned`,
IsActive default false; eight totals not createable/updateable, int or
currency; CampaignId/LeadId/ContactId create-only; member person fields
read-only; Status an unrestricted picklist with no values). Relationships:
Campaign.ParentId → `Parent`/`ChildCampaigns` (SetNull);
CampaignMember.CampaignId → `CampaignMembers` (Cascade); LeadId →
`CampaignMembers` on Lead (Cascade); ContactId → `CampaignMembers` on Contact
(Cascade); CampaignMemberStatus.CampaignId → `CampaignMemberStatuses`
(Cascade).

Storage: unique `(tenant_id, campaign_id, lead_id)` where lead_id is not
null and contact_id is null; unique `(tenant_id, campaign_id, contact_id)`
where contact_id is not null; unique `(tenant_id, campaign_id,
lower(label))`; partial unique `(tenant_id, campaign_id) WHERE is_default`.
Campaign org-wide default seeded `Edit` (new tenants in `seedSharing`,
existing tenants in the migration).

- [ ] **Step 1: Failing tests**
  - `TestCampaignCatalogUpgradeMatchesNewTenant`: describe of the three
        objects and Opportunity.CampaignId is equal for a migrated and a new
        tenant; an edited Opportunity layout is kept; a custom profile has no
        grant on the new objects.
  - `TestCampaignTablesTenantIsolation`: each new table hides other tenants'
        rows under the runtime role.
  - `TestCampaignMemberTwoParentAccess`: with Lead sharing None and campaign
        readable, a member of an unreadable lead is absent from
        `SELECT Id FROM CampaignMember`, from
        `SELECT (SELECT Id FROM CampaignMembers) FROM Campaign`, from
        `SELECT COUNT() FROM CampaignMember`, from a filter
        `WHERE Email = '<lead email>'`, and REST GET returns 404
        `NOT_FOUND`; a member of a readable contact is present. Edit on the
        member needs Edit on the campaign.
  - `TestCampaignMemberStatusFollowsCampaign`: statuses of an unreadable
        campaign are hidden; editing one needs Edit on the campaign.
  - Runtime privilege matrix includes the three tables.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'Campaign' ./internal/policy ./internal/soql`;
      expect failures (objects missing).
- [ ] **Step 3:** Implement the seed, migration, grants (Standard User CRUD on
      the three objects and Read/Edit on editable fields and
      Opportunity.CampaignId; Read Only read; Minimum Access none),
      two-parent clause in `soql.SharingClause` and `recordAccess`
      (CampaignMember: campaign at the requested level for edit, read for
      read, AND lead-or-contact read, contact when ContactId set), layouts
      (Campaign page sections and related lists per spec "Web app";
      Opportunity layout adds CampaignId; Lead and Contact layouts add the
      `CampaignMembers` related list labelled "Campaign History").
- [ ] **Step 4:** Tests pass; `go vet ./...`; `gofmt -l .`; file size.
- [ ] **Step 5:** Commit `feat: Plan 41 campaign catalog, storage and access`.

### Task 3: Campaign and member-status rules

**Files:**
- Create: `internal/records/campaign.go`, `internal/records/campaign_status.go`,
  `internal/platform/campaign_rules_test.go`

**Interfaces:**
- Consumes: Task 2 objects.
- Produces: `campaignDefaultStatus(ctx context.Context, db database, p Principal, campaignID string) (label string, responded bool, err error)`;
  `campaignStatus(ctx context.Context, db database, p Principal, campaignID, label string) (found bool, responded bool, err error)`
  — both read with system access (no caller sharing), used by Task 4.

- [ ] **Step 1: Failing tests** (codes and messages verbatim from the spec)
  - `TestCampaignCreateSeedsStatuses`: new campaign has exactly
        `Sent`(1, default, not responded) and `Responded`(2, not default,
        responded); defaults Type `Advertisement`, Status `Planned`,
        IsActive false, OwnerId = caller.
  - `TestCampaignHierarchy`: self-parent and a cycle through two campaigns
        fail `FIELD_INTEGRITY_EXCEPTION` on ParentId; a sixth level fails;
        deleting a parent clears the child's ParentId.
  - `TestStatusLabelUnique`: duplicate `Sent` (also `sent`) → 
        `FIELD_INTEGRITY_EXCEPTION` "Name already exists. Enter a unique name.: Member Status", field Label.
  - `TestStatusDefaultMoves`: setting IsDefault on `Responded` clears `Sent`;
        clearing it on the only default → `FIELD_NOT_UPDATABLE` "You must have a default campaign member status. Set another status as the default and try again."
  - `TestStatusDeleteRefused`: delete default → `DELETE_FAILED` "We couldn't delete the selected campaign member status because it's the default. Select a new default status first."; delete in-use → `DELETE_FAILED` "We couldn't delete the selected campaign member status because it's assigned to members of this campaign. Change those members' statuses first."
  - `TestStatusRenameInUseRefused`: → `FIELD_INTEGRITY_EXCEPTION` "Can’t rename a status assigned to a campaign member. Assign members another status and try again.: Member Status", field Label (note the typographic apostrophe); renaming an unused status works.
  - `TestStatusSortOrderDefaults`: a third status without SortOrder gets 3.
  - `TestStatusCampaignCreateOnly`: update sending CampaignId →
        `INVALID_FIELD_FOR_INSERT_UPDATE`.
  - Concurrency: two transactions each setting a different default end with
        exactly one default.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'TestCampaign|TestStatus'`; expect FAIL.
- [ ] **Step 3:** Implement hooks `Campaign` (After create: insert the two
      statuses; Before: hierarchy walk with the campaign rows locked
      `FOR SHARE`) and `CampaignMemberStatus` (Before/After/BeforeDelete).
      Refreshing members when a status's HasResponded changes belongs to
      Task 4, which adds it to this hook with its test.
- [ ] **Step 4:** Tests pass; vet, gofmt, file size.
- [ ] **Step 5:** Commit `feat: Plan 41 campaign and member status rules`.

### Task 4: Members, person copies and totals

**Files:**
- Create: `internal/records/campaign_member.go`,
  `internal/records/campaign_totals.go`,
  `internal/records/campaign_people.go` (Lead/Contact copy refresh and
  delete collection), `internal/platform/campaign_member_test.go`,
  `internal/platform/campaign_totals_test.go`
- Modify: `internal/records/lead.go` (hook gains After/BeforeDelete/AfterDelete),
  `internal/records/opportunity.go` (After and delete call the recount),
  `internal/records/campaign_status.go` (responded change refresh)
- Register a new `Contact` hook in `campaign_people.go`.

**Interfaces:**
- Consumes: `campaignDefaultStatus`, `campaignStatus` (Task 3).
- Produces: `recountCampaigns(ctx context.Context, db database, p Principal, ids ...string) error`
  — deduplicates and ignores empty ids, locks campaigns `FOR NO KEY UPDATE`
  in id order, writes all eight totals with system access. Used by Task 5
  and Plan 30.

- [ ] **Step 1: Failing tests**
  - `TestMemberStatusDefaults`: no Status → campaign default; Status `Nope`
        on create and on update → the default (observed); `Responded` sets
        HasResponded true and FirstRespondedDate = UTC today; back to `Sent`
        clears both; moving between two responded statuses keeps the date.
  - `TestMemberDuplicate`: same lead twice, same contact twice →
        `DUPLICATE_VALUE` "Already a campaign member."; concurrent duplicate
        creates → one succeeds, one gets `DUPLICATE_VALUE`.
  - `TestMemberRequiresPerson`: neither id → `REQUIRED_FIELD_MISSING`
        "Attempted to add a campaign member where either the member id 'null' or the campaign id '<15-char campaign id>' is null."
  - `TestMemberBothIds`: lead plus its converted contact allowed; lead plus
        an unrelated contact → `FIELD_INTEGRITY_EXCEPTION`.
  - `TestMemberReferencesCreateOnly`: update sending LeadId →
        `INVALID_FIELD_FOR_INSERT_UPDATE` with the observed message
        "Unable to create/update fields: LeadId. Please check the security settings of this field and verify that it is read/write for your profile or permission set."
  - `TestMemberPersonCopies`: lead member copies Name, Email,
        CompanyOrAccount (lead Company), Type `Lead`, LeadOrContactId;
        contact member's CompanyOrAccount = account name, Type `Contact`;
        updating the lead's Email, or the contact's AccountId, updates the
        copy (an account rename does not: G41-07).
  - `TestStatusRespondedChangeRefreshesMembers` (from Task 3).
  - `TestCampaignTotals`: table-driven — after member create/update/delete,
        status responded change, opportunity create/update of CampaignId,
        Amount, StageName to won, opportunity delete, lead delete and contact
        delete, every total equals the expected count/sum. Null Amount counts
        as 0. Totals ignore the reader's sharing.
  - `TestCampaignTotalsConcurrent`: Review Focus 1 — 20 concurrent member
        creates; a status change racing an Amount change; final totals equal
        a fresh count, no deadlock.
  - `TestTotalsNotWritable`: sending NumberOfLeads → the catalog's
        not-writable error.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'TestMember|TestCampaignTotals|TestTotals|TestStatusResponded'`; expect FAIL.
- [ ] **Step 3:** Implement the member hook (Before: status resolution,
      responded fields, person copies into `extra`/data; After: recount),
      `recountCampaigns`, Lead and Contact hooks (After update: refresh
      copies; BeforeDelete: collect campaign ids; AfterDelete: recount),
      Opportunity After/AfterDelete recount of old and new CampaignId.
      Map the unique-index violation to `DUPLICATE_VALUE` in this object's
      ValidationError path or `db_errors.go`.
- [ ] **Step 4:** Tests pass; vet, gofmt, file size.
- [ ] **Step 5:** Commit `feat: Plan 41 campaign members and totals`.

### Task 5: Lead conversion

**Files:**
- Modify: `internal/records/lead_convert.go` (or a new
  `internal/records/lead_convert_campaign.go` if the file would pass 500
  lines)
- Test: `internal/platform/lead_convert_campaign_test.go`

**Interfaces:**
- Consumes: `recountCampaigns` (Task 4).

- [ ] **Step 1: Failing tests**
  - `TestConvertMovesMembership`: lead in campaigns A (added first, Sent)
        and B (added second, Responded); convert with a new opportunity →
        both member rows have the new ContactId, Type `Contact`, statuses
        unchanged; opportunity CampaignId = B; B totals: NumberOfLeads 1,
        NumberOfConvertedLeads 1, NumberOfContacts 1, NumberOfOpportunities 1.
  - `TestConvertSkipsUnreadableCampaign`: B unreadable to the converting
        user → CampaignId = A.
  - `TestConvertExistingContactAlreadyMember` (Review Focus 4): converting
        into a contact that is already in A succeeds; A has one row with that
        ContactId and the lead's row keeps LeadId only.
  - `TestConvertWithoutOpportunity`: members move, no CampaignId written.
  - `TestConvertRollsBackCampaignChanges`: a conversion failing after the
        member move leaves members and totals unchanged.
- [ ] **Step 2:** Run `go test ./internal/platform -run 'TestConvert'`; expect FAIL.
- [ ] **Step 3:** Implement inside `convertLead`, after the contact exists and
      before the opportunity is created (so the opportunity create carries
      CampaignId through the normal path), then `recountCampaigns` for the
      lead's campaigns.
- [ ] **Step 4:** Tests pass, including the existing `lead_convert_*` tests.
- [ ] **Step 5:** Commit `feat: Plan 41 campaigns in lead conversion`.

### Task 6: API description

**Files:**
- Modify: `api/candidate-openapi.yaml`, `compat/clients/node/` (operations,
  inventory, schema tests)

- [ ] **Step 1:** Describe/CRUD for Campaign, CampaignMember,
      CampaignMemberStatus, Opportunity.CampaignId and the child
      relationships, with `x-source` (`observed` from the review).
- [ ] **Step 2:** The Node schema and inventory tests pass
      (`npm test` in `compat/clients/node`).
- [ ] **Step 3:** Commit `docs: Plan 41 campaigns in the candidate API description`.

### Task 7: Web app

**Files:**
- Create: `web/src/records/AddToCampaign.vue`, `web/src/records/campaign-member.ts`
- Modify: `web/src/records/RecordPage.vue` (action on Lead and Contact),
  `RelatedList.vue`/`RelatedTable.vue` (Open link, D41-08), `FieldInput.vue`
  (CampaignMember.Status options from the campaign's statuses),
  `web/src/locales/messages/*`
- Test: `web/test/` unit tests for `campaign-member.ts`

- [ ] **Step 1: Failing unit tests**: status options come from a
      `CampaignMemberStatus` query ordered by SortOrder and preselect the
      default; Add to Campaign sends `{CampaignId, LeadId|ContactId, Status}`;
      a `DUPLICATE_VALUE` response shows the server message.
- [ ] **Step 2:** Implement: Campaigns tab live (list views from Plan 42);
      Campaign page from the seeded layout; Add to Campaign dialog (campaign
      lookup, status picker); member Status edit offers the campaign's
      labels; every new string in every locale catalog.
- [ ] **Step 3:** `npm run typecheck`, `npm run build`, unit tests pass.
- [ ] **Step 4:** Commit `feat: Plan 41 campaigns in the app`.

### Task 8: Acceptance, documentation, final review, push

**Files:**
- Create: `compat/clients/node/src/candidate-campaigns.ts`,
  `web/test/campaigns.spec.ts`
- Modify: the acceptance contract/groups, `compat/clients/python/probe.py`,
  `docs/compat/plan-41-campaigns.md` (evidence), `docs/compat/ui/navigation-inventory.md`,
  `openspec/changes/plan-41-campaigns/tasks.md`, roadmap §3 implementation
  record line for Plan 41.

- [ ] **Step 1:** JSforce, simple-salesforce and CLI steps: create a
      campaign, read its two statuses, add a lead and a contact, mark one
      responded, duplicate refused, convert the lead with an opportunity,
      read the opportunity's CampaignId and the eight totals.
- [ ] **Step 2:** Browser journey (`en_US` and `iw`): create a campaign, Add
      to Campaign from a lead and a contact, mark the contact responded,
      convert the lead with an opportunity, see the opportunity under the
      campaign and the totals change.
- [ ] **Step 3:** Full `go test ./...`, vet, gofmt, web/Node checks, file
      size, DCO. Acceptance and Playwright are not run locally.
- [ ] **Step 4:** Whole-branch review on the most capable model; fix
      findings.
- [ ] **Step 5:** Push `plan-41-campaigns`; one CI watcher, checks no more
      than every 15 minutes; merge to main after green CI.
