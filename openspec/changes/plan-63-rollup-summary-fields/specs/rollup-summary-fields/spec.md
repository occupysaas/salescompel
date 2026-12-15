# Spec: rollup-summary-fields

## ADDED Requirements

### Requirement: Four operations with filters over a custom master-detail relationship

A roll-up summary field SHALL sit on the master of a master-detail field whose detail is a custom object, and SHALL hold `COUNT` of the detail records, or `SUM`, `MIN` or `MAX` of one detail field, over the detail records that match its filters. `SUM` SHALL take number, currency and percent fields; `MIN` and `MAX` SHALL take those and date and date-time fields. With no matching detail record, `COUNT` and `SUM` SHALL be 0 and `MIN` and `MAX` SHALL be null. Several filter items SHALL combine with AND, and each SHALL have the meaning the same filter has in a list view. A master SHALL carry at most 25 roll-ups.

#### Scenario: count with a filter

- **WHEN** a master has three detail records and a count roll-up filters on `Stage__c` equals `Won`, which two of them match
- **THEN** the roll-up is 2.

#### Scenario: sum of a currency field

- **WHEN** a master's detail records hold amounts 10.50 and 4.25
- **THEN** a sum roll-up of the amount is 14.75.

#### Scenario: min of a date field

- **WHEN** a master's detail records hold the dates 2026-03-01 and 2026-01-15
- **THEN** a min roll-up of the date is 2026-01-15.

#### Scenario: max of a number field

- **WHEN** a master's detail records hold the numbers 3 and 8
- **THEN** a max roll-up of the number is 8.

#### Scenario: no matching detail record

- **WHEN** a master has no detail record that matches the filters
- **THEN** its count and sum roll-ups are 0 and its min and max roll-ups are null.

#### Scenario: two filters

- **WHEN** a count roll-up has two filter items and a detail record matches only one of them
- **THEN** that record is not counted.

### Requirement: The value is right when the detail write commits

The record service SHALL write every roll-up value itself, in the transaction of the detail write, so the value is the aggregate over the detail rows that exist when that transaction commits. It SHALL do so on create, update, delete, undelete and reparent of a detail record, through REST, sObject Collections, Composite, Bulk and a data load. It SHALL lock the masters before it touches a detail row, and a delete SHALL also lock the surviving masters of the junction rows its cascade reaches. A value that no longer fits its column SHALL fail the detail write with HTTP 400 `NUMBER_OUTSIDE_VALID_RANGE` and store nothing.

#### Scenario: create a detail record

- **WHEN** a detail record is created under a master
- **THEN** the master's roll-ups include it when the create commits.

#### Scenario: update a summarized field

- **WHEN** a detail record's summarized field or filter field is changed
- **THEN** the master's roll-ups follow the new value when the update commits.

#### Scenario: delete a detail record

- **WHEN** a detail record is deleted
- **THEN** the master's roll-ups leave it out when the delete commits.

#### Scenario: undelete a detail record

- **WHEN** a deleted detail record is restored from the recycle bin
- **THEN** its live master's roll-ups include it again.

#### Scenario: reparent a detail record

- **WHEN** a detail record is moved from one master to another
- **THEN** the roll-ups of both masters are right when the update commits.

#### Scenario: every write path

- **WHEN** detail records are written through REST, sObject Collections, Composite and Bulk ingest
- **THEN** the master's roll-ups are right after each of them.

#### Scenario: a data load

- **WHEN** a data load inserts detail records
- **THEN** the masters' roll-ups are calculated when the load finishes its derived values.

#### Scenario: a junction row under a master's delete

- **WHEN** master A is deleted and its cascade removes junction records whose second master B survives, while another transaction writes a junction record under B
- **THEN** neither transaction deadlocks and B's roll-ups are right when both have committed.

### Requirement: Existing records are calculated by a background job

When a roll-up is created or its calculation changes, a job SHALL calculate it for the masters that already exist, in batches, outside the transaction that made the change. A batch SHALL take only the shared catalog lock, never the exclusive one. A job SHALL keep its place, so that after a stop it resumes after the last master it finished. `salescompel schema rollup recalculate` SHALL queue such a job and run it to the end.

#### Scenario: a new roll-up on existing records

- **WHEN** a roll-up is created on a master object that already has records
- **THEN** a job calculates every existing master, and the field reports `calculating` until it ends.

#### Scenario: a changed definition

- **WHEN** a roll-up's operation, summarized field or filters change
- **THEN** a new job recalculates every master, and a change of the label alone queues none.

#### Scenario: resume after a stop

- **WHEN** the worker stops while a job is running and starts again
- **THEN** the job resumes after the last master it saved and every later master ends right.

#### Scenario: no exclusive catalog lock

- **WHEN** another session holds the shared catalog lock
- **THEN** a job batch still completes.

### Requirement: An ordinary read-only field

A roll-up SHALL be served as a field of its result's type on every read path, and SHALL be refused on every write path. Describe SHALL give it `calculated: true`, `createable: false`, `updateable: false` and `nillable: true`.

#### Scenario: describe

- **WHEN** a client describes the master object
- **THEN** the roll-up has its result's type, `calculated: true`, `createable: false`, `updateable: false` and `nillable: true`.

#### Scenario: SOQL and list views

- **WHEN** a SOQL query selects, filters and sorts on the roll-up, and a list view filters on it
- **THEN** both return the stored values.

#### Scenario: every write path refuses it

- **WHEN** a client writes the roll-up through REST, sObject Collections or Bulk
- **THEN** the write is refused with `INVALID_FIELD_FOR_INSERT_UPDATE`.

### Requirement: Deploy, retrieve, CLI and dry run

Deploy and `schema field create` SHALL sort each roll-up definition into one of three outcomes. A supported definition SHALL become a live field with its job. An unsupported definition (a formula or roll-up operand, a standard detail object, a detail object that a price book entry cascade reaches, a relative date filter value, a filter item with `valueField`) SHALL stay a stored artifact, with a message that gives the reason. An invalid definition SHALL fail with the check's message and store nothing. Retrieve SHALL write a live roll-up as a `Summary` custom field that deploys again without change. The dry run SHALL NOT report `rollup-not-live` for a roll-up SalesCompel calculates.

#### Scenario: a supported definition

- **WHEN** a count roll-up over a custom master-detail field is deployed
- **THEN** the field is created, its job is queued and the deploy succeeds.

#### Scenario: an unsupported definition

- **WHEN** a roll-up whose summarized field is a formula field is deployed
- **THEN** it is stored as an artifact and the deploy message gives the reason.

#### Scenario: an invalid definition

- **WHEN** a roll-up with a filter operation `within` is deployed
- **THEN** the component fails with the check's message and nothing is stored.

#### Scenario: retrieve round trip

- **WHEN** a deployed roll-up is retrieved and the result is deployed again
- **THEN** the file has `type` `Summary` and a lower-case `summaryOperation`, and the second deploy changes nothing and queues no job.

#### Scenario: no rollup-not-live for a calculated roll-up

- **WHEN** an export holds a roll-up that SalesCompel calculates
- **THEN** the dry run reports it as supported and reports no `rollup-not-live`.
