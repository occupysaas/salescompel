# Spec: validation-rules

## ADDED Requirements

### Requirement: Enforce active rules on every user write

The record service SHALL run every active, accepted validation rule of the object on each user-initiated create and update through REST, Composite, Collections, Bulk and the app, after field validation, the before-save hook and defaults, and before the row is stored. Rules SHALL run on updates that change no field. System writes (lead convert, quote sync, roll-up recalculation, undelete, setup objects) SHALL NOT run rules.

#### Scenario: an update changes nothing

- **WHEN** a stored Contact already breaks an active rule and a client sends an update with an empty body or with its stored values
- **THEN** the update is refused with the rule's error.

#### Scenario: an object without a record hook

- **WHEN** an active rule on Account is broken by a REST create
- **THEN** the create is refused, as on objects with a hook.

#### Scenario: lead convert creates records

- **WHEN** a lead is converted while a rule on Contact would refuse the new contact
- **THEN** the conversion succeeds.

### Requirement: Write functions in rules

Rules SHALL support `ISNEW()`, `ISCHANGED(field)` and `PRIORVALUE(field)`. `ISNEW` SHALL be true only on create. `ISCHANGED` SHALL be false on create and compare old and new values on update, with blank and empty text equal and text compared case-sensitively. `PRIORVALUE` SHALL return the stored value on update and the new value on create. Outside a rule these functions SHALL be refused with "Function <NAME> may not be used in this type of formula".

#### Scenario: PRIORVALUE on create

- **WHEN** a rule `PRIORVALUE(Title) = "X"` is active and a Contact is created with Title X
- **THEN** the create is refused.

#### Scenario: ISNEW in a formula field

- **WHEN** a formula field uses `ISNEW()`
- **THEN** compilation is refused with "Function ISNEW may not be used in this type of formula".

### Requirement: Report failures as Salesforce does

A refused save SHALL return HTTP 400 with one `FIELD_CUSTOM_VALIDATION_EXCEPTION` error per failing rule, carrying the rule's message HTML-escaped and `fields` holding the error display field or an empty list for top of page. Errors SHALL be ordered with field-located rules first, then top-of-page rules, each group by rule name. A rule whose value is blank SHALL pass. A runtime error in a rule SHALL fail that rule with `Validation Formula "<Rule>" Invalid (<reason>)`, SHALL let the other rules report, and SHALL NOT abort the transaction.

#### Scenario: several rules fail

- **WHEN** two field-located rules and one top-of-page rule fail on one save
- **THEN** the response lists the two field errors by rule name, then the top-of-page error.

#### Scenario: division by zero in a rule

- **WHEN** a rule divides by a field holding zero
- **THEN** the save is refused with `Validation Formula "<Rule>" Invalid (Division by zero)` on the rule's error field.

### Requirement: Partial success and all-or-none

Collections SHALL report rule errors per row with HTTP 200. With `allOrNone` false, passing rows SHALL be saved and failing rows SHALL report their rule errors. Only when `allOrNone` is true and at least one row fails SHALL nothing be saved, with failing rows keeping their rule errors and passing rows reporting `ALL_OR_NONE_OPERATION_ROLLED_BACK`; when every row passes, all rows SHALL be saved. Bulk results SHALL put each error in `sf__Error` as `CODE:message:field --`.

#### Scenario: all-or-none with one failing row

- **WHEN** a Collections create with `allOrNone` true has one passing and one failing row
- **THEN** the passing row reports `ALL_OR_NONE_OPERATION_ROLLED_BACK`, the failing row reports the rule error, and no row is stored.

#### Scenario: Bulk ingest with a failing row

- **WHEN** a Bulk 2.0 insert has a row that breaks a top-of-page rule
- **THEN** its `sf__Error` is `FIELD_CUSTOM_VALIDATION_EXCEPTION:<message>:--`.

### Requirement: Deploy and retrieve rules

Deploying a `ValidationRule` SHALL check its formula with the engine. A syntax or type error SHALL fail the component with the observed message, whether the rule is active or not, and store nothing. A rule the engine refuses for an unsupported feature SHALL be stored but not enforced, with an informational message. Deploy SHALL be additive; destructive changes SHALL delete rules. Retrieve SHALL return every stored rule, including rules created on the page, sorted by full name.

#### Scenario: a rule left out of a later deploy

- **WHEN** an object is deployed again without one of its rules
- **THEN** the rule is kept.

#### Scenario: a rule with a global variable

- **WHEN** a rule using `$User` is deployed
- **THEN** it is stored, not enforced, and the dry run reports it.

### Requirement: Protect fields that rules read

Deleting a field that any rule references, or changing its type so that a rule no longer compiles, SHALL be refused, for active and inactive rules alike. Compatible changes, such as a number scale change, SHALL be allowed. The admin API SHALL refuse with `FIELD_INTEGRITY_EXCEPTION` and name each rule as `Object.Rule`. A Metadata deploy SHALL fail the component with Salesforce's observed texts: a deletion names the rule ("This custom field is referenced elsewhere in salesforce.com. : Validation Rule - <Rule>."), and a type change says "Cannot change type due to existing data" without naming it.

#### Scenario: deleting a referenced field

- **WHEN** a destructive deploy deletes a field an inactive rule reads
- **THEN** the deploy fails and names the rule.

#### Scenario: retyping a referenced field through deploy

- **WHEN** a deploy changes a Number field that a rule compares with a number to Text
- **THEN** the component fails with "Cannot change type due to existing data".

### Requirement: Manage rules on an admin page

Users with Modify All Data SHALL list, create, edit, activate and delete rules on a Setup page. The editor SHALL check syntax as the user types, show the engine's message and position, and save through the same storage as deploy.

#### Scenario: a syntax error while typing

- **WHEN** the formula is missing a closing parenthesis
- **THEN** the editor shows the problem at its line and column and Save is refused.

### Requirement: Test a rule against stored records

Before activation, the page SHALL report how many stored records visible to the admin the rule would reject, with up to 20 links, evaluated read-only under a time limit. Rules using `ISCHANGED` or `PRIORVALUE` SHALL be reported as untestable.

#### Scenario: a hidden failing record

- **WHEN** a failing record is not visible to the admin
- **THEN** it is neither counted nor linked.

### Requirement: Data loads and the dry run

`salescompel load` SHALL skip rules by default and run them with `--validation-rules=run`. The dry run SHALL report a blocker naming the reason for each rule the engine refuses, and for accepted rules the number of exported rows the rule would reject with up to five record IDs. `validation-rule-inactive` SHALL no longer be reported for accepted rules.

#### Scenario: a rule rejects exported rows

- **WHEN** three of ten exported Opportunity rows break an accepted rule
- **THEN** the dry run reports a warning with the count 3 and their IDs.
