# Plan 69 — After-save record-triggered flows

The [design](../superpowers/specs/2026-12-17-plan-69-after-save-flows-design.md)
says what the runtime does. This record holds what it is based on: the
observations made on the reference trial org on 2026-12-17 (Task 1), and
the decisions, gaps and open questions that follow. The probe flows and
scripts are in [`compat/fixtures/plan-69/`](../../compat/fixtures/plan-69/),
and the requests and responses are in its
[observation log](../../compat/fixtures/plan-69/observation-log.md)
(200-row bodies shortened to their distinct outcomes).

## Sources

- **H3, H5:** the Salesforce Help pages *Decide Between Before-Save and
  After-Save Record-Triggered Flows* and *Working with the Triggering Record
  in Record-Triggered Flows*, read 2026-12-17 for Plan 68
  ([record](plan-68-before-save-flows.md#sources)). No further pages were
  read: the observations below settle each question the design left to
  Task 1.
- **S1:** Plan 65's order-of-execution source and its G65-10 and G65-11
  ([record](plan-65-order-of-execution.md)).
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0).

## The probes

The five AutoLaunchedFlow definitions that Plans 65–68 hold took new
versions; nothing was deleted. The versions are written by
[`scripts/gen_flows.py`](../../compat/fixtures/plan-69/scripts/gen_flows.py)
and [`scripts/gen_elements.py`](../../compat/fixtures/plan-69/scripts/gen_elements.py);
[`results/versions.txt`](../../compat/fixtures/plan-69/results/versions.txt)
lists the version numbers each observation used.

| Definition | Probe label | What it does |
|---|---|---|
| `P65_Obs1_BeforeSave` | `P69 BS` | Opportunity before-save, `Name` starts with `P69`: appends `b` to `P68Tag__c`, so the tag counts the before-save runs. |
| `P65_Obs2_OppStage` | `P69 X` | Opportunity after-save. By `P68Mode__c`: `task` creates a Task whose Subject lists `$Record.Id`, `CreatedDate`, `LastModifiedDate`, `P68Tag__c`, `$Record__Prior.Amount` and `$Record__Prior.Id`; `self` runs Update Records on `$Record` (`P68Tag__c` + `S`, `Amount` + 10); `selfval` sets `P65Note__c = 'flow-set'` on `$Record`, which validation rule `P65_SawFlowValue` refuses; `fail` creates a Contact without `LastName`; `failfc` does the same with a fault connector that creates a Task with `$Flow.FaultMessage`; `loop` runs a Create Records `P65Loops__c` times; `chain` appends `o` to the Account's Description; `order` creates Task `P69 order X`. |
| `P65_Obs4_QueryLoop` | `P69 Y` | Opportunity after-save: mode `order` creates Task `P69 order Y`. Its later versions carried the element probes (observation 1). |
| `P65_Obs5_SelfUpdate` | `P69 AcctAS` | Account after-save, Description contains `chain`: sets `P68Tag__c = 'a'` on the Account's `P69` Opportunities. |
| `P67_Probe` | `P69 AcctBS` | Account before-save: appends `B` to Description. |

Every probe flow was deactivated at the end. The `P69`-named records were
left in the org.

## Observations

| # | Observation | Result |
|---|---|---|
| 1a | Check-only deploy of after-save flows with each questioned element. | Accepted: an assignment to `$Record.Name`; Update Records with `inputReference` `$Record` and no `inputAssignments`; a scheduled path; a Custom Error. Refused: an assignment to `$Record__Prior.Name`, "X (Assignment) - You can’t assign values to this read-only variable: $Record__Prior." |
| 1b | Activate the `$Record.Name` assignment alone and create a record. | 201; the stored Name is unchanged. The assignment changes only the interview's copy. |
| 1c | An assignment to `$Record.Description` followed by Update Records on `$Record` with no field. | 201; the stored Description is the assigned value. |
| 2 | Create with mode `task` (Amount 100), then PATCH Amount 200. | Create's Task: `P69|<Id>|<CreatedDate>|<LastModifiedDate>|b||`. Update's Task: `…|<new LastModifiedDate>|bb|100|<Id>`. `$Record` holds the Id, system fields and the before-save flow's change; `$Record__Prior` is empty on create and the stored record on update. |
| 3a | Create with mode `self` (Amount 50), then PATCH Description. | After create: tag `bS`, Amount 60. After the PATCH: tag `bSbS`, Amount 70. On each request the flow's own update stored its change once, and neither the before-save flow nor the after-save flow ran on that second save. |
| 3b | Create with mode `selfval`. | 400 `FIELD_CUSTOM_VALIDATION_EXCEPTION`, message `We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: P65 rule saw the flow value. You can look up ExceptionCode values in the SOAP API Developer Guide.`, `fields: []`. Validation runs on the flow's save of its own record. |
| 4a | Account `P69 Chain Acct3` (Description `chain`), then an Opportunity in mode `chain` without Amount. | Account Description `chainBoB`, Opportunity tag `a`. X updated the Account (its before-save flow appended `B`, its after-save flow set the Opportunity's tag); on that second save of the Opportunity neither its before-save flow nor X ran. The chain stops without a depth error. |
| 4b | The same with Amount 10 (twice, two accounts). | Account Description `chainBoBBo`, Opportunity tag `ab`: one more round ran, with the roll-up save of the Account in it. Not explained (open question 1). |
| 5a | Collections create of 200 in mode `task`, `allOrNone` false. | All 200 succeed; 200 Tasks exist. |
| 5b | Bulk API 2.0 create of 400 in mode `task`. | 400 processed, 0 failed; 400 Tasks exist. |
| 5c | Collections create of 10 in mode `loop` with 100 and 151 passes. | 100: all succeed. 151: all 10 fail with `LIMIT_EXCEEDED`, `We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: <n>-<n> (<n>)`. A Create Records in a loop costs one DML statement per pass for the batch. |
| 6a | REST create in mode `fail`. | 400 `REQUIRED_FIELD_MISSING`, `We can't save this record because the “P69 X” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the SOAP API Developer Guide.`, `fields: []`. No Contact remains. |
| 6b | REST create in mode `failfc`. | 201. The fault Task's Subject: `F:This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_a…` (cut at 250 characters by the probe), the form Plan 67 builds for a fault connector. |
| 6c | Collections create of three, modes `task`, `fail`, `task`, `allOrNone` false. | Rows 1 and 3 succeed; row 2 fails with 6a's `statusCode` and message. Exactly two Tasks exist (rows 1 and 3); no Contact. |
| 7 | X order 20, Y order 10; then X order 5, Y order 10. | Tasks by Id: `Y, X`; then `X, Y`. Order follows `triggerOrder` (D68-02a). Observation 2's tag `b` shows before-save flows ran before the after-save flow. |
| 8 | Account `P69 Rollup Acct`; Opportunity under it in mode `self` with Amount 50. | Opportunity Amount 60; Account `P65Total__c` 60 and Description `BB` (its before-save flow ran on create and once on the roll-up save). |

## Decisions

These change or confirm the design's decisions.

- **D69-01a, elements (changes D69-01).** An after-save flow may use what
  Plan 67 runs for autolaunched flows, plus:
  - assignments to `$Record` fields: they change the interview's copy of
    the record and store nothing by themselves (1a, 1b);
  - Update Records with `inputReference` `$Record`: with `inputAssignments`
    it saves those fields; without them it saves the fields of the
    interview's `$Record` that differ from the stored record (1c). Either
    is a real update of the triggering record.

  An assignment to `$Record__Prior` is refused with `invalid-reference`
  (1a). An assignment to an unknown `$Record` field is refused with
  `invalid-reference`, as Plan 68 does. Scheduled paths, which Salesforce
  accepts, were refused with `unsupported-option`, "Scheduled paths aren't
  supported yet (Plan 70)", until Plan 70 added them
  ([record](plan-70-scheduled-flows.md)). Custom Error, which Salesforce accepts, was
  refused with `runtime-missing` as in Plan 68 (G69-01), until Plan 86 added
  it ([record](plan-86-flow-custom-errors.md)). Screens stay
  refused as Plan 67 refuses them. Subflows and actions were refused too,
  until Plan 71 added subflows and Send Email
  ([record](plan-71-subflows-actions.md)).
- **D69-02a, `$Record`.** Confirmed: `$Record` is the stored record with its
  Id, system fields and before-save changes; `$Record__Prior` is null on
  create and the stored record before the update on update (2).
- **D69-03a, recursion (changes D69-03).** On a record's second or later
  save in one transaction, Salesforce runs neither its before-save flows nor
  its after-save flows, and does run validation (3a, 3b, 4a). The skip set
  is therefore G65-11's stages (assignment, auto-response, workflow,
  escalation, processes, after-save flows, entitlement) plus before-save
  flows. Before triggers, validation, duplicate rules, the save and after
  triggers still run. The skip is decided when the save starts, from whether
  the record has already been saved in this transaction. Roll-ups are left
  out of the skip: observation 8 can't tell whether Salesforce recalculates
  them on a second save (the first save's roll-up stage already reads the
  flow's stored change), and skipping them here would leave a master's total
  stale when the first save changed no summarized field or the second save
  moves the record to another master (G69-05). A test pins that the parent's
  total follows a flow's self-update (60 in observation 8).
- **D69-04a, counting.** Confirmed: a 200-row Collections create and a
  400-row Bulk create whose flow creates one record each succeed (5a, 5b).
  Salesforce charges a Create Records in a loop once per pass for the batch
  (5c); approach B charges it once per chunk (G69-02, as G68-05).
- **D69-05a, faults (changes D69-05).** An unhandled record-element failure
  fails the record with the element's own error code (`REQUIRED_FIELD_MISSING`,
  `FIELD_CUSTOM_VALIDATION_EXCEPTION`, …), not `CANNOT_EXECUTE_FLOW_TRIGGER`,
  and the message `We can't save this record because the “<label>” process
  failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: `
  followed by Plan 67's row message without the link (`This error occurred
  when the flow tried to <op> records: <CODE>: <detail>. You can look up
  ExceptionCode values in the SOAP API Developer Guide.`), `fields` empty
  (3b, 6a). Any other unhandled fault uses code `CANNOT_EXECUTE_FLOW_TRIGGER`
  and the same prefix and `CANNOT_EXECUTE_FLOW_TRIGGER: ` detail (not
  observed, G69-03). Limits keep D68-07a's shape (5c). With `allOrNone`
  false only the failing row fails and none of its flow's writes remain
  (6c). A fault connector receives Plan 67's row message with the link (6b).
  The `Error ID` suffix stays out (G68-07).
- **D69-07a, order.** Confirmed: after-save flows run in `triggerOrder`
  order (7), after every before-save flow (2).
- **Depth.** Not observed: the skip in D69-03a stops the chains the probes
  could build (4a). Plan 65's depth limit stands.

## Built

Active after-save flows run on every create and update path, including REST,
Collections, Composite and Bulk API 2.0. Data loads and roll-up master saves
skip them. Each matching flow runs one interview per record in trigger order
(D68-02a). Its entry conditions and `$Record` use the stored row, including
its Id, system fields and before-save changes. `$Record__Prior` is null on
create and holds the pre-update row on update.

Assignments change the interview copy. Update Records on `$Record` saves
the named fields or, when none are named, the changed updateable fields.
On a second save of the same Id in the transaction, validation, triggers,
duplicate checks and roll-ups still run. Before-save flows and the later
automation stages listed in D69-03a are skipped.

Record elements run in system context without sharing. Each Get costs one
query and each Create, Update or Delete costs one DML statement per chunk,
save depth, flow version and element. Rows count on every execution.
Charges reset with the counters, including retries and Composite subrequest
chunks.

A fault connector receives the row message with its help link. An unhandled
row error keeps the element's code and uses the flow label and row message
without the link. Other unhandled flow faults use
`CANNOT_EXECUTE_FLOW_TRIGGER`. Limits keep their limit error and infrastructure
errors pass through. With partial success, a failed row's writes roll back
and successful rows keep theirs.

The migration dry run marks an active flow as supported when it compiles
against the target catalog. This also covers a FlowDefinition when its
active version is in the deploy. Refused active flows get `flow-inactive`.

## Gaps

| Id | Gap |
|---|---|
| G69-01 | Closed by Plan 86. Custom Error elements in after-save flows were refused at activation; Salesforce accepts them. |
| G69-02 | A Create, Update or Delete Records inside a loop is charged once per chunk, not once per pass. |
| G69-03 | The error for an unhandled fault other than a record element or a limit is built from the observed shapes, not observed. |
| G69-05 | Roll-ups are recalculated on a record's second save in a transaction, though S1 lists them among the stages Salesforce skips (G65-11). |
| G69-04 | A Delete Records failure's message uses the verb `delete` by Plan 67's pattern; only `create` and `update` were observed. |
| G69-06 | An Update Records on `$Record` that changes no field issues no save; Salesforce's behavior wasn't observed. |
| G69-07 | All after-save flows on one save read one copy of the stored record, so a later flow's `$Record` doesn't show an earlier flow's self-update (its Get Records does); not observed. |
| G69-08 | The recursive-save skip applies to every later save of a record in the transaction, including across Composite subrequests that share it and after a roll-up master save; observation 4b suggests Salesforce's rule may be narrower. |

G69-01 is closed by Plan 86; see its [record](plan-86-flow-custom-errors.md).

## Open questions

1. Why the chain in observation 4b, with a roll-up change, ran one round
   more than 4a: the Opportunity's before-save flow and X ran once more after
   the Account's roll-up save.
