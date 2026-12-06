# SalesCompel — Design: Plan 41, campaigns

Status: draft for maintainer approval (2026-12-06). Issue #31. Brief:
`docs/paths/plan-41-campaigns.md`. Roadmap: §3, Plan 41 (Short).

## Intent

Teams want to know which marketing efforts (a trade show, an email blast, a
webinar) brought in which people and which deals. Salesforce answers that
with Campaigns: a campaign lists its members (leads and contacts) and how
far each one got (sent, responded), and an opportunity names its primary
campaign source, so a campaign shows the deals and money it produced.

The maintainer's direction (2026-12-05): primary-campaign attribution only,
and "just try to emulate Salesforce". Where Salesforce behaviour was
observed on the reference org it is copied; where it wasn't, the candidate
follows public documentation or makes the simplest consistent choice and
marks it assumed.

## Reference review (2026-12-05)

Probed on the authorized Base Edition trial org with the admin alias,
through public v65.0 REST describe, SOQL, record writes and SOAP
`convertLead` (CLI-bundled JSforce). All probe records were deleted
afterwards. No IDs, org IDs or instance names are published. No
restricted-user session was available.

Observed:

- **Campaign** (prefix `701`): Name (required), ParentId (lookup to
  Campaign, relationship `Parent`, child `ChildCampaigns`), Type (picklist:
  Advertisement, Email, Telemarketing, Banner Ads, Seminar / Conference,
  Public Relations, Partners, Referral Program, Other; default
  Advertisement), Status (Planned, In Progress, Completed, Aborted; default
  Planned), StartDate, EndDate, ExpectedRevenue, BudgetedCost, ActualCost
  (currency), ExpectedResponse (percent), NumberSent (double), IsActive
  (default false), Description, OwnerId. Read-only totals: NumberOfLeads,
  NumberOfConvertedLeads, NumberOfContacts, NumberOfResponses,
  NumberOfOpportunities, NumberOfWonOpportunities, AmountAllOpportunities,
  AmountWonOpportunities. No hierarchy totals in this edition.
- **CampaignMemberStatus** (prefix `01Y`): CampaignId (required, create
  only), Label (required), SortOrder, IsDefault, HasResponded.
  - A new campaign gets two: `Sent` (SortOrder 1, default) and `Responded`
    (SortOrder 2, HasResponded).
  - A new status without SortOrder gets the next number.
  - Duplicate label in the campaign: `FIELD_INTEGRITY_EXCEPTION`, "Name
    already exists. Enter a unique name.: Member Status", field Label.
  - Setting IsDefault on one status clears it on the old default.
  - Clearing IsDefault on the only default: `FIELD_NOT_UPDATABLE`, "You
    must have a default campaign member status. Set another status as the
    default and try again."
  - Deleting the default: `DELETE_FAILED`, "We couldn't delete the selected
    campaign member status because it's the default. Select a new default
    status first."
  - Deleting a status members use: `DELETE_FAILED`, "We couldn't delete the
    selected campaign member status because it's assigned to members of
    this campaign. Change those members' statuses first."
  - Renaming a status members use: `FIELD_INTEGRITY_EXCEPTION`, "Can’t
    rename a status assigned to a campaign member. Assign members another
    status and try again.: Member Status", field Label.
- **CampaignMember** (prefix `00v`): CampaignId (required), LeadId,
  ContactId (all three create-only; an update sending one fails
  `INVALID_FIELD_FOR_INSERT_UPDATE`), Status, HasResponded and
  FirstRespondedDate (read-only), read-only copies of the person (Name,
  FirstName, LastName, Salutation, Title, address fields, Email, Phone,
  Fax, MobilePhone, Description, DoNotCall, HasOptedOutOfEmail,
  HasOptedOutOfFax, LeadSource, CompanyOrAccount), Type (`Lead` or
  `Contact`), LeadOrContactId, LeadOrContactOwnerId.
  - No Status: the campaign's default status.
  - A Status not in the campaign's list (create or update): silently
    replaced by the campaign's default status.
  - A responded status sets HasResponded and FirstRespondedDate (today); a
    non-responded status clears both.
  - Same lead or contact twice in a campaign: `DUPLICATE_VALUE`, "Already a
    campaign member."
  - Neither LeadId nor ContactId: `REQUIRED_FIELD_MISSING`, "Attempted to
    add a campaign member where either the member id 'null' or the campaign
    id '<15-char id>' is null."
  - A contact member's CompanyOrAccount is the account name.
