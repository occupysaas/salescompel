# Duplicate rules

## ADDED Requirements

### Requirement: Rules run on save

An active duplicate rule SHALL be checked when a record of its object is created or updated, after validation rules and before the record is written. A rule SHALL be checked on an update only when the update changes a field its matching rule reads. Lead conversion, undelete, system writes and the data load SHALL NOT run duplicate rules.

#### Scenario: Blocked save

- **WHEN** a save matches an existing record under a rule whose action for that operation is Block
- **THEN** nothing is written and the save fails with `DUPLICATES_DETECTED`, whatever the request's header says.

#### Scenario: Alert

- **WHEN** a save matches under a rule whose action is Allow with Alert
- **THEN** it fails with `DUPLICATES_DETECTED` and `allowSave` true, and the same save with `Sforce-Duplicate-Rule-Header: allowSave=true` succeeds.

#### Scenario: Report only

- **WHEN** a rule's action is Allow without Alert
- **THEN** the save succeeds.

#### Scenario: Edit of another field

- **WHEN** an update changes no field of a rule's matching rule
- **THEN** that rule is not checked.

### Requirement: Duplicate result

A refused save SHALL carry a `duplicateResult` with the rule's name, object and alert text, and for each matching rule that found duplicates its name, object and the matching records with a field-by-field comparison. A record SHALL hold its ID, and with `includeRecordDetails=true` also its name and the matching rule's fields. REST, Collections, Composite, Composite Graph and Composite Tree SHALL return it on the failed record's error.

#### Scenario: First rule decides

- **WHEN** several rules of an object would match
- **THEN** the result names the first by sort order, and later rules are not checked for that record.

### Requirement: Matching rules

A matching rule SHALL compare each of its items with the method it names and combine them with its filter logic. Exact SHALL match the same text ignoring case. Each fuzzy method SHALL match at its documented threshold. Two blank values SHALL match only when the item matches blanks, and one blank value SHALL NOT match.

#### Scenario: Documented examples

- **WHEN** the phone numbers 1-415-555-1234 and 1-415-555-5678, the ZIP codes 94104-1001 and 94104, or the first names Bob and Robert are compared with their method
- **THEN** they match; the streets "123 Market Street, Suite 100" and "123 Market Drive, Suite 300" do not.

#### Scenario: Another object

- **WHEN** a duplicate rule names a matching rule of another object with a field mapping
- **THEN** the saved record's mapped fields are compared with that object's records.

### Requirement: Standard rules

Every tenant SHALL have the standard account, contact and lead duplicate rules and their matching rules, active, with the documented criteria: an alert on create and no action on edit. A deployed duplicate rule of the same name SHALL replace a standard one, and a deployed matching rule of a standard name SHALL set only whether it is active.

#### Scenario: Contact that duplicates a lead

- **WHEN** a contact is created with the first name, last name and email of an existing lead
- **THEN** the standard contact rule reports the lead.

### Requirement: Sharing

A rule that enforces sharing SHALL find only records and fields the saving user can read. A rule that bypasses sharing SHALL find them without sharing and field permissions, unless the request asks for the current user's sharing.

#### Scenario: Unreadable object

- **WHEN** the matching record is of an object the saving user can't read and the rule enforces sharing
- **THEN** the save succeeds without a message.

### Requirement: Deploy, retrieve and dry run

A deploy SHALL check a duplicate or matching rule and fail it on a value or field it can't use. A duplicate rule with conditions SHALL be kept with a message that it does not run. Retrieve and listMetadata SHALL return deployed and standard rules. The dry run SHALL report a rule the deploy check applies as supported, and an active rule that does not run as `duplicate-rule-inactive` with the reason.

#### Scenario: Unknown matching method

- **WHEN** a matching rule names a method that is not one of the nine documented ones
- **THEN** the component fails and nothing of the deploy is applied.

### Requirement: App warning

When a save in the app is refused for duplicates, the app SHALL show the rule's message and the existing records, keep the form, and offer to save anyway only when the rule allows it.

#### Scenario: Save anyway

- **WHEN** the user chooses Save anyway on an alert
- **THEN** the record is sent again with the alert accepted and the form closes as after any save.
