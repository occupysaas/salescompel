# Plan 65 — Order of execution

A detail write can now fail on a validation rule of its master (G63-08).
The [design](../superpowers/specs/2026-12-15-plan-65-order-of-execution-design.md)
records the reading of public documentation used for this build. The seven
observations ran on the reference trial org on 2026-12-16; the files deployed
for them are in [`compat/fixtures/plan-65/`](../../compat/fixtures/plan-65/) and
every request and response is in its
[observation log](../../compat/fixtures/plan-65/observation-log.md). S1, S2
and S4 were re-read on 2026-12-16 (below).

## Sources and order

S1 is the Apex Developer Guide, [*Triggers and Order of
Execution*](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm).
S2 is [*Execution Governors and
Limits*](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_gov_limits.htm)
in the same guide. S3 is Salesforce Flow Help, *Record-Triggered Flows*
(re-entry); no help page was found that states the re-run rule, so
observation 5 stands for it. S4 is the Apex Developer Guide's [*Bulk DML
Exception
Handling*](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_dml_bulk_exceptions.htm).

Re-read on 2026-12-16, S1 lists the steps of the table below in this order.
It adds one rule the table did not have: during a recursive save, steps 9
(assignment rules) through 17 (the grandparent roll-up) are skipped (G65-11).
S2 gives the limits of D65-03 and D65-04, and says Bulk API transactions take
the higher of the synchronous and asynchronous limits, so 200 queries
(D65-05). S4 gives up to three attempts with limits reset before the second
and third; when the third attempt still fails, the whole operation fails
(G65-12).

| Step | Save behavior | Evidence |
|---|---|---|
| 1 | Initialize a new record or load the original and apply inputs. API writes initially check foreign keys and restricted picklists. | documented (S1) |
| 2 | Run before-save record-triggered flows. | documented (S1) |
| 3 | Run before triggers. | documented (S1) |
| 4 | Repeat system validation and evaluate custom validation rules. | documented (S1) |
| 5 | Check duplicate rules. | documented (S1) |
| 6 | Store the record within the transaction. | documented (S1) |
| 7 | Run after triggers. | documented (S1) |
| 8 | Evaluate assignment rules. | documented (S1) |
| 9 | Evaluate auto-response rules. | documented (S1) |
| 10 | Evaluate workflow rules. A field update repeats update triggers once and skips custom rules, duplicate rules and flows on that pass. | documented (S1) |
| 11 | Evaluate escalation rules. | documented (S1) |
| 12 | Run processes and flows they launch. | documented (S1) |
| 13 | Run after-save record-triggered flows. | documented (S1) |
| 14 | Evaluate entitlement rules. | documented (S1) |
| 15 | Calculate roll-ups and run the parent's save procedure, continuing to the grandparent where applicable. | documented (S1) |
| 16 | Evaluate criteria-based sharing. | documented (S1) |
| 17 | Commit. | documented (S1) |
| 18 | Dispatch post-commit work, including email and asynchronous paths. | documented (S1) |
| Delete | Before-delete flows and triggers, delete, after-delete triggers and flow slot, parent roll-ups. | assumed (candidate slot order) |
| Undelete | Restore, after-undelete triggers and flow slot, parent roll-ups. | assumed (candidate slot order) |

## Reference observations

Run on the reference trial org (API 66.0) on 2026-12-16. The edition allows no
custom objects, so Account is the master and Opportunity the detail: Account
has a roll-up `P65Total__c` (SUM of `Opportunity.Amount`) and the rule
`P65_MasterCap`, `AND(BEGINS(Name, 'P65'), P65Total__c > 100)`. Flows deploy
as drafts in this org and were activated through the Tooling API.

