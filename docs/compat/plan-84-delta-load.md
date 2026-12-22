# Plan 84 — Delta load: observations, decisions and gaps

Status: 2026-12-22. Observations, decisions and gaps for
[Plan 84](../superpowers/specs/2026-12-21-plan-84-delta-load-design.md)
in review. Issue [#146](https://github.com/occupysaas/salescompel/issues/146).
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
| D84-01 | Conflicts | Equal rows are `unchanged`. Otherwise the load keeps local edits (`delta-conflict-kept`, exit 4) unless given `--on-conflict overwrite` (`delta-conflict-overwritten`). A retry of the latest delta applies only kept rows. | design |
| D84-02 | Deletions | After references and before files, the load moves records to the recycle bin in reverse plan order. It rechecks children after a parent cascade and marks those already in the bin `delete-already-deleted`. It keeps the parent if deleting it would delete a kept child. | design; observed (probe 1: children are listed) |
| D84-03 | Order | A delta is refused unless its base hash equals the manifest hash of the tenant's last completed run for that source org (exit 3). `--base-run <id>` asserts the order for a time-based delta or an old run. It cannot override a known mismatch. A repeat exits 0 without changes except for D84-01 retries. | design |
| D84-04 | Conflict detection | `sc_load.id_map.written_at`, backfilled from `runs.finished_at`. Load writes stamp the mapping in the same transaction. A later `SystemModstamp` counts as an edit. A null stamp disables the check. **2026-12-22.** The backfill sets each tenant in turn, since the migration login is under the forced tenant policy. Rows of an abandoned run take the finish time of the first completed run of its source org after it, the run that took its work over; rows of a run no later load completed keep null. | design; final review |
| D84-05 | Empty cells | An empty cell on update sets the field to null; a delta row is the whole record. | design |
| D84-06 | Audit fields | Load mode accepts `LastModifiedDate` and `LastModifiedById` from the source on update; `CreatedDate` and `CreatedById` are unchanged. | design |
| D84-07 | Recycle bin rows | A mapped row whose target is in the recycle bin is undeleted, then updated (`restored`). Salesforce's own undelete shows up as a change (probe 3, assumed). | design; assumed |
| D84-08 | Full-copied objects | Only live mapped records missing from a `delta.fullObjects` copy count as `delta-maybe-deleted`. These and `delta-deletions-incomplete` are warnings (exit 4). Neither causes a delete. | design |
| D84-09 | Users | New users are created or mapped as in Plan 45. Mapped users stay unchanged. Differences produce `delta-user-not-updated`. | design |
| D84-10 | Old-ID lookup (G45-05) | On a missing record, `GET sobjects/<Object>/<old id>` adds the new ID to the 404 `NOT_FOUND` message only if the latest remap points to the requested object. No redirect. | design |
| D84-11 | Reconcile | A delta alone is compared row by row, with listed deletions checked and no reverse check. With `--base` (repeatable, oldest first), reconcile checks manifest links and compares the combined view. It follows `baseRun` for an older run without a hash. The reverse check excludes records mapped only to other source orgs. | design |
| D84-12 | Deletion to another object | A deletion row whose source ID maps to another object, or to an object without a table or recycle bin, fails that row with `delta-delete-invalid-target` (exit 4); the rest of the delta loads. Reconcile reports the row with the same code, explained when the load recorded it, instead of refusing the run. The plan's code list did not name this case. | design; final review |

### Run and report details

- The run records `manifestSha256` when it opens. Only completed runs
  count for order. For equal finish times the highest run ID wins.
- Inserts keep the outcome `loaded` and count as inserted. The references
  pass also finds updated and restored rows in `sc_load.row_outcomes`.
  A failed reference replaces the row outcome but leaves the first pass
  count intact.
- Data rows start at 1. Deletion row N uses `-N` in `row_outcomes`. Missing
  IDs from full copies follow in source ID order at successively lower
  numbers. They are stored as skips and counted as warnings.
- Conflicts keep `target_id` and `edited_at` in `row_outcomes` so a later
  edit cannot change a rebuilt report. The CSV lists IDs, edit time and field names. It omits field values.
- For D84-10, `salescompel_records` can read only `tenant_id`, `source_id`,
  `target_id` and `loaded_at` on `sc_load.id_map`. Tenant row security applies.
  The grant comes from the plan's migration (0045 on this branch; its number
  is taken at merge), and the runtime refuses to start when the records role
  holds more in `sc_load`. The same migration indexes `id_map` on
  `(tenant_id, source_id)`, because the lookup has no source org.
