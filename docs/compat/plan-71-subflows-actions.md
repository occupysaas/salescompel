# Plan 71 — Subflows, Send Email and flow errors

The [design](../superpowers/specs/2026-12-18-plan-71-subflows-actions-design.md)
says what the runtime does. This record holds what it is based on: the
Salesforce Help pages and the observations made on the reference trial org
on 2026-12-18 (Task 1), and the decisions, gaps and open questions that
follow. The probe flows and scripts are in
[`compat/fixtures/plan-71/`](../../compat/fixtures/plan-71/), and the
requests and responses are in its
[observation log](../../compat/fixtures/plan-71/observation-log.md).

## Sources

All read 2026-12-18.

- **S1:** *Subflow Element*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_subflow.htm&type=5>.
  The referenced flow must be active, except for flow admins, who can run an
  inactive one; inputs are assigned when the flow is called and outputs when
  it finishes; a null text input becomes an empty string; input names are at
  most 40 characters.
- **S2:** *Send Email Action*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_actions_sendemail.htm&type=5>.
  Inputs, sender types (the running user by default), at least one
  recipient, and at most 150 recipients over To, CC, BCC and Recipient ID
  together.
- **S3:** *Troubleshooting Flow Run Time Errors*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_troubleshoot_email.htm&type=5>.
  A failed run emails the admin who last modified the flow, or the Apex
  exception email recipients. A batch of failed interviews gives several
  emails or one email with an error message for each failure. The email
  names the error, the flow and version, the element, and each element run.
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0), as a System Administrator.

## The probes

`P65_Obs5_SelfUpdate` took versions 8 and 9 as the child ("P71 Child") and
`P67_Probe` versions 24 to 36 as the parent, one variant each
(`scripts/gen_flows.py`). Both are inactive again. Accounts whose names
start with `P71` stay in the org.

The first runtime attempt is invalid for what its labels say: variant `run`
had not deployed, so its calls ran `mail_badinput`, the version still
active, and sent about 155 probe emails to the org user's own address. The
log marks those entries. `run.sh` now stops when a deploy fails.

## Observations

| # | Observation | Result |
|---|---|---|
| 1a | Deploy a Subflow element naming a flow that doesn't exist. | Deploy fails: "Call (Subflow) - The flow P71_Nowhere doesn't exist." |
| 1b | Name a record-triggered flow. | Deploy fails: "A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “P65_Obs2_OppStage” Subflow element or change its referenced flow." |
| 1c | A flow that names itself. | Deploy fails: "The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed." |
| 1d | A `faultConnector` on a Subflow element. | Deploy fails: "Element … faultConnector invalid at this location in type FlowSubflow". |
| 1e | An input name the child doesn't have; a child variable that isn't an input; an output name the child doesn't have. | All deploy and activate. |
| 1f | A String literal for a Number input. | Deploys; activation gives 400 `FLOW_EXCEPTION`, "Call (Subflow) - The type for the input parameter "num" doesn't match the type for the assigned value.", `INPUTPARAM_INCOMPATIBLE_DATATYPE`. |
| 1g | `storeOutputAutomatically`, then an assignment from `Call.Outputs.outText`, and from `Call.outText`. | `Call.Outputs.outText`: 400 "The element has an invalid reference". `Call.outText` activates. |
| 1h | `emailSimple` without a recipient; without a subject; with an unknown input name. | No recipient: 400 "Mail (Action) - Provide at least one email recipient." The other two activate. |
| 2a | Call the child with a text and a number. | Both come back in the parent's output variables. |
| 2b | Call it with neither. | The text comes back as `""`, the number as null. |
| 2c | Three interviews; the second one's child creates an Account, then fails. | Interviews 1 and 3 finish and keep their writes. Interview 2 fails with the child's own error, unchanged: `REQUIRED_FIELD_MISSING`, "This error occurred when the flow tried to create records: …". Neither the parent's earlier Account nor the child's exists. |
| 2d | 150 interviews, each running one Get Records in the child. | All finish, though a transaction allows 100 queries. Subflows are bulkified. |
| 2e | Call a child with no active version, as an administrator. | Finishes: the latest version ran. |
| 3a | Send Email to the running user's address. | Finishes. `outputValues` gains nothing. The `DailyWorkflowEmails` limit went down by one; `SingleEmail` stayed. |
| 3b | Send Email, then a failing Create Records. | The interview fails. `DailyWorkflowEmails` went down by one again, which may be the flow error email. |
| 3c | Send Email to `not-an-address`, with a fault connector. | The fault path ran with "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address" and a trailing line break. |

