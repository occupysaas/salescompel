# Plan 86 — Custom Error elements in record-triggered flows

The [implementation plan](../superpowers/plans/2026-12-20-plan-86-flow-custom-errors.md)
says what the checker and the runtime do; Plan 86 has no design. This
record holds what it is based on: the documentation read on 2026-12-20
(Task 1), the observations Plans 68 and 69 made on the reference trial org,
and the decisions, gaps and open questions that follow. The maintainer has
authorized no org for this plan, so nothing here is newly `observed`.

## Sources

All read on 2026-12-20, page text only, in a browser without signing in.

- **S1:** Metadata API Developer Guide, *Flow*
  (<https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-flow.html>),
  the types `FlowCustomError` and `FlowCustomErrorMessage`.
- **S2:** Salesforce Help, *Custom Error Element*
  (`platform.flow_ref_elements_custom_error.htm`).
- **S3:** Salesforce Help, *Decide Between Before-Save and After-Save
  Record-Triggered Flows*
  (`platform.automate_flow_build_get_started_record_triggered_before_or_after_save.htm`,
  Plan 68's H3) and *Working with the Triggering Record in Record-Triggered
  Flows* (`platform.automate_flow_build_triggering_record.htm`, Plan 68's H5).
- **S4:** Salesforce Help, *Scheduled paths in record-triggered flows*
  (`platform.flow_concepts_trigger_scheduled_path.htm`).
- **S5:** Salesforce Help, *Troubleshooting Flow Run Time Errors*
  (`platform.flow_troubleshoot_email.htm`).
- **S6:** REST API Developer Guide, *Status Codes and Error Responses*
  (<https://developer.salesforce.com/docs/platform/api-rest/guide/errorcodes.html>),
  and SOAP API Developer Guide, *Core Data Types*
  (<https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-concepts-core-data-objects.html>).
- **S7:** Winter '24 release notes (`release=246`), the item on custom error
  messages in record-triggered flows
  (`release-notes.rn_automate_flow_builder_create_custom_error_messages_in_record_triggered_flows.htm`),
  found through a web search. No later release item about the element was
  found.
- **O68:** [Plan 68 record](plan-68-before-save-flows.md), observations 1b and
  1c, reference trial org, 2026-12-17.
- **O69:** [Plan 69 record](plan-69-after-save-flows.md), observations 1a, 3b
  and 6c.

What the pages say, in short:

- **The element's fields (S1).** A `FlowCustomError` has an optional
  `connector` (the field list says not required, though its description opens
  with "Required"), optional `customErrorMessages` and an optional
  `description`. The type lists no `faultConnector`. A `FlowCustomErrorMessage`
  has `errorMessage` (required), `fieldSelection` (optional; the field the
  message is about, in a form the page doesn't give) and `isFieldError` (a
  Boolean: true shows the message on a field, false in a window on the record
  page; default false, though the field list marks it required). `Flow`
  holds the elements in `customErrors`. Neither type names the API version it
  arrived in.
- **Where it runs (S2, S7).** Only on the before-save or after-save path of a
  record-triggered flow. It can't run asynchronously and can't be used from
  another flow type. The release note says the same for before-save and
  after-save flows.
- **Messages (S2).** A message is shown either in a window on the record page
  or inline on the field that causes the error. One element holds at most one
  window message; another needs another element. It may hold several inline
  messages, at most one per field. A message is text or a selected resource,
  at most 255 characters, and can be translated with the Translation
  Workbench. Compound fields can't be chosen. Which fields can be chosen is
  not stated beyond that. The element uses the same mechanism as Apex's
  `addError`.
- **Rollback (S2, S7).** The change that triggered the flow is rolled back,
  and the user can correct it and save again. A fault path that leads to the
  element rolls the triggering change back too. What happens to records that
  other elements saved, or to other records in the same batch, is not stated.
- **Deletes (S2).** Some objects (for example `OpportunityTeamMember` and
  `CampaignMember`) don't support custom errors from a before-delete flow; the
  user sees an error that explains it. Deletes are not part of this plan
  (G86-09).
- **Scheduled paths (S4).** Scheduled and asynchronous paths run as
  asynchronous flows; the page doesn't mention the element.
- **Before-save versus after-save (S3).** The comparison table says a
  before-save flow can show error messages and block the save, and that an
  after-save flow can't, because the record has saved when it runs. That
  conflicts with S2 and S7 (open question 1). Neither page in S3 otherwise
  mentions the element.
- **Error email (S5).** A failed flow run sends an email to the admin who
  last changed the flow or to the Apex exception recipients. The page doesn't
  mention the element.
- **Error body (S6).** A REST error is an array of objects with `message`,
  `errorCode` and `fields` (the field names; it may be left out when no field
  applies). SOAP's `Error` has `statusCode`, `message` and `fields`. Neither
  says which code a custom error returns.

## Observations

Nothing new: no org is authorized for this plan (G86-01).

| # | Observation | Result |
|---|---|---|
| O68 1b | Deploy a before-save flow with a Custom Error. | Accepted. |
| O68 1c | Activate it and save. | 400 `[{"message": "P68 custom error", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []}]`, no flow prefix. The deployed element held one window message (`isFieldError` false). |
| O69 1a | Deploy an after-save flow with a Custom Error. | Accepted. |
| O69 3b | A validation failure in an after-save flow's own save. | The shape D86-09 follows. |
| O69 6c | A fault with `allOrNone` false. | Only the faulting row fails. |

## Decisions

The plan states each decision in full; this list gives its mark after Task 1.

- **D86-01, where the element is accepted.** `documented` (S2) that it runs
  only on the before-save and after-save paths of record-triggered flows and
  never asynchronously. Refusing it elsewhere at activation, and the codes and
  messages, are ours (`assumed`).
- **D86-02, the element's shape.** `documented` (S1, S2): `connector` is
  optional, the type has no `faultConnector`, `isFieldError` defaults to
  false, one window message and at most one message per field, no compound
  field, at most 255 characters. `assumed`: the `fieldSelection` form (an API
  name of the triggering object, any case), refusing these at activation
  rather than at deploy, and the codes and messages (D86-02a).
- **D86-02a, the new refusals.** Activation refuses, each with
  `unsupported-option`: a second window message ("The Custom Error element
  `<name>` has more than one window message."), a second message on the same
  field ("The Custom Error element `<name>` has more than one message on
  `<Field>`."), a field message on a compound field, which is any catalog
  field with components (address and person-name fields: "The Custom Error
  element `<name>` can't show a message on the compound field `<Field>`."),
  and an `errorMessage` whose written text, resources as written, is longer
  than 255 characters ("The Custom Error element `<name>` has a message longer
  than 255 characters."). The evaluated message is not checked (G86-13).
- **D86-03, the error.** `observed` for a before-save window message (O68
  1c). The body's form is `documented` (S6). A field message's `fields` and
  the escaping are `assumed` (G86-02, G86-05).
- **D86-04, several messages.** That an element may hold several field
  messages is `documented` (S2); one error per message, in the element's
  order, is `assumed` (G86-03).
- **D86-05, after-save.** `documented` (S2, S7) that the triggering change
  rolls back. The rollback of what this and earlier flows wrote, later flows
  not running and the shape without a prefix are `assumed` (G86-04). S3's
  table disagrees (open question 1); this plan follows S2.
- **D86-06, before-save stops at once.** `assumed` (G86-06).
- **D86-07, bulk and partial success.** `assumed`: the pages don't say what
  happens to the other records of a batch. `allOrNone` true follows D62-11
  (G86-12).
- **D86-08, not a fault.** `documented` (S2) that a fault path may lead to the
  element and that the change then rolls back. That it is no failed interview
  and sends no error email is `assumed` (G86-07): S5 doesn't mention it.
- **D86-09, a nested save.** Follows O69 3b; the first message only is
  `assumed` (G86-11). When a process made the nested save, the record fails
  with a process's own code, `CANNOT_EXECUTE_FLOW_TRIGGER`, and the message
  holds the Custom Error's code and text; `assumed`, as for any fault in a
  process.
- **D86-10, values in the message.** Resources are evaluated when the element
  runs, in system context. A message can show a field the user can't read if
  the author put it there. The Director decided this on 2026-12-20: "Yes,
  follow Salesforce". That messages are text or a resource is `documented`
  (S2); the `{!…}` syntax in the text is `assumed`. Translations are not
  supported (G86-14).
- **D86-11, dry run.** Ours; no code change (D69-06).
- **D86-12, the app.** Ours: unchanged, as for validation rules (G86-10).
- **D86-13, the seam for deletes.** Ours: `customErrorAllowed` decides which
  flows may hold the element. Whoever adds before-delete flows also meets S2's
  note on objects that refuse custom errors from them.

## Decision for the Director

1. **Values a user can't read in a message.** Decided by the Director on
   2026-12-20: "Yes, follow Salesforce". A message shows what its author put
   in it, read in system context (D86-10).

## What only an org can show

The after-save response; a field message's `fields`; how several messages
arrive and in what order; the escaping of the message; Collections
`allOrNone` true; the Bulk `sf__Error`; whether later flows and validation
rules still run after a before-save Custom Error; whether a flow error email
is sent; the form of `fieldSelection`; what happens to a message that is
longer than 255 characters once evaluated.

## Built

- **Checker** (`internal/flow/compile_errors.go`): a Custom Error element in
  a before-save or after-save flow compiles to its messages. Anywhere else,
  and on a scheduled path, activation refuses it and names the reason, and so
  it does for an element that breaks a rule of D86-02a. The dry run uses the
  same checker.
- **Runtime** (`internal/flow/run/customerror.go`): when a flow reaches the
  element, it evaluates the messages and the record fails with one
  `FIELD_CUSTOM_VALIDATION_EXCEPTION` per message, HTTP 400, with no flow
  prefix. A field message names its field in `fields`.
- **Paths:** REST create and update, the app, Composite, sObject Collections
  and Bulk API 2.0, all through the save stages of Plans 68 and 69. After an
  after-save Custom Error the record, this flow's writes and those of earlier
  flows roll back, and no scheduled path is queued.

**Deviations met while building**

- Plan 87 (delete-triggered flows) merged first, without this element
  (G87-06). `customErrorAllowed` therefore excludes before-delete flows: they
  still refuse it with `runtime-missing` (G86-09).
- Plan 74 (Process Builder) merged first as well. A process has an after-save
  trigger, so its checker refuses the element by name with
  `unsupported-option`, as it did before the element had a runtime (G86-09).

**Operator note.** Don't rely on a Custom Error alone to keep a value out: a
second save of the same record in one request skips flows, while a validation
rule still runs (G86-15). A message shows what the flow's author put in it, read in
system context (D86-10): it can show the value of a field that the person
saving the record can't read. Review the messages of flows you bring over.
The app shows its generic error banner, not the message, and marks a field
only when the element's first message is a field message (D86-12).

## Tests

Where to start reading, by decision. Database tests need `TEST_DATABASE_URL`,
`TEST_RECORDS_URL` and `TEST_IDENTITY_URL`.

| Decision | Tests |
|---|---|
| D86-01, where it is accepted | `TestCustomErrorCompiles`, `TestCustomErrorRefusedElsewhere`, `TestCustomErrorRefusedInProcess`, `TestCustomErrorPriorOnScheduledPath` (`internal/flow`) |
| D86-02 and D86-02a, shape and refusals | `TestCustomErrorCompiles`, `TestCustomErrorRefusals` (`internal/flow`) |
| D86-03 and D86-04, the error | `TestCustomErrorErrorShapes`, `TestBeforeSaveCustomError` (`internal/flow/run`); `TestCustomErrorRest` (`internal/platform`) |
| D86-05, after-save | `TestAfterSaveCustomError`, `TestAfterSaveCustomErrorRollsBack`, `TestCustomErrorNoScheduledWork` (`internal/flow/run`) |
| D86-06, the save stops at once | `TestCustomErrorStopsLaterFlows` (`internal/flow/run`); `TestCustomErrorBeforeValidation` (`internal/platform`) |
| D86-07, bulk and partial success | `TestCustomErrorCollections`, `TestCustomErrorAfterSaveCollections`, `TestCustomErrorAfterSaveAllOrNone`, `TestCustomErrorCollectionsUpdate`, `TestCustomErrorComposite`, `TestCustomErrorBulk` (`internal/platform`) |
| D86-08, not a fault | `TestCustomErrorFromFaultPath` (`internal/flow/run`); `TestCustomErrorRest` (`internal/platform`) |
| D86-09, a nested save | `TestCustomErrorInRelatedSave`, `TestCustomErrorInProcessSave` (`internal/flow/run`); `TestProcessItemCustomError` (`internal/flow/schedule`) |
| G86-15, a second save | `TestCustomErrorCompositeSecondSave` (`internal/platform`) |
| D86-10, values in the message | `TestCustomErrorMessageSeesAssignments` (`internal/flow/run`) |
| D86-11, dry run | `TestDryRunCustomErrorFlowsNotInactive` (`internal/dryrun`) |

The acceptance step `flows/custom-error`
(`compat/clients/node/src/candidate-custom-error-steps.ts`, fixtures in
`compat/fixtures/plan-86/acceptance/`) deploys a before-save and an after-save
flow through JSforce and checks both with sObject Collections. It runs in CI.

## Gaps

| Id | Gap |
|---|---|
| G86-01 | Nothing new observed: no authorized org. Only O68's before-save window message is observed; the rest is documented or assumed. |
| G86-02 | A field message's `fields: ["<Field>"]` is assumed from validation rules (D62-01). |
| G86-03 | Several messages give one error each, in the element's order; the order is assumed. |
| G86-04 | The after-save response has no flow prefix; assumed. |
| G86-05 | The message is HTML-escaped on the wire as a validation message is; assumed. |
| G86-06 | A before-save Custom Error stops the save at once: later flows and validation rules don't run and add no errors. |
| G86-07 | A Custom Error is not logged as a failed interview and sends no flow error email; assumed (S5 doesn't mention it). |
| G86-08 | Activation refuses the element on scheduled paths. That it can't run there is documented (S2, S4); that Salesforce refuses it at deploy rather than failing at run time is not stated. |
| G86-09 | Screen flows (Plan 72's scope) and delete-triggered flows still refuse the element. Plan 87 merged before this plan and leaves deletes to it (G87-06); this plan's scope is saves, so deletes need a follow-up. Processes (Plan 74) refuse it too, although they run on saves: Process Builder is a different tool with its own list of actions, and the pages read name the element for flows only (assumed, not observed). |
| G86-10 | The app shows the generic error banner, not the message, and marks a field only when the first message is a field message (it reads `errors[0].fields`); validation rules behave the same (D86-12). |
| G86-11 | A Custom Error raised in a save that a flow or process made reaches the outer record with its first message only. When a workflow rule's task raises it, all its messages reach the outer record: only the first names the rule, and a field message keeps the task's field name. A validation rule on the task does the same. |
| G86-12 | Collections `allOrNone` true: after an after-save Custom Error, later rows run in the same savepoint as the failed row's writes and unit counts; the whole request rolls back, so only side effects inside the request differ. Pre-existing for after-save validation failures (O69 3b). |
| G86-13 | The 255-character limit is checked on the message as written; a message that grows past 255 characters once its resources are evaluated is sent whole. |
| G86-14 | Messages translated with the Translation Workbench are not supported; the message as written is always shown. |
| G86-15 | Flows skip a record's second save in one unit, such as a Composite request that creates a record and then updates it, or an update made by the record's own after-save flow or process (D69-03a). A Custom Error doesn't guard that second save; validation rules still run. |

## Open questions

1. S3's comparison table says an after-save flow can't block the save, while
   S2 and S7 say the element works in after-save flows and rolls the change
   back. O69 1a shows only that such a flow deploys. This plan follows S2,
   the more specific page.
2. S1 marks `isFieldError` and `connector` both as required and not required
   in different places. This plan treats both as optional, `isFieldError`
   defaulting to false.
3. The API version that introduced the element: S1 and S7 don't give it.
