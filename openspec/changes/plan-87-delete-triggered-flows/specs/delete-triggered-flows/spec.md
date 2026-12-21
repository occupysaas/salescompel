# Spec: delete-triggered-flows

## ADDED Requirements

### Requirement: Activate a before-delete flow

Activation SHALL accept an `AutoLaunchedFlow` whose start has `triggerType` `RecordBeforeDelete`, an object, optional entry conditions and an optional trigger order, with `recordTriggerType` `Delete` or absent. `$Record` SHALL be read-only and `$Record__Prior` SHALL NOT exist. Activation SHALL refuse a save event, a record-changed requirement, an `IsChanged` condition, scheduled paths and an assignment to `$Record`. The dry run SHALL report an accepted active before-delete flow as supported.

#### Scenario: a save event on a delete flow

- **WHEN** a flow with a `RecordBeforeDelete` start and `recordTriggerType` `Update` is activated
- **THEN** activation is refused with a reason naming `recordTriggerType`, and the dry run reports the flow as `flow-inactive`.

### Requirement: Run before the record is deleted

When a record is deleted, the object's active before-delete flows whose entry conditions the record meets SHALL run before it is removed, in trigger order and in system context, with `$Record` holding the stored record. Their record elements SHALL write through the save pipeline. They SHALL run on REST, sObject Collections, Composite and Bulk API 2.0 deletes, soft and hard. They SHALL NOT run for a create, an update, an undelete, a data load, or a record deleted only because its parent was.

#### Scenario: logging a deletion

- **WHEN** an Opportunity is deleted and an active before-delete flow on Opportunity creates a Task named after `$Record.Name` and updates the Opportunity's Account
- **THEN** the Task exists, the Account is updated and the Opportunity is in the Recycle Bin.

#### Scenario: a child deleted with its parent

- **WHEN** an Account with an Opportunity is deleted and both objects have a before-delete flow
- **THEN** the Account's flow runs and the Opportunity's does not.

### Requirement: A failing flow fails the delete

An unhandled fault, a limit or a flow that can't run SHALL fail the delete with HTTP 400 and SHALL roll back everything the flows wrote. The record SHALL stay. The failure SHALL be logged with the source `before-delete`. A flow that deletes the record it runs for SHALL get `SELF_REFERENCE_FROM_TRIGGER`.

#### Scenario: a fault after a write

- **WHEN** a before-delete flow creates a Task and then fails on a later element
- **THEN** the delete answers 400, the record is still stored, the Task does not exist, and the failure log holds one entry with the source `before-delete` and the record's ID.