| # | Experiment | Result | Status |
|---|---|---|---|
| 1 | A before-save flow sets `P65Note__c` to `flow-set`; a rule on the same object fails on `flow-set`. | Create returns 400 `FIELD_CUSTOM_VALIDATION_EXCEPTION`, "P65 rule saw the flow value": the rule sees the flow's value. | observed; confirms steps 2 and 4 |
| 2 | A before-save flow sets `StageName` to Closed Won on a create sent with Prospecting. | Stored with Closed Won and `Probability` 100: the derived field follows the flow's value. | observed; confirms D65-01 |
| 3a | One detail insert takes the master over its rule. | 400 `FIELD_CUSTOM_VALIDATION_EXCEPTION`, the master rule's message, `fields: []`. The error does not name the master. | observed |
| 3b | Master already at 150 (built with the rule inactive). Detail rename only; detail amount 70 → 60; 70 → 80; the master's own update. | Rename 204. Both amount changes 400 with the master's error. Master update 400. | observed: the master rule runs only when the roll-up changes (D65-02) |
| 3c | Collections, `allOrNone: false`, three new details of 40 under one empty master. | All three fail with the master's error; nothing stored; total 0. | observed (D65-11) |
| 3e | Collections, `allOrNone: true`, one master at 90: X 60 → 100, Y 30 → 0 (in between 130, final 100). | Both succeed; total 100. | observed: the master is checked once per Collections request (D65-11) |
| 3f | The master rule shows its error on `Description`. | The detail's error has `"fields": ["Description"]`: the master's field, unqualified. | observed; matches the build |
| 3g | Composite with two detail updates under one master at 100, distinct records unless noted. | `allOrNone: false`, [Y → 105, X → 100]: `y` 400 master error, `x` 204. `allOrNone: true, collateSubrequests: false`, [X → 105, Y → 100]: `x` master error, `y` `PROCESSING_HALTED`. `allOrNone: true` with default collation, [X → 130, Y → 100]: both 204; with a GET between them the GET ran after both writes and read the final total. Same record twice, [Y → 105, Y → 100]: `y` master error, `y2` `PROCESSING_HALTED`. `collateSubrequests: true` with `allOrNone: false`: 400 `INVALID_API_INPUT`, "collateSubRequests must be true only with allOrNone true". | observed: without collation the master is checked after each subrequest; changes D65-09 |
| 4 | An after-save flow runs Get Records in a loop, `P65Loops__c` times. | 100 succeeds. 101 on REST: 400 `LIMIT_EXCEEDED`, `fields: []`, message "We can't save this record because the “P65 Obs4 Query Loop” process failed. … CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b> …". Collections `allOrNone: false` [101, 0] and [0, 101, 0]: only the 101 row fails, with `LIMIT_EXCEEDED`; the others are stored. `allOrNone: true` [101, 0]: `LIMIT_EXCEEDED` and `ALL_OR_NONE_OPERATION_ROLLED_BACK`. Three rows of 60 in one Collections request all succeed: the flow's query runs once for all three rows (60 queries, not 180). | observed; see G65-02, G65-06, G65-07 |
| 5 | An after-save flow on create and update adds 1 to `P65Count__c` on its own record. | `P65Count__c` is 1: the flow did not run again for its own update. | observed; see G65-10 |
| 6 | Bulk API 2.0, 400 rows, each with the 60-query flow. Then 400 rows under one master with amount 60 on rows 1 and 201, 0 elsewhere. | First job: 400 processed, 0 failed. Second job: rows 1–200 succeed, rows 201–400 all fail with the master's error (amount-0 rows too); the master ends at 60. | observed: Bulk commits each 200 rows separately (D65-05). A five-row job whose rows each issue 150 queries succeeds; the same create over REST fails with `LIMIT_EXCEEDED` (200-query Bulk limit, S2). |
| 7 | Collections `allOrNone: false`: A (master 1, 40), B (master 1, 70), C (master 2, 10). Then A (40) and B (120) under one master. | A and B fail with the master's error, C succeeds; master 1 at 0, master 2 at 10. In the second request both fail, though A alone would pass. | observed: every row that changed a failing master fails (D65-11) |

## Built decisions

