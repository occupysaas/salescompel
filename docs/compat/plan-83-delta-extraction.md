# Plan 83 — Delta extraction: sources, decisions and gaps

Status: 2026-12-19. Sources (Task 1), decisions, gaps and evidence of
[Plan 83](../superpowers/plans/2026-12-19-plan-83-delta-extraction.md).
User guides: [extract](../migration/extract.md),
[bundle format](../migration/bundle-format.md),
[dry run](../migration/dry-run.md).
Issue [#145](https://github.com/occupysaas/salescompel/issues/145).
Builds on [Plan 47](plan-47-connected-extraction.md) (the extractor) and
[Plan 30](plan-30-record-lifecycle.md) (SalesCompel's own `updated` and
`deleted` resources, observed on the reference org then).

## Summary

`salescompel extract --since <time|bundle>` writes a delta bundle: the
records changed since then, the records deleted since then, and their files.
`--resume` continues a run that failed. The dry run reads a delta and, with
`--base`, reports it against the bundle it continues. Loading a delta is
Plan 84.

No authorized org was available for this plan, so nothing here is newly
`observed`. Every row is one of:

- `documented`: a public page states it (paraphrased; sources below).
- `observed (Plan 30)`: seen on the reference org on 2026-12-08, recorded in
  Plan 30's record.
- `design`: SalesCompel's own choice.
- `assumed`: inferred. A gap says what would settle it.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). No Salesforce source, no
replication tool's source and no customer data was read.

## Sources (read 2026-12-19, developer.salesforce.com)

| Ref | Page | Used for |
| --- | --- | --- |
| S1 | REST API Developer Guide, "sObject Get Deleted" | `sobjects/<Object>/deleted?start=&end=`; the answer's `deletedRecords` (`id`, `deletedDate`), `earliestDateAvailable`, `latestDateCovered`; seconds are ignored; at most 15 days back, less after a Recycle Bin purge; 600,000 IDs, else `EXCEEDED_ID_LIMIT`; only records the user can access. |
| S2 | REST API Developer Guide, "sObject Get Updated" | `sobjects/<Object>/updated`: IDs only; at most 30 days back; 600,000 IDs; it decides by `SystemModstamp`, or `LastModifiedDate` where there is none. |
| S3 | SOAP API Developer Guide, `getDeleted()` | `start` must precede `end` by more than a minute; `INVALID_REPLICATION_DATE` for a span the log no longer covers, and the advice to take a full copy then; the delete log is trimmed when it exceeds a per-org size; the object's describe `replicateable` says whether the call applies. |
| S4 | SOAP API Developer Guide, `getUpdated()` | The 30-day limit; `replicateable`; objects that can't be deleted are deactivated instead. |
| S5 | SOAP API Developer Guide, "Data Replication Steps" | The documented procedure: `getUpdated`, retrieve each ID, `getDeleted`, and keep `latestDateCovered` as the next start. |
| S6 | SOAP API Developer Guide, "Polling for Changes" | Read redundantly rather than leave a gap; keep the span of the last complete replication; seconds are cut off and spans are inclusive. |

## Decisions

