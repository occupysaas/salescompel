# Plan 67 — Flow runtime core

The [design](../superpowers/specs/2026-12-16-plan-67-flow-runtime-design.md)
says what the runtime does. This record holds what it is based on: the
observations made on the reference trial org on 2026-12-16 (Task 1), the
documentation read the same day, and the decisions, gaps and open questions
that follow. The flow deployed for the observations is in
[`compat/fixtures/plan-67/`](../../compat/fixtures/plan-67/) and every
request and response is in its
[observation log](../../compat/fixtures/plan-67/observation-log.md).

## Sources

- **F1:** Salesforce Help, *Per-Transaction Flow Limits*
  (`platform.flow_considerations_limit_transaction.htm`), read 2026-12-16.
- **F2:** Salesforce Help, *Flow Limits per Org*
  (`platform.flow_considerations_limit.htm`), read 2026-12-16.
- **F3:** Salesforce Help, *Flow Run Context*
  (`platform.flow_distribute_context.htm`), read 2026-12-16.
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0), flow `P67_Probe`.

The Metadata API reference for `FlowAssignmentOperator` and
`FlowComparisonOperator` could not be reached on 2026-12-16 (the old URL
redirects to a new site that does not link it, and its search returns 404).
The operator names were taken from the org instead (observation 15).

## The probe

The org allows 5 autolaunched flows (F2: Professional Edition), and Plan 65's
four inactive flows hold four of them, so the probes are one flow,
`P67_Probe`, whose `mode` input picks a branch:

| Mode | What it does |
|---|---|
| `basic` | Assignments (Assign, Add on a value, Add on Null), a formula, a text template, IsNull and EqualTo "" decisions. |
| `query` | A loop running one Get Records (`Name = 'P67 Anchor'`) `loops` times. |
| `query2` | The same with a second Get Records element that has a fault connector; the fault path stores `$Flow.FaultMessage` and then creates an Account `P67 After` (version 3). |
| `dml` | A loop running one Update Records with a filter (`Id = acctId`) `loops` times. |
| `createfail` | Creates an Account `name`; when `failMe` is true, then creates one with no Name (unhandled failure). |
| `fault` | Creates `P67 First`, then an Account `name` with a fault connector, then `P67 After`. |

Versions 1–3 were active in turn during the probes and the flow was
deactivated afterwards. The `P67 …` Accounts the probes created were left in
the org.

## Observations

| # | Observation | Result |
|---|---|---|
| 1 | Invoke a flow with no active version, an unknown name, and a record-triggered flow. | All three: HTTP 400, one result with `statusCode` `MISSING_RECORD`, message `Action name not found: <name>`, `fields: []`, `isSuccess: false`, `outputValues: null`. |
| 2 | Describe (`GET /actions/custom/flow/P67_Probe`). | Inputs are every `isInput` variable, all `required: false`, types `STRING`, `DOUBLE` (Number), `BOOLEAN`. Outputs are every `isOutput` variable plus `Flow__InterviewStatus` (PICKLIST: Created, Started, Finished, Error, Waiting, NeedsCommit, Paused) and `Flow__InterviewGuid` (STRING). Full body in the log. |
| 3 | Result shape (`basic`, three inputs). | HTTP 200; one result per input in input order; keys `actionName`, `errors` (null on success), `expectedError`, `invocationId` (null), `isSuccess`, `outcome` (null), `outputValues`, `sortOrder` (-1), `version` (1). `outputValues` lists every output, Null ones as `null`, plus `Flow__InterviewGuid` and `Flow__InterviewStatus: Finished`. |
| 4 | Values (`basic`). | An input left out is Null (IsNull true). An input of `""` is not Null (IsNull false) and equals `""`. Add on a Null Number gives the added value (Null counts as 0); Add on a Null String gives the added text. A Number variable with scale 2 given 1.234: the text template shows `1.23`, a formula `{!inN} * 2` gives 2.47, and Assign then Add 2.5 outputs 3.73. The variable keeps 1.234 and scale is applied when it is shown or output. |
| 5 | Get Records in a loop, 60 times, with one input and with two inputs; 101 times with one input. | 60×1 and 60×2 succeed; 101×1 fails. One Get Records element run for several interviews counts one query (bulkified). |
| 6 | Two interviews, each running a different Get Records element 60 times (`query` + `query2`). | Both fail. One interview gets `LIMIT_EXCEEDED`; the other gets `UNKNOWN_EXCEPTION` "This interview has been terminated as another interview in the same bulk execution request failed with the following error: …". HTTP 400. All interviews of one call share one transaction and its limits. |
| 7 | Update Records with a filter in a loop: 100, 101, 150, 151 times; 100 times with two inputs. | 100 succeeds, 101 fails, and 100×2 succeeds. A filtered Update counts a query as well as a DML statement (F1 says the same) and is bulkified across interviews. Number into a text field stores `99` (no decimals). |
| 8 | Unhandled limit error message through the actions API. | `LIMIT_EXCEEDED`, message `<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.` (with the HTML), not Apex's `Too many SOQL queries: 101`. |
| 9 | Input count: 200, 201, 2000, 2001 inputs. | Up to 2000 succeed. 2001: HTTP 400, every result `UNKNOWN_EXCEPTION` "Cannot specify more than 2000 requests". |
| 10 | 250 inputs, with the `query` interview first and a `query2` interview at index 199 or 200. | Both fail all 250 with HTTP 400. The interviews are not split into separate 200-interview transactions. |
| 11 | Unhandled failure in one of three interviews (`createfail`, the second fails). | HTTP 200. Interviews 1 and 3 succeed and their Accounts exist. Interview 2 has `isSuccess: false`, `outputValues` with only `Flow__InterviewStatus: Error`, error `REQUIRED_FIELD_MISSING` "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [Name]. You can look up ExceptionCode values in the SOAP API Developer Guide.", `fields: []`. Its own first Account was rolled back. With one input that fails, HTTP 400. |
| 12 | Fault connector on a grouped Create (`fault`, the second of three names is 305 characters). | HTTP 200, all three succeed. The other two names were created. The faulted interview kept its earlier `P67 First`, took the fault path and created `P67 After`. `$Flow.FaultMessage` was "This error occurred when the flow tried to create records: STRING_TOO_LONG: Account Name: data value too large: … (max length=255). You can look up ExceptionCode values in the <a href='…'>SOAP API Developer Guide</a>." (with a link, unlike the unhandled message). |
| 13 | A query limit reached by a Get Records element that has a fault connector (`query2`, 101 times). | The interview succeeds: the fault path runs with `$Flow.FaultMessage` `Too many SOQL queries: 101`, `counter` is 100, and the Account it creates afterwards is committed. F1 says the transaction rolls back even when the element has a fault connector; the org did not. |

