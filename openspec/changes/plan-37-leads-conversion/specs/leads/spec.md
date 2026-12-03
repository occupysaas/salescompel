# Spec: leads

## Purpose

Track prospects with a Salesforce-compatible Lead subset and convert them into
accounts, contacts and opportunities. Literal values and their evidence are
defined by the Plan 37 compatibility record.

## ADDED Requirements

### Requirement: Lead catalog and upgrade
<!-- id: lead-01 -->
Every tenant SHALL have Lead (prefix `00Q`), read-only LeadStatus and the
conversion target fields the mapping needs. LastName, Company and Status SHALL
be required, and Status SHALL default to the default LeadStatus. Lead SHALL
support REST, SOQL, Composite, Collections, describe and the application. A
forward-only migration SHALL bring existing tenants to the same state with
forced tenant RLS, and SHALL NOT change access held by custom profiles or
permission sets.

#### Scenario: existing tenant upgrade
- **WHEN** a tenant created before this change is upgraded
- **THEN** its Lead catalog, statuses, seeded grants and layout match a new tenant
- **AND** its existing access to other records is unchanged

### Requirement: Lead write rules
<!-- id: lead-02 -->
Clients SHALL NOT write IsConverted, ConvertedDate, ConvertedAccountId,
ConvertedContactId or ConvertedOpportunityId. An ordinary write SHALL NOT set a
converted Status. A converted lead SHALL refuse every update and SHALL remain
readable and queryable.

#### Scenario: status alone does not convert
- **WHEN** a client updates Status to a converted value
- **THEN** the write is refused and the lead is not converted

### Requirement: Lead sharing
<!-- id: lead-03 -->
Lead SHALL have its own organization-wide default of None, Read, Edit or
ReadEditTransfer, initially ReadEditTransfer. ReadEditTransfer SHALL let a user
with Edit on leads change a lead's owner, SHALL NOT grant delete, and SHALL NOT
be accepted for another object. LeadShare SHALL be available at None and Read.
All API and query paths SHALL enforce the same access.

#### Scenario: transfer without delete
- **WHEN** a user edits a lead they do not own under ReadEditTransfer
- **THEN** they can change its owner
- **AND** they cannot delete it

### Requirement: Lead conversion
<!-- id: lead-04 -->
Conversion SHALL require Convert Leads, Edit on Lead, and Create and Edit on
Account and Contact, and on Opportunity unless it is declined. Links between the
records and the contact role SHALL need no further permission. It SHALL create or reuse an account and a contact,
and SHALL create, reuse or skip an opportunity as requested. New records SHALL
belong to the requested owner, or else to the lead's owner. Existing records
SHALL only gain values for empty fields, except LeadSource on an existing
contact when the caller asks to overwrite it. All changes SHALL commit together
or not at all.

#### Scenario: failed step
- **WHEN** any step of a conversion fails
- **THEN** no record created by that conversion remains
- **AND** the lead is unchanged

#### Scenario: concurrent conversions
- **WHEN** two requests convert the same lead
- **THEN** one succeeds and the other is refused without creating records

#### Scenario: hidden target
- **WHEN** a caller names an account, contact or opportunity they cannot read
- **THEN** the conversion answers as for an unknown ID

### Requirement: Conversion interface
<!-- id: lead-05 -->
`POST /services/data/v65.0/candidate/leads/{leadId}/convert` SHALL convert one
lead with the documented arguments as JSON, under the same authentication, scope
and API Enabled rules as other data requests. The application SHALL use it. A
SOAP `convertLead()` endpoint is not part of this change (G37-01).

#### Scenario: convert over HTTP
- **WHEN** a permitted client posts a converted status for a lead it can edit
- **THEN** the response carries the lead, account, contact and opportunity IDs

#### Scenario: hidden lead
- **WHEN** a client posts a conversion for a lead it cannot read
- **THEN** the response equals the one for an unknown lead

### Requirement: Lead application
<!-- id: lead-06 -->
The Leads tab SHALL list unconverted leads. An unconverted lead that the user
can edit SHALL offer Convert, with a new or existing account and contact, an
optional opportunity, and converted statuses read from LeadStatus. A converted
lead SHALL offer neither Edit nor Convert. The dialog SHALL be localized,
keyboard-usable and accessible to screen readers.

### Requirement: Lead acceptance
<!-- id: lead-07 -->
CI acceptance SHALL exercise lead creation, conversion, refused edits and access
by role with unmodified clients, and an English and a Hebrew browser journey.