| ID | Topic | Decision | Basis |
| --- | --- | --- | --- |
| D83-01 | Command | `extract --since <value>`. A value that parses as a time (RFC 3339, `YYYY-MM-DDTHH:MM:SS` or a date, read as UTC) starts the delta there. Any other value is the path of an earlier bundle, a folder or ZIP; the delta starts at that bundle's `coveredUntil` (its `createdAt` if it has none) and names it as its base. Only `manifest.json` of the base is read. An object the base lists as inaccessible, or as a deletion gap other than `not-replicateable`, starts where the base's own window for it began (its `objectSince` entry, else its `since`); a full base never held such an object, so the delta reads it whole and asks for none of its deletions. These objects are listed in `delta.objectSince`, so the next delta keeps them back too until one reads them. `--out` may not be the base's folder or a folder that holds it, because `--force` would replace the base. | design (the brief asks for a time or a previous bundle) |
| D83-02 | Changed records | Read with SOQL: `WHERE SystemModstamp >= <start>`, or `LastModifiedDate` where the object has no `SystemModstamp`. An object with neither is copied whole and listed in `delta.fullObjects`. Rows are whole records with the columns of a full bundle. | design; S2 says the source's own change list decides by the same two fields |
| D83-03 | `getUpdated` is not called | The `updated` resource returns IDs only, reaches back 30 days at most and stops at 600,000 IDs, so it would need a second read per record and would cap the span. The SOQL of D83-02 returns the same records, the records themselves, with no cap. | design; S2, S5. The brief names `getUpdated`; see "For the maintainer" |
| D83-04 | Overlap | Reads and deletion requests start 15 minutes before `since`, cut to the minute. A change saved in a transaction that was still open when the earlier run began carries a stamp from before that run but became visible after it; the overlap takes it. Rows can repeat between a base and its delta: they are the same records, to be applied by `Id`. | design; S6 (read redundantly). The 15 minutes are a choice (G83-02) |
| D83-05 | `coveredUntil` | Every bundle records the time it covers the source up to: the run's start on the source's clock (this machine's clock corrected by the `Date` header of the source's answers when they differ by a minute or more), cut to the minute. In a delta it is lowered to the smallest `latestDateCovered` the deletion requests return, when that is earlier (it can then lie before the delta's own `since`). The next delta starts there. Lowering it does not change the end of the requests for the other objects, which stays one minute past the run's start. | design; S5 (`latestDateCovered` as the next start) |
| D83-06 | Deleted records | Per object, `sobjects/<Object>/deleted` from the overlapped start to one minute past `coveredUntil`. The IDs and delete times are written to `deleted/<Object>.csv` (`Id`, `DeletedDate`), sorted by `Id`. An object with no deletions gets no file. On `EXCEEDED_ID_LIMIT` the span is asked for in halves, down to four minutes. Both halves are always asked for. | S1, S3; design (the file) |
| D83-07 | Deletions that can't be listed | The run never fails for this and never hides it. Per object the manifest's `delta.deletionGaps` gets one entry when: the span begins more than 15 days (less an hour's margin) before the source's time when the request is made, and the request then starts at that limit (`retention`); the answer's `earliestDateAvailable` is later than the start asked for (`purged`); the object's describe says `replicateable` is false, and no request is sent (`not-replicateable`); the answer's `latestDateCovered` is before the overlapped start (`not-settled`); or the source refuses, with its error code (for example `INVALID_REPLICATION_DATE`), in which case the part of a halved span that was listed is kept, and `availableFrom` says where it begins when the refused part is the older one. A failure that may pass is not a gap: see D83-15. The command prints a warning with the number of objects, and the dry run reports each (D83-12). | S1, S3 (limits, the error); design (how it is said). The brief's risk: "the extract must say so" |
| D83-08 | Files and links | Changed Attachment and ContentVersion rows bring their bodies. ContentDocumentLink is asked for every document the run would extract, not only the changed ones, with the `SystemModstamp` condition, because an unchanged document can gain a link. | design |
| D83-09 | Metadata | A delta retrieves metadata in full, as a full run does. | design: the Metadata API has no change feed the extractor could trust for every type |
| D83-10 | Bundle format 1.1 | The manifest gains optional `coveredUntil` and `delta` (`since`, `base` with the base's `createdAt`, `orgId` and `manifest.json` SHA-256, `fullObjects`, `deletionGaps`) and the bundle gains the `deleted/` folder. `version` stays `1`. A reader older than 1.1 reports a delta that lists deletions as invalid (`file-missing`), so it can't drop them silently. | design: the brief's "Decisions needed" |
| D83-11 | Resume | State is saved in `<out>.partial/extract-state.json` after every finished object: the files written, the entries that could not be read, the counts and the delta's gaps. Each stored file body is journaled under `<out>.partial/.resume/` by row `Id` and `SystemModstamp`. A run that fails after finishing anything keeps the partial folder and says so; `--resume` skips finished objects, adopts journaled bodies after re-hashing them, and reads the cut-off object and the metadata again. The options, the instance URL and the org must match the first attempt. The journal stays until the bundle is finished, so an object cut off after its downloads keeps them. The state is removed only after `manifest.json` is written, so a failure while writing it can be resumed too. Without `--resume` the partial folder is removed and the run starts over. `import export`, which has no `--resume`, still removes it on every failure. Neither file is in the finished bundle. | design. Closes G47-14. Changes Plan 47's rule that a failed run removes its partial folder |
| D83-12 | Dry run | A delta bundle is read like any bundle, plus: `delta-bundle` (span and base), `delta-object` per object (changed or new, and deleted), `delta-object-full`, `delta-deletions-incomplete` (warning, per object), `delta-deletions-unlisted` (information, one line). With `--base <bundle>`: `delta-base-mismatch` (blocker) unless the base's `manifest.json` hash is the one the delta recorded, or, for a delta taken with a time, the orgs match; `delta-base-gap` (warning) when a time-based delta begins after the base ends; `delta-object` then splits changed from new and counts deletions the base never held; `delta-columns-changed` (warning) names fields added or removed since the base. A base that is itself a delta is checked by its hash and for a gap but not counted against (`delta-base-is-delta`). Only a blocker in the base makes it invalid; a warning such as `folder-unknown` does not. `delta-bundle` names the objects in `delta.objectSince`. A `deleted/` file that can't be read or has no `Id` column is `csv-malformed`. | design: the brief's "reports it against its base" |
| D83-13 | Loading and reconciling | `import load` and `import reconcile` refuse a delta bundle with a message that says why. **2026-12-22.** Superseded by [Plan 84](plan-84-delta-load.md#decisions): `import load` applies a delta to the tenant that holds its base, and `import reconcile` checks it alone or with `--base`. | design: loading a delta is Plan 84; without the guard a delta would load as a small full bundle |
| D83-14 | SalesCompel as the source | The extractor reads SalesCompel's own `deleted` resource the same way (Plan 30, D30-17 to D30-19). | observed (Plan 30) for the resource; tested here end to end |
| D83-15 | Failures that may pass | A call that could not reach the source (`CONNECTION_ERROR`), a server error (`SERVER_ERROR` or any 5xx status, after the client's retries), a broken answer (`BAD_RESPONSE`) or a file body cut off mid-download stops the run instead of becoming an `inaccessible` entry or a deletion gap. The step is not checkpointed, so `--resume` reads it again. Before this, such an object was checkpointed as inaccessible and a resume never read it. Other error codes (for example `INSUFFICIENT_ACCESS`) still record the object and go on. | design (review) |

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G83-01 | Nothing was run against Salesforce for this plan. The `deleted` resource's shape is Plan 30's observation; the behavior at the 15-day edge, after a purge and for `EXCEEDED_ID_LIMIT` is documented, not observed. | A run of a delta against an authorized org, with a deletion older than the limit |
| G83-02 | The 15-minute overlap is a choice. A transaction open for longer than that across the base run's start would be missed. | Salesforce's longest transaction time, observed or documented for the org's features |
| G83-03 | Deletions older than the source lists are not in a delta, and deletions of objects that are not `replicateable` never are. The bundle and the dry run say which objects. | A full extraction |
| G83-04 | What `earliestDateAvailable` holds when nothing was ever purged is assumed to be early enough not to mark a gap. If an org answers with a recent time, the delta marks a gap that isn't one. That errs on the side of a warning. | G83-01's run |
| G83-05 | A record the extracting user can no longer see (sharing or a field's access changed) looks unchanged or absent, as in a full run (G47-13). A changed formula result does not change `SystemModstamp`, so the record is not in the delta; formula values are not loaded anyway. | none planned |
| G83-06 | Resume is per object. The object in progress is read again from its first row, and the metadata retrieve from the start. | a row-level cursor, if runs show the need |
| G83-07 | Old ContentVersion versions are still left out for a Salesforce source (Plan 47). When a new version is uploaded, the delta holds the new latest version and the changed ContentDocument; the earlier latest version is not marked. | Plan 84's design |
| G83-08 | A delta can't be loaded. | Plan 84 |
| G83-09 | The dry run with `--base` reads the whole base, hashing every file. It does not check that a changed record's lookups point at records in the base or the delta. | Plan 84, where a missing parent matters |
| G83-11 | A failure while the finished bundle is moved into place (for example `<out>.old` appeared during the run) removes the partial folder, as before this plan. A failure before that, including writing `manifest.json`, keeps it for `--resume` (D83-11). The output path is checked before anything is read, so this needs a change on disk during the run. | keep the folder, if it ever happens |
| G83-12 | The clock correction (D83-05) ignores a difference under a minute. | none needed: times are cut to the minute and the overlap is 15 minutes |
| G83-10 | Data is still read through REST (G47-12). A delta is small, so the Bulk API was not needed for it. | the Bulk follow-up of Plan 47 |

## For the maintainer

- **`getUpdated` (D83-03).** The brief lists it. It is left out on purpose,
  for the reasons in the row. If you want it, the natural place is a
  cross-check of the SOQL result for spans under 30 days.
- **The format (D83-10).** The brief asks how a delta and its deletions are
  marked. `version` stays `1` so that full bundles written by this build
  still load in older builds. An older build given a delta with deletions
  refuses it; given one with none, it would read it as a small full bundle.
  Bumping `version` to `2` for deltas only would make older builds refuse
  every delta, at the cost of the "minor version" the brief asks for.
- **The partial folder (D83-11).** A failed run now leaves record data on
  disk in `<out>.partial` (mode 0700) until it is resumed, replaced or
  deleted. The error and the guide say so.

## Evidence

- `internal/extract`: `TestDeltaRun` (queries, the deletion span, the file,
  gaps, `coveredUntil` lowered), `TestDeltaDeletionLimits` (the 15-day limit,
  halving, `purged`), `TestDeltaChecksWindowAndOrg`, `TestDeltaFrom`,
  `TestResumeContinues` (the resumed manifest equals an uninterrupted run's),
  `TestResumeRefusals`, `TestResumeKeepsDownloads`,
  `TestRunTokenExpiresMidway`, `TestRunFailsBeforeAnyObject`,
  `TestDeltaRefusesOutOverBase`, `TestFinishFailureCanResume`,
  `TestTemporaryErrorIsNotCheckpointed`, `TestDeltaFromCarriesBaseGaps`,
  `TestDeletionLimitFromSourceTimeNow`, `TestLaggingDeletionListKeepsRequestEnd`,
  `TestHalvedSpanAsksBothHalves`, `TestBadPagingStops`, `TestBodyReadErrorStops`.
- `internal/bundle`: `TestResumeWriter`, `TestDeltaManifest`.
- `internal/dryrun`: `TestClassifyDelta`, `TestClassifyDeltaAgainstBase`,
  `TestClassifyDeltaBaseWarningsOnly`, `TestClassifyDeltaGapAgainstDeltaBase`,
  `TestClassifyDeltaObjectSince`,
  `TestEveryCodeHasMessageAndDoc`.
- `internal/platform`: `TestDeltaExtractFromSalesCompel` (a base and a delta
  extracted from a running SalesCompel, the dry run with `--base`, and the
  load's refusal).
- `cmd/salescompel`: `TestExtractDeltaAndResume`.