- `import load` warns, without failing, when `--on-conflict` or `--base-run`
  is given with a full bundle. The summary line counts every delta outcome,
  `delete-not-loaded` and `delete-already-deleted` included.

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G84-01 | No field-level merge of a record changed on both sides. | a merge design, if teams need it |
| G84-02 | `delta-maybe-deleted` records of full-copied objects are not deleted automatically. | operator review; a flag if asked |
| G84-03 | Changes to existing users in a delta are reported, not applied. | a user-update design |
| G84-04 | For a differing row, even a local roll-up recompute can count as a conflict. | comparing columns instead of the stamp |
| G84-05 | Merge was not observed (probe 2): REST has none and Apex is off. What `Account/deleted` and the reparented Contacts' `SystemModstamp` show is assumed. A merge missed as a change would leave a Contact under the old Account in the tenant. | a merge through SOAP on an authorized org, or the public merge page |
| G84-06 | Undelete was not observed (probe 3): REST has none. Whether `SystemModstamp` moves is assumed. If it does not, a restored record stays deleted in the tenant. | an undelete through SOAP or the UI on an authorized org |
| G84-07 | `latestDateCovered` of the `deleted` resource lagged the request by about 15 hours on this org, so a delta's `coveredUntil` can be much earlier than its run start (D83-05). Deltas then overlap more; they stay correct. | none needed; seen once |
| G84-08 | A stage change moves the `SystemModstamp` of the older history rows too (probe 4), so a delta holds more `OpportunityHistory` rows than the new ones. They are updates of mapped rows with equal values and count as `unchanged`; observed on one Opportunity. | more observations |
| G84-09 | Chain reconcile keeps an index per object, estimated at 100–150 MB per million changed IDs. | spill large indexes to disk |
| G84-10 | New bytes for an already mapped ContentVersion are ignored without warning. | send a new version ID or warn on a changed hash |
| G84-11 | A mapped Attachment with a missing body file fails with `file-missing` even if its hash is unchanged. | supply the file or reuse the stored body after checking the hash |
| G84-12 | Recomputing a Campaign, Quote or Opportunity can advance `written_at` even if the parent stayed unchanged. This can hide a local edit. **2026-12-22.** Closed in the final review: the load moves `written_at` only for rows it wrote that were clean before the write. | stamp only parents actually written |
| G84-13 | If the catalog lookup fails for a full copy, the load silently skips the missing-record check. | report the lookup failure |
| G84-14 | A mismatch between a mapped Contact and the person account's generated Contact can give `person-account-missing` even when the account exists. | a distinct error for the mismatch |
| G84-15 | The references pass writes deferred fields on touched rows even when all are null. | skip writes when the values already match |
| G84-16 | A delta row bound by natural key or alias to a tenant-native record (a standard Pricebook2, a ContentDocumentLink) is applied as an update, so it can change the tenant's own record. A full load leaves it `already-loaded`. | treat alias and natural-key targets as `unchanged` or warn |
| G84-17 | After a full rerun of the base bundle, the next delta in the chain is refused as out of order: the rerun carries the base's hash, and `--base-run` cannot override a recorded mismatch. | let `--base-run` name an older run when every later run reloaded a bundle already in the chain |
| G84-18 | A failed delta row can't be retried. A repeat of the delta exits 0 with "already loaded" even when its run exited 4 with failures; only kept conflicts are retried. | an overwrite-style retry of failed rows |
| G84-19 | A conflict-overwritten row that then fails in the second pass counts in `conflictsOverwritten` but no longer appears in the conflict list. | count from the stored outcomes |
| G84-20 | The old-ID hint in a 404 names the new ID even when sharing hides that record from the caller. It discloses only an ID within the same tenant and grants no access. | add the hint only when the caller can read the target |
| G84-21 | A parent deletion can take an unmapped child created in SalesCompel during a load for the same tenant and source org without a conflict. The loader treats children created during that run as generated by the load. An unfinished run counts through the time of the check. | record which children the load actually generates |
| G84-22 | `syncActivityAccounts`, undelete invariants (primary contact role and hierarchy repairs) and line mirrors on restore can restamp a mapped row without advancing `written_at`. A later delta can report `delta-conflict-kept` and exit 4 even though nobody edited the row. An unmapped child a user's edit adds (such as an `OpportunityHistory` row from a stage change) also holds a later delta deletion of its parent. | record the prior stamps for these writes and apply `TouchClean` |
| G84-23 | `opportunityAfter` reads quote stamps and `accountAfter` reads the person contact stamp before locking the rows. If a SalesCompel edit commits between that read and the load's write, `TouchClean` can advance `written_at` past the edit and hide it. | lock the rows before reading their stamps |

