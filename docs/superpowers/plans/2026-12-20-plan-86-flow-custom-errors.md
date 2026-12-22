# Plan 86 — Custom Error elements in record-triggered flows: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:**
- **Activation.** Before-save and after-save record-triggered flows that contain a Custom Error element (`customErrors`) activate. Everywhere the element can't run (other flow types, scheduled paths) activation still refuses it.
- **Run time.** When an interview reaches the element, the triggering record fails with `FIELD_CUSTOM_VALIDATION_EXCEPTION` and the element's messages, the shape Plan 68 observed (observation 1c). In a bulk write or with `allOrNone` false only that record fails.
- **Rollback.** An after-save Custom Error rolls back the record and what that flow and earlier flows wrote, as an unhandled fault does (D69-05a).
- **Dry run.** Such flows are no longer reported as `flow-inactive`.

**Architecture:**
- **`internal/flow`** (checker) compiles `customErrors` into a node with its messages (`Node.CustomErrors`). The element is accepted only when the flow has a record trigger (`Graph.Trigger`), the runtime has registered the kind, and no scheduled path reaches it.
- **`internal/flow/run`** runs the node as a logic step. The interview ends with a `*CustomError` that holds the finished `*records.APIError` (first message, the rest in `Additional`). `RunRecord` and `RunAfterSave` return it, and the slot wrappers pass it through unwrapped, so no flow prefix is added.
- **`internal/records`** is not changed. A slot error already fails the row, the row's savepoint rolls back what the save wrote, and `APIError.Additional` already reaches REST, Collections, Composite and Bulk (Plan 62).
- **`internal/dryrun`** is not changed. It compiles with the same checker (D69-06).

**Tech Stack:** Go, PostgreSQL 17, pgx v5, the Node acceptance client (`compat/clients/node`). No migration, no new dependency, no new endpoint (so no `api/candidate-openapi.yaml` change), no UI text.