| 14 | Inputs (version 3 reactivated, then deactivated): an unknown name, an output-only variable, `"abc"` and `"4.5"` for a Number, `null` for a Number and a String, `inputs: []`. | Unknown and output-only names: `INVALID_INPUT` "The flow doesn't have a variable with the name "<name>", or the variable isn't available for input." A JSON string for a Number: `INVALID_INPUT` "The input parameter "inN" can't accept values of type String." (no conversion). Each fails only its own interview (HTTP 200 when another succeeds, 400 when none does). `null` is accepted and is Null: Add 2.5 to a Null Number input gives 2.5, and a text template shows Null as empty (`n=`). `inputs: []` returns HTTP 200 with `[]`. |

| 15 | Operator names, by validate-only deploys of a one-element flow (nothing saved). An unknown name fails parsing with `'<name>' is not a valid value for the enum 'FlowAssignmentOperator'` (or `FlowComparisonOperator`); a known one parses and stops at the org's flow limit. Names tried and the results are in [`operator-names.txt`](../../compat/fixtures/plan-67/operator-names.txt). | Assignment: `Assign`, `Add`, `Subtract`, `AddItem`, `AddAtStart`, `RemoveFirst`, `RemoveAll`, `RemoveAfterFirst`, `RemoveBeforeFirst`, `RemovePosition`, `RemoveUncommon`, `AssignCount` exist (`Equals`, `EqualTo` don't). Comparison: `EqualTo`, `NotEqualTo`, `GreaterThan`, `LessThan`, `GreaterThanOrEqualTo`, `LessThanOrEqualTo`, `StartsWith`, `EndsWith`, `Contains`, `IsNull`, `IsChanged`, `WasSet`, `WasSelected`, `WasVisited`, `In`, `NotIn`, `IsBlank`, `IsEmpty` exist. `IsChanged` in an autolaunched flow is refused: "You can use the Is changed operator only in a flow that's triggered to run when a record i[s …]". The list holds the names tried; the enums may have more. |

Documentation (F1–F3):

- F1: SOQL queries 100 (Get Records, and Update or Delete Records with
  filters), rows retrieved 50,000, DML statements 150, DML rows 10,000, CPU
  10,000 ms, duplicate updates of one record in one batch 12. An
  autolaunched flow shares the limits of the transaction that launched it.
- F2: no limit on elements run per interview since API 57.0 (2,000 before);
  heap per interview 215 MB since API 61.0 (750 MB before), which Salesforce
  doesn't report; 5 active and 5 total flows per flow type in Essentials and
  Professional, 2,000 and 4,000 in Enterprise and above; 50 versions per flow.
- F3: a flow started from the REST API runs in user context by default.
  Record-triggered, schedule-triggered and platform-event flows run in system
  context without sharing.

