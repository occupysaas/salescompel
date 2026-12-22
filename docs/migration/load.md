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

- **Old IDs for remapped rows.** When a source ID cannot be kept, the record
  gets a new ID and the load reports `id-remapped`. There is no lookup from the
  old ID to the new one yet (G45-05).
- **No deltas.** A rerun skips rows already loaded and never updates them.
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
2. **metadata.** The metadata ZIP is deployed as a Plan 35 job.
3. **users.** Source users are matched or created (below).
4. **records.** Pass 1 loads every object in dependency order, 200 rows per
   chunk, one transaction per chunk. Lookups that point at rows not yet loaded
   are deferred.
5. **references.** Pass 2 sets the deferred lookups.
6. **files.** Attachment, ContentDocument, ContentVersion and
   ContentDocumentLink rows, with their file bodies.
7. **derived.** Totals that waited for the end (campaign counts, opportunity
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
| 0 | Complete. |
| 4 | Complete, but some rows failed or were skipped in a way that loses their data. |
| 2 | The dry run found blockers and `--accept-blockers` was not given. |
| 3 | The input is invalid. |
| 5 | Another run for this tenant is unfinished and its input differs. |
| 1 | The load could not run, or was stopped. |

## The users mapping file

A CSV with the header `SourceUserId,Target`. Each row maps one source user
(`005…`) to:

- a SalesCompel username, to use that user;
- `create`, to create an inactive user even if a match exists;
- `skip`, to give the user's records to the acting user.

Without a row, a user is matched by username, then by email when exactly one
user has it, and otherwise created. A source profile with no matching
SalesCompel profile gets the acting user's profile (`profile-mapped`); this is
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

Delta outcome codes

- `delta-conflict-kept` SalesCompel kept a local edit. Review the listed fields before retrying with overwrite.
- `delta-conflict-overwritten` The delta replaced a local edit under the overwrite policy.
- `delete-not-loaded` No loaded record matched the deletion. Check the base load for failures.
- `delete-already-deleted` The record was already absent or in the recycle bin.
- `delta-maybe-deleted` The record was missing from a full object copy. Check the source before deleting it.
- `delta-deletions-incomplete` The source could not list all deletions. Review the gap before cutover.

The load rewrites `load-report.json`, `load-report.md` and
`errors/<Object>.csv` in `--out` after every phase. A report that already
exists for another run makes the command stop (exit 1) unless you give
`--force`; a report whose run is still `running` for the same tenant is
rewritten without it (that is how a resume works).

`load-report.json` has `"format": "salescompel-load-report"` and `"version":
1`, and these keys: `run`, `state` (`running`, `complete` or `abandoned`),
`inputHash`, `sourceOrg`, `tenant`, `actingUser`, `startedAt`, `finishedAt`,
`acceptedBlockers`, `dryRun` (the dry run's verdict and report path),
`phases` (each with a state), `objects`, `users`, `files` and `derived`.

Each entry in `objects` is one object in one phase and pass (`phase`, `pass`:
1 for records and files, 2 for references). It has `inputRows`, `loaded`,
`alreadyLoaded`, `skipped`, `failed` (counts by code), `remapped`,
`unresolved`, `deferred`, `warnings`, `firstRows` (the first five row numbers
per warning), `ignoredColumns` and, when set, `prefixNotAdopted`. Loaded,
already loaded, skipped and failed add up to the input rows.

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
Records a **completed** run loaded are never updated by a later run. (A later run's derived phase can still recompute totals on such a parent when an abandoned run loaded children under it.)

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
