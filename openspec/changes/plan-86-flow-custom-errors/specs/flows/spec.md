# Delta: flows

Literal values come from the
[D86 record](../../../../../docs/compat/plan-86-flow-custom-errors.md).

## ADDED Requirements

### Requirement: Custom Error activation
<!-- id: flow-48 -->
Activation SHALL accept a Custom Error element (`customErrors`) in an
AutoLaunchedFlow whose start has `triggerType` RecordBeforeSave or
RecordAfterSave. The element holds one or more `customErrorMessages`. Each has
an `errorMessage` that may use `{!…}` resources, and an optional field
message (`isFieldError` true and `fieldSelection` naming a field of the
triggering object).

Activation SHALL refuse:
- a message without text, or a field message without a field or with an
  unknown field (`invalid-reference`);
- any other child, a `faultConnector` among them (`unsupported-option`);
- a second window message, a second message on the same field, a field
  message on a compound field (a catalog field with components), or a
  message longer than 255 characters as written (`unsupported-option`);
- the element in any other flow type (`runtime-missing`, "Custom Error runs
  only in before-save and after-save flows.");
- the element on a scheduled path (`unsupported-option`, "Custom Error isn't
  supported on scheduled paths.").

Without the runtime's registration of the kind, the refusals that Plans 68 and
69 pinned SHALL stay unchanged.

#### Scenario: accepted
- **WHEN** a before-save or an after-save flow holds a Custom Error with a window message using `{!$Record.Name}` and a field message on `Description`
- **THEN** it compiles, and the node holds both messages in order, the field in the catalog's case (TestCustomErrorCompiles)

#### Scenario: malformed element
- **WHEN** the element has no message, an empty message, a field message without a field or with an unknown one, an `isFieldError` other than true or false, a fault connector, an unknown resource or a connector to a missing element
- **THEN** activation is refused naming the element, with the code and message the record gives (TestCustomErrorRefusals)

#### Scenario: message rules
- **WHEN** the element has two window messages, two messages on one field in different case, a field message on a compound field, or a 256-character message
- **THEN** activation is refused with `unsupported-option` and the record's message, while a 255-character message compiles (TestCustomErrorRefusals, TestCustomErrorCompiles)

#### Scenario: where it can't run
- **WHEN** the element is in an autolaunched flow without a trigger, a screen flow, a schedule-triggered flow, a before-delete flow or a process, or a scheduled path reaches it
- **THEN** activation is refused (TestCustomErrorRefusedElsewhere, TestCustomErrorRefusedInProcess)

### Requirement: Custom Error fails the triggering record
<!-- id: flow-49 -->
When an interview of a before-save or after-save flow reaches a Custom Error,
the save of the triggering record SHALL fail:
- with HTTP 400 and one `FIELD_CUSTOM_VALIDATION_EXCEPTION` error per
  message, in the element's order;
- each message evaluated when the element runs, with no flow prefix;
- `fields` empty for a window message and naming the field for a field
  message.

The message SHALL be HTML-escaped on the wire as a validation rule's is. A
Custom Error SHALL NOT be logged as a failed interview, and a fault connector
SHALL NOT catch it.

#### Scenario: before-save
- **WHEN** a before-save flow's Custom Error with a window message and a field message on `Description` runs on create or update
- **THEN** the save fails with both errors and nothing is stored (TestBeforeSaveCustomError)

#### Scenario: message values
- **WHEN** a before-save flow assigns `$Record.Description` and then shows it in a Custom Error
- **THEN** the message holds the assigned value (TestCustomErrorMessageSeesAssignments)

#### Scenario: from a fault path
- **WHEN** a record element's fault connector leads to a Custom Error that shows `{!$Flow.FaultMessage}`
- **THEN** the record fails with that message and the Custom Error code (TestCustomErrorFromFaultPath)

#### Scenario: the wrappers pass it through
- **WHEN** the before-save or after-save wrapper receives a Custom Error, also wrapped
- **THEN** it returns the element's error unchanged (TestCustomErrorErrorShapes)

#### Scenario: REST and the app
- **WHEN** a REST or app create or update meets a before-save Custom Error
- **THEN** the response is 400 with the element's errors, nothing is stored, and no failed interview is logged (TestCustomErrorRest)

### Requirement: After-save Custom Error rolls back the save
<!-- id: flow-50 -->
An after-save Custom Error SHALL fail the triggering record with the shape of
flow-49 and roll back the record and what that flow and earlier flows wrote.
Later flows SHALL NOT run and no scheduled path SHALL be queued. A Custom Error
raised by a before-save flow of a record that an after-save flow saves SHALL
fail the outer record as that element's row error (D69-05a).

#### Scenario: earlier flows' writes
- **WHEN** an after-save flow of order 1 creates a Task and one of order 2 raises a Custom Error
- **THEN** the save fails with the second flow's message and neither the record nor the Task remains (TestAfterSaveCustomError, TestAfterSaveCustomErrorRollsBack)

#### Scenario: nothing scheduled
- **WHEN** an after-save flow with a scheduled path raises a Custom Error on its immediate path
- **THEN** no scheduled item exists (TestCustomErrorNoScheduledWork)

#### Scenario: nested save
- **WHEN** an after-save flow updates a record whose before-save flow raises a Custom Error
- **THEN** the outer record fails with code `FIELD_CUSTOM_VALIDATION_EXCEPTION`, the flow prefix and the row message, and the other record keeps its value (TestCustomErrorInRelatedSave)

### Requirement: Custom Error in bulk writes and the dry run
<!-- id: flow-51 -->
With Collections `allOrNone` false and in Bulk API 2.0, a Custom Error SHALL
fail only its record. With `allOrNone` true it SHALL count as a validation
failure, and a blocked row of an existing record SHALL keep its `id` in the
result. The dry run SHALL NOT report an accepted flow with a Custom Error as
`flow-inactive`.

#### Scenario: partial success
- **WHEN** Collections create `P86 a`, `Blocked b` and `P86 c` with `allOrNone` false, through a before-save or an after-save Custom Error
- **THEN** only `Blocked b` fails, each other row is stored with its own related Task, and no failed interview is logged (TestCustomErrorCollections, TestCustomErrorAfterSaveCollections)

#### Scenario: all or none
- **WHEN** the same rows are sent with `allOrNone` true, through a before-save or an after-save Custom Error
- **THEN** the passing rows get `ALL_OR_NONE_OPERATION_ROLLED_BACK` with the validation wording, the blocked row its own errors, and nothing is stored (TestCustomErrorCollections, TestCustomErrorAfterSaveAllOrNone)

#### Scenario: update keeps the id
- **WHEN** a Collections update renames an existing record so that a Custom Error blocks it
- **THEN** its result keeps the record's `id`, carries the element's errors, and the stored record is unchanged (TestCustomErrorCollectionsUpdate)

#### Scenario: Composite and Bulk
- **WHEN** a Composite request or a Bulk ingest holds a blocked row
- **THEN** that subrequest or row carries the element's errors, the Bulk `sf__Error` joined as for validation rules (TestCustomErrorComposite, TestCustomErrorBulk)

#### Scenario: dry run
- **WHEN** a metadata set has active before-save and after-save flows with a Custom Error, and an autolaunched flow with one
- **THEN** the first two are supported and the third gets `flow-inactive` (TestDryRunCustomErrorFlowsNotInactive)