## Evidence

These Go tests use synthetic data. The Salesforce observations are above.

| Decision | Tests |
| --- | --- |
| D84-01 | `TestDeltaConflictKept`, `TestDeltaConflictOverwritten`, `TestDeltaConflictRerun`, `TestDeltaConflictsFile`, `TestDeltaReportDeletionConflict` |
| D84-02 | `TestDeltaDeleteToBin`, `TestDeltaDeleteCascadeListed`, `TestDeltaDeleteKeptChild`, `TestDeltaDeleteRecomputesTotals`, `TestDeltaCascadeLocalAfterParentUpdate`, `TestDeltaCascadeGeneratedChild` |
| D84-03 | `TestDeltaChainInOrder`, `TestDeltaChainLegacyBase`, `TestDeltaChainOtherOrg`, `TestDeltaChainUnfinished`, `TestImportLoadDeltaOrder` |
| D84-04 | `TestWrittenAtBackfill`, `TestWrittenAtFollowsLoadWrites`, `TestWrittenAtMapScope`, `TestDeltaRepeatedTenantEdit` |
| D84-05 | `TestDeltaEmptyCellNulls`, `TestDeltaReferenceCleared`, `TestDeltaReferencePassTwoFailure` |
| D84-06 | `TestLoadUpdateTakesLastModified`, `TestLoadUpdateRefusesCreatedDate` |
| D84-07 | `TestDeltaRowRestored`, `TestDeltaRowPurged`, `TestDeltaReferenceRestored`, `TestDeltaAttachmentRestoreAndPurge` |
| D84-08 | `TestDeltaMaybeDeleted`, `TestDeltaMaybeDeletedOnlyLiveRecords`, `TestDeltaReportCounts` |
| D84-09 | `TestDeltaUserChangeReported` |
| D84-10 | `TestGetRemappedIDNamesNewID`, `TestDataLoadMigration`, `TestRuntimeRejectsExtraSetupGrants` |
| D84-11 | `TestReconcileDeltaAlone`, `TestReconcileDeltaDeletionOnly`, `TestReconcileChain`, `TestReconcileChainRestore`, `TestReconcileChainOutOfOrder`, `TestReconcileChainLegacyBase`, `TestReconcileChainOtherSourceOrg` |
| D84-12 | `TestDeltaReportInvalidDeletion`, `TestReconcileDeltaInvalidDeletion` |

| Design acceptance item | Evidence |
| --- | --- |
| Base plus delta, including files and links, reconciles with exit 0 | `TestDeltaLoadEndToEnd`, `TestDeltaReparentedChildSurvivesDelete`, `TestDeltaNewContentVersion`, `TestDeltaNewLinkOldDocument` |
| Keep and report local edits, exit 4, retry with overwrite | `TestDeltaConflictKept`, `TestDeltaReportExit`, `TestDeltaConflictRerun`, `TestDeltaFileConflictRetry` |
| Equal overlap row stays unchanged | `TestDeltaRepeatedRowUnchanged`, `TestDeltaRepeatedTenantEdit` |
| Wrong order, duplicate and time-based delta without a base run | `TestDeltaChainOutOfOrder`, `TestDeltaChainAlreadyLoaded`, `TestDeltaChainTimeBased` |
| Deletion gaps and missing rows warn without deleting | `TestDeltaDeletionGapsReported`, `TestDeltaMaybeDeleted`, `TestDeltaMaybeDeletedOnlyLiveRecords` |
| Load skips automation | `TestLoadUpdateDeleteRunNoAutomation` (workflow and flows), `TestAssignmentSkipsLoadConvertAndMasterSave` (assignment). The load guard in `internal/records/duplicate_rules.go` skips duplicate rules. |
| Stop and resume | `TestDeltaResumeAtDeletionsBoundary`, `TestDeltaResumeAcrossDeletions`, `TestDeltaDeletePendingCascadeResume` |
| Old ID returns 404 naming the new ID | `TestGetRemappedIDNamesNewID` |
