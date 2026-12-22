# Plan 84 — Delta load: observations, decisions and gaps

Status: 2026-12-22. Observation (Task 1), decisions and gaps of
[Plan 84](../superpowers/specs/2026-12-21-plan-84-delta-load-design.md)
(design). Issue [#146](https://github.com/occupysaas/salescompel/issues/146).
Builds on [Plan 83](plan-83-delta-extraction.md) (delta bundles) and
[Plan 45](plan-45-data-load.md) (the load).

## Summary

`salescompel import load` takes a delta bundle for the tenant that holds its
base: it updates, inserts and deletes (into the recycle bin) in load mode,
keeps records edited in SalesCompel unless `--on-conflict overwrite`, checks
the order of deltas, and reports what a delta could not list. `import
reconcile --base` checks base plus delta.

Four Salesforce behaviors were checked on the reference trial org
(2026-12-22, API v65.0, raw REST; raw notes in
[compat/fixtures/plan-84/observation-2026-12-22.md](../../compat/fixtures/plan-84/observation-2026-12-22.md)).
Rows are one of `observed`, `documented` or `assumed`. Policy:
[CLEAN_ROOM.md](../../CLEAN_ROOM.md). No Salesforce source was read. The
public Salesforce documentation pages for merge and undelete could not be
fetched (HTTP 403), so no row is `documented` from a page read for this plan.

## Observation

| # | Behavior | Status | Result |
| --- | --- | --- | --- |
| 1 | Deleting an Account with a Contact and an Opportunity | observed | `Account/deleted`, `Contact/deleted` and `Opportunity/deleted` each list their record, all with the same `deletedDate` (the delete's second). Cascaded children are listed. `queryAll` shows the children `IsDeleted: true` and their `SystemModstamp` moved to the delete time. The window needs `start` and `end` and is cut to the minute; `latestDateCovered` lagged the request by about 15 hours (`earliestDateAvailable` was 25 days back). A request made in the same second as the delete listed nothing. |
| 2 | Merging two Accounts | assumed | REST has no merge: `POST sobjects/Account/<id>/merge` is 404. Describe says `mergeable: true` (SOAP and Apex offer it); Apex is not enabled in the edition. Assumed: the merged-away Account appears in `Account/deleted`, and the reparented Contacts change (`SystemModstamp` moves), so a delta holds them as updates. See G84-05. |
| 3 | Undeleting a record | assumed | REST has no undelete: a composite subrequest to `.../undelete` is 404. Describe says `undeletable: true`. `queryAll` returns recycle-bin rows with `IsDeleted: true`. Assumed: an undelete moves `SystemModstamp`, so the next delta holds the record as a change (D84-07). See G84-06. |
| 4 | Changing an Opportunity's `StageName` | observed | A new `OpportunityHistory` row is created and returned by `WHERE SystemModstamp > <t>`. The older history row's `SystemModstamp` also moved to the same time (its `CreatedDate` did not), so it is returned too: a delta holds both rows, and the load updates the older one (it is mapped) and inserts the new one. |

Spec check: probe 1 confirms the spec's statement that Salesforce lists
cascaded children in their own `deleted/` files. No observation contradicts
the spec.

## Decisions

| ID | Topic | Decision | Basis |
| --- | --- | --- | --- |
| D84-01 | Conflicts | A record changed in SalesCompel since the load wrote it is kept and reported (`delta-conflict-kept`, exit 4); `--on-conflict overwrite` applies the delta and reports `delta-conflict-overwritten`. | design |
| D84-02 | Deletions | Deleted rows go to the recycle bin, in load mode. No hard delete is offered. Children listed in their own `deleted/` files after a cascade are `delete-already-deleted`. | design; observed (probe 1: children are listed) |
| D84-03 | Order | A delta is refused unless its base hash equals the manifest hash of the tenant's last completed run for that source org (exit 3). `--base-run <id>` asserts the order for a time-based delta or an old run. A delta already loaded is refused with exit 0. | design |
| D84-04 | Conflict detection | `sc_load.id_map.written_at`, backfilled from `runs.finished_at`. Any `SystemModstamp` later than it is a SalesCompel edit. Every load write moves it. | design |
| D84-05 | Empty cells | An empty cell on update sets the field to null; a delta row is the whole record. | design |
| D84-06 | Audit fields | Load mode accepts `LastModifiedDate` and `LastModifiedById` from the source on update; `CreatedDate` and `CreatedById` are unchanged. | design |
| D84-07 | Recycle bin rows | A mapped row whose target is in the recycle bin is undeleted, then updated (`restored`). Salesforce's own undelete shows up as a change (probe 3, assumed). | design; assumed |
| D84-08 | Full-copied objects | Mapped records missing from a `delta.fullObjects` copy are listed as `delta-maybe-deleted`, never deleted. | design |
| D84-09 | Users | New users are created or mapped as in Plan 45. Changes to mapped users are reported, not applied. | design |
| D84-10 | Old-ID lookup (G45-05) | `GET sobjects/<Object>/<old id>` for a remapped ID answers 404 `NOT_FOUND` with the new ID in the message, never a redirect. | design |
| D84-11 | Reconcile | A delta alone is compared row by row, with listed deletions checked and no reverse check. With `--base` (repeatable, oldest first) the combined view is compared in full. | design |

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G84-01 | No field-level merge of a record changed on both sides. | a merge design, if teams need it |
| G84-02 | `delta-maybe-deleted` records of full-copied objects are not deleted automatically. | operator review; a flag if asked |
| G84-03 | Changes to existing users in a delta are reported, not applied. | a user-update design |
| G84-04 | Any SalesCompel write counts as a conflict, including a recomputed roll-up. | comparing columns instead of the stamp |
| G84-05 | Merge was not observed (probe 2): REST has none and Apex is off. What `Account/deleted` and the reparented Contacts' `SystemModstamp` show is assumed. A merge missed as a change would leave a Contact under the old Account in the tenant. | a merge through SOAP on an authorized org, or the public merge page |
| G84-06 | Undelete was not observed (probe 3): REST has none. Whether `SystemModstamp` moves is assumed. If it does not, a restored record stays deleted in the tenant. | an undelete through SOAP or the UI on an authorized org |
| G84-07 | `latestDateCovered` of the `deleted` resource lagged the request by about 15 hours on this org, so a delta's `coveredUntil` can be much earlier than its run start (D83-05). Deltas then overlap more; they stay correct. | none needed; seen once |
| G84-08 | A stage change moves the `SystemModstamp` of the older history rows too (probe 4), so a delta holds more `OpportunityHistory` rows than the new ones. They are updates of mapped rows with equal values and count as `unchanged`; observed on one Opportunity. | more observations |

## Evidence

Filled in by later tasks.
