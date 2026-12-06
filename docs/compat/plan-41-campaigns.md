# Plan 41 campaign compatibility record

## Reference capture, 2026-12-05

Probed on the authorized Base Edition trial org as an administrator,
through public v65.0 REST describe, SOQL, record writes and SOAP
`convertLead` (CLI-bundled JSforce). All probe records were deleted
afterwards. No IDs, org IDs or instance names are published. No
restricted-user session was available.

## Observed behavior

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
  - Status describes as an unrestricted picklist with no values.
  - No Status: the campaign's default status.
  - A Status not in the campaign's list (create or update): silently
    replaced by the campaign's default status.
  - A responded status sets HasResponded and FirstRespondedDate (today); a
    non-responded status clears both.
  - Same lead or contact twice in a campaign: `DUPLICATE_VALUE`, "Already a
    campaign member."
  - Neither LeadId nor ContactId: `REQUIRED_FIELD_MISSING`, `Attempted to
    add a campaign member where either the member id 'null' or the campaign
    id '<15-char id>' is null.`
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

## Candidate decisions

| Decision | Basis | Candidate behavior |
| --- | --- | --- |
| D41-01 | assumed | Object permissions and sharing govern writes without a Marketing User check. The capture covered an administrator only (G41-01). |
| D41-02 | assumed | Store all eight totals. Recompute affected campaigns with `recountCampaigns` in the write transaction. Counts include every qualifying tenant row regardless of reader access. |
| D41-03 | assumed | Store person fields on the member and refresh them on Lead or Contact updates. Use the contact when present, otherwise the lead. See G41-07. |
| D41-04 | documented | Attribute a new conversion opportunity to the most recently added campaign. SalesCompel uses the latest readable membership by CreatedDate (assumed). Keep the membership and add ContactId (observed). If the contact already belongs, keep the lead-only row (assumed). |
| D41-05 | documented | Reading a member requires read access to its campaign and person. Writes require campaign edit and person read. Use the contact when present, otherwise the lead. Restricted-user access was unprobed. |
| D41-06 | assumed | Match status labels exactly. Fall back to the campaign default on any mismatch. The capture used a clearly unknown label. |
| D41-07 | assumed | Enable Campaign search by Name and list views. Exclude members and statuses from standalone search and list views. |
| D41-08 | assumed | Provide an Open link for each related-list row without a name column, including members and statuses. |

## Known gaps

- G41-01 — Marketing User flag enforcement for non-admins
- G41-02 — Manual CampaignShare
- G41-03 — Multi-touch CampaignInfluence and influence models
- G41-04 — Hierarchy totals (absent in the reference edition)
- G41-05 — Bulk member import and Advanced Setup
- G41-06 — CampaignMember record types and campaign Brief
- G41-07 — Renaming an account does not refresh contact members’ CompanyOrAccount.
- G41-08 — The Add to Campaign picker lists at most 200 campaigns. Enter a campaign ID to select one outside the list.
- G41-09 — LeadOrContactId is stored as an 18-character text value rather than a polymorphic reference.

## Evidence

Every row passed in
[CI run 47645515955](https://github.com/occupysaas/salescompel/actions/runs/47645515955)
on commit `1ff3f10`, with all six groups and the combined verdict. Two earlier runs
failed. In both, the campaign journeys could not find the Status field by its exact
label: a label that wraps a select adds the selected option to its accessible name,
and `1ff3f10` fixed that. The other failures were not caused by Plan 41. The list
view sharing journey failed once and passed when run again. The report timing check
read 1.02 s against its 1 s limit; on fresh local databases the report took 380–400 ms
both on this branch and on main, and the passing run read 669 ms.

| Gate | Required coverage |
| --- | --- |
| OAuth | `campaigns/jsforce-members` checks seeded statuses, default membership, response and duplicate refusal. `campaigns/cli-attribution` reads Primary Campaign Source after conversion. `campaigns/python-totals` reads all eight totals before and after closing the opportunity as won. |
| Connected browser | `campaign journey en_US` and `campaign journey iw` cover campaign creation, membership, conversion, the related opportunity and visible totals. |

### Assumed campaign behavior

- **Assumed.** Hierarchy cycles return `FIELD_INTEGRITY_EXCEPTION` with “Campaign hierarchy cannot contain a cycle”. Exceeding five levels returns the same code with “Campaign hierarchy cannot exceed five levels”.
- **Assumed.** Deleting a campaign clears Opportunity.CampaignId. Conversion sets this field as a system value even when the converter lacks field-level edit access. The reference attributed the opportunity with the field hidden.
- **Assumed.** Changing a status's HasResponded refreshes matching members. A newly responded member gets the current UTC date in FirstRespondedDate. Clearing HasResponded clears that date.
- **Assumed.** Fax, DoNotCall, HasOptedOutOfEmail and HasOptedOutOfFax stay empty for both source types. MobilePhone stays empty for leads and LeadSource stays empty for contacts because those sources lack the field.
- **Assumed.** Creating a lead-only member for a converted lead returns `CANNOT_UPDATE_CONVERTED_LEAD` with “cannot reference converted lead”. Deleting a converted lead clears LeadId on memberships carrying a contact, preserves their contact copies and recounts affected campaigns. Lead-only memberships are deleted.
- **Assumed.** Creating a member with both IDs exposes the converted lead's ID to readers of the contact who can read the membership. A mismatch returns `FIELD_INTEGRITY_EXCEPTION` with “Contact must be the lead's converted contact”.
