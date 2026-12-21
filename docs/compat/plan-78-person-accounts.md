no org; documentation only

# Plan 78 — Person accounts

Task 1, 2026-12-21. No Dev Hub, scratch org, profile, API session or client
version to report. No captures, so no `compat/fixtures/plan-78/` directory.
Under [CLEAN_ROOM.md](../../CLEAN_ROOM.md), `documented` means a public
source states the behavior. `assumed` identifies a proposed SalesCompel
contract and its rationale. No row represents a live test.

## Sources

Fetched with curl on 2026-12-21. S1–S4 and S7–S9 are Salesforce Object
Reference field entries. For S5 and S6 curl returned the Help shell, so
the article text was read through the public web index.

| Ref | Public page | Evidence | Status |
|---|---|---|---|
| S1 | [Account](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-account.html) | Field properties, person record type, generated Name, associated Contact and business restrictions | documented |
| S2 | [Contact](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-contact.html) | Read-only person flag | documented |
| S3 | [RecordType](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-recordtype.html) | Feature-dependent IsPersonType | documented |
| S4 | [Lead](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html) | Company nullability and conversion | documented |
| S5 | [Viewing contacts](https://help.salesforce.com/s/articleView?id=sales.contacts_view.htm&language=en_US&type=5) | List navigation and Recently Viewed exception | documented |
| S6 | [Self-service enablement](https://help.salesforce.com/s/articleView?id=release-notes.rn_sales_accounts_enable_person_accounts.htm&language=en_US&release=238&type=5) | Sharing alternatives, existing Account record type and matching profile read access | documented |
| S7 | [CampaignMember](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-campaignmember.html) | ContactId targets Contact | documented |
| S8 | [OpportunityContactRole](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitycontactrole.html) | ContactId targets Contact | documented |
| S9 | [Task](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-task.html) | WhoId targets Contact or Lead | documented |

## Decisions

Error pairs below are exact API status codes and messages. The sources
do not establish their wording. Each failed write leaves the pair unchanged.

| ID | Status | Contract and basis |
|---|---|---|
| D78-01 | documented | S6 permits Setup enablement with Contact ControlledByParent or both Account and Contact Private. S1 and S3 gate person fields on enablement. |
| D78-01 | assumed | Enable once, idempotently, with no undo to preserve links. Seed PersonAccount and, if needed, Business_Account for tenants lacking types. Hide all new describe fields until enabled. Any disabled person path returns `FEATURENOTENABLED` — `Person accounts are not enabled for this organization.` per the plan's feature gate. |
| D78-02 | assumed | Uniform nullable Account columns including bin, Contact flag and unique tenant/PersonContactId link avoid per-tenant DDL and prevent sharing one Contact across accounts. |
| D78-03 | documented | S1–S3 give the fields below. Account.Name allows create/update generally. A person record derives it from first, middle, last and suffix where available. LastName is required for a person. Business records cannot set person fields. |
| D78-03 | assumed | Mirror only available Contact fields. Maintain `X__c` → `X__pc` through Contact schema changes and reject independent Account deployment to keep one definition. |
| D78-04 | assumed | Use RecordTypeId to select kind per S1. Reject either cross-kind change with `FIELD_INTEGRITY_EXCEPTION` — `Cannot change the record type between business and person accounts.` Conversion is outside scope. |
| D78-04 | assumed | Person Name write → `INVALID_FIELD_FOR_INSERT_UPDATE` — `Unable to create/update fields: Name`. Business person-field write → `INVALID_FIELD_FOR_INSERT_UPDATE` — `Unable to create/update fields: LastName` or `Unable to create/update fields: PersonEmail`. Substitute the offending API name for other fields to identify the invalid input. |
| D78-05 | assumed | Account creates or updates one Contact atomically with matching fields, owner and currency. Skip Contact triggers, flows and validation rules to avoid duplicate side effects. Roll back both on failure. |
| D78-06 | assumed | Direct person Contact create or update → `FIELD_INTEGRITY_EXCEPTION` — `Cannot create or update a person contact directly. Use the person account instead.` Ordinary Contact assigned to a person Account → `FIELD_INTEGRITY_EXCEPTION` — `Cannot associate a contact with a person account.` Both enforce the single writer. |
| D78-07 | assumed | REST, Composite, Collections and Bulk API 2.0 use identical create/update/delete rules through the shared service. Upsert, load, conversion and automation also maintain the pair to prevent drift. |
| D78-08 | assumed | Direct person Contact delete → `DELETE_FAILED` — `Cannot delete a person contact directly. Delete the person account instead.` Cascade Account delete, SOAP undelete with original IDs and purge together to preserve references. |
| D78-09 | assumed | SOQL on Account exposes and filters person columns. SOQL on Contact returns the row with Id = Account.PersonContactId, IsPersonAccount = true and AccountId = Account.Id, consistent with S1–S2. SOSL returning both objects yields only the Account once for matching name, email or phone to avoid duplicate hits. Account reports include it. |
| D78-10 | assumed | Transfer both owners together. Use parent access under ControlledByParent and ordinary private sharing for both-private tenants to reuse existing access checks. |
| D78-11 | assumed | Store the 003 PersonContactId in CampaignMember.ContactId, OpportunityContactRole.ContactId and Task.WhoId because S7–S9 accept Contact IDs and S1 supplies one. Resolve Event.WhoId and email recipients the same way. |
| D78-12 | documented | S4 marks Company nillable and specifies conversion to a person account for null Company with person record types enabled. |
| D78-12 | assumed | Company is optional when enabled. Treat blank as null. Without a target create a person for blank Company, a business plus Contact otherwise. Explicit business target uses normal business conversion even for blank Company. Existing person target reuses its Contact. Map name, email, phones, address and custom fields, return PersonContactId as contactId and ConvertedContactId and move memberships and activities there to preserve identity. Keep Company required when disabled. |
| D78-13 | assumed | Data Export includes Account.csv (Id, IsPersonAccount, PersonContactId, person fields) and Contact.csv (Id, IsPersonAccount, AccountId, mirrored fields). Each person contributes one row to each, both true, linked as in D78-09. Business flags are false. Expect the same shape on extract for round trips. |
| D78-14 | assumed | Count person Accounts and block disabled targets with `person-accounts-disabled` (demand item 4), recommending `salescompel person-accounts enable --tenant <id>` before load to avoid losing person data. |
| D78-15 | assumed | Load Account first, bind source person Contact ID to generated PersonContactId, never insert a second Contact. Report a missing Account as a failed Contact row. Warn on differences, Account wins. Reconcile both objects to detect dropped references. |
| D78-16 | documented | S5 includes person accounts in Contacts list views, opens the Account on selection and excludes them from Contacts Recently Viewed. |
| D78-16 | assumed | Show an indicator by default and route all person Contact links to Account for one editing surface. Offer record type selection and a localized person form with name parts, email, phones, birthdate and mailing address. |

## D78-03 field comparison

S1 individual field entries govern where its summary differs (the summary
lists Update for PersonContactId and Nillable for LastName). C/U/N/D mean
createable, updateable, nillable and defaulted on create. A missing flag
is false in that entry. The last column compares
[seed.go](../../internal/metadata/seed.go) with the proposed map.
Flags describe the object. D78-04 still checks each record's kind.

| Field on Account unless qualified | Type | Flags | Status | Local counterpart or action |
|---|---|---|---|---|
| Account.IsPersonAccount, Contact.IsPersonAccount, RecordType.IsPersonType | boolean | D | documented | New flags (S1–S3) |
| PersonContactId | reference Contact | N | documented | Generated link |
| Name | string | CU | documented | Existing Account field, generated on person records |
| FirstName, LastName | string | CUN, CU respectively | documented | Same names on Contact |
| Salutation | picklist | CUN | documented | Salutation |
| PersonEmail | email | CUN | documented | Email |
| PersonMobilePhone | phone | CUN | documented | MobilePhone |
| PersonBirthdate | date | CUN | documented | Birthdate |
| PersonTitle, PersonDepartment | string | CUN | documented | Title, Department |
| PersonMailingAddress | address | N | documented | MailingAddress, read compound, write parts |
| PersonMailingStreet | textarea | CUN | documented | MailingStreet |
| PersonMailingCity, PersonMailingState, PersonMailingPostalCode, PersonMailingCountry | string | CUN | documented | Corresponding Mailing parts |
| MiddleName, Suffix | string | CUN | documented | Absent, omit |
| PersonHomePhone, PersonOtherPhone | phone | CUN | documented | Absent, omit |
| PersonLeadSource | picklist | CUN | documented | Absent, omit |
| PersonHasOptedOutOfEmail, PersonDoNotCall | boolean | CUD | documented | Absent, omit |

Additional S1 fields absent from the seed and excluded from the map follow.
Prefix each suffix with `Person`. Braces expand each listed component.

| Suffixes | Type | Flags | Status |
|---|---|---|---|
| AssistantName, EmailBouncedReason, {First,Middle,Last,Informal}NameLocal | string | CUN | documented |
| AssistantPhone | phone | CUN | documented |
| HasOptedOutOfFax | boolean | CUD | documented |
| EmailBouncedDate | datetime | CUN | documented |
| IndividualId, ReportsToId | reference | CUN | documented |
| GenderIdentity, Pronouns, {Mailing,Other}{CountryCode,StateCode,GeocodeAccuracy} | picklist | CUN | documented |
| {Mailing,Other}{Latitude,Longitude} | double | CUN | documented |
| OtherAddress | address | N | documented |
| OtherStreet | textarea | CUN | documented |
| Other{City,State,PostalCode,Country} | string | CUN | documented |
| ActionCadenceAssigneeId, ActionCadenceId | reference | N | documented |
| ActionCadenceState | picklist | N | documented |
| ActiveTrackerCount | int | N | documented |
| FirstCallDateTime, FirstEmailDateTime, LastCURequestDate, LastCUUpdateDate, ScheduledResumeDateTime | datetime | N | documented |

## Open gaps

| ID | Status | Reason |
|---|---|---|
| G78-01 | assumed | Cross-kind conversion is deferred because it changes the linked Contact lifecycle. |
| G78-02 | assumed | Merge needs survivor and reference remapping rules outside this plan. |
| G78-03 | assumed | Person-account duplicate matching and enforcement are deferred to duplicate-rule work. |
| G78-04 | assumed | Household and relationship objects require other cloud schemas. |
| G78-05 | assumed | Contacts to Multiple Accounts needs a separate relationship model. |
| G78-06 | assumed | Carry forward [G77-14](plan-77-duplicate-rules.md). No standard person-account rule is seeded. Plan 77's alert localization remains unchanged. |
| G78-07 | assumed | No org. Verify describe, CRUD errors and automation, SOQL/SOSL, conversion, reference IDs and both CSVs against synthetic records before claiming parity. |
| G78-08 | assumed | Enablement bootstraps missing types and does not model S6's profile prerequisite in this plan. |
