# SalesCompel — Design: Plan 38, opportunities

Status: draft for maintainer approval (2026-12-02). Issue #28. Brief:
`docs/paths/plan-38-opportunities.md`. Roadmap: §3, Plan 38 (Short).

## Intent

SalesCompel has Accounts and Contacts but nowhere to track a deal. Plan 38
adds Salesforce's Opportunity: a deal against an account that moves through
fixed sales stages, with the contacts involved and a history of how the
stage, amount and close date changed.

It is chosen now because it unblocks the most later work:
- Plan 39 (products and line items) needs it.
- Plan 41 (campaign attribution) needs it.
- Plan 43 (report totals) uses it.
- Plan 37 (leads) converts into it. The roadmap does not list 38 as a
  dependency of 37, but conversion has nowhere to create an Opportunity
  without it.

Each later plan should find a finished object it can extend, not something
it has to complete first.

Behaviour follows Salesforce's public documentation. Task 1 confirms it on
the trial org under `CLEAN_ROOM.md` where a session is available, and
otherwise logs the gap. The first release targets new teams and simple orgs.

## Goals

- **Opportunity object.** A standard `Opportunity` (key prefix `006`) for new
  and existing tenants:
  - Name, AccountId, OwnerId, CloseDate, Amount (single currency), StageName,
    Probability, Type, LeadSource, NextStep, Description.
  - Read-only, set from the stage: IsClosed, IsWon, ForecastCategoryName.
  - Usable through REST, SOQL, Composite, Collections, describe, the app and
    the unmodified clients.
- **Fixed stages.** Salesforce's default stage list, with each stage's
  default probability, closed/won flags, forecast category and order.
  - The list is exposed read-only as the `OpportunityStage` object, so
    clients and the app read it rather than hard-coding it.
  - Picking a stage fills in its default probability unless the same write
    sets Probability. A user can still edit Probability afterwards.
- **Sales path.** On an Opportunity record page, a path shows the stages:
  - completed stages are ticked, the current stage is marked, and later
    stages are open;
  - "Mark Stage as Complete" moves to the next open stage;
  - selecting another stage offers "Mark as Current Stage";
  - "Closed" asks for Won or Lost (Lost stores its closed-lost stage).
  - It is localized and keyboard- and screen-reader-usable, in the app's
    existing style.
- **Contact roles.** `OpportunityContactRole` links an opportunity to a
  contact with a Role picklist and IsPrimary.
  - At most one primary per opportunity. Saving a new primary clears the old
    one in the same transaction.
  - Related lists appear on Opportunity and on Contact.
- **Stage history.** `OpportunityHistory` is written by the system, never by
  clients. A row is added on create, and on any change to StageName, Amount,
  Probability, CloseDate or ForecastCategoryName.
  - Each row records those values after the change, plus who made it and
    when.
  - It is readable through SOQL and REST and shown as a "Stage History"
    related list. Any client write is refused.
- **Sharing.**
  - Opportunity gets its own org-wide default, settable with the existing
    operator command.
  - The opportunity access levels Plan 34 stored but didn't enforce (gap
    G34-12) now grant access to an account's opportunities. These are:
    - AccountShare.OpportunityAccessLevel
    - the role's OpportunityAccessForAccountOwner
    - an Account owner rule's opportunity access (new column)
  - A user who can read an opportunity can read its account (implicit
    parent), as Plan 34 does for contacts.
  - Contact roles and history follow their opportunity's access.
- **Account and Contact pages.** Account gets an Opportunities related list,
  and Contact gets an Opportunity Contact Roles related list.
  - The Opportunities tab placeholder from Plan 36 becomes a real list.
- **Default layout.** Opportunity gets a seeded layout with the fields,
  Contact Roles and Stage History. The path is added by the app (see Web
  app).
- **Acceptance.** Black-box steps use JSforce, simple-salesforce and the CLI,
  plus a browser journey: create an opportunity, move it along the path,
  close it, check history and contact roles, and check access by role.

## Non-goals

- Forecasting, forecast categories as a feature, and multi-currency (roadmap
  §5). ForecastCategoryName is stored and derived only.
- Products, price books and line items (Plan 39). Amount stays a plain
  editable field until then.
