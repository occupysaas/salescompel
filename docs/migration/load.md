# Loading data

`salescompel import load` puts the input you checked with the
[dry run](dry-run.md) into a SalesCompel tenant. It keeps source IDs, owners
and audit dates where it can, loads files, and can be stopped and resumed. It
writes no record values to its report, its error files or the terminal.

Run the load from a machine that can reach the tenant's database
(`MIGRATION_DATABASE_URL`, as for the other `import` commands). There is no
load page in the app.

## Known gaps, first

These are what the load does not do, so you can decide before you start. Each
has a number in the [compatibility record](../compat/plan-45-data-load.md).

- **LeadStatus prefix.** SalesCompel's LeadStatus uses the prefix `01g`;
  Salesforce uses `01J`. LeadStatus rows are matched by their name, not by ID,
  so their IDs differ from the source.
- **Polymorphic SOQL paths.** A query such as `Attachment.Parent.Name` is not
  supported. Query the parent by its ID instead.
- **`Attachment.IsPrivate`** is stored, not enforced.
- **`User.Title`** is not loaded.
- **Unresolved parents in the files phase.** A file row whose required parent
  (`ParentId`, `ContentDocumentId`, `LinkedEntityId`) did not load is skipped
  with `reference-unresolved`, not failed. It counts as lost data (exit 4).
- **Ids that cannot be keyed.** A source `Id` that is not a valid 15- or
  18-character ID fails the row with `MALFORMED_ID`. The load does not give it
  a new ID, because it could not tell on a rerun whether the row was loaded.
- **Content type.** A file's `ContentType` comes from the source and is served
  from the same origin as the app, with `X-Content-Type-Options: nosniff` only.
  A `text/html` attachment is served as HTML. Review attachments from sources
  you do not trust.
- **`FirstRespondedDate`** on campaign members takes the load date (G45-15).
- **Quote lines** are not paired with opportunity lines (G45-14).
- **Bulk API and multipart** with blob columns are not observed in the
  reference org (G45-16, G45-17).
- **Territories.** Territory models, types and territories match the
  target's by name or are created; user and account assignments load after
  them. Imported account assignments become manual so they survive local
  rule runs even if their source rule is inactive. Territory assignment rules come with the metadata deploy, not the
  data. The load never activates a model: activate it in Setup → Territories
  when the load is done, then run the rules there if you want them applied
  to the loaded accounts ([record](../compat/plan-82-territories.md), D82-14).

- **Forecasts.** Quotas and manager adjustments of the opportunity revenue
  forecast type load as records. Forecast items and periods are not loaded:
  SalesCompel calculates them from the loaded opportunities. Other forecast
  types report `forecast-type-unmapped` and their rows are not loaded
  ([record](../compat/plan-81-forecasting.md), D81-09).
- **Metadata deploy cannot be cancelled** while it runs (see "Stopping").

## Person accounts

Run the dry run first. If it reports `person-accounts-disabled`, set Contact
sharing to Controlled by Parent or set both Account and Contact to Private.
Then run `salescompel person-accounts enable --tenant <id>` on the target.
You can repeat the command, but you cannot disable the feature.

Keep both CSV rows and their source IDs. The loader processes Account first.
It maps the source Contact ID to the generated PersonContactId so dependent
records can still refer to the person. A skipped `person-contact-merged` row
is expected. For `person-account-missing`, check Contact.AccountId and fix
any Account errors before retrying.

