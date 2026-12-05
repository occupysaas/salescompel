# Plan 37 — Leads and conversion: design

Issue [#27](https://github.com/occupysaas/salescompel/issues/27). Brief:
[plan-37-leads-conversion.md](../../paths/plan-37-leads-conversion.md).
Roadmap: §3, Plan 37. Size: Short.

## Intent

A new team using SalesCompel needs somewhere to keep people who aren't
customers yet, and a way to turn a qualified one into an account, a contact
and a deal without retyping it. Salesforce users expect that to be the Lead
object and Convert. This plan adds both, with the same object, field and
status names Salesforce uses, so data and habits carry over.

## Goals

- A standard **Lead** object with the commonly used fields, its own tab,
  list views, search, record pages and reports (from Plans 36, 42 and 43).
- **Lead statuses** as a read-only `LeadStatus` setup object, like
  `OpportunityStage`: the four Salesforce defaults, one default, one
  converted status.
- **Conversion** of one lead into a new or existing Account, a new or
  existing Contact on that account, and optionally a new Opportunity, in one
  transaction, as the user, with sharing and permissions enforced.
- After conversion the lead is read-only and records what it became
  (`IsConverted`, `ConvertedDate`, `ConvertedAccountId`, `ConvertedContactId`,
  `ConvertedOpportunityId`).
- A **Convert page** in the web app, and a **candidate REST route** for
  clients.
- Tests by role through the browser and the API.

## Non-goals

- Assignment rules, auto-response rules, web-to-lead and other automation
  (roadmap §5).
- SOAP `convertLead` and Apex `Database.convertLead` (no SOAP or Apex in the
  first release). Recorded as a gap; the candidate route is built so a SOAP
  binding can call the same service later.
- Custom lead field mapping (Setup → Lead Fields → Map Lead Fields), duplicate
  matching rules, campaign influence (Plan 41), person accounts, and queues as
  lead owners. Each is a gap.
- Converting several leads in one request (Salesforce allows up to 100 per
  call). Gap.

## Anti-goals

- A conversion that half-happens: an account without its contact, or a
  converted lead pointing at records that were rolled back.
- A conversion that lets a user create or see records they couldn't create
  or see by hand. Conversion is no back door around object permissions,
  field security or sharing.
- A converted lead that can still be edited, or converted again.

## Constraints

- Same names, types and error codes as Salesforce wherever we can observe
  them. Task 1 confirms them against the reference trial org (private
  capture; no IDs or instance names published).
- No new source file over 500 lines; migration number taken at merge time;
  every commit signed off.
- Acceptance and Playwright run in CI only.
- Five catalogs (en_US, de, fr, pt_BR, iw, RTL) for every new UI string.

## Approaches

How clients convert a lead (decided 2026-12-04, "go with your choice"):

1. **SOAP `convertLead` only.** Existing integrations would work unchanged,
   at the cost of a SOAP layer nothing else uses yet.
2. **Candidate REST route only** — chosen. `POST
   /services/data/v65.0/candidate/leads/{id}/convert` with a JSON body
   shaped like Salesforce's `LeadConvert`. It fits the rest of our API, the
   web app needs it anyway, and it keeps the plan Short. SOAP is a recorded
   gap.
3. **Both.** Most compatible, but doubles the surface for this plan.

How statuses are stored: as a read-only `LeadStatus` setup object (chosen),
mirroring `OpportunityStage` so SOQL `SELECT ... FROM LeadStatus` works and
the converted status is data, not code; rather than a plain picklist, which
couldn't say which value is the converted one.

## Design

### Objects

- **Lead** (prefix `00Q`), searchable, owner-based sharing. Fields:
  `Salutation`, `FirstName`, `LastName` (required), `Name` (read-only
  compound), `Title`, `Company` (required), `Email`, `Phone`, `MobilePhone`,
  `Website`, `Status` (required picklist from active `LeadStatus` values,
  default from the default status), `LeadSource` (same values as
  Opportunity), `Industry`, `Rating`, `AnnualRevenue`, `NumberOfEmployees`,
  the address parts (`Street`, `City`, `State`, `PostalCode`, `Country`),
  `Description`, `OwnerId`, and read-only `IsConverted`, `ConvertedDate`,
  `ConvertedAccountId`, `ConvertedContactId`, `ConvertedOpportunityId`.
- **LeadStatus**: read-only setup object, readable by every API user (like
  `OpportunityStage`): `ApiName`, `MasterLabel`, `SortOrder`, `IsDefault`,
  `IsConverted`. Seeded with `Open - Not Contacted` (default), `Working -
  Contacted`, `Closed - Converted` (converted), `Closed - Not Converted`.
- New and upgraded tenants get the objects, picklists, layouts and
  permissions. Defaults to confirm in Task 1: System Administrator full;
  Standard User Read/Create/Edit/Delete on Lead and the **Convert Leads**
  system permission (`PermissionsConvertLeads`); Read Only reads; Minimum
  Access none. Lead org-wide default starts at Salesforce's default (Public
  Read/Write/Transfer, stored as our Edit level; transfer is a gap).