## Decisions

These change or confirm the design's decisions.

- **D67-06a, limits:** the limits are Plan 65's counters, plus F1's rows
  retrieved (50,000) and duplicate updates (12 per record per batch). A
  filtered Update or Delete counts a query and a statement. The design's
  1,000,000-step guard stays (it stands in for the CPU limit). The heap guard
  becomes 215 MB per interview (F2), measured approximately, instead of 6 MB.
  The duplicate-update limit is not enforced: its error was not observed
  (G67-07).
- **D67-06b, limits a flow element reaches:** before a record element runs,
  the runtime checks whether it would go over a limit. If it would, the
  element fails with the Apex message (`Too many SOQL queries: 101`) as a
  normal fault: a fault connector catches it and the transaction goes on
  (observation 13). An unhandled one fails the whole call (observation 6). A
  limit reached inside a save the flow started (a validation rule or
  roll-up's own work) is still Plan 65's uncatchable limit error (Q67-02).
- **D67-06c, limit message:** an unhandled limit error is returned through
  the actions API as `LIMIT_EXCEEDED` with the HTML message of observation 8.
  Every other interview of the call is ended with the `UNKNOWN_EXCEPTION`
  message of observation 6 and the call returns HTTP 400.
- **D67-07a, run mode:** an autolaunched flow started from the API runs in
  user context unless `runInMode` says otherwise (F3).
- **D67-08a, faults and partial success:** confirmed (observations 11 and
  12). A faulted interview keeps its earlier writes and goes on; an
  unhandled failure rolls back only that interview's writes.
- **D67-09a, actions API:** at most 2000 inputs per call, one transaction for
  all of them (observations 9 and 10); HTTP 200 when any interview succeeds,
  400 when none does; the shapes of observations 1–3, 11 and 12.
- **D67-02a, values:** Null and `""` are different values; Add treats Null
  as 0 or empty; a Number keeps its full value and its scale applies when it
  is shown, output or written (observation 4).
- **D67-02a, ordering with Null:** in an ordering comparison (LessThan and
  the others) a Null Number counts as 0. Only `Null LessThan N` was observed
  (the `counter` of `P67_Probe`, observations 5, 7 and 13); Null on the right
  and Null against Null are inferred.

- **D67-09b, inputs:** each input set is checked before its interview
  starts, as observation 14: unknown or non-input names and JSON types that
  don't match the variable's type fail that interview with `INVALID_INPUT`
  and the messages above; JSON `null` is Null.
- **D67-09c, who may run a flow:** any user who can use the API may invoke
  an active autolaunched flow; what the flow then does is checked by its run
  mode. Salesforce's run-flow permission is a gap (G67-09) until Q67-03 is
  answered.

- **D67-09d, retries:** each attempt of the partial-success retry gets a
  fresh step budget, and the governor counters also reset per attempt, so
  the worst case is 3 times `maxSteps` of work per call (G67-06).
- **D67-03a, formulas:** relationship paths in flow formulas and merge fields
  (`{!rec.Lookup__r.Field}`) are refused at activation, as in G67-08; only a
  record variable's own fields can be referenced.
- **D67-11a, catalog changes after activation.** Each invocation compiles the active version against the current catalog. If compilation fails, HTTP 400 returns an unhandled failure for each input with `UNKNOWN_EXCEPTION`, the prefix `The flow can't run: ` followed by the reason messages joined with `; `, and only `Flow__InterviewStatus: Error` in its outputs.

## Gaps

- **G67-01:** no CPU-time limit; the step guard stands in for it, with the
  CPU-time error text.
- **G67-02:** the heap guard is an estimate of interview size, not
  Salesforce's measure (which Salesforce doesn't report either).
- **G67-03:** every `apiVersion` runs with current behavior (the 2,000-element
  limit before 57.0 and the 750 MB heap before 61.0 are not applied).
- **G67-04:** deleting a field or object an active flow uses is not refused;
  the flow fails at run time instead.
- **G67-05:** the per-edition limits on active and total flows per type (F2)
  are not enforced.
- **G67-06:** after three attempts of the partial-success retry, the
  remaining interviews fail (as G65-12).

- **G67-07:** the limit of 12 duplicate updates of one record in one batch
  (F1) is not enforced; its error text is unobserved.