- Campaign attribution (Plan 41) and lead conversion (Plan 37). This plan
  only makes them possible.
- Editable stages, sales processes, record types and per-stage path guidance
  or key fields. Editable stages are recorded as a gap pointing at Plan 35.
- General field history tracking (`OpportunityFieldHistory`, or history on
  other objects).
- Opportunity teams, splits and territory management.
- Report totals in the acceptance test, which are added when Plan 43 lands.

## Anti-goals

- **An opportunity reachable on one path but hidden on another.** The same
  access rules apply to SOQL (root, relationships, subqueries, semi-joins,
  aggregates, locators), REST, Composite, Collections and the app.
- **History that can be forged or that misses a change.** Every write path
  produces it in the same transaction as the change, and clients can never
  write it.
- **Stage values or probabilities typed into the web app.** The app reads
  them from `OpportunityStage` and describe.
- **Changing anyone's existing access to accounts or contacts.** The upgrade
  adds opportunity rules only.
- **Claiming compatibility that no evidence supports.** Unconfirmed
  behaviour is marked assumed on the compatibility page.

## Constraints

- **Repo rules:** forward-only migration with an upgrade test, numbered at
  merge time; RLS on every new table; no source file over 500 lines; DCO
  sign-off.
- **API description:** endpoints and objects go in
  `api/candidate-openapi.yaml` with `x-source` provenance and traffic
  validation.
- **UI text:** localized through the existing catalogs, in every supported
  locale.
- **Acceptance:** runs in CI only. Plan 38's steps join the existing groups
  (`clients`, `api`, `browser`) and pass in the combined verdict.
- **Plan 30:** claimed by anthonypaddison. It changes the record write path
  (audit fields). Whichever plan merges second rebases onto the other.
  History's own `CreatedById` and `CreatedDate` are written by this plan's
  hook and don't wait for Plan 30.
- **Bulk API (Plan 32):** this design relies on every write passing through
  the records service. Plan 32 must route through it. Plan 38 adds that note
  to Plan 32's brief.

## Approaches

The open question was where the opportunity-specific rules live: stage
defaults, derived fields, history rows and the single-primary rule.

1. **A per-object behaviour hook in the Go records service. Chosen by the
   maintainer.**
   - Before and after each write to a registered object, inside the same
     transaction.
   - Every API path and the app already write through the records service,
     so one place covers them all, and it is unit-tested with the rest of
     `internal/records`.
   - Cost: a future path that bypasses the service would skip the rules.
2. **Postgres triggers on the opportunity tables.**
   - The database enforces the rules for any writer.
   - Cost: the logic moves into SQL, and triggers have to read the user and
     tenant from session settings. They are harder to test alongside RLS,
     and the codebase has no business-rule triggers today.
3. **Hybrid.** Derived fields in Go, history via a trigger. Cost: the
   downsides of both, with one feature split across two places.

Also decided by the maintainer: **fixed stages**, over an editable stage list
(about a third more work) or editable stages plus per-stage path guidance.

## Design

### Objects and storage

- **Opportunity.** A standard object in the seeded catalog (`StandardObjects`
  in `internal/metadata/seed.go`), with a table in `public` like `accounts`
  and `contacts`.
  - Required: Name, CloseDate, StageName.
  - AccountId is an optional lookup, with child relationship
    `Opportunities`.
  - StageName is a restricted picklist whose values are the stage list.
  - IsClosed, IsWon and ForecastCategoryName are not createable or
    updateable through the API.
  - Type and LeadSource use Salesforce's default picklist values.
  - OwnerId is the standard owner field from Plan 34.
- **OpportunityStage.** A read-only setup-style object seeded per tenant:
  - fields: MasterLabel, ApiName, IsActive, IsClosed, IsWon,
    DefaultProbability, ForecastCategoryName, SortOrder;
  - queryable and describable, not writable.
- **OpportunityContactRole.** Fields: OpportunityId (required, cascade on
  opportunity delete), ContactId (required, cascade on contact delete), Role
  (picklist, Salesforce defaults), IsPrimary.
- **OpportunityHistory.** Fields: OpportunityId (cascade), StageName, Amount,
  Probability, CloseDate, ForecastCategory, CreatedById, CreatedDate.
  - Read-only to every client, and not an owner-bearing object.