- **Totals** were current on the next read after each write.
- **Lead conversion**: the lead's member row is kept and gains the new
  ContactId; Type becomes `Contact`, Status and HasResponded are unchanged.
  The campaign then counted NumberOfLeads 2 (converted lead still counts),
  NumberOfConvertedLeads 1, NumberOfContacts 2 and NumberOfOpportunities 1,
  so the new opportunity was attributed to the campaign.
- **Opportunity.CampaignId** ("Primary Campaign Source") is not visible to
  the admin in this org (no user has Marketing User), but conversion still
  attributed the opportunity. Its behaviour comes from documentation.
- **Marketing User**: no user in the org has it, yet the admin created
  campaigns, members and statuses.

## Goals

- **Campaign** object with the observed fields, defaults, totals, parent
  hierarchy, owner and its own org-wide default.
- **CampaignMemberStatus** per campaign, seeded with Sent/Responded on
  campaign create, with every observed rule.
- **CampaignMember** linking a campaign to a lead or contact, with the
  observed status, response, duplicate and create-only rules, and the
  person copy fields.
- **Opportunity.CampaignId** ("Primary Campaign Source"), a lookup to
  Campaign with child relationship `Opportunities`.
- **Totals** on Campaign, kept exact in the same transaction as every write
  that changes them.
- **Lead conversion** carries campaigns over as observed and sets the new
  opportunity's CampaignId.
- **Usable everywhere:** REST, SOQL (including `Parent`, `CampaignMembers`,
  `Opportunities` subqueries), Composite, Collections, describe, search, the
  app and the unmodified clients.
- **App:** a live Campaigns tab, campaign record page and related lists, an
  "Add to Campaign" action on Lead and Contact, and a Campaign History
  related list on both.
- **Acceptance:** JSforce, simple-salesforce and the CLI, plus a browser
  journey (see Testing).

## Non-goals

- Multi-touch campaign influence (`CampaignInfluence`, influence models).
- Marketing automation, list emails, sending anything (brief: out of scope).
- Hierarchy totals (`Hierarchy*` fields): absent in the reference edition.
- Bulk member import/wizards, the "Advanced Setup" page, CampaignMember
  record types, campaign `Brief`.
- Manual `CampaignShare` (recorded as a gap, like G37-13).
- Activities on campaigns: Plan 40 owns Task/Event `WhatId` and may add
  Campaign as a target.
- Reports on campaigns: Plan 43's builder picks objects from the catalog;
  campaign report types are not added here.

## Anti-goals

- **A total that is wrong or depends on who looks.** Totals count every
  member and opportunity in the tenant regardless of the reader's sharing,
  as Salesforce does, and are never stale after a committed write.
- **A member that reveals a hidden lead or contact.** Member rows, their
  copied fields and related lists follow the access rules below on every
  path.
- **Duplicate members**, even under concurrent writes.
- **Changing existing access** to leads, contacts or opportunities.
- **Claiming compatibility without evidence.** Unobserved behaviour is
  marked assumed on the compatibility page.

## Constraints

- Repo rules: forward-only migration with an upgrade test, numbered at merge
  time; RLS on new tables; no file over 500 lines; DCO sign-off; full Go
  suite before push; acceptance and Playwright in CI only.
- `api/candidate-openapi.yaml` gets the objects with `x-source` provenance.
- UI text localized in every supported catalog.
- New tenants get the objects from the seed; existing tenants from the
  migration (the Plan 37–39 pattern).
- **Plan 30** (anthonypaddison, record lifecycle): its delete/undelete must
  recount campaign totals for removed/restored members and opportunities.
  Plan 41 exposes one function for that and adds a note to the Plan 30
  brief. Whichever merges second rebases.
- **Plan 40** (mejriahmednourallah, activities): no dependency; coordination
  note only.

## Approaches

The maintainer chose the scope (primary campaign only) and handed over the
how. One build approach fits: the one Plans 37–39 already use.

1. **Catalog objects plus per-object hooks in `internal/records` (chosen).**
   Rules run in Go inside the write transaction, totals are stored columns
   recomputed by one function, child access follows the parents. Every API
   path and the app already write through the records service.