**Spec:** none. Plan 86 is a Short plan (roadmap §1, "Design depth"), planned from the brief and Task 1's reading of public documentation. ·
**Record:** `docs/compat/plan-86-flow-custom-errors.md` (Task 1) ·
**Brief:** [plan-86-flow-custom-errors.md](../../paths/plan-86-flow-custom-errors.md) ·
**Issue:** [#158](https://github.com/occupysaas/salescompel/issues/158) · **Builds on:** Plan 68 ([record](../../compat/plan-68-before-save-flows.md), closes G68-01), Plan 69 ([record](../../compat/plan-69-after-save-flows.md), closes G69-01), Plan 62 (the validation error shape), Plan 70 (scheduled paths), Plan 71 (failure log and error email). **Leaves a seam for:** Plan 87 (delete-triggered flows, D86-13).

## Sources (read in Task 1 on 2026-12-20; no authorized org)

The maintainer has authorized no org for this plan, so nothing new is `observed`. Task 1 read each page's text in a browser on 2026-12-20 (page text only, `CLEAN_ROOM.md`). The [record](../../compat/plan-86-flow-custom-errors.md) gives each answer, with its URL and access date, as `documented` or "not stated"; the rest stays `assumed`. Nobody reads Salesforce CLI code or its dependencies. That includes the type files under `compat/clients/node/node_modules/@salesforce/`.

**What Task 1 found** (the decisions below are already updated to it): Q1 and Q2 are answered by S1 except `fieldSelection`'s form; Q3, Q5, Q8 and Q9 by S2; Q4, Q6 and Q7 in part by S2 and S7; Q10 is not stated anywhere; Q11's body is documented by S6, but no page names the code a custom error returns. S3's comparison table says an after-save flow can't block the save, which conflicts with S2 and S7 (the record's open question 1; this plan follows S2). S7 is only the Winter '24 release item; no later one was found.

| Ref | Source | Questions it should settle |
|---|---|---|
| S1 | Metadata API Developer Guide, [Flow](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-flow.html), sections `FlowCustomError` and `FlowCustomErrorMessage` | Q1: the element's fields and types: `customErrorMessages`, `connector` (present?), `faultConnector` (absent?), `description`. Q2: `errorMessage`, `fieldSelection` (an API name, or `$Record.`-prefixed?), `isFieldError` (default?). Q3: which `processType` and trigger types may hold the element. |
| S2 | Salesforce Help, *Custom Error Element*, [platform.flow_ref_elements_custom_error.htm](https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_custom_error.htm&type=5). If the id has moved, search Help for "Custom Error element" and record the URL that was read. | Q3 again. Q4: a window message vs. a field message, which fields can be chosen (fields of the triggering record only?), and whether a field message works in after-save flows. Q5: several messages in one element. Q6: resources (`{!…}`) in the message. Q7: what is rolled back in before-save and after-save flows, and whether other records in the batch are saved. Q8: whether it's allowed on scheduled or asynchronous paths. Q9: whether a fault path may lead to it. |
| S3 | Help, *Decide Between Before-Save and After-Save Record-Triggered Flows* ([platform.automate_flow_build_get_started_record_triggered_before_or_after_save.htm](https://help.salesforce.com/s/articleView?id=platform.automate_flow_build_get_started_record_triggered_before_or_after_save.htm&type=5)) and *Working with the Triggering Record* ([platform.automate_flow_build_triggering_record.htm](https://help.salesforce.com/s/articleView?id=platform.automate_flow_build_triggering_record.htm&type=5)), Plan 68's H3 and H5 | Whether Custom Error is listed among the elements for each flow type. Read again for changes since 2026-12-17. |
| S4 | Help, *Scheduled paths in record-triggered flows* ([platform.flow_concepts_trigger_scheduled_path.htm](https://help.salesforce.com/s/articleView?id=platform.flow_concepts_trigger_scheduled_path.htm&type=5)), read by Plan 70 | Q8 from the paths' side. |
| S5 | Help, *Troubleshooting Flow Run Time Errors* ([platform.flow_troubleshoot_email.htm](https://help.salesforce.com/s/articleView?id=platform.flow_troubleshoot_email.htm&type=5)), Plan 71's S3 | Q10: whether a Custom Error counts as a failed interview and sends the flow error email. |
| S6 | REST API Developer Guide, [Status Codes and Error Responses](https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/errorcodes.htm); SOAP API, [Core Data Types / StatusCode](https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm) | Q11: the error body (`message`, `errorCode`, `fields`) and what `FIELD_CUSTOM_VALIDATION_EXCEPTION` means. |
| S7 | Release notes (roadmap §1, step 1): search Help release notes from Summer '23 onward for "Custom Error" and read every item about the Flow element. Record each URL and release. | When record-triggered flows got the element, later changes (field messages, screen flows, delete flows), and anything since Plan 72 (2026-12-19). |
| O68 | [Plan 68 record](../../compat/plan-68-before-save-flows.md), observation 1c, and its [observation log](../../../compat/fixtures/plan-68/observation-log.md) ("refused customErrors create"), reference org, 2026-12-17 (`observed`) | A before-save window message: HTTP 400 `[{"message": "P68 custom error", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []}]`, no flow prefix. The deployed shape `<customErrors><name/><label/><locationX/><locationY/><customErrorMessages><errorMessage/><isFieldError>false</isFieldError></customErrorMessages></customErrors>` (`compat/fixtures/plan-68/scripts/gen_refused.py`). |
| O69 | [Plan 69 record](../../compat/plan-69-after-save-flows.md), observations 1a, 3b and 6c (`observed`) | An after-save flow with a Custom Error deploys (1a). A validation failure in a flow's own save has the 3b shape (D86-09). With `allOrNone` false only the faulting row fails (6c). |
| O62 | [Plan 62 record](../../compat/plan-62-validation-rules.md), D62-01, 02, 03, 11, 12 (`observed` for validation rules) | The shape that D86-03, D86-04 and D86-07 follow by analogy: `fields` holds the error field, several failing rules give several errors, the message is HTML-escaped on the wire, Collections `allOrNone` true and Bulk `sf__Error`. |

**Gaps that only an org can close** (Task 1 records each as a gap): the after-save response, a field message's `fields`, how several messages arrive and in what order, escaping of the message, Collections `allOrNone` true, the Bulk `sf__Error`, whether later flows and validation rules still run after a before-save Custom Error, whether a flow error email is sent, the form of `fieldSelection`, and what happens to a message longer than 255 characters once evaluated.

## Decisions made while planning

Each is recorded in Task 1 as a D86 row, with its mark after the reading of 2026-12-20. No page contradicted a decision; S2's message rules added D86-02's last four refusals.

- **D86-01 Where the element is accepted.**
  - **Accepted:** before-save and after-save record-triggered flows (`AutoLaunchedFlow`, `RecordBeforeSave` or `RecordAfterSave`), on the path that runs during the save. Salesforce accepts it at deploy in both (O68 1b, O69 1a).
  - **Other flow types** keep refusing it with `runtime-missing` and the message "Custom Error runs only in before-save and after-save flows.". That covers autolaunched flows without a trigger, schedule-triggered flows and screen flows. Screen flows are out of scope (brief) and before-delete flows are Plan 87's.
  - **Scheduled paths** (timed and `AsyncAfterCommit`) refuse an element they reach with `unsupported-option` "Custom Error isn't supported on scheduled paths.". A path runs after the save has committed, so there is no save to fail. It fails closed. S2 says the element can't run asynchronously, and S4 counts scheduled paths as asynchronous, so the rule is documented; refusing at activation is ours (G86-08).
  - **The registry decides too.** The checker accepts the element only when the runtime has registered the kind `customErrors` (`flow.Supports`). Without it the old refusals stay word for word, so `TestBeforeSaveRefusals` and `TestAfterSaveRefusals`, which compile without that registration, keep passing unchanged.
  - **Marks:** `documented` (S2, S7) that the element runs only on the before-save and after-save paths of record-triggered flows and can't be used from another flow type. The refusals' codes and messages are ours.
- **D86-02 The element's shape.**
  - **Children:** the placement fields (`name`, `label`, `description`, `locationX`, `locationY`), an optional `connector`, and one or more `customErrorMessages`. S1 lists `connector` as optional (its description says "Required", an inconsistency the record notes) and lists no `faultConnector`.
  - **Each message:**
    - `errorMessage` is required. It is text with `{!…}` resources, compiled as a text template (`compiler.parts`).
    - `isFieldError` is `true` (a field message) or `false` (a window message); absent means `false`, S1's default.
    - `fieldSelection` names a field of the triggering object by API name, in any case, and is stored in the catalog's case. It is required when `isFieldError` is `true` and ignored when it is `false`.
  - **Refusals:**
    - no message, or an empty `errorMessage`: `invalid-reference` "The Custom Error element `<name>` has no error message.";
    - a field message without `fieldSelection`: `invalid-reference` "Invalid flow reference: fieldSelection";
    - an unknown field: `invalid-reference` "Invalid flow reference: `<field>`";
    - another `isFieldError` value, a `faultConnector` or any other child: `unsupported-option`, through `compiler.schema`;
    - S2's rules, each `unsupported-option` (the code the checker already uses for shapes Salesforce refuses, such as a second `AsyncAfterCommit` path):
      - a second window message: "The Custom Error element `<name>` has more than one window message.";
      - a second message on the same field (compared in the catalog's case): "The Custom Error element `<name>` has more than one message on `<Field>`.";
      - a field message on a compound field, which is any catalog field with components (`len(f.Options.Components) > 0`, as `internal/soql/compile.go:299` reads them: address and person-name fields): "The Custom Error element `<name>` can't show a message on the compound field `<Field>`.";
      - an `errorMessage` whose written text, resources as written (`{!…}` included), is longer than 255 characters (`utf8.RuneCountInString`): "The Custom Error element `<name>` has a message longer than 255 characters.". The evaluated message is not checked (G86-13).
  - **`connector`** is checked like any connector and never followed, because the interview ends at the element.
  - **Marks:** only `customErrorMessages`, `errorMessage` and `isFieldError` `false` were ever deployed (`compat/fixtures/plan-68/scripts/gen_refused.py:16`, `compat/fixtures/plan-69/scripts/gen_elements.py:20`). `documented` (S1, S2): the fields, the optional `connector`, no `faultConnector`, `isFieldError` and its default, one window message, one message per field, no compound field, 255 characters. `assumed`: `fieldSelection`'s form (the API name, any case), the ignored `fieldSelection` of a window message, which fields may be chosen (the triggering object's), and refusing S2's rules at activation with our codes and messages.
- **D86-03 The error (brief's open decision 1).**
  - **Status and code:** HTTP 400 and `FIELD_CUSTOM_VALIDATION_EXCEPTION`, on create and update.
  - **Message:** the evaluated `errorMessage`, with no flow prefix.
  - **`fields`:** `[]` for a window message (observed, O68). A field message lists its field: `fields: ["<Field>"]`. That is assumed after D62-01, which Salesforce shows for a validation rule's error field (G86-02); a field message itself was never deployed (D86-02).
  - **Other paths:** Collections use `statusCode`, and Bulk writes `sf__Error` as D62-12 does.
  - **Escaping:** the message is HTML-escaped on the wire as D62-03 escapes rule messages (`contract.APIError.WireMessage`, keyed on the code). Assumed (G86-05).
  - **Marks:** the body's form (`message`, `errorCode`, `fields`) is documented (S6). No page names the code a custom error returns; O68 1c observed it for a window message.
- **D86-04 Several messages (brief's open decision 2).** Each message is its own error in the same response, in the element's order. The first is the `APIError` and the rest are its `Additional`, the shape Plan 62 uses for several failing rules. That an element holds several field messages is documented (S2); that several errors are reported follows D62-02 (observed for rules); the order is ours (G86-03).
- **D86-05 After-save.**
  - **Shape:** the same as D86-03 and D86-04, without D69-05a's prefix. The element is an author's refusal, not a fault. Assumed (G86-04).
  - **Rollback:** the triggering record's save fails, so the record and everything the save wrote roll back. That includes this flow's writes and those of earlier after-save flows, as D69-05a does for an unhandled fault.
  - **What doesn't happen:** later after-save flows don't run, and no scheduled path is queued.
  - **Marks:** `documented` (S2, S7) that the element works in after-save flows and the triggering change rolls back. What other elements saved, later flows and the shape are `assumed`. S3's comparison table says an after-save flow can't block the save; this plan follows S2, the page about the element (the record's open question 1).
- **D86-06 Before-save.** The save stops at the first Custom Error. Later before-save flows, validation rules and the rest of the save don't run, and the response holds only that element's messages. This is how every before-save failure works here. Assumed: Salesforce might go on and report validation errors as well (G86-06).
- **D86-07 Bulk and partial success.**
  - **Per record:** with Collections `allOrNone` false and in Bulk API 2.0, only the failing record fails. The others are saved with their flows' writes, as O69 6c shows for a fault. Assumed for Custom Error: no page says what happens to the other records of a batch.
  - **`allOrNone` true:** the error has the validation code, so Collections treat it as a validation failure (`internal/platform/collections.go`). The other rows are still tried, and the passing rows get `ALL_OR_NONE_OPERATION_ROLLED_BACK` "Record rolled back because not all records were valid and the request was using AllOrNone header". That is D62-11 (observed for rules), assumed here.
  - **`allOrNone` true with an after-save Custom Error (planner's decision: no `collections.go` change here).** A row gets its own savepoint only when `obj.HasActiveValidationRules || validationFailed` (`internal/platform/collections.go:277-283`). An after-save Custom Error fails after its row was written and, having the validation code, lets processing go on (`:311-313`) inside the request's shared savepoint. Later rows then run beside the failed row's writes and unit counts (for example D69-03a's recursion entries). The response doesn't show it: the whole request rolls back. Task 4's `TestCustomErrorAfterSaveAllOrNone` pins today's outcome. This is the same effect that already follows from O69 3b (a validation failure in an after-save flow's own save has the validation code). Gap G86-12.
  - **Updates and upserts.** A Collections update or upsert row of an existing record that fails on a Custom Error keeps its `id` in the result, as a validation failure does (`internal/platform/collections.go:197`, `internal/records/upsert.go:231`).
- **D86-08 Not a fault.**
  - A Custom Error is no failed interview: no `sc_flow.interview_failures` row and no flow error email (Plan 71).
  - A fault connector doesn't catch it. A fault path may lead to the element, and its message may then show `{!$Flow.FaultMessage}`.
  - **Marks:** `documented` (S2) that a fault path may lead to the element and that the triggering change then rolls back. Not logged and no email stay `assumed` (G86-07): S5 doesn't mention the element.
- **D86-09 A Custom Error in a nested save.** An after-save flow's record element may save another record whose before-save flow raises a Custom Error. That is the element's row error:
  - **With a fault connector:** `$Flow.FaultMessage` gets Plan 67's row message.
  - **Without one:** the outer record fails with D69-05a's shape: code `FIELD_CUSTOM_VALIDATION_EXCEPTION` and detail "This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: `<first message>`. You can look up ExceptionCode values in the SOAP API Developer Guide.".
  - **Marks:** this follows O69 3b for a validation rule. That only the first message is kept is assumed (G86-11). No code change: `rowMessage` already builds it.
- **D86-10 Values in the message.**
  - **When:** resources are evaluated when the element runs, in the flow's system context (D68-06). A before-save `$Record` includes the flow's earlier assignments.
  - **Format:** values are formatted as Plan 67's text templates format them.
  - **Hidden fields:** a field the user can't read appears if the flow's author put it in the message. Decided by the Director on 2026-12-20: "Yes, follow Salesforce" (Decisions for the Director, 1).
  - **Marks:** that a message is text or a resource is documented (S2); the `{!…}` syntax inside the text is assumed. Translations (S2's Translation Workbench) are not supported (G86-14).
- **D86-11 Dry run.** No new code. The dry run compiles with the same checker (D69-06), so an accepted flow loses `flow-inactive`. A flow refused for a Custom Error on a scheduled path, or outside a record trigger, keeps it with the checker's reason.
- **D86-12 The app (planner's decision: keep it as today, as for validation rules).** No change. The app saves through REST (`ui` session) and reads only `errors[0].fields` (`web/src/api.ts:185`, `web/src/records/form-state.ts:163-166`). `FIELD_CUSTOM_VALIDATION_EXCEPTION` is not in `web/src/error-messages.ts`, so the form shows the generic banner, never the author's message. A field is marked only when the first message is a field message; with a window message first (as in Task 4's `gateError`) no field is marked. Validation rules behave the same today. Gap G86-10.
- **D86-13 Plan 87's seam.**
  - **Checker:** whether a flow may hold the element is one function, `compiler.customErrorAllowed()` in `internal/flow/compile_errors.go` (a record trigger that is not `RecordBeforeDelete`; Plan 87 merged before this plan without using the seam).
  - **Runtime:** the error (`run.CustomError`) and its mapping (`customFailure` in `internal/flow/run/customerror.go`) don't depend on the operation.
  - **Plan 87 then:** allows RecordBeforeDelete in that function, calls `customFailure` from its delete slot, and decides field messages for deletes. S2 notes that some objects (for example `OpportunityTeamMember`, `CampaignMember`) don't support custom errors from a before-delete flow; that is Plan 87's to settle. Nothing for deletes is built here.

## Decisions for the Director

1. **Values a user can't read in a message (safety).** A message may include `{!$Record.Field}`, evaluated in system context (D86-10). A user who can't read that field sees its value in the error.
   - **Recommendation: follow Salesforce.** Flows run in system context and the flow's author chooses what the message shows. Record it as an operator note. Precedents: `rowMessage` already puts a record's value into a fault message (`internal/flow/run/faults.go:155-157`, the `STRING_TOO_LONG` detail), and `TestBeforeSaveHiddenField` pins that a flow writes a field the user can't read.
   - **Alternative:** evaluate merge fields with the running user's field access, so an unreadable field merges blank.
   - **Decided** by the Director on 2026-12-20: "Yes, follow Salesforce". Task 3 builds it; Task 6 writes the operator note.

## Gaps (recorded in Task 1)

| ID | Gap |
|---|---|
| G86-01 | Nothing new observed: no authorized org. Only O68's before-save window message is observed; the rest is documented or assumed. |
| G86-02 | A field message's `fields: ["<Field>"]` is assumed from validation rules (D62-01). |
| G86-03 | Several messages give one error each, in the element's order; the order is assumed. |
| G86-04 | The after-save response has no flow prefix; assumed. |
| G86-05 | The message is HTML-escaped on the wire as a validation message is; assumed. |
| G86-06 | A before-save Custom Error stops the save at once: later flows and validation rules don't run and add no errors. |
| G86-07 | A Custom Error is not logged as a failed interview and sends no flow error email; assumed (S5 doesn't mention it). |
| G86-08 | Activation refuses the element on scheduled paths. That it can't run there is documented (S2, S4); that Salesforce refuses it at deploy rather than failing at run time is not stated. |
| G86-09 | Screen flows (Plan 72's scope) and delete-triggered flows still refuse the element. Plan 87 merged first and leaves deletes to a follow-up (G87-06). |
| G86-10 | The app shows the generic error banner, not the message, and marks a field only when the first message is a field message (it reads `errors[0].fields`); validation rules behave the same (D86-12). |
| G86-11 | A Custom Error raised in a nested save reaches the outer record with its first message only. |
| G86-12 | Collections `allOrNone` true: after an after-save Custom Error, later rows run in the same savepoint as the failed row's writes and unit counts; the whole request rolls back, so only side effects inside the request differ. Pre-existing for after-save validation failures (O69 3b). No `collections.go` change in this plan (D86-07). |
| G86-13 | The 255-character limit is checked on the message as written; a message that grows past 255 characters once its resources are evaluated is sent whole (D86-02). |
| G86-14 | Messages translated with the Translation Workbench are not supported; the message as written is always shown (D86-10). |

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation and Plan 68/69's recorded observations only. No org is authorized, so no new claim is `observed`. Fixture messages and labels are our own words.
- Same access on every path: the plan adds no read and no write path. Flow record elements keep writing through `records.Automation` (`SaveBatchOnce`, `DeleteBatchOnce`) in system context. The Custom Error writes nothing.
- No safety-critical file is planned to change (`.userrules` 1.5): `internal/records`, `internal/metadata`, `internal/policy`, `internal/soql` and `internal/migration` stay untouched. If a task finds it must change one, it stops: that change gets the planner's full read and a `risk-reviewer` pass with no must-fix on the saved staged diff before its commit.
- `internal/records` must not import `internal/flow` (Plan 69).
- No source file over 500 lines (`sh scripts/check-file-size.sh`). The files this plan touches are small (`compile.go` 385, `compile_schedule.go` 220, `logic.go` 218, `beforesave.go` 183, `aftersave.go` 113, `trigger.go` 62, `aftersave_run.go` 60, `graph.go` 96, `dryrun/flow_test.go` 221, `candidate-flow-steps.ts` 355). `compat/clients/node/test/candidate-acceptance-contract.test.ts` is at 480 and grows by one line. New code goes into the new files named per task. No pure-move commit is needed. The 480-line margin applies to Go files a task grows with code: past 480, a move-only commit comes first (`<area>: move <group> to its own file`, checked with `git diff --color-moved` and the focused tests before and after). The contract test's one-line step list (480 → 481) is exempt: it stays under the 500-line limit, and splitting a list that every flow plan extends would cost more than it saves.
- No test compares elapsed time to a limit (AGENTS.md, "Timing in tests"). No `t.Skip` except for an unset database URL. No new top-level test name that exists in another package: `grep -rhoE '^func (Test|Fuzz|Example|Benchmark)[A-Za-z0-9_]*\(' --include='*_test.go' . | sort | uniq -d` prints nothing.
- Database tests run with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass. One database suite at a time, `go test -p 2`.
- Checks before every commit:
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's focused tests (`go test -p 2 ./internal/<pkg> -run <Pattern> -count=1`), `sh scripts/check-file-size.sh`.
  - `compat/clients/node/`: `npm run typecheck`, `npm run format:check` and the focused test (`node --import tsx --test test/<file>.test.ts`).
  - After each commit `scripts/check-dco.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check` (AGENTS.md). No acceptance script and no Playwright locally.
- Every commit `git commit -s`, with the session's attribution lines.

## Review Focus

1. **The before-save shape.** A REST create of `Blocked one` meets a before-save flow whose Custom Error has a window message and a field message on `Amount`. Expect 400 with `[{"message":"Deal Blocked one is blocked","errorCode":"FIELD_CUSTOM_VALIDATION_EXCEPTION","fields":[]},{"message":"Amount needs &lt;review&gt; &amp; approval","errorCode":"FIELD_CUSTOM_VALIDATION_EXCEPTION","fields":["Amount"]}]`. Nothing is stored and no failure is logged. The same holds through the app session. Pinned by Task 4 `TestCustomErrorRest` and Task 3 `TestBeforeSaveCustomError`.
2. **After-save rollback.** Flow `First` (order 1) creates a Task and flow `Second` (order 2) raises a Custom Error. Expect the save to fail with `Second`'s message and no Account and no Task to remain. Pinned by Task 3 `TestAfterSaveCustomErrorRollsBack`.
3. **Partial success.** Collections `allOrNone` false and a Bulk ingest with rows `P86 a`, `Blocked b`, `P86 c`. Expect only `Blocked b` to fail; `P86 a` and `P86 c` are stored, each with one Task from an after-save flow. With `allOrNone` true nothing is stored, also after an after-save Custom Error (G86-12). A blocked update keeps its `id`. Pinned by Task 4 `TestCustomErrorCollections`, `TestCustomErrorAfterSaveCollections`, `TestCustomErrorAfterSaveAllOrNone`, `TestCustomErrorCollectionsUpdate`, `TestCustomErrorBulk`.
4. **Fail closed where the element can't run.** An element reached by a scheduled path, or in a flow without a record trigger, is refused at activation, and so is one that breaks S2's message rules (two window messages, two messages on one field, a compound field, more than 255 characters as written). Without the runtime's registration the old refusals hold word for word. Pinned by Task 2 `TestCustomErrorRefusedElsewhere` and the unchanged `TestBeforeSaveRefusals` and `TestAfterSaveRefusals`.
5. **Not a fault.** A fault path may lead to a Custom Error that shows `$Flow.FaultMessage`. A Custom Error is never logged as a failed interview. Pinned by Task 3 `TestCustomErrorFromFaultPath` and Task 4 `TestCustomErrorRest`.
6. **What a message reads.** Resources are read in system context and see before-save assignments (Decisions for the Director, 1, decided 2026-12-20). Pinned by Task 3 `TestCustomErrorMessageSeesAssignments`.

---

### Task 1: Record and OpenSpec change

Done by the planner (browser for the pages); no coder.

**Files:**
- Create: `docs/compat/plan-86-flow-custom-errors.md` (layout of `docs/compat/plan-68-before-save-flows.md`: Sources, What the pages say, Observations (O68 and O69 rows cited, none new), Decisions, Gaps, Open questions, and an empty Built and Tests section that Task 6 fills)
- Modify: `openspec/changes/plan-86-flow-custom-errors/{proposal.md,tasks.md,specs/flows/spec.md}` (written with this plan)
- Modify: `docs/compat/plan-68-before-save-flows.md`, `docs/compat/plan-69-after-save-flows.md` (one line each)
- Modify: this plan (the D and G rows and the tasks that depend on them)

- [x] **Step 1: Read the sources.** Read S1–S7 in a browser, page text only. For each question Q1–Q11, record the answer with its URL and access date as `documented`, or "not stated" if no page answers it. Paraphrase; copy no Salesforce prose.
- [x] **Step 2: Settle the decisions.** Re-mark D86-01…13 by what Step 1 found. Change any row a page contradicts, and the tasks and expected values below that depend on it. In particular:
  - Q2 decides `fieldSelection`'s form.
  - Q1 decides whether `connector` is accepted.
  - Q8 decides D86-01's scheduled-path refusal.
  - Q10 decides D86-08.
- [x] **Step 3: Write the record.** It holds the sources with access dates and marks, D86-01…13, G86-01…14, the Decision for the Director, and the list of what only an org could show (Sources, last paragraph).
  - One line goes into each of Plan 68's and Plan 69's records: "G68-01 (G69-01) is closed by Plan 86; see its record."
- [x] **Step 4: OpenSpec.** Update the OpenSpec change to any decision Steps 1–2 changed. Run `openspec validate plan-86-flow-custom-errors --strict` if the CLI is installed; otherwise say so in the commit.
- [ ] **Step 5:** `git diff --cached --stat` shows only the files above. Commit `docs(plan-86): record and OpenSpec change`; then `scripts/check-dco.sh upstream/main HEAD`.

### Task 2: Checker — Custom Error in before-save and after-save flows

**Files:**
- Create:
  - `internal/flow/compile_errors.go`: `func (c *compiler) customErrorAllowed() bool`, `func (c *compiler) customErrors(e *xmlOption)` and the message `msgCustomErrorPlace = "Custom Error runs only in before-save and after-save flows."`.
  - `internal/flow/compile_errors_test.go`
- Modify:
  - `internal/flow/graph.go`: `type CustomMessage struct{ Text []Part; Field string }` and `Node.CustomErrors []CustomMessage`.
  - `internal/flow/compile_trigger.go`: `beforeElement` gets `if k == "customErrors" && Supports(k) { c.customErrors(e); return true }`, placed after the `start` branch and before the after-save early return (`if c.g.Trigger.AfterSave {`, line 77), so it serves both trigger kinds. The before-save switch's `case "customErrors": c.refuseBefore(e, CodeRuntimeMissing)` stays, not deleted. An unregistered element therefore keeps `CodeRuntimeMissing`: before-save through that case, after-save by returning `false` to `checkElement`, which reports `msgRuntimeMissing`. `TestBeforeSaveRefusals` (`compile_trigger_test.go:91-93`) and `TestAfterSaveRefusals` stay green unchanged.
  - `internal/flow/compile.go`:
    - `schemas` gains `"customErrors": placement + "connector customErrorMessages"` and `"customErrorMessages": "errorMessage fieldSelection isFieldError"`.
    - `schema`'s repeatable list gains `customErrorMessages`.
    - `checkElement` refuses a registered `customErrors` outside a record trigger with `runtime-missing` and `msgCustomErrorPlace`, right after the `beforeElement` call.
  - `internal/flow/compile_schedule.go`: `finishPaths` refuses a `customErrors` element in its `reachable` set with `unsupported-option` "Custom Error isn't supported on scheduled paths.".
  - `internal/dryrun/flow_test.go`: one new test.

**Behaviour:** D86-01, D86-02, D86-11. `customErrors` checks:
- each `customErrorMessages` child: `errorMessage` compiled with `c.parts`, which also records `$Record.<Field>` in `Graph.Fields`;
- the written `errorMessage` is at most 255 characters (`utf8.RuneCountInString`, before `c.parts`);
- `isFieldError` (`""`, `false` or `true`), with at most one window message;
- `fieldSelection` through `c.snap.Field(Trigger.Object, name)` when a snapshot is given, stored as `f.Name`, refused when `len(f.Options.Components) > 0` (a compound field) and when an earlier field message named the same field (compared after resolving, so `description` and `Description` are one field; without a snapshot, compared with `strings.EqualFold`);
- the `connector` through `c.connector`.

All new refusals and their messages are D86-02's.

The node is `Kind "customErrors"` with `CustomErrors` in document order. The kind is not registered in this task (Task 3 does it), so production keeps refusing until the runtime exists.

- [ ] **Step 1: Failing tests** (each calls `registerForTest(t, "customErrors")` and uses `beforeCatalog`, `beforeXML` and `afterXML`):
  - `TestCustomErrorCompiles`: for `beforeXML` and `afterXML` (with `registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")`), the start connects to `Stop`, and `Stop` has a window message `Blocked {!$Record.Name}` and a field message `Describe it` on `description`.
    - The report is `Supported`.
    - `g.Nodes["Stop"].Kind == "customErrors"`.
    - `reflect.DeepEqual` holds for `CustomErrors[0]` and `{Text: [{Text: "Blocked "}, {Ref: "$Record.Name"}], Field: ""}`, and for `CustomErrors[1]` and `{Text: [{Text: "Describe it"}], Field: "Description"}`.
    - `g.Fields["$Record.Name"].Name == "Name"`.
    - The same flow with `Stop`'s window message replaced by exactly 255 characters (`strings.Repeat("x", 255)`) is `Supported` too: 255 is allowed.
  - `TestCustomErrorRefusals` (table of 12 rows, run for before-save and after-save; each expects exactly one `Reason`; every case but the message cases carries one valid message, so only the tested fault is reported). The test copies `beforeCatalog`'s snapshot and adds `metadata.Field{Name: "BillingAddress", Options: metadata.Options{Components: []string{"BillingStreet", "BillingCity"}}}` to Account:
    - no `customErrorMessages`: `{customErrors, X, invalid-reference, "The Custom Error element X has no error message."}`;
    - `<errorMessage> </errorMessage>`: the same;
    - `isFieldError` `true` without `fieldSelection`: `{customErrors, X, invalid-reference, "Invalid flow reference: fieldSelection"}`;
    - `fieldSelection` `Missing`: `{customErrors, X, invalid-reference, "Invalid flow reference: Missing"}`;
    - `isFieldError` `maybe`: `{customErrors, X, unsupported-option, "maybe isn't supported in flows yet"}`;
    - a `faultConnector` child: `{customErrors, X, unsupported-option, "faultConnector isn't supported in flows yet"}`;
    - `{!Nope}` in the message: `{customErrors, X, invalid-reference, "Invalid flow reference: Nope"}`;
    - a `connector` to `Gone`: `{customErrors, X, invalid-reference, "Invalid flow reference: Gone"}`;
    - two window messages (one with `isFieldError` absent, one `false`): `{customErrors, X, unsupported-option, "The Custom Error element X has more than one window message."}`;
    - field messages on `description` and on `Description`: `{customErrors, X, unsupported-option, "The Custom Error element X has more than one message on Description."}`;
    - a field message on `billingaddress`: `{customErrors, X, unsupported-option, "The Custom Error element X can't show a message on the compound field BillingAddress."}`;
    - a window message of 256 characters (`strings.Repeat("x", 256)`): `{customErrors, X, unsupported-option, "The Custom Error element X has a message longer than 255 characters."}`.
  - `TestCustomErrorRefusedElsewhere` (Review Focus 4). With `beforeCatalog` (which registers the record kinds and `start`) and `customErrors` registered, `Report.Reasons` contains:
    - `{customErrors, X, runtime-missing, "Custom Error runs only in before-save and after-save flows."}` for an autolaunched flow without a trigger (`registerTypeForTest(t, "AutoLaunchedFlow", "")`), a screen flow (`registerTypeForTest(t, "Flow", "")`) and a schedule-triggered flow (`registerTypeForTest(t, "AutoLaunchedFlow", "Scheduled")`, with the schedule of `TestDryRunScheduledFlowsNotInactive`);
    - `{customErrors, X, unsupported-option, "Custom Error isn't supported on scheduled paths."}` for an after-save flow whose start has `<scheduledPaths><connector><targetReference>X</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths>`.
  - `TestDryRunCustomErrorFlowsNotInactive` (`internal/dryrun/flow_test.go`). The test calls `registerForTest(t)`, then `flow.Register("customErrors")` with an `Unregister` cleanup. `activeFlow` gets `<connector><targetReference>Stop</targetReference></connector>` in its start and the element `<customErrors><name>Stop</name><customErrorMessages><errorMessage>No</errorMessage></customErrorMessages></customErrors>`.
    - For `RecordBeforeSave` and `RecordAfterSave`: one item, `Classification` `Supported`, no `flow-inactive`.
    - For the same element in an `AutoLaunchedFlow` whose start holds only the connector (not `activeFlow`, whose `recordTriggerType` without a `triggerType` is refused on its own): `flow-inactive`, and its message contains "It can't run: ". This row guards the refusal; it passes before and after the change.
- [ ] **Step 2:** `go test -p 2 ./internal/flow ./internal/dryrun -run 'CustomError' -count=1`. Expected: FAIL (the element is refused with `runtime-missing`).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes. `go test -p 2 ./internal/flow/... ./internal/dryrun -count=1` passes, with `TestBeforeSaveRefusals`, `TestAfterSaveRefusals` and `TestBeforeDeleteStillRefused` unchanged.
- [ ] **Step 5:** Checks; commit `flow: accept Custom Error in before-save and after-save flows`.

### Task 3: Runtime — the element fails the triggering record

**Files:**
- Create:
  - `internal/flow/run/customerror.go`:
    - `type CustomError struct{ API *records.APIError }` with `Error()`;
    - `func (r *runner) customErrors(n *flow.Node, m []*interview)`;
    - `func customFailure(err error) (*records.APIError, bool)`.
  - `internal/flow/run/customerror_test.go` (before-save and shape tests), `internal/flow/run/customerror_after_test.go` (after-save tests).
- Modify:
  - `internal/flow/run/register.go`: `flow.Register("customErrors")`.
  - `internal/flow/run/logic.go`: `case "customErrors": r.customErrors(n, m)`.
  - `internal/flow/run/interview.go`: `custom *CustomError` on `interview`.
  - `internal/flow/run/trigger.go`: `RunRecord` returns `i.custom` after the `r.err` and `r.limited` checks and before the fault check.
  - `internal/flow/run/aftersave_run.go`: `RunAfterSave` does the same.
  - `internal/flow/run/beforesave.go`, `internal/flow/run/aftersave.go`: `beforeSaveError` and `afterSaveError` start with `if api, ok := customFailure(err); ok { return api }`.

**Behaviour:** D86-03…10.
- **Evaluating.** `customErrors` evaluates every message for the group with `evaluation.template`, which charges the step and byte budgets as text templates do. It returns on `r.limited` or `r.err`.
- **Building the error.** For each live member it builds one `*records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: <text>, Fields: []string{} or []string{<Field>}}` per message. The first carries the rest in `Additional`.
- **Ending the interview.** It sets `i.custom` and calls `i.fail` with the first message, so the interview is done and never follows `Next`.
- **Not logged.** `Origin.triggerFault` ignores a `*CustomError` (D86-08): its switch already returns for any error that isn't a `*FlowError` or a `*records.LimitError`.

- [ ] **Step 1: Failing tests** (database; `recordProbe` or `afterProbe`; `activateBefore` and `installAfter`; saves inside `f.tx.Retry(ctx, 1, …)` as `TestUnhandledFaultRollsBack` does):
  - `TestBeforeSaveCustomError` (Review Focus 1). The before-save flow `Gate` on Account has the entry `Name StartsWith "Blocked"` and the messages `Blocked {!$Record.Name}` (window) and `Describe it` (field `Description`).
    - Create `Blocked acme`: the error is `*records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Blocked Blocked acme", Fields: []string{}}`, with `Additional` `[{400, FIELD_CUSTOM_VALIDATION_EXCEPTION, "Describe it", ["Description"]}]`. No Account exists.
    - Create `Open`: it succeeds.
    - Update it to `Blocked later`: the same error with "Blocked Blocked later". The stored Name is still `Open`.
  - `TestCustomErrorMessageSeesAssignments` (Review Focus 6): a before-save flow assigns `$Record.Description` = `set by flow`, then raises `Saw {!$Record.Description}`. The message is "Saw set by flow".
  - `TestAfterSaveCustomError`: the after-save flow `Guard` on Account runs `createTask("Step", "Written", "Stop")`, then the Custom Error `Stop` with `Stopped {!$Record.Name}`. Creating `acme` fails with `{400, FIELD_CUSTOM_VALIDATION_EXCEPTION, "Stopped acme", []}`, with no `Additional` and no `Label Guard` prefix. No Account and no Task remain.
  - `TestAfterSaveCustomErrorRollsBack` (Review Focus 2): `First` (`<triggerOrder>1</triggerOrder>`) runs `createTask("Step", "First", "")`; `Second` (`<triggerOrder>2</triggerOrder>`) is a Custom Error named `Step` with `Second stops`. The create fails with "Second stops", and no Account and no Task remain.
  - `TestCustomErrorFromFaultPath` (Review Focus 5): an after-save Create Records of a Contact without `LastName` has a `faultConnector` to the Custom Error `Stop`, whose message is `{!$Flow.FaultMessage}`.
    - The message equals the fault-connector form in `TestRunAfterSaveFaultConnector`'s `want`, with the link: "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the `<a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>`.".
    - The code is `FIELD_CUSTOM_VALIDATION_EXCEPTION`, and no Contact and no Account remain.
  - `TestCustomErrorInRelatedSave` (D86-09):
    - Account has the before-save flow `Gate` with the entry `Description EqualTo "blocked"` and the message `Stop here`.
    - Contact has the after-save flow `Touch`: Update Records of the Account with `Id` = `$Record.AccountId`, setting `Description` = `blocked`.
    - Create Account `acct` with Description `open` (it succeeds), then a Contact on it. The Contact fails with `{400, "FIELD_CUSTOM_VALIDATION_EXCEPTION", fmt.Sprintf(afterPrefix, "Touch") + "This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: Stop here. You can look up ExceptionCode values in the SOAP API Developer Guide.", []}`.
    - The Account's Description is still `open` and no Contact exists.
  - `TestCustomErrorNoScheduledWork` (D86-05), a guard: `afterSave` already skips the paths when the run fails (`internal/flow/run/aftersave.go:69`), so this pins that and passes once the element runs. An after-save flow's start holds an `AsyncAfterCommit` path to `createTask("Later", "Later", "")` and connects to the Custom Error `Step`. After the failed create, `SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1` is 0.
  - `TestCustomErrorErrorShapes` (no database):
    - for `ce := &CustomError{API: &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "m", Fields: []string{}}}`, `beforeSaveError("L", ce)` and `afterSaveError("L", ce)` both return `ce.API`, the same pointer;
    - so does `fmt.Errorf("wrapped: %w", ce)`;
    - a `*FlowError` keeps today's results.
- [ ] **Step 2:** `go test -p 2 ./internal/flow/run -run 'CustomError' -count=1`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `go test -p 2 ./internal/flow/... -count=1` passes.
- [ ] **Step 5:** Checks. Commit `flow/run: a Custom Error fails the triggering record`. (Decisions for the Director 1 was decided on 2026-12-20; Task 3 builds that option.)

### Task 4: Every write path

**Files:**
- Create: `internal/platform/flow_custom_errors_test.go`
- Modify: only if a test exposes a fault, the file of Task 2 or 3 that caused it. A needed change in `internal/records` or `internal/platform` outside tests stops the task (Global Constraints).

**Fixtures in the test file:**
- `gateFilter` is `<filters><field>Name</field><operator>StartsWith</operator><value><stringValue>Blocked</stringValue></value></filters>`.
- `gateError` is a Custom Error named `Stop` with two messages:
  - a window message: `Deal {!$Record.Name} is blocked`;
  - a field message on `Amount`, written in the XML as `Amount needs &lt;review&gt; &amp; approval` (its text is `Amount needs <review> & approval`).
- `wantGate(name)` is the decoded REST body `[]any{map[string]any{"message": "Deal " + name + " is blocked", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []any{}}, map[string]any{"message": "Amount needs &lt;review&gt; &amp; approval", "errorCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "fields": []any{"Amount"}}}`.
- The before-save flow is installed with `installSaveFlow(t, f, "Opportunity", gateFilter, "Stop", gateError)`, and the after-save flow with `installAfterSaveFlow`.

- [ ] **Step 1: Failing tests:**
  - `TestCustomErrorRest` (Review Focus 1, 5):
    - `POST sobjects/Opportunity` with `f.oppBody("Blocked one")` gives 400 and `wantGate("Blocked one")`. The same through the app session (`ui` true) with `Blocked app` gives `wantGate("Blocked app")`.
    - `SELECT Id FROM Opportunity WHERE Name LIKE 'Blocked%'` is empty.
    - `P86 open` is created (201). A PATCH of its Name to `Blocked two` gives 400 and `wantGate("Blocked two")`, and its stored Name stays `P86 open`.
    - `SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1` is 0.
  - `TestCustomErrorCollections` (Review Focus 3):
    - `collectionRows` (`allOrNone` false) with `P86 a`, `Blocked b`, `P86 c`: rows 0 and 2 succeed. Row 1 is `{"success": false, "errors": [{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Deal Blocked b is blocked", "fields": []}, {"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Amount needs &lt;review&gt; &amp; approval", "fields": ["Amount"]}]}`.
    - Then `POST composite/sobjects` with `allOrNone` true and `P86 d`, `Blocked e`, `P86 f`: rows 0 and 2 are exactly `{"success": false, "errors": [{"statusCode": "ALL_OR_NONE_OPERATION_ROLLED_BACK", "message": "Record rolled back because not all records were valid and the request was using AllOrNone header", "fields": []}]}` (no `id`). Row 1 holds the two custom errors for `Blocked e`. No Opportunity named `P86 d` or `P86 f` exists.
  - `TestCustomErrorAfterSaveCollections` (Review Focus 3):
    - The after-save flow on Opportunity runs `relatedTask("Check")`, then a Decision `Check` whose rule `IsBlocked` (`$Record.Name` StartsWith `Blocked`) connects to `Stop`. `Stop` is a Custom Error with the window message `Deal {!$Record.Name} is blocked`.
    - `collectionRows` with `P86 a`, `Blocked b`, `P86 c`: row 1's errors are `[{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Deal Blocked b is blocked", "fields": []}]`.
    - `wantRelatedTasks` holds each of rows 0 and 2's own name, and `SELECT Id FROM Task` has 2 rows.
    - `SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1` is 0 (D86-08 for after-save).
  - `TestCustomErrorAfterSaveAllOrNone` (D86-07, G86-12): the same after-save flow; `POST composite/sobjects` with `allOrNone` true and `P86 a`, `Blocked b`, `P86 c`. Rows 0 and 2 are exactly `{"success": false, "errors": [{"statusCode": "ALL_OR_NONE_OPERATION_ROLLED_BACK", "message": "Record rolled back because not all records were valid and the request was using AllOrNone header", "fields": []}]}` (no `id`). Row 1 is `{"success": false, "errors": [{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "Deal Blocked b is blocked", "fields": []}]}`. No Opportunity named `P86 a`, `Blocked b` or `P86 c` and no Task exist. The test pins today's outcome; its comment cites G86-12.
  - `TestCustomErrorCollectionsUpdate` (D86-07): with the before-save gate, create `P86 x` and `P86 y` (201 each), then `collectionRows(t, f, "PATCH", …)` renaming them to `P86 x2` and `Blocked y`. Row 0 succeeds. Row 1 is `{"id": <P86 y's id>, "success": false, "errors": <the two custom errors for "Blocked y">}`, and its stored Name stays `P86 y`.
  - `TestCustomErrorComposite`: with the before-save gate, `POST composite` with `allOrNone` true and the subrequests `P86 first` and `Blocked second` gives 200. `compositeResponse[1]` has `httpStatusCode` 400 and body `wantGate("Blocked second")`. No Opportunity named `P86 first` exists.
  - `TestCustomErrorBulk` (Review Focus 3): with the before-save gate, an insert ingest of `Name,StageName,CloseDate` rows `P86 a`, `Blocked b`, `P86 c` (`Prospecting`, `2027-01-01`).
    - The job is `JobComplete` with `numberRecordsProcessed` 3 and `numberRecordsFailed` 1.
    - The `failedResults` body contains `FIELD_CUSTOM_VALIDATION_EXCEPTION:Deal Blocked b is blocked:--FIELD_CUSTOM_VALIDATION_EXCEPTION:Amount needs &lt;review&gt; &amp; approval:Amount --` (`RowError.Text`, D62-12).
    - The Opportunities `P86 a` and `P86 c` exist.
- [ ] **Step 2:** `go test -p 2 ./internal/platform -run 'CustomError' -count=1`. Tasks 2–3 built the behaviour, so these tests pin it on each path rather than drive it, as Plan 69's Task 8 did. Without those tasks each fails at activation (`installSaveFlow` and `installAfterSaveFlow` report the refusal). Expected: PASS; a failure is a gap on that path.
- [ ] **Step 3:** Fix what the tests expose (Tasks 2–3's files only).
- [ ] **Step 4:** `go test -p 2 ./internal/platform -run 'CustomError|BeforeSave|AfterSave|PartialSuccess|ValidationRule|MultipleRules' -count=1` passes.
- [ ] **Step 5:** Checks; commit `platform: Custom Error on every write path`.

### Task 5: Acceptance step

**Files:**
- Create:
  - `compat/fixtures/plan-86/acceptance/P86_Before_Error.flow-meta.xml`: a before-save flow on Opportunity, entry `Name` StartsWith `P86 Blocked`, Custom Error `Stop` with the window message `P86 blocked {!$Record.Name}` and the field message `P86 amount needs review` on `Amount`; `<status>Active</status>`; standard fields only; the layout of `compat/fixtures/plan-68/acceptance/P68_Fast_Field_Update.flow-meta.xml`.
  - `compat/fixtures/plan-86/acceptance/P86_After_Error.flow-meta.xml`: an after-save flow on Opportunity, entry `Name` StartsWith `P86 Stop`, that creates a Task (`Subject` `P86 after {!$Record.Name}`, `WhatId` `$Record.Id`) and then raises `P86 after-save stop`.
  - `compat/clients/node/src/candidate-custom-error-steps.ts`: `flowCustomError(c, { admin, passed })`, and the pure `checkCustomErrorRows(results, blocked, expected)`, which throws an `AssertionError` that names the row on any mismatch.
  - `compat/clients/node/test/candidate-custom-error-steps.test.ts`
- Modify:
  - `compat/clients/node/src/candidate-flow-steps.ts`: import the step, add `"flows/custom-error"` after `"flows/after-save"` in `flowSteps`, and call `flowCustomError(c, o)` after `flowAfterSave(c, o)`.
  - `compat/clients/node/test/candidate-flow-steps.test.ts` and `compat/clients/node/test/candidate-acceptance-contract.test.ts`: the step list.

**The step** (against the candidate only, names unique to the run as `flowAfterSave` makes them):
- **Deploy.** Deploy both fixtures with `deployAndWait` and `deployZip` under `Compat_P86_Before_<suffix>` and `Compat_P86_After_<suffix>`. Check `FlowDefinitionView.IsActive`.
- **Before-save.** Create `P86 Blocked <suffix>`, `P86 Open <suffix>` and `P86 Blocked2 <suffix>` with `allOrNone` false (JSforce sends an array through sObject Collections). `checkCustomErrorRows` expects:
  - row 1 to succeed;
  - rows 0 and 2 to fail with `[{statusCode: "FIELD_CUSTOM_VALIDATION_EXCEPTION", message: "P86 blocked <row name>", fields: []}, {statusCode: "FIELD_CUSTOM_VALIDATION_EXCEPTION", message: "P86 amount needs review", fields: ["Amount"]}]`.
- **After-save.** Create `P86 Stop <suffix>` as a one-row array with `allOrNone` false, so the result has the same shape as above. It fails with `[{statusCode: "FIELD_CUSTOM_VALIDATION_EXCEPTION", message: "P86 after-save stop", fields: []}]`, and `SELECT Id FROM Task WHERE Subject = 'P86 after P86 Stop <suffix>'` is empty.
- **Clean up.** `removeRunFlow` both flows and delete the `P86 ` records in `withReportCleanup`'s cleanup. Then `passed("custom-error", "flows")`.

- [ ] **Step 1: Failing tests:**
  - `test/candidate-custom-error-steps.test.ts`:
    - matching rows pass;
    - a missing `Amount` in `fields`, a success where a failure is expected, an extra error, and a wrong `statusCode` each throw, naming the row.
  - The two step-list tests expect `"flows/custom-error"` after `"flows/after-save"`.
- [ ] **Step 2:** `node --import tsx --test test/candidate-custom-error-steps.test.ts test/candidate-flow-steps.test.ts test/candidate-acceptance-contract.test.ts` in `compat/clients/node`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step 2 passes; `npm run typecheck` and `npm run format:check` pass. `wc -l test/candidate-acceptance-contract.test.ts` is at most 481.
- [ ] **Step 5:** Checks; commit `compat: Custom Error acceptance step`.

### Task 6: Documentation and final review

**Files:**
- `docs/compat/plan-86-flow-custom-errors.md`: Built (what runs, on which paths), deviations met while building, the Tests table (decision → test names, as Plan 71's record has it), and an operator note.
  - The operator note: a message shows what the author put in it, read in system context (Decision for the Director 1, as decided); the app shows the generic banner and marks a field only when the first message is a field message (D86-12).
- `docs/compatibility.md`:
  - The before-save bullet drops "Activation refuses Custom Error" and gains "A Custom Error element fails the record with its messages (`FIELD_CUSTOM_VALIDATION_EXCEPTION`)".
  - The after-save bullet drops "and Custom Error (…Plan 86…) are refused at activation" and gains "A Custom Error rolls back the save".
  - A Plan 86 sentence lists the gaps users are likely to hit: G86-06, G86-08, G86-09, G86-10, G86-12, G86-13, G86-14, and the record link.
- `docs/paths/README.md`: a Plan 86 status paragraph at the top of the status paragraphs, above Plan 72's (newest first: "in review", the record link).
- `openspec/changes/plan-86-flow-custom-errors/tasks.md`: ticked.

- [ ] **Step 1:** Update the docs. `docs/compatibility.md` says plainly that a Custom Error message can show any field the author named, even one the user can't read (D86-10, kept by the Director on 2026-12-20).
- [ ] **Step 2:** Whole-branch review by a strong model, split by area: checker and dry run; runtime and wrappers; platform tests, Node step and docs. Fold in the must-fix items.
- [ ] **Step 3:** Every check of the Global Constraints, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-86): record, compatibility page and paths`. Then push `plan-86-flow-custom-errors` to the fork.
  - Opening the pull request needs the Director's sign-off. The pull request says `Closes #158`. It asks for the `full-ci` label, because the change touches the before-save and after-save wrappers that every save with a flow uses.
  - CI runs the acceptance.
