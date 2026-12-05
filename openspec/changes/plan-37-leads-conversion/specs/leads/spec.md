# Spec: leads

## Purpose

Track a prospect through qualification and conversion while preserving the
caller's sharing, object permissions and field security. Literal metadata,
messages, mappings and provenance are in the
[D37 compatibility record](../../../../../docs/compat/plan-37-leads-conversion.md).

## ADDED Requirements

### Requirement: Lead and status metadata
<!-- id: lead-01 -->
New and upgraded tenants SHALL have a searchable, owner-shared Lead (00Q),
its layouts, All Open Leads view and the D37-04 grants. REST, SOQL, SOSL,
Composite, describe and reporting SHALL use normal object capabilities.
Every API user SHALL be able to read LeadStatus. The candidate SHALL seed the
D37-01 statuses and D37-03 picklists, omit MobilePhone and expose the five
conversion fields as neither createable nor updateable.

#### Scenario: ordinary lead creation
- **WHEN** a caller supplies LastName and Company and omits Status
- **THEN** Status defaults to New and IsConverted is false
- **AND** a subsequent ordinary write of Qualified leaves IsConverted false

### Requirement: Conversion authority and atomicity
<!-- id: lead-02 -->
Conversion SHALL require Convert Leads, object and sharing Edit on Lead,
Create on each new target, Read on a reused account and Edit on a reused
contact. A reused contact SHALL belong to the supplied account. The service
SHALL apply D37-05 errors and D37-08 field filtering. It SHALL lock the lead
and commit all changes, including history and contact role, in one transaction.

#### Scenario: late failure
- **WHEN** contact or opportunity creation fails validation after account creation
- **THEN** all writes roll back and the lead remains unconverted

#### Scenario: inaccessible target
- **WHEN** the supplied account is missing or hidden
- **THEN** both cases return the same D37-05 cross-reference error

### Requirement: Targets and conversion state
<!-- id: lead-03 -->
The service SHALL apply D37-06 mappings, preserve a reused account and update
only LeadSource on a reused contact when overwriteLeadSource is requested.
A new opportunity SHALL use the supplied name or Company, first active open
stage by SortOrder, UTC calendar quarter end and a primary contact role with
null Role. New records SHALL use the authorized ownerId or the caller.
Success SHALL set Status to the required converted status, IsConverted to true,
ConvertedDate to today's UTC date and the three target references. Subsequent
updates and conversions SHALL fail. Deletion SHALL follow normal delete access.

#### Scenario: omit the deal
- **WHEN** doNotCreateOpportunity is true
- **THEN** account and contact are linked, opportunityId is null and no opportunity or role is created

#### Scenario: concurrent conversions
- **WHEN** two authorized callers convert the same lead
- **THEN** only one conversion commits and the other returns CANNOT_UPDATE_CONVERTED_LEAD

### Requirement: Candidate conversion action
<!-- id: lead-04 -->
POST /services/data/v65.0/candidate/leads/{id}/convert SHALL accept strict
camelCase JSON using the inputs in the design. OpenAPI SHALL mark the action
with x-source: candidate and cover it through traffic validation. Success
SHALL return HTTP 200 with leadId, accountId, contactId and nullable
opportunityId. Errors SHALL use an array of objects with errorCode and message.

#### Scenario: invalid request
- **WHEN** the body contains an unknown key
- **THEN** return 400 before any write

#### Scenario: hidden lead
- **WHEN** the caller cannot see the lead
- **THEN** return 404 with NOT_FOUND

### Requirement: Leads tab and Convert page
<!-- id: lead-05 -->
The tab SHALL provide the live list and record page. The path SHALL show active
non-converted statuses. The Convert action on an unconverted lead requires
Convert Leads and Create on Account and Contact. The page SHALL offer a new
account prefilled from Company or an existing account, a new or associated
contact, optional named opportunity, converted status and owner. Controls SHALL
support keyboard use, accessible labels, RTL and en_US, de, fr, pt_BR and iw.
Success SHALL link to each resulting record. The converted record page SHALL
show its targets and omit edit and convert actions.

#### Scenario: caller cannot create opportunities
- **WHEN** an otherwise eligible caller opens Convert without Create on Opportunity
- **THEN** the page hides the opportunity section and submits doNotCreateOpportunity

### Requirement: Acceptance evidence
<!-- id: lead-06 -->
CI SHALL cover conversion as System Administrator and Standard User, same-user
JSforce SOQL readback, Read Only denial and refusal of converted-lead edits.

#### Scenario: browser conversion
- **WHEN** a user converts a lead with defaults and follows the opportunity link
- **THEN** the opportunity shows the expected name and primary contact