### Conversion

One service function, used by the route and the web app:

```
Convert(ctx, p Principal, req ConvertRequest) (ConvertResult, error)
```

`ConvertRequest`: `leadId`, `convertedStatus` (required; must be a
converted status), `accountId` (existing, optional), `contactId` (existing,
optional; needs `accountId`), `opportunityName` (default: the lead's
`Company`), `doNotCreateOpportunity`, `ownerId` (default: the caller),
`overwriteLeadSource`. `ConvertResult`: `leadId`, `accountId`, `contactId`,
`opportunityId` (null when not created).

In one transaction, as the caller:

1. Lock the lead; refuse a converted lead (`CANNOT_UPDATE_CONVERTED_LEAD` or
   the code Task 1 observes) and a status that isn't a converted status.
2. Require Convert Leads, Edit on the lead (sharing and object), and Create
   on each object it will create; Read and Edit on an existing account or
   contact it attaches to, through sharing.
3. Create or reuse the Account (`Company` → `Name`, address → billing
   address, `Phone`, `Website`, `Industry`, `AnnualRevenue`,
   `NumberOfEmployees`, `Description`), the Contact (`Salutation`,
   `FirstName`, `LastName`, `Title`, `Email`, `Phone`, `MobilePhone`,
   address → mailing address, `LeadSource`, `AccountId`), and unless told
   not to, the Opportunity (`Name`, `AccountId`, `LeadSource`, `StageName`
   = default stage, `CloseDate` = last day of the current calendar quarter,
   to confirm in Task 1) with the contact as its primary contact role.
   Every create goes through the records service, so field security,
   validation, sharing and history apply exactly as for a hand-made record;
   a mapped field the user can't edit is left empty rather than failing.
4. Mark the lead converted (`Status`, `IsConverted`, `ConvertedDate`, the
   three IDs) and make it read-only from then on.

Any failure rolls everything back.

### API

- `POST /services/data/v65.0/candidate/leads/{id}/convert`, documented in
  `api/candidate-openapi.yaml` with `x-source: candidate`, strict JSON keys,
  traffic-validated like the other candidate routes.
- Lead and LeadStatus are ordinary sObjects for REST, SOQL, SOSL, describe
  and Composite. Updates to a converted lead fail.

### Web app

- Leads tab with the live list and record page (from Plan 36), status path
  like the Opportunity sales path, and a **Convert** button for users with
  Convert Leads on unconverted leads.
