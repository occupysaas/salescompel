# Plan 78 — Person Accounts: design

Brief: [docs/paths/plan-78-person-accounts.md](../../paths/plan-78-person-accounts.md).
Issue: [#140](https://github.com/occupysaas/salescompel/issues/140).
Decisions, gaps and sources will go in `docs/compat/plan-78-person-accounts.md`.

Status: draft for the maintainer, 2026-12-21. Calls made in drafting are
marked *(call)*; the rest restates the brief.

## Goal

Orgs that sell to individuals can move to SalesCompel without splitting
their customers in two. A person account is an Account that is also a
Contact: one record people open and edit, with a person's name, email,
phone and mailing address, that can be a campaign member, a contact role
and the `WhoId` of an activity.

Success: an export from a B2C org passes the dry run, loads, and every
person account comes out of SOQL, the app and the export as one person
account with the same fields and the same related records.

## What exists

- Account (`001`) and Contact (`003`) are standard objects in
  `internal/metadata/seed.go`. Contact has the compound person `Name`
  (`Salutation`, `FirstName`, `LastName`), `Email`, `Phone`, `MobilePhone`,
  `Birthdate`, `Title`, `Department` and the `Mailing` address; Account has a
  plain text `Name`.
- Record types and their visibility per profile and permission set are
  modeled (`internal/records/record_type.go`, `sc_setup.record_types`).
- Org settings that can't be turned off already exist: multi-currency
  (`metadata.EnableMultiCurrencyTx`, the `salescompel currency` command,
  Plan 54).
- Contact sharing can be `ControlledByParent`, and Contact can't be wider
  than a private Account (`internal/platform/sharing_admin.go`).
- One record service writes every object, with per-object hooks
  (`internal/records/hooks.go`). Quote and opportunity line items already
  keep a second record in step inside the same transaction
  (`quote_mirror.go`).
- Lead conversion creates the Account and Contact, moves campaign members
  and activities, and marks the Lead converted in one transaction
  (`internal/records/lead_convert.go`).
- Nothing mentions person accounts. The test profile says
  `personAccounts: false` (`docs/compat/profiles/pilot.yaml`), and Plan 77
  left person-account duplicate rules open (G77-14).

## Task 1: observation

The trial org lacks person accounts. Self-service enablement in Setup
is assumed (S6 was unreadable). A scratch org can have them: a Developer Edition org
can act as a Dev Hub, and the scratch org definition takes the
`PersonAccounts` feature. Task 1 creates one and records, under
CLEAN_ROOM.md:

1. Describe of Account and Contact with person accounts on: the `Person*`
   field names, types and flags, `IsPersonAccount`, `PersonContactId`, and
   `RecordType.IsPersonType`.
2. Create, update and delete of a person account through REST, Composite
   and Bulk API 2.0, and the errors for: setting `Name`, setting `LastName`
   on a business account, writing the person Contact directly, and changing
   `RecordTypeId` between a business and a person type.
3. SOQL and SOSL over both objects: are person contacts returned by
   `SELECT ... FROM Contact`, with what `AccountId` and `IsPersonAccount`?
4. Lead conversion with and without `Company`, and with a business account
   given.
5. `CampaignMember`, `OpportunityContactRole` and `Task.WhoId` pointing at a
   person account, and which id they store.
6. The Data Export CSVs for Account and Contact with person accounts.

If no scratch org can be had, follow the documentation, mark each point
assumed, and log the gap. Task 1 never blocks the plan.

## Approaches

1. **The Account is the only writer, and the person Contact is a copy kept
   in the same transaction (chosen).** Person fields are real columns on
   `accounts`. A hidden Contact row exists for each person account and is
   rewritten from the Account by the Account hook, never written on its own.
   Reads need nothing new: SOQL, reports, list views, formulas, validation
   rules, flows and search all see ordinary columns on both objects. This is
   how Salesforce behaves from the outside (a person Contact can't be
   written directly; to be confirmed in Task 1), and it reuses the mirror
   pattern the quote plans already use.
2. **One row, person fields read through a join.** Person fields live only
   on the Contact, and Account reads them through `PersonContactId`. There
   is one copy of each value, but every reader that takes Account columns
   (SOQL compiler, Bulk query, reports, formulas, validation, flows, search
   index, export) would need the join. Rejected as much larger and easier to
   get wrong.
3. **No Contact row; a person Contact is a view over the Account.** Contact
   queries would union in rows built from accounts. Contact ids for
   activities and campaign members would need a stable id with no row, and
   every foreign key to `contacts` would need an exception. Rejected.

## Design

### Turning it on (D78-01)

- `salescompel person-accounts enable --tenant <id>`, in the shape of the
  currency command. It is one owner transaction and can't be undone *(call: the brief asked whether SalesCompel should allow
  undoing it; one-way enablement keeps exports and reloads symmetric)*.