Compare the files before loading. Account wins when mirrors differ. Move
populated Contact-only values such as Phone and Description into suitable
Account fields or archive them first. The loader discards these values.
[person-contact-differs](dry-run-codes.md#person-contact-differs) lists
affected fields and sample rows. Reconciliation reports populated fields
without mirrors as `load-gap`.

## Running a load

```
salescompel import load --tenant acme --as admin@acme.example \
  --metadata metadata.zip --users users.csv ./export-1.zip ./export-2.zip
```

The inputs are the same as for the dry run: Data Export ZIPs, a folder of CSV
files or a SalesCompel bundle.

| Flag | Meaning |
| --- | --- |
| `--tenant` | Required. The tenant to load into. |
| `--as` | The acting user. It must be an active user with Modify All Data. Default: the tenant's first active System Administrator. |
| `--metadata` | A metadata ZIP, deployed before the data. |
| `--skip-metadata` | Do not deploy metadata. |
| `--users` | A user mapping file (below). |
| `--source-org` | The source org ID, the first part of the key that remembers loaded rows. Default: the manifest's `source.orgId`, then the `Id` of the single `Organization.csv` row, then `unknown` (warned). |
| `--on-conflict keep\|overwrite` | Keep local edits by default. See [Loading a delta](#loading-a-delta) before choosing `overwrite`. A full bundle ignores it with a warning. |
| `--base-run <run id>` | Identify the last completed load when a delta or its base lacks a manifest hash. A full bundle ignores it with a warning. |
| `--validation-rules` | `skip` (default) or `run`. `skip` loads rows without running validation rules. `run` enforces the active rules the engine accepts and lists the rows they refuse in the report. Check the dry run's [`validation-rule-rejects-rows`](dry-run-codes.md#validation-rule-rejects-rows) items first. |
| `--accept-blockers` | Load although the dry run found blockers. Without it a blocked dry run exits 2. |
| `--out` | The report folder. Default `./load-report`. |
| `--force` | Overwrite an existing report that belongs to another run. |
| `--namespace` | The package namespace, as for the dry run. |
| `--max-entry-size` | The largest data entry in bytes, as for the dry run. |
| `--status` | Print the latest run for the tenant. |
| `--abandon` | Abandon the unfinished run. |

The load runs in phases: `dry-run`, `metadata`, `users`, `records`,
`references`, `deletions`, `files`, `derived`, `complete`.

1. **dry-run.** The same checks as `import dry-run`, written to
   `<out>/dry-run/`. Blockers stop the load unless `--accept-blockers`; invalid
   input never loads.
2. **metadata.** The metadata ZIP is deployed as a Plan 35 job. With
   `--accept-blockers`, components the deploy refuses are left out and listed
   in the load report. Without it, any refused component stops the load and
   nothing of the metadata is kept.
3. **users.** Source users are matched or created (below).
4. **records.** Pass 1 loads every object in dependency order, 200 rows per
   chunk, one transaction per chunk. Lookups that point at rows not yet loaded
   are deferred.
5. **references.** Pass 2 sets the deferred lookups.
6. **deletions.** For a delta, process the listed deletions, then check for
   missing records and gaps in deletion coverage.
7. **files.** Attachment, ContentDocument, ContentVersion and
   ContentDocumentLink rows, with their file bodies.
8. **derived.** Totals that waited for the end (campaign counts, opportunity
   amounts, quote totals, roll-up summary fields) are recomputed once per
   parent. If a roll-up was removed from an object after its rows were
   loaded, this phase fails for that object with `INVALID_TYPE`, on every
   rerun too; nothing is changed (G63-19 in the Plan 63 record).

The load does not run triggers' side effects that a source already applied:
no history rows, no default campaign member statuses, no quote line mirroring.
Source history rows load as data.

### Progress

Progress goes to standard error: one line per committed chunk (for example
`records Account pass 1: 400 rows committed`) and one `phase <name> done` line
at the end of each phase. Standard output has the final summary, which holds
counts and the report path only.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Complete, or the delta is already loaded and nothing changed. |
| 4 | Complete with failed rows, skips that lose data, kept conflicts, possible deletions or gaps in deletion coverage. |
| 2 | The dry run found blockers and `--accept-blockers` was not given. |
| 3 | Invalid input, a delta out of order or a missing required `--base-run`. |
| 5 | Another run for this tenant is unfinished and its input differs. |
| 1 | The load could not run, or was stopped. |

## Loading a delta

Load the full bundle first. At cutover, stop writes in Salesforce, extract
the changes since that bundle and load the delta into the same tenant. Use
the same source org and give each run its own report folder.

```sh
salescompel import load --tenant acme --out ./report-1 ./delta-1
```

### Check the order

The delta's base manifest hash must match the **last completed load** for
this tenant and source org. For the next delta, use the bundle you just
loaded as its base. A missing base load or a known mismatch stops the
command before the dry run (exit 3). Load any intervening bundles in order.

For a time-based extract (`--since <time>`) or an older load that recorded
no manifest hash, check the window yourself. Use `--status` or the previous
report to find the run ID and pass `--base-run <run id>`. It must identify
that last completed load. It cannot override a known mismatch.

An already loaded delta prints “The delta is already loaded.” and exits 0
without changing the tenant or report. The exception is a retry of kept
conflicts on the latest delta. That retry reports the delta's deletion gaps
and possible deletions again, so a retry of a delta with any of them still
exits 4. Failed rows of a delta are not retried (G84-18). For an unfinished run, resume with the same
command. A different input exits 5 until you finish or abandon that run.

### Review changes and conflicts

A delta supplies whole rows. An empty cell clears a writable field. A row
that matches the tenant is `unchanged`, even during the extract's overlap.
For a differing row or a deletion, the loader checks whether the target's
`SystemModstamp` is later than the stamp from its last load write. Any
later write counts, including a roll-up recalculation. Records loaded before
this check existed take the finish time of the run that completed them. A
record with no stamp (one of an unfinished run, or of an abandoned run no
later load completed) is never checked: the delta overwrites it.

A record deleted in SalesCompel after the load last wrote it is also a
conflict when the delta brings it again: with `keep` it stays in the
recycle bin and `conflicts/<Object>.csv` lists it with field `IsDeleted`;
with `overwrite` it is restored and updated. A record a previous delta
deleted and Salesforce restored is restored without a conflict.

If a parent deletion would take a child already kept in this run, the
loader keeps the parent as `delta-conflict-kept`, even with
`--on-conflict overwrite`, and lists `IsDeleted` in `Fields`. Otherwise,
with `keep`, either of these children holds the deletion.

- A mapped child edited since the loader last wrote that child.
- An unmapped child created after the parent's first load and outside
  all load runs for the same tenant and source org. Later updates to the
  parent do not change that cutoff. A run that stopped with an error
  counts as running until it is resumed or abandoned. A local child
  created during a load can be missed (G84-21).

For these two cases, the report lists the parent as `delta-conflict-kept`.
`Fields` names `IsDeleted` and each affected child object with its count,
for example `IsDeleted;Contact:1`. With `--on-conflict overwrite` the parent
goes to the recycle bin with those children and the report lists it as
`delta-conflict-overwritten`.

`LastModifiedDate` and `LastModifiedById` never decide a conflict and are
never listed in `Fields`: every SalesCompel edit moves them. A SalesCompel
edit whose values match the source is updated to Salesforce's
last-modified stamps without a conflict.

The loader tracks side writes such as line renames, standard price
changes and recalculated totals. It
preserves earlier local edits as conflicts. Some side writes can cause
false conflicts, and a concurrent edit to a quote or person contact can
be missed (G84-22 and G84-23).

With the default `--on-conflict keep`, the local record stays in place and
the run exits 4. Review `conflicts/<Object>.csv` before proceeding. Its
columns are `SourceId,TargetId,EditedAt,Fields`. The time is the target's
stamp at the decision. The final column contains field names separated by
`;`, with `IsDeleted` for a deletion. The report and CSV omit field values.

If the source should win for **all** kept conflicts, rerun the same delta
before loading the next one. This opens a new run and retries only the
kept rows. There is no field-by-field merge.

The retry run records `retryOf`, the run it retries, and keeps that run's
`baseRun`. Its report shows both (`retryOf` in `load-report.json`, "Retry
of" in `load-report.md`). An interrupted run resumes with the conflict
policy it started with: resume a retry with or without `--on-conflict
overwrite`; a run started with `keep` keeps conflicts even if `overwrite`
is given on resume (the load prints a warning). Rerun with `overwrite`
after it completes.

```sh
salescompel import load --tenant acme --on-conflict overwrite --out ./report-1-retry ./delta-1
```

The Delta section in both reports gives the window (`since` through
`coveredUntil`), `baseRun`, outcome counts, conflict details and deletion
gaps. It counts records, files and listed deletions once, excluding the
second pass over references. Overwritten conflicts also count as writes.
Possible deletions and gaps are warnings without input rows.

| Outcome | What to check |
| --- | --- |
| `loaded` (counted as `inserted`) | A new or purged record was inserted. Check any ID remapping warnings. |
| `updated` | The source row replaced writable fields. Verify the result with reconcile. |
| `restored` | The loader restored the record from the recycle bin and applied the row. Check its relationships. |
| `unchanged` | An equal row needed no write. On a retry this also includes rows outside the retry set. No action is needed. |
| `deleted` | The record went to the recycle bin. Restore an unintended deletion before retention ends. |
| `delete-not-loaded` | No loaded target matched. Check the base load for missing or failed rows. |
| `delete-already-deleted` | The record was absent or already in the bin, possibly through a parent cascade. No further deletion is needed. |
| `delta-delete-invalid-target` | The ID maps to another object, the object has no table or it cannot use the recycle bin. Check the deletion file and target mapping. The deletion failed. |
| `delta-conflict-kept` | Review the CSV and decide whether to keep the local version or retry. For a held parent deletion, check the [child conflict rules](#review-changes-and-conflicts). A locally deleted record the delta brings again stays in the bin. |
| `delta-conflict-overwritten` | The source replaced a local edit, deleted the record, or restored a record deleted in SalesCompel. Review the affected IDs in the report. |
| `delta-user-not-updated` | A supplied user field differs from the mapped user. The loader left the user unchanged. Review the source row and make any needed changes in Setup. New users follow the usual mapping rules. |
| `delta-maybe-deleted` | A mapped record was missing from an object copied in full. Find its ID in `errors/<Object>.csv`, check Salesforce and remove it manually only if confirmed. |
| `delta-deletions-incomplete` | Salesforce could not list all deletions. Check the reason and `availableFrom` time when present. Compare the uncovered period against the source before cutover. |

The loader processes listed deletions after record updates and deferred lookups,
children before parents. It never deletes a row solely because it is missing
from a full copy or falls within a deletion gap. Either warning exits 4.
An unmapped or already absent deletion alone exits 0.

## The users mapping file

A CSV with the header `SourceUserId,Target`. Each row maps one source user
(`005…`) to:

- a SalesCompel username, to use that user;
- `create`, to create an inactive user even if a match exists;
- `skip`, to give the user's records to the acting user.

Without a row, a user is matched by username, then by email when exactly one
user has it, and otherwise created. A source profile with no matching
SalesCompel profile gets the Minimum Access profile (`profile-mapped`); this is
often an administrator profile, so review it. Queues named as owners map to the
acting user (`owner-queue-mapped`).

### Created and placeholder users

Created users are inactive, have no password and no login method, and the
report lists their IDs under "Created users to review". A **placeholder** is a
user the data names (an owner or `CreatedById`) but `User.csv` does not contain;
it is named "Migrated user <source ID>" (`user-placeholder`). After the load,
open Setup, Users, and activate and set up the ones who should sign in. Leave
the others inactive: they keep owning their records.

Where a cell's user cannot be resolved, `CreatedById` and `LastModifiedById`
become the acting user. The report says the value was substituted with the
acting user; the acting user did not create or change the record.

## Reading the report

After every phase the load rewrites `load-report.json`, `load-report.md`,
`errors/<Object>.csv` and any `conflicts/<Object>.csv` files in `--out`.
A report from another run stops the command (exit 1) unless you give
`--force`. A resume rewrites a report whose run is still `running` for the
same tenant.

`load-report.json` has `"format": "salescompel-load-report"` and `"version":
1`, and these keys: `run`, `state` (`running`, `complete` or `abandoned`),
`inputHash`, `sourceOrg`, `tenant`, `actingUser`, `startedAt`, `finishedAt`,
`acceptedBlockers`, `dryRun` (the dry run's verdict and report path),
`phases` (each with a state), `objects`, `users`, `files`, `derived` and, for a delta, `delta`.

Each entry in `objects` is one object in one phase and pass (`phase`, `pass`:
1 for records, deletions and files, 2 for references). It has `inputRows`, `loaded`,
`alreadyLoaded`, `skipped`, `failed` (counts by code), `remapped`,
`unresolved`, `deferred`, `warnings`, `firstRows` (the first five row numbers
per warning), `ignoredColumns` and, when set, `prefixNotAdopted`. Loaded,
already loaded, skipped and failed add up to the input rows when you also
include `updated`, `unchanged`, `restored`, `deleted` and `pendingCascades`.
Pending cascades are child deletions awaiting their parent in an unfinished
run. Negative row numbers in the error files identify deletion rows by
their absolute number. Possible deletions have synthetic numbers after the
last deletion, so use their source IDs.

Two kinds of reference counts differ:

- **deferred** is informational: the lookup pointed at a row not loaded yet and
  pass 2 sets it. The Markdown report lists it as "values deferred to pass 2".
- **unresolved** is a warning (`reference-unresolved`): the target was never
  loaded. An optional lookup is left empty; an unresolved owner or audit user
  is substituted with the acting user; a required one fails or skips the row.

`errors/<Object>.csv` has the columns `Row`, `SourceId`, `Code`, `Message`
and `Fields`: row numbers, IDs, codes and field names, never values. Fix the
named rows in the source, or accept the loss. Codes are explained in the
[reason codes](dry-run-codes.md).

## Resuming, status and abandoning

Run the same command again after a crash or a stop. The load continues from
the last committed chunk and skips rows it already loaded
(`already-loaded`), so a rerun makes no duplicates.

If you **change the input** (a corrected CSV, a rebuilt metadata ZIP, a
different file), it is a new input and the load exits 5 while the old run is
unfinished. Look at it with `--status`, then `--abandon` it and start again.
Abandoning keeps the records already loaded and their ID map rows, so the new
run skips them (`already-loaded`).

The new run also finishes the abandoned run's deferred work. An abandoned run
never completed, so lookups it left for the references phase (such as a
campaign's `ParentId` to a campaign later in the file) and the derived values
it touched (opportunity and quote line totals, campaign totals) may still be
undone. The next run of the same tenant and source org treats the rows of
every abandoned run since the last completed one as its own for those two
phases: it sets their deferred lookups from its own input and recomputes
their derived values. The report's per-object counts still show those rows as
`already-loaded`; `derived.deferred` counts every parent it recomputes.
A later full load skips mapped records. A delta can update them. Either
can recompute totals on parents touched by an abandoned run.

When a record gets a new ID (`id-remapped`), a REST GET for a missing old
ID returns 404 with the new ID in the message. Use the new ID for subsequent
requests.

A rerun must use the same `--source-org` as the original load (or let it fall
back to the same manifest or `Organization.csv` value). The ID map remembers
rows per source org, so a different source org finds nothing already loaded
and loads every row again as new records, with new IDs where the old ones are
taken (`id-remapped`). That is what you want when you merge a second org into
the same tenant, and a duplicate of everything when you don't.

```
salescompel import load --tenant acme --status
salescompel import load --tenant acme --abandon
```

## Stopping

Ctrl-C (or SIGTERM) stops after the current chunk commits; the exit code is 1
and the message says to rerun the same command to resume. A second Ctrl-C ends
the process at once. A metadata deploy cannot be cancelled once running: if you
stop during it, the job is left for a worker to finish (the deploy has a 10-minute
deadline), and the metadata phase is not complete until a rerun runs it again.

## Evidence

The local test commands and CI run for this plan are in the
[compatibility record](../compat/plan-45-data-load.md#evidence).

## Checking and moving a tenant

[Reconcile the load or source export](reconcile.md) to review field, relationship
and file differences. To move a SalesCompel tenant, [export and reload its bundle](export.md).