- **Account delete.** Opportunity.AccountId is restricted-delete, the same
  as Contact.AccountId today. An Account with opportunities can't be deleted
  until they are deleted or moved. This is my call.
  - Salesforce cascades the delete, but cascading needs per-record access
    checks and share cleanup, which belong with Plan 30's recycle bin and
    undelete.
  - Recorded as gap G38 "Account delete does not cascade", pointing at
    Plan 30.
  - Deleting an Opportunity goes through the normal delete path. Its contact
    roles and history go by database cascade, since they aren't separately
    shared. Its manual shares are dropped by the existing `dropShares`.
  - Deleting a Contact removes its contact roles by cascade.
- **Object and field permissions.** These follow Plan 33's seeded-profile
  pattern. This is my call.
  - **Opportunity and OpportunityContactRole:** Standard User gets full
    CRUD and Read/Edit on every permissionable field. Read Only gets Read.
    Minimum Access gets nothing. System Administrator reaches them through
    Modify All Data.
  - **Profiles and permission sets created after Plan 33** get no grant,
    matching Salesforce, where a custom profile starts without access to an
    object it didn't have. The upgrade changes nobody's existing access.
  - **OpportunityHistory** has no permission rows. A user can read it when
    they can read Opportunity and the opportunity record itself.
  - **OpportunityStage** is readable by any API-enabled user, like the
    setup objects.
  - The migration seeds the same grants for existing tenants' seeded
    profiles, and the upgrade test compares them to a new tenant.
- **Existing tenants.** One migration seeds all four objects into their
  catalogs, as migrations 7 and 8 did. It also adds the owner rules'
  opportunity access column and seeds the default layout.
  - The upgrade test checks a pre-38 tenant ends up identical to a new one.

### Write behaviour (the hook)

- A small registry in `internal/records` maps an object to before-write and
  after-write functions. Each runs in the write's transaction with the
  principal and the catalog snapshot.
- Opportunity, as it is registered:
  - **Before create or update:** load the stage row for the new StageName.
    Set IsClosed, IsWon and ForecastCategoryName from it. If StageName
    changed and the same write did not set Probability, set Probability to
    the stage's default.
  - **After create or update:** if it was a create, or any tracked field
    changed, insert one OpportunityHistory row with the new values, the
    principal and the time.
- OpportunityContactRole:
  - **After create or update with IsPrimary true:** clear IsPrimary on the
    opportunity's other roles.
- **Validation errors** use Salesforce's documented codes, confirmed in
  Task 1. Examples: an unknown stage gives `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST`;
  writing a read-only field gives `INVALID_FIELD_FOR_INSERT_UPDATE`.
- **The hook also runs on:**
  - Composite, Collections and upsert, since they go through the same
    service;
  - the cascade paths, so deleting an opportunity removes its rows without
    writing history.

### Sharing

- **OWD for Opportunity:** None, Read or Edit, set with Plan 34's operator
  command.
  - New and migrated tenants get Salesforce's documented new-org default for
    Opportunity.
  - If the documentation is unclear and Task 1 can't observe it, use Edit,
    matching D34-18 and keeping simple orgs open. This is my call.
- **The predicate** (`internal/soql/sharing.go`). Opportunity is owner-based
  like Account. A private or read-only Opportunity also admits, for the
  opportunity's account:
  - **The account owner and their managers,** at the owner role's
    OpportunityAccessForAccountOwner. None gives nothing; no role or no
    setting gives Read.
  - **Grantees of an AccountShare** whose OpportunityAccessLevel covers the
    level.
  - **Target groups of an Account owner rule** whose opportunity access
    covers the level.
  - Delete still needs owner-level access.
  - This is the same shape as the Contact terms Plan 34 built, so share the
    helper rather than copying it.
- **Implicit parent.** Reading an opportunity through ownership, the
  hierarchy, a share or a rule grants Read on its Account. This extends
  Plan 34's D34-21 term.
- **Contact roles and history** are visible when their opportunity is.
  - Creating, editing or deleting a contact role needs Edit on the
    opportunity and Read on the contact.
- **Share object.** `OpportunityShare` is offered only when the OWD is None
  or Read, matching D34-08. Inserting manual shares works as AccountShare
  does, without child levels.