| ID | Behavior |
|---|---|
| D65-01 | The object's before hook follows before-save flows and triggers, allowing derived fields to use their output. Observation 2 can change this placement. |
| D65-02 | At chunk end a master with a net roll-up change runs before-save, rule, duplicate, after-save, roll-up and sharing stages. Validation compares the first-entry row with the current row for PRIORVALUE and ISCHANGED. Master access, object hooks, stamps, locks and preconditions are skipped during this save. The master save writes only what before-save flows set (#156, [D68-08a](plan-68-before-save-flows.md#decisions)); to a before-trigger slot its row is read-only, and `Set` fails with a clear error instead of being dropped. A master save consumes one level of depth and zero governor counts. A master whose roll-up changes again after its save in the same chunk saves again; that second save compares PRIORVALUE and ISCHANGED with its previous save, not the first-entry row. A master still changing after 16 drain passes fails the unit with UNKNOWN_EXCEPTION (500). |
| D65-03 | Automation gets 100 SOQL queries, 150 DML statements and 10,000 DML rows per unit (S2). Internal SQL, system hooks and caller writes consume none. CPU time is unmetered. |
| D65-04 | The context also enforces 50,000 rows returned by automation queries (S2). |
| D65-05 | Bulk resets counters every 200 rows (observation 6) and allows 200 automation queries per chunk (S2; a Bulk API 2.0 row issuing 150 queries succeeds where REST fails). Data load uses its existing transaction boundaries: files 20, records configured by the loader (default 200), derived values 200. |
| D65-06 | Stages run once per row in a shared chunk context. Each operation has a named sequence and later automation registers by stage and object or wildcard. |
| D65-07 | Automation DML re-enters the sequence. Depth 17 fails with “maximum trigger depth exceeded”. After-save entries are counted per record for Plan 69. Workflow field-update re-entry keeps system validation, write, hooks and update triggers. |
| D65-08 | Loads defer roll-ups and skip master saves for either validation-rules setting. |
| D65-09 | REST, Collections, Tree and Composite use one unit per request, Graph one per graph, Batch one per subrequest. A Collections request is one chunk; a Composite subrequest is one chunk, so its masters are checked when it ends (observation 3g). Bulk and load end each chunk separately. A governor error rolls back the whole unit even with partial success (G65-07). HTTP mapping is 400 LIMIT_EXCEEDED with fields [] (observation 4). |
| D65-10 | Automation explicitly selects user or system access for Query, Save and Delete. User mode applies caller access and sharing checks. System mode bypasses those checks. Both modes enforce validation rules. |
| D65-11 | Drain changed masters in lock order before chunk completion. A master save that queues another master, or changes a saved master's roll-up again, causes another pass; a master queued during a master save takes that save's rows. The passes are bounded by the save depth (16); a queue still pending after that fails the unit as undrained. All rows that changed a failing master get FIELD_CUSTOM_VALIDATION_EXCEPTION with the rule message and fields. Partial success rolls back the attempt and replays survivors. Atomic units roll back together. |
| D65-12 | Named masks preserve the existing stages of lead conversion, quote sync/mirror, files, setup and other internal writes. Internal create/update/delete keeps its non-slot stages. Internal writes add no depth except the master save in D65-02. |

### Implementation details and deviations

Tenant and record-service transaction entry creates a unit if absent. Commit
rejects an undrained master queue. On create/update, the validate stage takes
master locks and prepares stamps, identifiers, columns and the precondition
before rule enforcement can lock the detail. On delete, access acquires master
locks immediately after the delete check, before delete hooks. The later
roll-up calculation follows the detail's after-save stages.

Partial success retries a chunk at most three times. When the retries end
(third attempt, or an attempt that fails no new row) with masters still
failing, every remaining row fails: rows a failing master names get that
master's error, and the others get the first failure of the last attempt.
Nothing in the chunk commits. Collections, recycle-bin undelete and Bulk all
do this instead of returning a server error or failing the job. A Composite
subrequest that fails its master's rule fails alone when `allOrNone` is false;
when it is true, it gets the master's error and every other subrequest
`PROCESSING_HALTED`.

Mapping governor failures to 400 LIMIT_EXCEEDED with `"fields": []` also
changes the existing LIMIT_EXCEEDED bodies (Composite Tree size limits and the
recycle-bin ID count): they now carry `"fields": []` as well.

System writes (setup, hook-made and other internal writes through the system
masks) calculate roll-ups as they did before Plan 65, and queue the master save
like any other write.

Bulk partial-success replay runs inside lock-conflict retry. The two-master
acceptance case stores 50 under A and rejects 150 under B. A same-master
failure can reject every contributing row. Graph independence and Bulk counter
resets are tested through automation queries (100, 100 and 1 across three
Bulk chunks). Load ends each chunk with its existing transaction.

## Gaps and open questions

| ID | Scope |
|---|---|
| G65-01 | CPU time has no enforced limit. |
| G65-02 | Slots run per row. Batched trigger invocations remain future work. The reference runs a flow's Get Records once for all rows of a chunk (observation 4); the build will count each row's query. |
| G65-03 | Closed by observation 6: Bulk commits each 200 rows separately. |
| G65-04 | Cascade-deleted children run no automation slot. Reference behavior for flows remains assumed. |
| G65-05 | System-write automation remains open for Plans 68–69. |
| G65-06 | The code, status and `fields` of a governor failure match the reference (observation 4). The reference wraps the message as a failed flow ("We can't save this record because the “…” process failed …"); the build's message names the limit with the reference's own words, "Too many SOQL queries: 101", which the org's flow-error email gives for the failing element. Plans 68–69 settle the wrapping once flows run. |
| G65-07 | Applying Apex's depth limit to flows is assumed. A governor failure rolls back the whole partial-success unit here; in the reference a flow's limit failure fails only the row whose flow hit it, and the other rows are stored (observation 4). This edition has no Apex, so a trigger's limit failure is not observed. Plans 68–69 decide per automation kind. |
| G65-08 | Closed by observations 3 and 7. Summarizing another roll-up remains G63-04. |
| G65-09 | Composite collation is not implemented (Plan 31): subrequests run in array order and each is its own chunk. With `allOrNone: true` the reference collates by default, saving writes to distinct records of one object together and checking their master once (observation 3g), so an in-between total that passes there fails here, and a read between writes can see a different state. |
| G65-10 | An after-save flow that updates its own record does not run again for that update (observation 5). Applied by Plan 69 on the second and later saves of the same record Id in a transaction (D69-03a). |
| G65-11 | S1 skips steps 9 (assignment rules) through 17 (the grandparent roll-up) during a recursive save. Plan 69 applies the skip with two differences: a second save also skips before-save flows, and roll-ups still run ([D69-03a and G69-05](plan-69-after-save-flows.md)). |
| G65-12 | When the third partial-success attempt still fails, S4 fails the whole operation with "Too many batch retries in the presence of Apex triggers and partial failures". The build fails the remaining rows with their master's error and keeps the others' results. The code of the reference error is not documented. |
| Q65-01 | Which flows should run on records created or updated by lead conversion, quote sync/mirror, files, setup and hook-made writes? Plans 68–69 should resolve each mask. |
| Q65-02 | Answered by observation 4: REST and Collections return `LIMIT_EXCEEDED` as the error code, with the flow failure in the message. |
| Q65-03 | Answered by observations 3c and 7: every row that changed a failing master fails, even one that would pass alone; rows of other masters are stored with their totals. |