2. **Totals computed at read time** (SQL subqueries in SOQL). No upkeep, but
   the SOQL engine has no computed-column support, filters and ORDER BY on
   totals would need it, and reads get slower. Dropped.
3. **Postgres triggers.** Rejected for Plan 38 for the same reasons
   (session-derived tenant/user, no trigger business rules today). Dropped.

## Design

Decision IDs D41-xx, gap IDs G41-xx on the compat page.

### Objects and storage

- **Campaign** — table `public.campaigns`, standard, searchable (Name),
  owner-bearing.
  - ParentId: lookup to Campaign, `SetNull` on parent delete. A write that
    would make a campaign its own ancestor fails `FIELD_INTEGRITY_EXCEPTION`
    on ParentId (assumed message: "Campaign hierarchy cannot contain a
    cycle"). Depth limit 5 levels (documented Salesforce limit; message
    assumed).
  - Totals are stored columns, not createable or updateable.
  - Deleting a campaign removes its members and statuses (cascade) and
    clears Opportunity.CampaignId (`SetNull`) (assumed).
- **CampaignMemberStatus** — table `public.campaign_member_statuses`,
  ownerless, cascade with its campaign. Unique (campaign, lower(label)).
  At most one default per campaign (partial unique index); the hook moves
  the default in the same write.
