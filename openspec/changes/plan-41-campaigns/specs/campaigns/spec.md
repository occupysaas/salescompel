# Campaigns

## ADDED Requirements

### Requirement: Campaign catalog

Campaign SHALL expose the fields, types, ordered picklists, relationships and read-only totals in the compatibility record.

#### Scenario: Campaign catalog

- **WHEN** a client describes Campaign
- **THEN** describe returns prefix `701` and the following fields: Name (required), ParentId (lookup to Campaign, relationship `Parent`, child `ChildCampaigns`), Type (picklist: Advertisement, Email, Telemarketing, Banner Ads, Seminar / Conference, Public Relations, Partners, Referral Program, Other; default Advertisement), Status (Planned, In Progress, Completed, Aborted; default Planned), StartDate, EndDate, ExpectedRevenue, BudgetedCost, ActualCost (currency), ExpectedResponse (percent), NumberSent (double), IsActive (default false), Description, OwnerId. Read-only totals: NumberOfLeads, NumberOfConvertedLeads, NumberOfContacts, NumberOfResponses, NumberOfOpportunities, NumberOfWonOpportunities, AmountAllOpportunities, AmountWonOpportunities. No hierarchy totals in this edition.

### Requirement: Campaign creation defaults

Campaign SHALL default Type to Advertisement, Status to Planned and IsActive to false.

#### Scenario: Campaign creation defaults

- **WHEN** a client creates a campaign with Name alone
- **THEN** the next read returns those three defaults.

### Requirement: Member status catalog

CampaignMemberStatus SHALL use prefix `01Y` and expose CampaignId, Label, SortOrder, IsDefault and HasResponded.

#### Scenario: Member status catalog

- **WHEN** a client describes CampaignMemberStatus
- **THEN** CampaignId is required and create-only, and Label is required.

### Requirement: Seed statuses

A new campaign SHALL have two initial statuses.

#### Scenario: Seed statuses

- **WHEN** a campaign is created
- **THEN** Sent has SortOrder 1 and is default. Responded has SortOrder 2 and HasResponded set.

### Requirement: Automatic status order

An omitted SortOrder SHALL default to the next number.

#### Scenario: Automatic status order

- **WHEN** a status is added after the two initial statuses without SortOrder
- **THEN** its SortOrder is 3.

### Requirement: Unique status label

The write SHALL fail with the recorded error.

#### Scenario: Unique status label

- **WHEN** a duplicate Label is submitted within a campaign
- **THEN** the error is `FIELD_INTEGRITY_EXCEPTION`, "Name already exists. Enter a unique name.: Member Status", field Label.

### Requirement: Retain a default

The write SHALL fail with the recorded error.

#### Scenario: Retain a default

- **WHEN** a client clears the only default
- **THEN** the error is `FIELD_NOT_UPDATABLE`, "You must have a default campaign member status. Set another status as the default and try again."

### Requirement: Protect the default status

The write SHALL fail with the recorded error.

#### Scenario: Protect the default status

- **WHEN** a client deletes the default status
- **THEN** the error is `DELETE_FAILED`, "We couldn't delete the selected campaign member status because it's the default. Select a new default status first."

### Requirement: Protect an assigned status from deletion

The write SHALL fail with the recorded error.

#### Scenario: Protect an assigned status from deletion

- **WHEN** a client deletes an assigned non-default status
- **THEN** the error is `DELETE_FAILED`, "We couldn't delete the selected campaign member status because it's assigned to members of this campaign. Change those members' statuses first."

### Requirement: Protect an assigned status from rename

The write SHALL fail with the recorded error.

#### Scenario: Protect an assigned status from rename

- **WHEN** a client renames an assigned status
- **THEN** the error is `FIELD_INTEGRITY_EXCEPTION`, "Can’t rename a status assigned to a campaign member. Assign members another status and try again.: Member Status", field Label.

### Requirement: Unique membership

The write SHALL fail with the recorded error.

#### Scenario: Unique membership

- **WHEN** the same person is added to the same campaign twice
- **THEN** the error is `DUPLICATE_VALUE`, "Already a campaign member."

### Requirement: Require a member identity

The write SHALL fail with the recorded error.

#### Scenario: Require a member identity

