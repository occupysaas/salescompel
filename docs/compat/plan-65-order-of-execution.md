# Plan 65 — Order of execution

A detail write can now fail on a validation rule of its master (G63-08).
The [design](../superpowers/specs/2026-12-15-plan-65-order-of-execution-design.md)
records the reading of public documentation used for this build. Reference-org
observation and independent source review are pending the maintainer's login.

## Sources and order

S1 is the Apex Developer Guide, *Triggers and Order of Execution*. S2 is
*Execution Governors and Limits* in the same guide. S3 is Salesforce Flow
Help, *Record-Triggered Flows* (re-entry). The Apex Developer Guide's
*Bulk DML Exception Handling* describes partial success. The Evidence column
below is documented per the design's reading of S1 (not re-verified; Task 1
pending): no one has yet re-read the sources against this table. The
observations below are separate.

| Step | Save behavior | Evidence |
|---|---|---|
| 1 | Initialize a new record or load the original and apply inputs. API writes initially check foreign keys and restricted picklists. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 2 | Run before-save record-triggered flows. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 3 | Run before triggers. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 4 | Repeat system validation and evaluate custom validation rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 5 | Check duplicate rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 6 | Store the record within the transaction. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 7 | Run after triggers. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 8 | Evaluate assignment rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 9 | Evaluate auto-response rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 10 | Evaluate workflow rules. A field update repeats update triggers once and skips custom rules, duplicate rules and flows on that pass. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 11 | Evaluate escalation rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 12 | Run processes and flows they launch. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 13 | Run after-save record-triggered flows. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 14 | Evaluate entitlement rules. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 15 | Calculate roll-ups and run the parent's save procedure, continuing to the grandparent where applicable. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 16 | Evaluate criteria-based sharing. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 17 | Commit. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| 18 | Dispatch post-commit work, including email and asynchronous paths. | documented per the design's reading of S1 (not re-verified; Task 1 pending) |
| Delete | Before-delete flows and triggers, delete, after-delete triggers and flow slot, parent roll-ups. | assumed (candidate slot order) |
| Undelete | Restore, after-undelete triggers and flow slot, parent roll-ups. | assumed (candidate slot order) |

## Reference observations

| # | Experiment and evidence sought | Status |
|---|---|---|
| 1 | Set a value in a before-save flow and test whether custom validation reads it. | pending (Task 1) |
| 2 | Set Opportunity.StageName in that flow and read Probability. | pending (Task 1) |
| 3 | Break a master rule with a detail write. Capture the error and named record, unchanged roll-up behavior, same-master Collections attribution and an intermediate excess with a valid final total. | pending (Task 1) |
| 4 | Issue 101 Get Records queries. Capture REST and Collections codes, messages and wrapping. | pending (Task 1) |
| 5 | Have a flow update its own record and count re-runs. | pending (Task 1) |
| 6 | Ingest 400 Bulk API 2.0 rows with a querying flow and check the 200-row reset. | pending (Task 1) |
| 7 | Submit three Collections rows with partial success and one master-rule failure. Record every row result and the surviving total after retry. | pending (Task 1) |

## Built decisions

| ID | Behavior |
|---|---|
| D65-01 | The object's before hook follows before-save flows and triggers, allowing derived fields to use their output. Observation 2 can change this placement. |
| D65-02 | At chunk end a master with a net roll-up change runs before-save, rule, duplicate, after-save, roll-up and sharing stages. Validation compares the first-entry row with the current row for PRIORVALUE and ISCHANGED. Master access, object hooks, stamps, locks and preconditions are skipped during this save. The master save writes nothing, so its row is read-only: a before-save slot's `Set` fails with a clear error instead of being dropped. A master save consumes one level of depth and zero governor counts. A master whose roll-up changes again after its save in the same chunk saves again; that second save compares PRIORVALUE and ISCHANGED with its previous save, not the first-entry row. A master still changing after 16 drain passes fails the unit with UNKNOWN_EXCEPTION (500). |
| D65-03 | Automation gets 100 SOQL queries, 150 DML statements and 10,000 DML rows per unit (S2). Internal SQL, system hooks and caller writes consume none. CPU time is unmetered. |
| D65-04 | The context also enforces 50,000 rows returned by automation queries (S2). |
| D65-05 | Bulk resets counters every 200 rows. Data load uses its existing transaction boundaries: files 20, records configured by the loader (default 200), derived values 200. |
| D65-06 | Stages run once per row in a shared chunk context. Each operation has a named sequence and later automation registers by stage and object or wildcard. |
| D65-07 | Automation DML re-enters the sequence. Depth 17 fails with “maximum trigger depth exceeded”. After-save entries are counted per record for Plan 69. Workflow field-update re-entry keeps system validation, write, hooks and update triggers. |
| D65-08 | Loads defer roll-ups and skip master saves for either validation-rules setting. |
| D65-09 | REST, Collections, Tree and Composite use one unit per request, Graph one per graph, Batch one per subrequest. Bulk and load end each chunk separately. A governor error rolls back the whole unit even with partial success. HTTP mapping is 400 LIMIT_EXCEEDED with fields []. |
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
Nothing in the chunk commits. Collections, Composite with allOrNone false,
recycle-bin undelete and Bulk all do this instead of returning a server error
or failing the job.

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
| G65-02 | Slots run per row. Batched trigger invocations remain future work. |
| G65-03 | The 200-row Bulk governor reset awaits observation 6. |
| G65-04 | Cascade-deleted children run no automation slot. Reference behavior for flows remains assumed. |
| G65-05 | System-write automation remains open for Plans 68–69. |
| G65-06 | Reference wire code, fields and wrapping for governor failures await observation 4. |
| G65-07 | Applying Apex's depth limit to flows and rolling back a partial-success unit on governor failure are assumptions. |
| G65-08 | Once-per-chunk master validation, unchanged-roll-up suppression and row attribution await observations 3 and 7. Summarizing another roll-up remains G63-04. |
| Q65-01 | Which flows should run on records created or updated by lead conversion, quote sync/mirror, files, setup and hook-made writes? Plans 68–69 should resolve each mask. |
| Q65-02 | Does the reference surface LIMIT_EXCEEDED directly or wrap it as a flow error on REST and Collections? |
| Q65-03 | Which contributing rows receive a failing master's error during partial success, and which totals survive retry? |