- **CampaignMember** — table `public.campaign_members`, ownerless.
  - CampaignId cascades with the campaign; LeadId and ContactId cascade with
    their record. Unique (campaign, lead) and (campaign, contact) indexes back
    the duplicate rule; a violation maps to `DUPLICATE_VALUE` "Already a
    campaign member."
  - Status is stored as the label. Status labels can't be renamed while in
    use, so no id is needed. In describe it is an unrestricted picklist with
    no values (as observed); the hook, not picklist validation, checks it.
  - Create with both LeadId and ContactId: allowed only when the contact is
    that lead's ConvertedContactId; otherwise `FIELD_INTEGRITY_EXCEPTION`
    (assumed). Type is `Contact` whenever ContactId is set.
  - Copied person fields (D41-03, my call): Salutation, Name, FirstName,
    LastName, Title, Street, City, State, PostalCode, Country, Email, Phone,
    Fax, MobilePhone (lead only; contact's), Description, DoNotCall,
    HasOptedOutOfEmail, HasOptedOutOfFax, LeadSource, CompanyOrAccount, as
    far as the source object has the field in the catalog (Lead lacks
    MobilePhone, G37-10; Contact lacks LeadSource, G37-12 — left empty).
    They are stored and refreshed by Lead and Contact update hooks for every
    member row of that person, so SOQL filters and sorts work. Contact
    members copy from the contact, lead-only members from the lead.
  - LeadOrContactId and LeadOrContactOwnerId follow the contact when set,
    else the lead.
- **Opportunity.CampaignId** — "Primary Campaign Source", lookup to Campaign,
  child relationship `Opportunities`, `SetNull`. Readable and editable by
  default where Opportunity is.

### Rules (hooks)

- **Campaign create:** seed Sent and Responded statuses (as observed).
- **Status writes:** label uniqueness, single default, the observed refusals
  for clearing the only default, deleting the default, deleting or renaming
  an in-use status. Changing HasResponded on an in-use status updates those
  members' HasResponded and FirstRespondedDate (assumed) and recounts.
  SortOrder defaults to max+1.
- **Member writes:** missing status or unknown status → campaign default;
  HasResponded and FirstRespondedDate from the status (set the date, as the
  UTC date, only when moving from not-responded to responded; clear it when
  moving back);
  create-only references refused on update with
  `INVALID_FIELD_FOR_INSERT_UPDATE`.
- **Totals (D41-02):** one function `recountCampaigns(ctx, db, tenant,
  ids...)` recomputes all eight totals for the given campaigns from the
  tables. Called after:
  - member create/update/delete,
  - status HasResponded changes,
  - opportunity create/update (CampaignId, Amount, StageName/IsWon) and
    delete (old and new campaign),
  - lead conversion and lead/contact delete (members cascade; BeforeDelete
    collects campaign ids, AfterDelete recounts),
  - Plan 30 delete/undelete (exported for it).
  Definitions: NumberOfLeads = members with LeadId; NumberOfConvertedLeads =
  members whose lead IsConverted; NumberOfContacts = members with
  ContactId; NumberOfResponses = HasResponded members;
  NumberOfOpportunities / AmountAllOpportunities = opportunities with this
  CampaignId (count / sum of Amount, null Amount as 0);
  NumberOfWonOpportunities / AmountWonOpportunities = the IsWon subset.
  Recount locks the campaign row (`FOR NO KEY UPDATE`) after the child-row
  locks, keeping Plan 39's lock order.
- **Lead conversion (D41-04):** in the same transaction, every member row of
  the lead gets ContactId = the converted contact, unless that contact is
  already a member of the campaign, in which case the lead's row keeps only
  its LeadId (assumed). If an opportunity is created, its CampaignId is the
  lead's most recently added member campaign that the converting user can
  read (the convert request has no campaign parameter) (documented behaviour;
  "most recent" = latest member CreatedDate).
- **Lookups:** CampaignId on members, statuses and opportunities goes through
  `checkLookups`: the user must be able to read the campaign (and, for
  members, the lead or contact).

### Access

- **Campaign org-wide default:** seeded `Edit` (Salesforce's default is
  Public Full Access; ReadEditTransfer and Full Access are stored as Edit, as
  in G37-06). Settable with the existing operator command. Owner, role
  hierarchy and sharing rules apply as for other owned objects.
- **CampaignMemberStatus:** follows its campaign (read → read, edit → edit).
- **CampaignMember (D41-05, documented):** read needs read on the campaign
  and on the lead or contact (the contact when ContactId is set, else the
  lead); create, edit and delete need edit on the campaign and read on the
  lead or contact. This is a two-parent rule; `soql.SharingClause` and
  `recordAccess` gain it for this object.
- **Marketing User (D41-01):** not required. The reference admin without it
  created campaigns and members. Object permissions and sharing decide.
  Recorded as an assumption: Salesforce documents the flag as required for
  non-admin users (G41-01).
- **Profiles:** Standard User gets full CRUD on Campaign, CampaignMember and
  CampaignMemberStatus and Read/Edit on their editable fields and on
  Opportunity.CampaignId; Read Only gets Read; Minimum Access nothing;
  System Administrator via Modify All Data (Plan 33 pattern).

### Web app

- Navigation: `campaigns` becomes live under Sales and Marketing.
- Campaigns tab: the Plan 42 list view, with All Campaigns and, if Plan 42
  supports seeded views, My Active Campaigns.
- Campaign record page (seeded layout): details, totals section, related
  lists Campaign Members (Name, Type, Status, Company), Opportunities, Child
  Campaigns, Campaign Member Statuses (Label, Default, Responded, Sort
  Order).
- Member status is edited from the member row (status picklist offers the
  campaign's labels, read from CampaignMemberStatus, never hard-coded).
- Lead and Contact pages: "Add to Campaign" action (pick a campaign, pick a
  status, defaults to the campaign default) and a "Campaign History" related
  list (Campaign Name, Start Date, Type, Status, Responded).
- Opportunity layout: Primary Campaign Source field.
- All text localized; keyboard and screen-reader usable, existing style.

### API description and compat

- `api/candidate-openapi.yaml`: three objects and the new field.
- `docs/compat/plan-41-campaigns.md`: observations above (no identifiers),
  decisions D41-01…, gaps G41-01…, evidence.
- Gaps to record: G41-01 Marketing User not enforced; G41-02 CampaignShare;
  G41-03 CampaignInfluence; G41-04 hierarchy totals; G41-05 member import
  and Advanced Setup; G41-06 CampaignMember record types and Brief.

## Testing

- Go unit/DB tests (`internal/records`, `internal/platform`): every observed
  rule with its exact code and message; totals after each kind of write and
  under conversion; concurrent duplicate member inserts; two-parent member
  access through SOQL root, subquery, relationship and REST; hierarchy cycle
  and depth; upgrade test for an existing tenant.
- Acceptance (CI only): `clients` and `api` steps through JSforce,
  simple-salesforce and the CLI (create campaign, statuses, members, convert
  a member lead, read totals); browser journey: create a campaign, add a
  lead and a contact from their pages, mark one responded, convert the lead
  with an opportunity, see the opportunity under the campaign and the
  totals change.

## Left to the builder

- Table/column names, index names, migration layout.
- Exact file split in `internal/records` (stay under 500 lines).
- Component structure for the Add to Campaign dialog, within existing
  patterns.