- **G67-08:** a merge field that follows a relationship from a record
  variable (`{!acct.Owner.Name}`) is refused at activation; only the record
  variable's own fields can be referenced. This holds for ordinary flows;
  processes can read such fields
  ([D74-01a](plan-74-process-builder.md#decisions)).

- **G67-09:** no permission is needed to invoke a flow (D67-09c).
  A flow whose metadata sets `isAdditionalPermissionRequiredToRun` to `true`
  is refused at activation (and at each invocation's recompile) with an
  `unsupported-option` reason, because the org restricted it to explicitly
  permitted users and we have no such permission to check; `false` or absent
  stays inert. Without this, every API user could run it, possibly in
  system mode.

- **G67-10:** the Account Name field's seed label is "Name", where the org
  says "Account Name", so the `STRING_TOO_LONG` fault text differs from
  observation 12.
- **G67-11:** these messages are invented, not observed, and reach clients:
  `MISSING_ARGUMENT` "The record ID is required."; `INVALID_FIELD` "Field is
  unavailable"; and, as `UNKNOWN_EXCEPTION`, "The formula could not be
  evaluated.", "Circular resource reference: <name>", "unsupported
  assignment "<operator>" for <type> and <type>", and the record-field
  conversion errors (`field "<name>" requires a valid number` and `The input
  parameter "<field>" can't accept values of type <kind>.`, reused from the
  input check for a stored field value of the wrong type).
- **G67-12:** query, access and master-detail errors lack the "This error
  occurred when the flow tried to ..." prefix that create errors carry.
- **G67-13:** rows an interview wrote before it took a fault path stay
  written (as observation 12 shows for a create); other cases are unobserved.
- **G67-14:** a create by reference with an Id or a Null record creates a
  row instead of faulting; Salesforce's behavior is unobserved.
- **G67-15:** writes by reference silently drop fields that aren't createable
  or updateable; Salesforce's behavior is unobserved.
- **G67-16:** when a limit ends a retry attempt, the terminated text replaces
  the failure result an earlier attempt gave that interview.
- **G67-17:** a reservation fault reaches members of the batch that have
  nothing to write.
- **G67-18:** a Null Number in a Get Records filter becomes `X < null` in
  SOQL, which may differ from Salesforce.
- **G67-19:** `ISPICKVAL` on a picklist record field fails, because a
  picklist is text in flow formulas.
- **G67-20:** the 215 MB memory cap applies to the whole call, not to each
  interview: the estimated size of every interview's values (and text
  templates being built) counts against it, checked on every store. The
  interview whose store crosses it fails with `LIMIT_EXCEEDED` and the rest
  are terminated, as for the step limit. Salesforce's per-transaction heap
  limit is measured differently (G67-02). Text concatenation (`Add`) and
  text template output also charge one step per started 1,000 characters.
- **G67-21:** setting or comparing a record's fields is not charged steps
  beyond the element's own step; the work per step is bounded by the size of
  the record, which the call-wide memory cap (G67-20) limits.
- **G67-22:** custom condition logic lacks `NOT`.
- **G67-23:** a Get Records with no listed fields selects Id plus every field
  the flow references on records of that object; this is unobserved and may
  be wider than Salesforce.
- **G67-24:** the order of parameters in describe for names that differ only
  in case is unobserved.
- **G67-25:** a dry run checks flows with the catalog-less check, so a dry
  run can pass a flow whose activation then warns about a missing field.
- **G67-26:** Plan 64's additions are refused in flow formulas: a bare global
  (`$User.Id`; a flow writes `{!$User.Id}`, which is not a flow resource yet),
  `REGEX`, `IMAGE`, `VLOOKUP` and `CURRENCYRATE`. A flow formula is evaluated
  with no running user or tenant bound.

## Open questions

- **Q67-01 (answered by observation 15):** operators.

  | Operator | Where | Plan 67 |
  |---|---|---|
  | Assign, Add, Subtract, AddItem, AddAtStart, RemoveFirst, RemoveAll, RemoveAfterFirst, RemoveBeforeFirst, RemovePosition, RemoveUncommon, AssignCount | assignment | supported, on the types Salesforce allows each |
  | EqualTo, NotEqualTo, GreaterThan, LessThan, GreaterThanOrEqualTo, LessThanOrEqualTo, StartsWith, EndsWith, Contains, IsNull, In, NotIn, IsBlank, IsEmpty | decision condition; record filter where Flow Builder offers it | supported |
  | IsChanged | condition | supported in before-save record-triggered flows (Plan 68), false on create. Autolaunched flows without a record trigger refuse it (`unsupported-option`) |
  | WasSet, WasSelected, WasVisited | condition | refused here; in screen flows, WasSelected and WasVisited work within the limits in [Plan 72](plan-72-screen-flows.md#gaps) |
  | any other name | | refused at activation |
- **Q67-02:** whether a limit reached inside a save that a flow element
  started can be caught by that element's fault connector. Plan 65 treats it
  as uncatchable; testing it needs a validation rule or roll-up that queries,
  which the trial org's edition allows only through flows.
- **Q67-03:** which user a flow can't run for lack of permission (the "Run
  Flows" permission and flow access) and the error then. The trial org has
  one user.