Not observed: the error emails themselves (the mailbox isn't available to
the probes), whether 3b's mail was delivered, the nesting limit, the child's
running mode, what a user without flow permissions gets in 2e, and the
Send Email permission in system context.

## Decisions

These change or confirm the design's decisions. Each one overrides the
design where they differ.

- **D71-01a, activation (changes D71-01).**
  - `subflows`: `name`, `label`, `description`, `locationX`, `locationY`,
    `connector`, `flowName`, `inputAssignments` (`name`, `value`),
    `outputAssignments` (`assignToReference`, `name`) and
    `storeOutputAutomatically`. A `faultConnector` is refused (1d).
  - `actionCalls`: the same placement fields, `connector`, `faultConnector`,
    `actionName`, `actionType`, `flowTransactionModel`
    (`CurrentTransaction` or `Automatic`), `nameSegment`,
    `versionSegment`, `versionString`, `offset`, `inputParameters`
    (`name`, `value`), `outputParameters` (`assignToReference`, `name`) and
    `storeOutputAutomatically`.
  - An automatic output is referenced as `<Element>.<variable>` (1g).
  - A missing target and a flow that names itself are `invalid-reference`,
    with 1a's and 1c's messages (1a, 1c). A longer cycle activates and
    stops at the nesting limit.
  - A target with any trigger is `unsupported-option` (1b; G71-07).
  - Unknown input and output names activate (1e). `emailSimple` with none of
    the recipient inputs (`emailAddresses`, `emailAddressesArray`, the CC
    and BCC inputs, `recipientId`) is refused with 1h's message. An unknown
    `emailSimple` input activates and is ignored, as Plan 52 ignores it
    (D52-06).
  - The type check of 1f needs the child and happens at run time (G71-08).
