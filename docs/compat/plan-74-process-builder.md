# Plan 74 — Process Builder

The [design](../superpowers/specs/2026-12-19-plan-74-process-builder-design.md)
says what the runtime does. This record holds what it is based on: the survey
of public process files, the observations made on the reference trial org on
2026-12-19, and the decisions, gaps and open questions that follow. The probes
are in [`compat/fixtures/plan-74/`](../../compat/fixtures/plan-74/): `scripts/`
builds and deploys synthetic processes and makes the calls, `results/` holds
the requests and responses.

## Sources

- **S1:** *Triggers and Order of Execution* (the
  [Plan 65 record](plan-65-order-of-execution.md)): processes run after workflow
  and escalation rules and before after-save flows.
- **F1:** 389 distinct public `Workflow` files, read for their shape only.
  Neither the files nor their names are in this repository.
- **O:** the reference trial org (API 67.0), as a System Administrator.

## Survey

| | Files |
|---|---|
| `Workflow` files | 389 |
| only record changes, launched flows and simple email | 279 |
| — of these, reading a field of a related record | 92 |
| — of these, reading an org-wide value (`$User`, `$Label`, …) | 12 |
| — of these, with neither | 182 |
| blocked only by an email alert | 40 |
| with scheduled actions | 103 |
| with the repeat option | 31 |

Of the 103 files with waits, all waits have a surveyed shape: no wait has a
default path, 58 belong to `onAllChanges` processes and all of those sit behind
a decision on the prior record, and no offset is fractional. The repeat
variable is named only in the root metadata; no element uses it.

## Observations

| # | Observation |
|---|---|
| O1 | A process updates its own record by adding 1. Without the repeat option it runs once per save; with it, 6 times (1 + 5). Each repeat sees the new values. |
| O2 | Process A updates the record so that it meets process B. B runs again only with the repeat option. The evaluation that didn't match wasn't counted: B still ran 6 times. |
| O3 | An after-save flow's own update of the record makes no process run again, with or without the repeat option. |
| O4 | Later actions of one run see the record as it was when the run started. |
| O5 | `onCreateOnly` doesn't run on update. |
| O6 | A failing action fails the save: 400 `CANNOT_EXECUTE_FLOW_TRIGGER`, `fields` `[]`, Plan 69's prefix with the process label, then the row message directly. After-save flows return the element's own code instead. A failure in a launched process names the outer process. |
| O7 | Blank number `LessThan` 5: true. Blank `NotEqualTo` x: true. Blank `Contains` or `StartsWith`: false. Text compares without case. All as the runtime does today. |
| O8 | On create `myVariable_old` is null. Reading one of its fields is an unhandled fault. |
| O9 | `ISNEW()`, `ISCHANGED(...)` and `PRIORVALUE(...)` work in formulas over the process's record. |
| O10 | An update filtered by a blank parent Id changes nothing and goes on. |
| S1 | A scheduled action uses the record as stored when it runs. |
| S2 | `onAllChanges`: an edit that leaves the criteria cancels the action. Leaving and meeting them again queues it again. |
| S3 | `onCreateOnly`: leaving the criteria cancels nothing. |
| S4 | Both triggers: changing the date moves the action, later or sooner. A date moved into the past runs at once, as does one already past when queued. |
| S5 | A blank date queues nothing that runs. Setting it later does, though the rule isn't entered again. |
| S6 | Clearing the date cancels the run. A date then set again hadn't run 5 minutes after it was due. |
| S7 | An action that already ran doesn't run again when the date moves. |
| S8 | Deactivating the process leaves waiting actions, and they run. |
| S9 | Deleting the record drops its waiting actions. |
| S10 | A process with waiting actions can't be deleted; once they are gone, it can. |
| R1 | A condition reads `Account.Description`; the process then updates that account. Later actions, through a value and through a formula, see the changed text. The related record is read again for each use, unlike the process's own record (O4). |
| R2 | With a blank lookup, a related field is null: `IsNull` is true, `NotEqualTo` x is true, `ISBLANK` is true, and writing it to a field clears the field. |
| R3 | `myVariable_old.Account.Description` follows the old `AccountId`. |
| N1 | The "null" choice is stored as a condition or field value without a value element. `EqualTo` null is true for a blank number, text or lookup and false for 0 or text; `NotEqualTo` is the opposite. A field set to it is cleared. |

## Decisions

D74-01 to D74-06 are in the design. Added while building:

- **D74-01a, related records:** processes may read fields through up to five
  single-target lookups (R1 to R3). Ordinary flows still can't (G67-08). The
  reads use system access and don't count toward the governor limits (*our
  call*).
- **D74-02a, formula fields of the record:** processes, after-save flows and
  scheduled runs read them as calculated when the run starts. `$Record__Prior`
  and the prior record have the value calculated over the old row. A formula
  that reads a parent uses the parent as it is now, so a change of only the
  parent isn't seen as a change of the field (*our call*).
- **D74-05a, replacing a version:** a version with waiting actions can't be
  replaced with other bytes, as it can't be deleted (S10). The actions would
  otherwise run steps that the save didn't queue. *Our call.*

## Gaps

- **G74-01:** on create, a field of the prior record reads as null. Salesforce
  fails the save (O8).
- **G74-02:** processes of one object run by API name. Salesforce promises no
  order.
- **G74-03:** nested saves count toward the save depth of 16. Several processes
  that keep setting each other off can fail with the depth error before each
  has run 6 times.
- **G74-04:** a date that is cleared and set again runs its action. Salesforce
  hadn't run it 5 minutes after it was due (S6).
- **G74-05:** a later save in the same transaction that skips the stage doesn't
  re-time waiting actions (as G73-06).
- **G74-06:** processes started by a platform event, Apex, Chatter posts,
  approvals, custom notifications, quick actions, Quip and email alerts keep a
  process inactive, with the reason. Email alerts wait for Plan 79, approvals
  for Plan 75.
- **G74-07:** scheduled actions inside an invocable process keep it inactive.
- **G74-08:** org-wide values (`$User`, `$Label`, `$Setup`, custom metadata)
  and lookups with several possible objects keep a process inactive. So does
  "is changed" on a field of a related record.

## Open questions

- **Q74-01:** does Salesforce eventually run an action whose date was cleared
  and set again (S6)?