- **WHEN** a client inserts a member without a lead or contact
- **THEN** the error is `REQUIRED_FIELD_MISSING`, `Attempted to add a campaign member where either the member id 'null' or the campaign id '<15-char id>' is null.`

### Requirement: Transfer the default

Setting IsDefault SHALL clear the previous default.

#### Scenario: Transfer the default

- **WHEN** a second status is made default
- **THEN** only the new default has IsDefault set.

### Requirement: Member catalog

CampaignMember SHALL expose the recorded identity, status, response and person fields.

#### Scenario: Member catalog

- **WHEN** a client describes CampaignMember
- **THEN** describe returns prefix `00v` and the following fields: CampaignId (required), LeadId, ContactId (all three create-only; an update sending one fails `INVALID_FIELD_FOR_INSERT_UPDATE`), Status, HasResponded and FirstRespondedDate (read-only), read-only copies of the person (Name, FirstName, LastName, Salutation, Title, address fields, Email, Phone, Fax, MobilePhone, Description, DoNotCall, HasOptedOutOfEmail, HasOptedOutOfFax, LeadSource, CompanyOrAccount), Type (`Lead` or `Contact`), LeadOrContactId, LeadOrContactOwnerId.

### Requirement: Immutable member links

CampaignId, LeadId and ContactId SHALL be create-only.

#### Scenario: Immutable member links

- **WHEN** an update supplies any of these fields
- **THEN** the update fails with `INVALID_FIELD_FOR_INSERT_UPDATE`.

### Requirement: Omitted member status

A member created without Status SHALL receive the campaign default.

#### Scenario: Omitted member status

- **WHEN** the default is Sent and Status is omitted
- **THEN** the member has Status Sent.

### Requirement: Unknown member status

An unknown Status on create or update SHALL silently resolve to the campaign default.

#### Scenario: Unknown member status

- **WHEN** a client writes a label absent from that campaign
- **THEN** the write succeeds with the default status.

### Requirement: Response date

Member response fields SHALL track the assigned status.

#### Scenario: Response date

- **WHEN** a member moves into a responded status
- **THEN** HasResponded is true and FirstRespondedDate is today. Moving back to a non-responded status clears both.

### Requirement: Contact company

CompanyOrAccount SHALL use the account name for a contact member.

#### Scenario: Contact company

- **WHEN** a contact with an account joins a campaign
- **THEN** CompanyOrAccount contains the account name.

### Requirement: Current totals

All eight campaign totals SHALL reflect committed writes on the next read.

#### Scenario: Current totals

- **WHEN** a member, conversion or attributed opportunity changes a total
- **THEN** the next read counts lead links (including converted leads), converted leads, contact links, responses, all opportunities and won opportunities, and sums Amount for all and won opportunities separately.

### Requirement: Conversion preserves membership

Conversion SHALL retain the member row, add ContactId and preserve Status and HasResponded.

#### Scenario: Conversion preserves membership

- **WHEN** a lead member converts to a new contact
- **THEN** Type becomes Contact and the member counts toward both lead and contact totals.

### Requirement: Conversion attribution

A conversion opportunity SHALL be attributed to the primary campaign.

#### Scenario: Conversion attribution

- **WHEN** a member lead in one readable campaign converts with a new opportunity
- **THEN** the campaign counts the new opportunity. The reference capture ended with NumberOfLeads 2, NumberOfConvertedLeads 1, NumberOfContacts 2 and NumberOfOpportunities 1.

### Requirement: Primary campaign source

Opportunity.CampaignId SHALL represent Primary Campaign Source, a lookup to Campaign.

#### Scenario: Primary campaign source

- **WHEN** a candidate client describes the lookup
- **THEN** its child relationship is Opportunities. The reference administrator could observe attribution through totals but could not see the field.

### Requirement: Administrator writes

An administrator SHALL be able to create campaigns, members and statuses without Marketing User.

#### Scenario: Administrator writes

- **WHEN** an administrator without that flag creates those records with valid fields
- **THEN** the writes succeed.

### Requirement: Member status describe

CampaignMember.Status SHALL describe as an unrestricted picklist with no values.

#### Scenario: Discovering available statuses

- **WHEN** a client describes CampaignMember.Status
- **THEN** the field has no catalog picklist values. The available labels come from the campaign’s CampaignMemberStatus records.