- Allow Contact sharing `ControlledByParent` or both Account and Contact
  `Private` (assumed, S6). Refuse other combinations.
- It adds `sc_catalog.settings.person_accounts`, the person fields on Account,
  `IsPersonAccount` on Account and Contact, `PersonContactId` on Account and
  `IsPersonType` on RecordType. It creates an active Account record type
  `PersonAccount` with `IsPersonType` true, visible to the System
  Administrator profile. If Account has no record type yet, it also creates
  a `Business_Account` type, so the two kinds can be told apart.
- Running it again changes nothing. Until it runs, none of these fields
  appear in describe, and every person-account path is refused with
  `FEATURENOTENABLED`.

### Storage (D78-02)

- A migration adds nullable columns to `public.accounts` and the bin table:
  `is_person_account`, `person_contact_id` and one column per person field.
  Columns are added for every tenant, but the catalog lists the fields only
  where the setting is on *(call: one migration rather than DDL at enable
  time, which keeps the tables the same shape for every tenant)*.
- `public.contacts` gets `is_person_account`. A unique index on
  `(tenant_id, person_contact_id)` and a check keep one Contact per person
  account.

### Fields (D78-03)

On Account when enabled: `IsPersonAccount`, `PersonContactId`, `FirstName`,
`LastName`, `Salutation`, `MiddleName` and `Suffix` if Contact has them,
`PersonEmail`, `PersonMobilePhone`, `PersonHomePhone`, `PersonOtherPhone`,
`PersonBirthdate`, `PersonTitle`, `PersonDepartment`, `PersonLeadSource`,
`PersonHasOptedOutOfEmail`, `PersonDoNotCall` and the `PersonMailing`
address. The exact list is whatever of these Contact has in SalesCompel,
checked against Task 1's field table. Account describe keeps `Name` createable
and updateable for business records (S1). On a person account `Name` is generated
from first, middle, last and suffix where present, excluding salutation, and is not writable; on a business account the person
fields are refused when set.

A custom Contact field `X__c` appears on Account as `X__pc`. Creating,
changing or deleting the Contact field does the same to the Account column
in the same catalog transaction, and deploys of `X__pc` on Account are
refused.

### Writes (D78-04 to D78-08)

- **Kind:** a create is a person account when its `RecordTypeId` is a
  person type. `IsPersonAccount` is read-only and follows from it. Changing
  the record type between business and person is refused (out of scope).
- **The person Contact:** the Account hook, in the same transaction as the
  Account write, creates or updates the Contact with the name, the mapped
  person fields, `AccountId` set to the account, the same owner and
  currency, and `IsPersonAccount` true. It is a system write without Contact
  automation *(call: whether Contact triggers, flows and rules run for the
  person Contact is a Task 1 question; until observed they don't, and the
  record says so)*.
- **Direct writes to a person Contact** through any API are refused with the
  error Task 1 records. `AccountId` on a business Contact can't point at a
  person account.
- **Every write path:** REST, Composite (all forms), Collections, Bulk API
  2.0, SOAP `undelete`, load, lead conversion, flows, workflow field updates
  and Process Builder all go through the record service, so the hook covers
  them. The plan's tests write a person account through each one and check
  the Contact.
- **Delete and undelete:** deleting the Account deletes its Contact (the
  existing cascade). Deleting the Contact alone is refused. Undelete restores
  both. Merging accounts stays out of scope.

### Reads (D78-09)

- SOQL on Account returns the person fields as columns; on Contact, person
  contacts are returned with `IsPersonAccount` true, as Salesforce does (to
  confirm in Task 1).