- **The setup surfaces get the Opportunity column:** owner rules, the
  AccountShare insert (already stored) and the operator OWD command.
- **Missing levels.** A NULL opportunity level on an existing AccountShare
  or owner rule means None. Enforcement therefore grants only what was
  explicitly set. This is my call.
  - The new owner-rule column defaults to None.
  - New AccountShare inserts and new rules require OpportunityAccessLevel
    when the documentation or Task 1 confirms Salesforce requires it, and
    otherwise default it to None.

### Web app

- **Opportunity record page:** the generic record page from Plan 36, with a
  path component above the layout's sections. The path is a web component
  the app adds for Opportunity. It is not part of the stored layout model,
  matching Salesforce, where Path is a page component and not a page-layout
  element. describe/layouts and `internal/layout` don't change for it. This
  is my call.
  - The path reads stages from `OpportunityStage` and saves through the
    normal record update, so permissions, field-level security and errors
    behave like any edit.
  - With no Edit access, the path is shown but its actions are not offered.
- **Closing:** the closed step opens a small dialog that chooses Won or
  Lost. It uses the closed-won stage or the closed-lost stage.
- **Related lists** (from Plan 36's related-list component):
  - Contact Roles on Opportunity, with add, edit, remove, and setting the
    primary;
  - Stage History on Opportunity, read-only and newest first;
  - Opportunities on Account;
  - Opportunity Contact Roles on Contact.
- **Opportunities tab:** the list built from the existing list page.
- **Localization:** all strings go in every locale catalog. Stage and
  picklist labels come from describe.

### Tests and evidence

- **Go unit tests:**
  - hook behaviour: stage defaults, derived fields, history on each tracked
    field and not on others, single primary;
  - writes to read-only fields are refused;
  - sharing predicate cases for each new term at Read, Edit and Delete;
  - tenant isolation for every new table.
- **Migration upgrade test:** a pre-38 tenant matches a new tenant
  (catalog, layout, sharing column), and its Account and Contact access is
  unchanged.
- **Web unit tests:** path states, actions and keyboard handling; the
  close dialog; the related lists.
- **Acceptance (CI):**
  - JSforce, simple-salesforce and CLI steps: describe, create, update the
    stage, query history, contact roles with the primary switch, refused
    history writes;
  - access by role in the `api` group;
  - a Playwright journey in the `browser` group.
  - Report totals are added with Plan 43.
- **Task 1 record:** `docs/compat/plan-38-opportunities.md`, with D38-xx
  decisions and G38-xx gaps, each marked observed, documented or assumed.
  This includes the editable-stages gap.
- **Coordination:** add the Bulk routing note to Plan 32's brief. Add the
  note to Plan 37's brief that Opportunity now exists.

## Left to the builder

- Exact column names, indexes and the hook registry's Go shape.
- Error codes and messages, from Task 1 or the documentation.
- Picklist values for Type, LeadSource and Role, and the exact stage table
  (labels, probabilities, forecast categories, order), all from Task 1 or
  the documentation, never from memory.
- The task split. The migration and catalog land before the hook, the hook
  and sharing land before the UI, and acceptance comes last.

## Calls made in this design (check while reading)

- **OpportunityStage** is exposed read-only so the app and clients read the
  stage list from data.
- **Probability** is reset to the stage default only when the stage changes
  and the write doesn't set Probability itself.
- **History** is written on create as well as on change, matching
  Salesforce's OpportunityHistory.
- **Account delete** is restricted while the account has opportunities, as
  for contacts today. Cascading is a gap for Plan 30.
- **Object permissions** follow the seeded-profile pattern. Profiles created
  after Plan 33 get no grant. History follows its opportunity, and stages
  are readable by everyone.
- **A NULL opportunity level** on existing shares and rules means None.
- **The path is a web component,** not part of the stored layout.
- **The new-tenant OWD for Opportunity** follows Salesforce's documented
  default, falling back to Edit if that can't be confirmed.
- **Contact-role writes** need Edit on the opportunity and Read on the
  contact.
- **Owner rules** gain an opportunity access column, completing G34-12.
- **The path never shows actions** a user can't perform.
- **Plan 32's brief** gets a "route through the records service" note, and
  **Plan 37's brief** gets an "Opportunity exists" note.