- Convert page: account (new, prefilled from Company, or choose existing),
  contact (new or existing on that account), opportunity (name, or "Don't
  create an opportunity"), converted status, owner. On success it shows the
  three new or reused records with links. Keyboard, labels, RTL and five
  catalogs as usual.
- A converted lead's page shows what it became and no edit or convert
  actions.

### Tests and evidence

- Go: conversion service by role and sharing (new vs existing records,
  no-opportunity, hidden existing account, missing Create on Contact,
  missing Convert Leads, converted lead, non-converted status, rollback when
  a later step fails, primary contact role), LeadStatus reads, converted
  lead read-only.
- API acceptance (CI): convert as System Administrator and as Standard User,
  then read the results back through JSforce SOQL as the same user.
- Browser journey (CI): create a lead, convert it, open the new opportunity.
- Compatibility record `docs/compat/plan-37-leads-conversion.md` with the
  Task 1 observations and gaps.

### Settled during the builder check

- **Observation wins.** Where Task 1 sees Salesforce behave differently from
  a default stated here (error codes, close date, mapping, profile
  defaults), the observed behaviour is built and the compat page records the
  difference; anything left unimplemented becomes a gap.
- **Read-only converted lead and system fields.** The conversion fields
  (`IsConverted`, `ConvertedDate`, `ConvertedAccountId`,
  `ConvertedContactId`, `ConvertedOpportunityId`) are not createable or
  updateable by anyone, like Opportunity's `IsClosed`/`IsWon`: a Lead write
  hook (the Plan 38 `opportunity.go` pattern) refuses user values for them,
  refuses any update or delete of a converted lead, and the conversion
  service sets them itself in its final step.
- **Field mapping and field security.** The service reads the lead as the
  caller (fields the caller can't read are treated as empty) and builds each
  new record's data from the mapping, dropping fields the caller can't edit
  on the target object before the create, so nothing fails for lack of field
  access. Anything else the records service rejects — a required custom
  field, a validation error, missing Create — fails the whole conversion
  with that error and rolls back.
- **Permission and sharing semantics.** Convert Leads plus Edit on the lead
  (object permission and sharing; a lead the caller can't see is
  `NOT_FOUND`). Create on Account, Contact and Opportunity for each record
  created. An existing account needs Read only (it isn't modified); an
  existing contact needs Edit (conversion may update its `LeadSource` when
  `overwriteLeadSource` is set, and links it). Hidden or missing
  `accountId`/`contactId` return `INVALID_CROSS_REFERENCE_KEY`, like the
  contact-role parent rule. A `contactId` on another account than
  `accountId` is refused. New records are owned by `ownerId` (default the
  caller), which must be an active user; ownership follows the normal
  owner-change rules.
- **No duplicate matching.** Without `contactId` a new contact is always
  created; the Convert page shows no match list (gap).
- **API shape.** Follows the Plan 43 candidate routes: camelCase JSON,
  strict keys, Salesforce `[{errorCode, message}]` errors, 400 for bad input
  (checked before any write), 404 for a hidden lead, 200 with the result.
  Concurrent conversions serialize on the lead lock; the loser gets the
  converted-lead error, so a retry after a timeout is safe to detect.
- **Seed, permissions and migration.** Lead and LeadStatus are catalog
  seeds with an upgrade migration, as Plan 38 did for Opportunity; the
  Convert Leads system permission is added the way Plan 43 added its five
  report permissions (migration column, policy `SystemPerms`, seed defaults,
  describe and setup display). An existing custom object can't collide:
  custom names end in `__c`.
- **Layout, path and views.** Lead gets its default page and compact layout
  and an "All Open Leads" list view (unconverted) like Plan 36/42 defaults.
  The status path shows the active non-converted statuses; the converted
  status is reached only through Convert.
- **History.** Field history follows whatever Plan 36/38 tracks; conversion
  writes through the same path, so tracked fields record it.
- **Convert page without Create on Opportunity** hides the opportunity
  section and sends `doNotCreateOpportunity`; without Create on Account or
  Contact the Convert button isn't shown.

## Left to the builder

Table names, file split, hook placement, the exact Convert page layout, and
how the lookup pickers for existing account and contact reuse Plan 36's
lookup field.

## Calls made in this design (check while reading)

- Candidate REST route, SOAP as a gap (your decision).
- `LeadStatus` as a setup object like `OpportunityStage`.
- Mapped fields the user can't edit are left empty instead of failing the
  conversion (Salesforce behaviour to confirm in Task 1).
- One lead per request; bulk conversion is a gap.
- Opportunity close date at the end of the calendar quarter until fiscal
  years exist.
- Transfer access level on Lead's org-wide default stored as Edit; transfer
  is a gap.