- **D71-02a, running a subflow (changes D71-02).**
  - A subflow has no fault path. A failed child fails the parent with the
    child's error unchanged, and the parent interview's writes are rolled
    back with the child's, as Plan 67 does for any unhandled failure (1d,
    2c). No savepoint per child is needed.
  - In an after-save flow the refused save carries the child's own error
    code, such as `REQUIRED_FIELD_MISSING`, where a failure in the parent's
    own logic gives `CANNOT_EXECUTE_FLOW_TRIGGER` (D69-05a; not observed).
  - An unset or null input of type String, Picklist or Multipicklist that
    isn't a collection becomes `""` when the parent assigns it (2b, S1). An
    input the parent doesn't assign keeps the child's default.
  - Unknown input and output names are ignored at run time, as they
    activate (1e; what Salesforce does with them when run is G71-09).
  - A child with no active version runs its latest version when the running
    user has Modify All Data, which stands in for Salesforce's flow
    permissions, and fails otherwise (2e, S1).
  - Nesting limit 25 (the design's value; not observed). The child's
    `DefaultMode` takes the parent's mode (not observed).
- **D71-03a, Send Email (confirms D71-03).** No outputs. The running user
  needs Send Email in every context (not observed). Fault messages are
  Plan 52's, plus 3c's trailing line break. At most 150 recipients
  together in a flow (S2), where Plan 52's REST action allows 150 in each
  list. Mail goes out only after the commit.
- **D71-06a, error emails (confirms D71-06).** One email per flow version
  and flush, with one error for each failure (S3). The subject and body are
  SalesCompel's own. The entry and the email name the flow that was started
  and the element that failed; a child's element is written
  `<Subflow element> > <element>`. A call refused for its inputs before any
  element ran isn't logged.

## Gaps

| Gap | What differs |
|---|---|
| G71-01 | Email alerts (`emailAlert`) are refused: they need Workflow email alerts (Plan 73) and templates (Plan 79). |
| G71-02 | Chatter posts (`chatterPost`) are refused: there is no Chatter. |
| G71-03 | Custom notifications (`customNotificationAction`) are refused. |
| G71-04 | Quick actions (`quickAction`) and the `createTask` action are refused. A Create Records element on Task does the same work. |
| G71-05 | Submit for approval (`submit`) is refused until Plan 75. |
| G71-06 | Apex actions, external services and every other action type are refused. |
| G71-07 | Salesforce's message (1b) names only schedule-triggered and before-save flows; SalesCompel refuses a target with any trigger. |
| G71-08 | A wrong input type fails when the flow runs, not when it is activated (1f). |
| G71-09 | Unknown subflow input and output names are ignored when the flow runs. Salesforce's run-time behavior wasn't observed. |
| G71-10 | Flow mail is charged to the daily single-email allowance. Salesforce charges `DailyWorkflowEmails` (3a). |
| G71-11 | A crash between the reservation and the refund leaves the day's allowance over-charged. If the connection is lost while a save commits, the refund may look before the commit lands, and the day is then under-charged by that save's messages. |
| G71-12 | A send that fails after the commit shows in the run log; the flow has finished by then, and `logEmailOnSend` rows stay. |
| G71-16 | Mail can arrive twice, with the same Message-ID, when a worker stops, or the relay's connection is lost, between the relay accepting the message and the worker recording it. |
| G71-13 | An automatic output can't be used in a flow formula, as a variable's or constant's default, or as a record element's `inputReference`: its type is known only when the child has run. Store it in a variable first. |
| G71-14 | Error emails don't list every element the interview ran and have no link to a builder or debugger (S3). The second recipient choice is a list of addresses. |
| G71-15 | `DefaultWorkflowUser` and `OrgWideEmailAddress` senders, email templates, attachments and threading tokens are refused (as Plan 52). |
| G71-17 | The import dry run doesn't check the flows a subflow calls. A flow whose target is missing or has a trigger is reported as supported, and its deploy then leaves it inactive with a Warning. |
| G71-18 | More than 150 recipients together fail with Plan 52's message, which says 150 in each of To, Cc and Bcc. Salesforce's message wasn't observed. |

## Tests

Where to start reading, by decision. Database tests need `TEST_DATABASE_URL`,
`TEST_RECORDS_URL` and `TEST_IDENTITY_URL`.

| Decision | Tests |
|---|---|
| D71-01a, subflow activation | `TestSubflowCompiled`, `TestSubflowAutoOutputReference`, `TestSubflowDeferredReferenceContexts`, `TestCheckTargets` (`internal/flow`); `TestDeployParentAndChildTogether`, `TestDeployFlowCycle` (`internal/metadeploy`) |
| D71-01a, action activation | `TestEmailActionCompiled`, `TestActionRefusals`, `TestCallsRefusedBeforeSave` (`internal/flow`) |
| D71-02a, values | `TestSubflowInputsOutputs`, `TestSubflowDefaults`, `TestSubflowNullText`, `TestSubflowAutoOutputs`, `TestSubflowChangedChild` (`internal/flow/run`) |
| D71-02a, failures | `TestSubflowFailure`, `TestSubflowAfterSaveChildFault`, `TestSubflowInactiveChild`, `TestSubflowTriggeredChild` (`internal/flow/run`) |
| D71-02a, limits | `TestSubflowBulkified`, `TestSubflowAfterSaveChargedOnce`, `TestSubflowCycleStops`, `TestSubflowSharesStepBudget` (`internal/flow/run`) |
| D71-03a, Send Email | `TestFlowEmailQueuedWithSave`, `TestFlowEmailRolledBack`, `TestFlowEmailFaults`, `TestFlowEmailCombinedRecipients`, `TestFlowEmailAllowanceExhausted`, `TestFlowEmailAfterSaveRunningUser` (`internal/platform`) |
| D71-03a, delivery | `TestMailWorkerSendsFlowEmailToSink` (`internal/platform`); `TestOutboxIgnoresUncommitted`, `TestOutboxRetriesThenFails`, `TestOutboxReclaimKeepsMessageID` (`internal/mail/outbox`) |
| D71-06a, run log | `TestFlowFailureLoggedREST` and its siblings, `TestFlowFailureLoggedOncePerRow`, `TestFlowFailureSubflowInvalidInput`, `TestFlowFailuresList`, `TestFlowFailuresAccess` (`internal/platform`); `TestRunLogPrune` (`internal/flow/runlog`) |
| D71-06a, error emails | `TestFlowErrorEmailRecipients`, `TestFlowErrorEmailGroupsAndCaps`, `TestFlowErrorEmailNotCharged`, `TestFlowErrorEmailSetting` (`internal/platform`) |

The acceptance steps `flows/subflow-email` and `flows/failure-log`
(`compat/clients/node/src/candidate-subflow-steps.ts`, fixtures in
`compat/fixtures/plan-71/acceptance/`) and the Playwright case "failed flow
interviews journey en_US" (`web/test/flows.spec.ts`) run in CI only; this
record claims no result for them.