- Search indexes a person account once, as an Account, with its name, email
  and phones. Whether SOSL also returns the person Contact follows Task 1.
- List views and reports need no change beyond the new fields; the Accounts
  report type includes them.

### Sharing (D78-10)

Use the existing `ControlledByParent` rule when selected. When both objects
are private, apply their private sharing rules.
Owner changes on the Account move the Contact's owner in the same write.

### References to a person (D78-11)

`CampaignMember.ContactId`, `OpportunityContactRole.ContactId`,
`Task.WhoId`, `Event.WhoId` and email recipients take the person Contact's
id (`PersonContactId`). The app and the email dialog offer person accounts
wherever they offer contacts, and resolve to that id.

### Lead conversion (D78-12)

With person accounts on, a Lead with a blank `Company` converts into a new
person account: the Lead's name, email, phones, address and mapped custom
fields go on the Account's person fields, and the result's `contactId` is
the person Contact. A Lead with a `Company`, or a conversion into an
existing business account, works as today. Converting into an existing
person account attaches to it, as for an existing Contact. Lead `Company`
becomes optional when the setting is on (to confirm in Task 1).

### Migration in and out (D78-13 to D78-15)

- **Extract:** nothing changes: describe lists the person fields, and both
  CSVs carry `IsPersonAccount`.
- **Dry run:** counts person accounts. A bundle with person accounts against
  a tenant without the setting is a blocker, `person-accounts-disabled`,
  that names the command to run *(call: a new reason code; the map in
  `internal/demand/map.json` sends it to item 4)*.
- **Load:** an Account row with `IsPersonAccount` true is created as a
  person account. A Contact row with `IsPersonAccount` true is not created:
  its id is mapped to the new account's `PersonContactId`, so activities,
  campaign members and contact roles that point at it load correctly. A
  person Contact row whose values differ from its Account is reported, not
  silently dropped.
- **Export and reconciliation (Plan 46):** person accounts go out the way
  they came in, and the reconciliation counts them on both objects.

### The app (D78-16)

- The Accounts tab's New button asks for the record type when the user has
  more than one, as for other objects, and a person type opens a form with
  the name parts, email, phones, birthdate and mailing address.
- A person account's page shows the person fields, its activities, campaign
  history, opportunities and contact roles. The person Contact never has a
  page of its own: links to it open the Account.
- Show person contacts with an indicator in Contacts list views. Exclude
  them from Contacts Recently Viewed (assumed, S5).
- All new text is in `locales/messages/` for every catalog.

### Duplicate rules

Standard person-account duplicate rules (G77-14) stay open and are recorded
as a gap *(call: out of scope here; the brief doesn't ask for them)*.

## Testing

- Unit and database tests for enable (idempotent, refused outside the two
  sharing configurations in D78-01), field mapping, each write path, refused direct
  Contact writes, delete and undelete, lead conversion and load.
- An upgrade test for the migration (roadmap §1, item 3).
- Black-box: jsforce and simple-salesforce create, query and update a person
  account, and `sf data` imports and exports one, in the acceptance script.
- Playwright: create a person account from the Accounts tab and log a call
  on it.

## Not in this plan

Converting business accounts to person accounts and back; merging accounts;
person-account duplicate rules; household and relationship objects from
other clouds; and Contacts to Multiple Accounts. Each goes in the record as
a gap.

## Risks

- **A missed write path** leaves a person Contact out of step with its
  Account. The hook sits in the record service, and each path has a test.
- **Task 1 may not get an org.** Then several behaviors (Contact queries,
  SOSL, the direct-write error, Lead `Company`) rest on documentation and are
  marked assumed.
- **Large tenants:** enabling adds no rows and rewrites nothing, so it is
  fast; the migration only adds nullable columns.

## For the maintainer to check

1. Approach 1: the Account as the only writer, with a copied Contact.
2. Enabling can't be undone (D78-01).
3. Person columns are added to every tenant's table by migration, but shown
   only when enabled (D78-02).
4. Contact automation doesn't run for the person Contact until Task 1 shows
   otherwise (D78-04).
5. A new dry-run code, `person-accounts-disabled` (D78-14).
