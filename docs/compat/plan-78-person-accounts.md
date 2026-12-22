no org; documentation only

# Plan 78 — Person accounts

Task 1, 2026-12-21. No Dev Hub, scratch org, profile, API session or client
version to report. No captures, so no `compat/fixtures/plan-78/` directory.
Under [CLEAN_ROOM.md](../../CLEAN_ROOM.md), `documented` means a public
source states the behavior. `assumed` identifies a SalesCompel
contract and its rationale. No row represents a live test.

## Sources

Fetched on 2026-12-21. S1–S4 and S7–S9 are Salesforce Object
Reference field entries. S5 and S6 returned only the Help shell.
Neither article could be verified.

| Ref | Public page | Evidence | Status |
|---|---|---|---|
| S1 | [Account](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-account.html) | Field properties, person record type, generated Name, associated Contact and business restrictions | documented |
| S2 | [Contact](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-contact.html) | Read-only person flag | documented |
| S3 | [RecordType](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-recordtype.html) | Feature-dependent IsPersonType | documented |
| S4 | [Lead](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html) | Company nullability and conversion | documented |
| S5 | [Viewing contacts](https://help.salesforce.com/s/articleView?id=sales.contacts_view.htm&language=en_US&type=5) | List navigation and Recently Viewed exception | assumed |
| S6 | [Self-service enablement](https://help.salesforce.com/s/articleView?id=release-notes.rn_sales_accounts_enable_person_accounts.htm&language=en_US&type=5) | Sharing alternatives, existing Account record type and matching profile read access | assumed |
| S7 | [CampaignMember](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-campaignmember.html) | ContactId targets Contact | documented |
| S8 | [OpportunityContactRole](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitycontactrole.html) | ContactId targets Contact | documented |
| S9 | [Task](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-task.html) | WhoId targets Contact or Lead | documented |

## Decisions

D78-01 through D78-16 are implemented on the branch subject to the gaps below.
Evidence status remains documented or assumed pending reference-org testing.
Review and full CI are pending.

| ID | Status | Contract and basis |
|---|---|---|
| D78-01 | documented | S1 and S3 gate person fields on enablement. |
| D78-01 | assumed | S6 was unreadable. Retain the planned Setup options of Contact ControlledByParent or both Account and Contact Private pending verification. Enable once, idempotently, with no undo to preserve links. Adopt existing Account types named `PersonAccount` and `Business_Account` by developer name, preserving IDs and labels. Activate both, mark only the former as a person type and grant System Administrator visibility. Preserve existing defaults. Create missing PersonAccount and seed Business_Account when no other business type exists. Enablement does not convert existing rows. Hide all new describe fields until enabled. Reject disabled person paths. |
| D78-02 | assumed | Uniform nullable Account columns including bin, Contact flag and unique tenant/PersonContactId link avoid per-tenant DDL and prevent sharing one Contact across accounts. |
| D78-03 | documented | S1–S3 give the fields below. Account.Name allows create/update generally. A person record derives it from first, middle, last and suffix where available. LastName is required for a person. Business records cannot set person fields. |
| D78-03 | assumed | Treat null person values and unchecked person checkboxes as absent on business writes. Mirror only available Contact fields (exceptions in G78-11 and G78-12). Maintain `X__c` → `X__pc` through Contact schema changes and reject independent Account deployment to keep one definition. |
| D78-04 | assumed | Select the person type by RecordTypeId or the user’s default Account record type. In either case require LastName. Reject changes between kinds because conversion is outside scope. Enforce S1 write restrictions by kind. |
| D78-05 | assumed | Account creates or updates one Contact atomically with matching fields, owner and currency. Skip Contact triggers, flows and validation rules to avoid duplicate side effects. Roll back both on failure. |
| D78-06 | assumed | Reject direct person Contact writes and ordinary Contact assignments to person accounts to keep Account as the single writer. |
| D78-07 | assumed | REST, Composite, Collections and Bulk API 2.0 use identical create/update/delete rules through the shared service. Upsert, load, conversion and automation also maintain the pair to prevent drift. |
| D78-08 | assumed | Reject direct person Contact deletion. Cascade Account delete, SOAP undelete with original IDs and purge together to preserve references. |
| D78-09 | assumed | SOQL on Account exposes and filters person columns. SOQL on Contact returns the row with Id = Account.PersonContactId, IsPersonAccount = true and AccountId = Account.Id, consistent with S1–S2. SOSL returning both objects yields only the Account once for matching name, email or phone to avoid duplicate hits. Account reports include it. Previously indexed person Contact terms clear on the next index sync or rebuild. |
| D78-10 | assumed | Transfer both owners together. Use parent access under ControlledByParent and ordinary private sharing for both-private tenants to reuse existing access checks. |
| D78-11 | assumed | Store the 003 PersonContactId in CampaignMember.ContactId, OpportunityContactRole.ContactId and Task.WhoId because S7–S9 accept Contact IDs and S1 supplies one. Resolve Event.WhoId and email recipients the same way. |
| D78-12 | documented | S4 marks Company nillable and specifies conversion to a person account for null Company with person record types enabled. |
| D78-12 | assumed | Company is optional when enabled. Treat blank as null. Without a target create a person for blank Company, a business plus Contact otherwise. Explicit business target uses normal business conversion even for blank Company. Existing person target reuses its Contact. Keep standard Account mappings except Name and overlay person fields for name, email, address and custom fields, return PersonContactId as contactId and ConvertedContactId and move memberships and activities there to preserve identity. Keep Company required when disabled. |
| D78-12 | assumed | Without a Lead field mapping table, conversion falls back to matching custom field names. Lead X__c populates Account X__pc when Contact has X__c and no mapped value is available. |
| D78-13 | assumed | Data Export includes Account.csv (Id, IsPersonAccount, PersonContactId, person fields) and Contact.csv (Id, IsPersonAccount, AccountId, mirrored fields). Each person contributes one row to each, both true, linked as in D78-09. Business flags are false. Expect the same shape on extract for round trips. |
| D78-14 | assumed | Count person Accounts and block disabled targets with `person-accounts-disabled` (demand item 4), recommending `salescompel person-accounts enable --tenant <id>` before load to avoid losing person data. |
| D78-15 | assumed | Load Account first, bind source person Contact ID to generated PersonContactId, never insert a second Contact. Report a missing Account as a failed Contact row. Warn on differences, Account wins. Reconcile both objects to detect dropped references. |
| D78-16 | assumed | S5 was unreadable. Keep the planned Contacts list behavior pending verification. Include person accounts and open the Account on selection, but exclude them from Contacts Recently Viewed. |
| D78-16 | assumed | Show an indicator by default and route all person Contact links to Account for one editing surface. Offer record type selection and a localized person form with name parts, email, phones, birthdate and mailing address. |
| D78-17 | assumed | Submit the Account for approval. Reject person Contact submissions. The ordinary Account lock governs edits and lead conversion (D75-11). System saves are exempt. Permitted Account writes mirror to the Contact as usual, including custom fields. Business accounts reject populated person field actions. See D75-19 through D75-22. |

## Write errors

All pairs are assumed. No source verifies the exact wording. Failed writes
leave both records unchanged. Replace `<field>` with the offending API
name, such as `LastName` or `PersonEmail`.

| Decision | Condition | Code | Message |
|---|---|---|---|
| D78-01 | Feature disabled | `FEATURENOTENABLED` | `Person accounts are not enabled for this organization.` |
| D78-04 | Change account kind | `FIELD_INTEGRITY_EXCEPTION` | `Cannot change the record type between business and person accounts.` |
| D78-04 | Write Name on a person account | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Unable to create/update fields: Name` |
| D78-04 | Write a person field on a business account | `INVALID_FIELD_FOR_INSERT_UPDATE` | `Unable to create/update fields: <field>` |
| D78-06 | Create or update a person Contact directly | `FIELD_INTEGRITY_EXCEPTION` | `Cannot create or update a person contact directly. Use the person account instead.` |
| D78-06 | Assign an ordinary Contact to a person account | `FIELD_INTEGRITY_EXCEPTION` | `Cannot associate a contact with a person account.` |
| D78-08 | Delete a person Contact directly | `DELETE_FAILED` | `Cannot delete a person contact directly. Delete the person account instead.` |

## D78-03 field comparison

Use the individual LastName entry where S1’s summary lists Nillable. C/U/N/D mean
createable, updateable, nillable and defaulted on create. A missing flag
is false in that entry. The last column compares
[seed.go](../../internal/metadata/seed.go) with the implemented map.
Flags describe the object. D78-04 still checks each record's kind.

| Field on Account unless qualified | Type | Flags | Status | Local counterpart or action |
|---|---|---|---|---|
| Account.IsPersonAccount, Contact.IsPersonAccount, RecordType.IsPersonType | boolean | D | documented | New flags (S1–S3) |
| PersonContactId | reference Contact | UN | documented | S1 lists “Filter, Nillable, Update”. SalesCompel deliberately omits Update (N only) because the generated link is never caller-written. |
| Name | string | CU | documented | S1 Account Name properties list “Create, Filter, Group, Sort, Update”. Generated on person records. |
| FirstName, LastName | string | CUN, CU respectively | documented | Same names on Contact |
| Salutation | picklist | CUN | documented | Salutation |
| PersonEmail | email | CUN | documented | Email |
| PersonMobilePhone | phone | CUN | documented | MobilePhone |
| PersonBirthdate | date | CUN | assumed (no org) | The reference page (S1) writes PersonBirthDate. SalesCompel uses PersonBirthdate and maps it to Contact.Birthdate. |
| PersonTitle, PersonDepartment | string | CUN | documented | Title, Department |
| PersonMailingAddress | address | N | documented | MailingAddress, read compound, write parts |
| PersonMailingStreet | textarea | CUN | documented | MailingStreet |
| PersonMailingCity, PersonMailingState, PersonMailingPostalCode, PersonMailingCountry | string | CUN | documented | Corresponding Mailing parts |
| MiddleName, Suffix | string | CUN | documented | Absent, omit |
| PersonHomePhone, PersonOtherPhone | phone | CUN | documented | Absent, omit |
| PersonLeadSource | picklist | CUN | documented | Absent, omit |
| PersonHasOptedOutOfEmail | boolean | CUD | documented | HasOptedOutOfEmail (Plan 80) |
| PersonEmailBouncedDate | datetime | CUN | documented | EmailBouncedDate (Plan 80) |
| PersonEmailBouncedReason | string | CUN | documented | EmailBouncedReason (Plan 80) |
| PersonDoNotCall | boolean | CUD | documented | Absent, omit |

Additional S1 fields absent from the seed and excluded from the map follow.
Prefix each suffix with `Person`. Braces expand each listed component.

| Suffixes | Type | Flags | Status |
|---|---|---|---|
| AssistantName, {First,Middle,Last,Informal}NameLocal | string | CUN | documented |
| AssistantPhone | phone | CUN | documented |
| HasOptedOutOfFax | boolean | CUD | documented |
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
| G78-08 | assumed | Enablement bootstraps missing types and omits the unverified profile prerequisite (S6) in this plan. |
| G78-09 | assumed | Lead lacks MobilePhone, so conversion cannot populate PersonMobilePhone from it. |
| G78-10 | assumed | Load discards populated Contact-only values such as Phone and Description. `person-contact-differs` details the fields and sample rows. Reconciliation reports `load-gap` for these fields. |
| G78-11 | assumed | Contact auto-numbers and roll-up summaries have no Account mirror. Their counters and aggregate relationships belong to Contact. Account copies omit uniqueness and external ID flags. Master-detail fields become nullable lookups with SetNull to avoid cascading Account deletion. |
| G78-12 | assumed | The catalog stores no controlling field name. Account picklists retain their values but omit the dependency and validFor masks until the controller can be resolved. |
| G78-13 | assumed | Lead Description maps to Contact Description, which has no person field. Person conversion omits it. |
| G78-14 | assumed | Undeleting the pair restores both records without approval history. Deletion removes requests under D75-18. |

## Tests

These are candidate checks. Their presence does not establish Salesforce parity.

| Test name | Decision |
|---|---|
| `TestPersonAccountsCommandUsage`, `TestEnablePersonAccountsTwice`, `TestEnablePersonAccountsPrivatePair`, `TestEnablePersonAccountsNeedsParentSharing`, `TestPersonAccountNotEnabled` | D78-01 |
| `TestPersonAccountsMigration` | D78-02 |
| `TestSnapshotWithoutPersonAccounts`, `TestSnapshotWithPersonAccounts`, `TestContactCustomFieldAddsPC`, `candidateContractShapes` | D78-01, D78-03 |
| `TestPersonAccountNameNotWritable`, `TestBusinessAccountRefusesPersonFields`, `TestPersonAccountKindChangeRefused` | D78-04 |
| `TestPersonAccountCreateMakesContact`, `TestPersonAccountUpdateMirrors`, `TestPersonAccountRollbackLeavesNoContact` | D78-05 |
| `TestPersonContactDirectWriteRefused`, `TestBusinessContactCannotJoinPersonAccount` | D78-06 |
| `TestPersonAccountEveryWritePath`, `TestPersonAccountUpsertCreatesOneContact` | D78-07 |
| `TestPersonAccountDeleteTakesContact`, `TestPersonContactDeleteRefused`, `TestPersonAccountUndeleteRestoresContact`, `TestPersonAccountEmptyBin` | D78-08 |
| `TestPersonAccountReads`, `TestPersonAccountSearchRebuild` | D78-09 |
| `TestPersonAccountOwnerTransfer` | D78-10 |
| `TestPersonAccountReferences` | D78-11 |
| `TestConvertLeadToPersonAccount`, `TestConvertLeadWithCompanyStaysBusiness`, `TestConvertLeadIntoExistingPersonAccount`, `TestConvertLeadPersonWithoutSetting` | D78-12 |
| `TestExportPersonAccountsRoundTrip` | D78-13, D78-15 |
| `TestDryRunPersonAccountsDisabled`, `TestDryRunPersonAccountsEnabled`, `TestDryRunBusinessOnlyPersonColumns` | D78-14 |
| `TestLoadPersonAccounts`, `TestLoadPersonContactDiffers`, `TestLoadPersonContactWithoutAccount`, `TestLoadPersonContactFields`, `TestExpectPersonContactGap` | D78-15 |
| `person account: create from the Accounts tab and log a call` | D78-16 |
| `accounts/person-accounts` (JSforce, simple-salesforce and sf data) | D78-01, D78-05, D78-07, D78-09 |
