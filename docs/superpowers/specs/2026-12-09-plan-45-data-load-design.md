# Plan 45 — Data load: design

Issue: [#35](https://github.com/occupysaas/salescompel/issues/35).
Brief: [docs/paths/plan-45-data-load.md](../../paths/plan-45-data-load.md).
Roadmap: §3, Plan 45; the 2026-10-14 compatibility roadmap, "Import
procedure", steps 3 to 6 and 9. Status: written 2026-12-09. The maintainer
asked for Salesforce-like behavior and left every choice to the designer, so
every decision below is the designer's call (listed at the end).

## Intent

Someone who ran `salescompel import dry-run` and got an acceptable report
runs one more command, with the same input, and their Salesforce data is in
SalesCompel: records with the **same record IDs** they had in Salesforce,
owned by the same people, with the same created and last-modified dates,
their files and notes attached, nothing duplicated and no automation fired
along the way. If the machine dies halfway, they run the same command again
and it finishes where it stopped.

"Work like Salesforce" here means two things:

1. **The loaded org looks like the source org** through the API and the app.
   An integration that stored `0015g00000AbCdEAAZ` still finds that account.
   A report grouped by `CreatedDate` shows the source dates. An inactive
   user still owns their old opportunities.
2. **The load behaves like a careful Salesforce data migration**: parents
   before children, self-references in a second pass, failed rows in an error
   file with Salesforce error codes, "Set Audit Fields upon Record Creation"
   and "Update Records with Inactive Owners" in effect for the load only, and
   automation that would fire on insert held back.

## Goals

- `salescompel import load` reads the same inputs as the dry run (Data
  Export ZIPs, CSV folders, bundle v1, optional metadata ZIP), runs the dry
  run first, and refuses an **invalid** input, and a **blocked** one unless
  the operator accepts the blockers.
- It deploys the input's metadata through the Plan 35 engine, maps users,
  then loads every object it can, in dependency order, with cycles and
  polymorphic references resolved.
- It keeps each source record ID as the SalesCompel record ID when it can,
  and records every source-to-target ID pair in an ID map either way.
- It maps owners and audit users to SalesCompel users, creating inactive
  users for people who don't have one.
- It sets `CreatedDate`, `CreatedById`, `LastModifiedDate` and
  `LastModifiedById` from the source, and keeps provenance (which run, which
  source org, which source ID, when loaded) beside each record.
- It loads files (Attachment, ContentVersion with its ContentDocument and
  ContentDocumentLink) and notes (enhanced notes, which are ContentVersion
  rows; classic `Note` rows once Plan 40 adds the object).
- It's resumable after a crash and idempotent on rerun: crash, restart and
  rerun never duplicate a record, a file or a side effect.
- Suppressed side effects: business actions that an insert would trigger
  (generated history, default child rows, mirrored lines) don't run on the
  load path. Derived values (totals, roll-ups, search index, sharing) still do.
- It writes a load report and per-object error files.

## Non-goals

- Deltas, incremental sync and cutover (roadmap §5; the brief's out of
  scope). A rerun skips rows already loaded, it doesn't update them.
- A web page to run a load. Like the dry run, the load is an operator
  command run where the server runs (see Approaches).
- Defining the classic `Note`, `Task` or `Event` objects. Plan 40 (claimed,
  track C) owns them. The loader is catalog-driven, so their rows load
  without loader changes once Plan 40 merges; until then the dry run reports
  them `object-absent`.
- Running Apex, Flow or any stored automation. The dry run already blocks on
  them.
- Translating old IDs that had to be remapped (see Source IDs). That's a gap.
- Multipart (binary) REST upload of files, and uploading files in the app.
  Both are gaps; base64 JSON create is in scope.
- Field history beyond `OpportunityHistory`, chatter feeds, and other
  objects SalesCompel doesn't have. The dry run reports them.

## Anti-goals (a failure even if it technically works)

- **A duplicate.** Any rerun, resume or crash pattern that leaves two
  SalesCompel records for one source record, or two blobs for one file.
- **A second write path.** Records go through `internal/records` create and
  update, with validation, sharing, search indexing and derived values. Load
  mode only relaxes the specific rules listed in "Load mode".
- **A side effect on load**: a generated history row, a default child row or
  a mirrored line that the source didn't have, or anything leaving the
  system (email, webhook, outbox event for a business action).
- **A silent drop.** Every source row ends as loaded, already loaded,
  skipped with a reason, or failed with a code, and the counts add up to the
  input's row count.
- **False history.** A source audit value presented as if SalesCompel
  recorded the event. Provenance says the row was loaded, from where, when.
- **An unbounded memory footprint.** Inputs stream; memory is bounded by
  chunk size and the ID map index, not by file size.

## Constraints

- `CLEAN_ROOM.md`: Salesforce behavior comes from observation on the trial
  org and public documentation, never from Data Loader, CLI or SDR source.
- No source file over 500 lines; tests follow AGENTS.md (no wall-clock
  limits, acceptance in CI only).
- The command uses the operator connection (`MIGRATION_DATABASE_URL`), like
  `import dry-run`, and can run while `serve` is serving the same tenant.
- The bundle format stays version 1. Additions are optional manifest keys,
  which version 1 readers already ignore.
- Every new table is tenant-scoped with row-level security, through a
  forward-only migration with an upgrade test. The migration number is taken
  at merge time (CONTRIBUTING.md).

## Approaches

- **A. A catalog-driven loader on `internal/records` in load mode
  (chosen).** A new `internal/load` package plans the load from the tenant
  catalog, streams the input through `internal/bundle`, converts cells with
  Plan 32's CSV value rules, and writes each chunk of rows in one transaction
  through the records service with a load-mode principal. Checkpoints, ID
  map rows and outcomes commit in the same transaction as the records, the
  way Plan 32's ingest commits outcomes with rows. One write path, exact
  resume, and every Salesforce-like relaxation is explicit and testable.
- **B. Drive Plan 32 Bulk ingest jobs, one per object and pass.** Reuses the
  job machinery whole, but bulk jobs can't set `Id` or audit fields, can't
  resolve source IDs to target IDs between jobs, and expire after 7 days. The
  missing pieces would be bolted onto the public Bulk API or bypass it, so
  it gains little over A.
- **C. Direct `COPY` into the record tables.** Fastest, but it skips
  validation, derived values, sharing and the search index: the "second
  write path" anti-goal.

Entry point: **command line only**, like the dry run. A Data Import page
would need multi-GB uploads, background workers and progress UI; the people
moving an org run the server already. A page that lists load runs and their
reports is a recorded follow-up.

## Command

```text
salescompel import load --tenant <tenant> [--as <username>]
    [--metadata <metadata.zip>] [--users <users.csv>] [--source-org <id>]
    [--accept-blockers] [--skip-metadata] [--out <dir>] [--force]
    [--namespace <ns>] [--max-entry-size <bytes>] <input> [<input> ...]
salescompel import load --tenant <tenant> --status [--out <dir>]
salescompel import load --tenant <tenant> --abandon
```

- Inputs, `--metadata`, `--namespace` and `--max-entry-size` mean what they
  mean for `import dry-run`.
- `--as` names the active SalesCompel user the load acts as (permissions,
  default owner, fallback audit user). It defaults to the tenant's default
  owner (the first active System Administrator, as `defaultOwner` picks).
  That user needs the `ModifyAllData` system permission; the load refuses
  anyone else.
- `--users` is an optional mapping file (see Users and owners).
- `--source-org` names the source org. Default: the bundle manifest's
  `source.orgId`, else the `Id` of the single row in `Organization.csv`,
  else the literal `unknown` with a warning.
- `--accept-blockers` lets a **blocked** dry run proceed; the accepted
  blocker counts are stored on the run. **Invalid** input never proceeds.
- The metadata phase submits a Plan 35 deploy job and runs the deploy
  engine in process until the job finishes, so it needs no running server.
  A failed deploy stops the load before any record is written.
- `--skip-metadata` doesn't deploy the metadata (for an operator who has
  deployed it already). The dry run still checks it.
- `--out` (default `./load-report`) receives the dry-run report, the load
  report and the error files. `--force` overwrites an existing report.
- `--status` prints the latest run's state and counts without loading.
- `--abandon` marks an unfinished run abandoned so a different input can be
  loaded. Records already loaded stay, and so do their ID map rows: a later
  run with any input still skips them.

Exit codes, extending the dry run's:

| Code | Meaning |
| --- | --- |
| 0 | Load complete, no failed rows |
| 4 | Load complete, some rows failed or were skipped with a blocker reason (see the error files) |
| 2 | Not started: the dry run is **blocked** and `--accept-blockers` wasn't given |
| 3 | Not started: the input is **invalid** |
| 5 | Not started: an unfinished run exists for a different input (`--status`, `--abandon`) |
| 1 | Could not run (flags, database, tenant, `--as` user, `--out`), or stopped by an error; rerun to resume |

## Run lifecycle and resume

A **run** is one load of one input set into one tenant.

- The run's identity is the **input hash**: SHA-256 over the sorted
  `(kind, path, size, sha256)` of every input file and the metadata ZIP.
- Starting the command looks for an unfinished run in the tenant. Same input
  hash: resume it. Different hash: exit 5. None: create one.
- At most one unfinished run per tenant (a partial unique index), and the
  running process holds a session advisory lock on the run, so two loaders
  can't run at once. A second process exits 1 with "a load is already
  running".
- A run moves through **phases**, each recorded when it completes:
  `dry-run` → `metadata` → `users` → `records` → `references` → `files` →
  `derived` → `complete`. Resume restarts the first incomplete phase.
- Inside the `records`, `references` and `files` phases, work goes in
  **steps** (one object in one pass) and **chunks** (default 200 rows). Each
  chunk commits its records, ID map rows, provenance rows, outcomes and the
  step's checkpoint (last committed row number) in **one transaction**. A
  crash loses at most the uncommitted chunk, which reruns cleanly from the
  checkpoint.
- Rows number from 1 per object in input order, as Plan 32 numbers ingest
  rows, so a resumed run numbers them the same way. The input hash ensures
  the input didn't change.
- Independently of checkpoints, every insert first checks the ID map
  (see Idempotency), so even a lost checkpoint can't duplicate.
- The process holds no long transaction. The catalog lock is taken shared
  per chunk, like any record transaction, except for the prefix adoption
  step (see Source IDs), which takes it exclusive briefly.
- Ctrl-C stops after the current chunk commits and exits 1; rerun resumes.

## Load mode

Load mode is a field on the records principal set only by `internal/load`.
No HTTP request can set it. It changes exactly these rules, each the
counterpart of a Salesforce permission or practice:

| Rule | Normal path | Load mode | Salesforce counterpart |
| --- | --- | --- | --- |
| `Id` on insert | refused | accepted when it passes the ID rules below | none (SalesCompel-specific: keeps IDs) |
| `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById` on insert | refused (D30-06) | accepted; `SystemModstamp` is still the load time | "Set Audit Fields upon Record Creation" |
| `OwnerId` naming an inactive user | `INVALID_CROSS_REFERENCE_KEY` | accepted | "Update Records with Inactive Owners" |
| Owner lacks read access on the object | refused | accepted, reported as a warning | same permission |
| System-written objects (`OpportunityHistory`) | refused | insertable with source values | none (history is kept as provenance) |
| Converted lead fields (`IsConverted`, `Converted*Id`, `ConvertedDate`) | set only by conversion | accepted as data; no conversion runs | none |
| Hook side effects | run | per hook, as declared (below) | automation held back during migration |

Everything else (field types, required fields, picklist validity, lookup
existence, sharing writes, search indexing, the recycle bin) is unchanged.

### Side effects

Every registered record hook declares its load behavior, and a registration
test fails if a hook doesn't, so a future hook can't slip through:

- **keep**: it computes a derived value or keeps an invariant, and runs on
  load (for example, line-item totals onto `Opportunity.Amount`, campaign
  member counts, price book entry checks).
- **skip**: it is a business action an insert would trigger, and doesn't run
  on load. Its effect comes from the source data instead.
- **defer**: it is derived but expensive per row; it is skipped per row and
  run once per affected parent in the `derived` phase.

The initial classification (the builder confirms each against the code and
records it in the compatibility doc):

| Hook | Effect | Load |
| --- | --- | --- |
| Opportunity | writes an `OpportunityHistory` row on create and on stage/amount changes | **skip** the history row (source `OpportunityHistory` loads as data); keep stage-derived values (probability, forecast category, `IsClosed`, `IsWon`) only when the source row leaves them blank |
| Campaign | creates default `CampaignMemberStatus` rows "Sent" and "Responded" | **skip** (source statuses load as data); hierarchy checks keep |
| CampaignMember, Contact, Lead campaign totals | recount campaign totals | **defer** to one recount per campaign |
| OpportunityLineItem, QuoteLineItem totals | roll amounts up to the parent | **defer** to one recompute per parent |
| Quote / QuoteLineItem sync | mirrors lines between a synced quote and its opportunity | **skip** (both sides load as data); keep the `SyncedQuoteId` link |
| Product2, PricebookEntry | standard price entry rules | keep |
| Lead | conversion and status rules | keep validation, skip conversion side effects |
| OpportunityContactRole | primary-role invariant | keep |

Outside hooks, nothing in the load path sends email, calls a webhook or
writes a business outbox event; a test asserts the load writes no rows to
`sc_bulk.job_events` or any future outbox table except the run's own.

## Dependency order, cycles and polymorphic references

The plan is built from the tenant catalog **after** the metadata phase, for
the objects the input has:

1. Build a graph: an edge from object A to object B for each lookup or
   master-detail field on A that references B. A polymorphic field
   (`OwnerId` to User or Group, `ParentId` on Attachment and Note,
   `LinkedEntityId`, later `WhoId` and `WhatId`) adds an edge to each target
   the input has.
2. Remove edges that can be **deferred**: nillable lookups whose target is
   loaded later or in the same object (self-reference, such as
   `Account.ParentId`, `Campaign.ParentId`, `Contact.ReportsToId`). These
   columns are left null in pass 1 and set in the `references` phase.
3. Topologically sort the rest, breaking ties by a fixed order (setup
   objects, then Account, Contact, Lead, Campaign, Product2, Pricebook2,
   Opportunity, then the rest alphabetically), so the plan is deterministic.
4. A cycle that only non-nillable edges close (rare: master-detail both ways)
   fails the plan with `cycle-unbreakable`, naming the objects; the operator
   gets that before any record is written.

Owner and audit user fields always point at users, which load in the
`users` phase, so they never defer.

**Resolving a reference cell** during a load:

1. Empty cell: null.
2. Normalize the source ID (15 or 18 characters, `recordid.Normalize`) and
   look it up in the ID map under `(run's source org, any object)`: found
   gives the target ID.
3. Not found and the column is deferred: keep the source ID for the
   `references` phase.
4. Not found otherwise, or still not found in the `references` phase: the
   target isn't in the input (not exported, deleted in the source, or failed
   to load). A nillable field is set null and counted under
   `reference-unresolved` (warning, per field, first five row numbers). A
   required field fails the row with `INVALID_CROSS_REFERENCE_KEY`, and rows
   that depend on it fail in turn when their own reference doesn't resolve.

For a polymorphic field, the target object comes from the ID map entry (or,
for a not-yet-loaded row, the key prefix), and the target must be one the
field allows; otherwise the cell is unresolved.

The `references` phase streams each object's input again, and for rows
that had deferred cells, updates only those fields on the loaded record, in
chunks with checkpoints. The update runs in load mode, so it changes neither
`LastModifiedDate` nor `LastModifiedById` (they keep the source values),
only `SystemModstamp`.

### Natural-key objects

Some objects can't keep source IDs because the target already has its own
row for the same thing. These map by a natural key instead, before records
load, and their mappings go into the ID map like any other:

| Object | Key | When the target has no match |
| --- | --- | --- |
| RecordType | `SobjectType` + `DeveloperName` (from `RecordType.csv`) | the metadata phase created it; without a match, or without `RecordType.csv`, the cell is unresolved and the record takes the default record type, warning `reference-unresolved` |
| Profile | `Name` | mapped to the `--as` user's profile, warning `profile-mapped` |
| UserRole | `DeveloperName` | created (roles are data in SalesCompel) |
| Group (public groups and queues) | `DeveloperName` + `Type` | created for public groups; a queue, which SalesCompel can't own records with, maps to the `--as` user as owner, warning `owner-queue-mapped` |
| Pricebook2 where `IsStandard` | the tenant's standard price book | always exists |
| Organization | the tenant | always one; not loaded |
| CampaignMemberStatus, OpportunityStage, LeadStatus | loaded as rows (statuses) or carried by metadata picklists (stages) | as for any record |

## Source IDs

The source record ID is kept as the SalesCompel record ID when all of these
hold:

- it normalizes (15 or 18 characters, valid checksum on 18),
- its three-character key prefix is the target object's prefix,
- no record in the tenant, in any object or in the recycle bin, has that ID.

Otherwise the record gets a new ID, and the report counts `id-remapped`
(warning, per object, with the first five row numbers and the reason:
`prefix-mismatch`, `id-taken` or `id-malformed`).

Standard object prefixes in SalesCompel already match Salesforce's (001
Account, 003 Contact, 006 Opportunity, 00Q Lead, 005 User and so on); a test
pins that list and fails if a seeded prefix differs from Salesforce's
documented one. Custom objects are different: Salesforce assigns
org-specific prefixes (`a0X`), and SalesCompel assigns `a00`, `a01`… in
creation order. So before an object's first chunk, the loader **adopts the
source prefix**: if the custom object has no records (including the
recycle bin), the input's IDs for it all share one prefix, and no other
object in the tenant uses that prefix, it changes the object's prefix to the
source's, under the exclusive catalog lock. Otherwise its rows are remapped
and the report says why (`prefix-not-adopted`).

### The ID map

`sc_load.id_map(tenant_id, source_org, source_id, object, target_id, run_id,
loaded_at)`, with `source_id` in its 18-character form, unique on
`(tenant_id, source_org, source_id)` and on `(tenant_id, target_id)`. One row
per loaded record, natural-key mapping and created user. It's written in the
same transaction as the record, so a record exists if and only if its map row
does. "Source org plus object plus ID" from the 2026-10-14 roadmap is the
key; `object` is stored for reporting and for polymorphic resolution, since
Salesforce IDs are unique across objects within an org.

Provenance is the same row plus `sc_load.runs`: which run loaded the record,
from which source org and input hash, when, and with which source ID. That is
what "keeps source audit values as provenance" needs beyond the audit fields
themselves: anyone can tell a loaded `CreatedDate` from one SalesCompel
recorded. Plan 46 reads it for reconciliation.

## Idempotency

- Before inserting a row, the loader looks up `(source org, source ID)` in
  the ID map. Found: the row is **already loaded**, counted and skipped. Not
  updated (no deltas in this plan).
- The insert and the map row commit together, and the map's unique index
  means a racing duplicate fails its transaction instead of committing.
- Rows without a source `Id` column (a hand-made CSV) can't be made
  idempotent: the loader refuses such an object with `id-column-missing`
  (blocker in the report, object skipped) rather than risk duplicates. The
  dry run gains the same check so it shows up before the load.
- Files dedupe by content: a blob is stored once per tenant per SHA-256.
- Users dedupe through the ID map and the mapping rules.
- A second run with a different input on the same tenant (another export of
  the same org, for example) skips every row whose source ID it already
  loaded, so "reimport" never duplicates.
- Source rows with `IsDeleted=true` (a `queryAll` export) are skipped with
  `source-deleted` (info).

## Users and owners

The `users` phase runs before records. For each source user (from
`User.csv`, plus any user ID that appears in an owner or audit column but
not in `User.csv`):

1. **Mapping file** (`--users`): CSV with header `SourceUserId,Target`,
   where `Target` is a SalesCompel username, or `create`, or `skip`. A
   mapping to an existing user puts that pair in the ID map.
2. **Automatic match**, when the file doesn't name the user: an existing
   SalesCompel user with the same `Username`, else the same `Email` if exactly
   one user has it. Matching is case-insensitive.
3. **Create**: otherwise the user is created **inactive**, keeping the
   source ID, name, email, alias, title, time zone, locale and language,
   with a username of the source username (suffixed `.migrated` and a
   number if taken), the profile and role mapped as above, and no password
   or login method. Inactive users can own records and appear on them, can't
   sign in, and an administrator activates them later in Setup (Plan 33).
   This is the safe reading of "maps inactive users": nobody gains access as
   a side effect of a load.
4. **Unknown user ID** (in an owner column, not in `User.csv`, not mapped):
   an inactive placeholder user named "Migrated user <source ID>", warning
   `user-placeholder`, so ownership is still kept apart per source person.
5. **skip**: owner cells for that user become the `--as` user; audit cells
   too. Warning `user-skipped` with the count.

Source users that were active stay active only when they map to an
existing active SalesCompel user. The report lists every created user so
the administrator can decide whom to activate.

Owner and audit columns then resolve through the ID map like any reference.
An owner that resolves to a queue goes to the `--as` user (see natural-key
objects). A blank `CreatedById` or `LastModifiedById` falls back to the
`--as` user; a blank `CreatedDate` falls back to the load time.

## Files and notes

SalesCompel has no file objects today. This plan adds them, with storage,
REST access and a read-only place in the app, because loaded files nobody can
open aren't loaded.

### Objects

| Object | Prefix | Key fields | Notes |
| --- | --- | --- | --- |
| Attachment | 00P | `ParentId` (polymorphic), `Name`, `Body` (blob), `BodyLength`, `ContentType`, `Description`, `IsPrivate`, `OwnerId` | Classic attachments. Deleted with the parent. |
| ContentDocument | 069 | `Title`, `LatestPublishedVersionId`, `FileType`, `FileExtension`, `ContentSize`, `OwnerId`, `ParentId` (library, stored only) | Created automatically for a ContentVersion insert without `ContentDocumentId`, as in Salesforce. |
| ContentVersion | 068 | `ContentDocumentId`, `VersionData` (blob), `Title`, `PathOnClient`, `FileType`, `FileExtension`, `ContentSize`, `Checksum` (MD5, as Salesforce reports it), `VersionNumber`, `IsLatest`, `ReasonForChange`, `ContentUrl` (links), `FirstPublishLocationId`, `OwnerId` | Enhanced notes are versions with `FileType` `SNOTE`. |
| ContentDocumentLink | 06A | `ContentDocumentId`, `LinkedEntityId` (polymorphic), `ShareType` (V, C, I), `Visibility` | Created for the owner and `FirstPublishLocationId` on a new document, as in Salesforce. `ShareType` is stored; access follows the linked record's sharing, and stricter `ShareType` semantics are a gap. |
| ContentNote | — | `Title`, `Content` | Not a separate table: a SOQL/REST view over SNOTE versions is a gap; notes are readable as ContentVersion and in the app. |

Classic `Note` (prefix 002) is Plan 40's object. When it exists in the
catalog, its rows load like any polymorphic-parent object; this plan's
acceptance covers it only if Plan 40 has merged first, and otherwise records
the gap.

### Storage

Blobs live in a new tenant-scoped store, `sc_files.blobs` keyed by
`(tenant_id, sha256)` with chunked content, following Plan 32's
`bulkstore` design (Postgres behind an interface; S3 is the same recorded
follow-up). File records point at a blob by hash, so a file referenced by
several versions or attachments is stored once. Blobs with no referencing
record are removed by a housekeeping pass after the referencing record is
permanently deleted (not while it's in the recycle bin).

### API

- Describe, SOQL, REST read, update and delete for the four objects, with
  sharing derived from the parent (Attachment) or linked records
  (ContentDocument, ContentVersion through their links).
- `GET /services/data/vXX.X/sobjects/Attachment/{id}/Body` and
  `.../ContentVersion/{id}/VersionData` stream the binary with its content
  type, as Salesforce does.
- REST create of Attachment and ContentVersion with a base64 `Body` /
  `VersionData` in JSON, as JSforce and simple-salesforce send it.
  Multipart create is a gap.
- Bulk API rows for these objects work for the non-blob fields; blob
  columns in Bulk are refused as Salesforce refuses them.
- Every endpoint goes into `api/candidate-openapi.yaml` with `x-source`
  provenance.

### App

A **Notes & Attachments** related list on record pages (Account, Contact,
Lead, Opportunity, Campaign, custom objects) lists the record's attachments,
linked files and enhanced notes with name, type, size, owner and date, and
downloads on click. An enhanced note opens in a read-only view of its text.
Upload and edit in the app are a recorded follow-up. Labels go through the
catalogs; the list follows `docs/ui-ux.md`.

### Loading files

In the `files` phase, after all records (parents must exist):

1. Attachment rows, with `ParentId` resolved like any reference. The binary
   comes from `Attachments/<Id>` in an export or `files/<sha256>` via
   `SalesCompelFileSha256` in a bundle (the Plan 44 conventions).
2. ContentVersion rows grouped by `ContentDocumentId`, oldest version first.
   The first version creates the document **with the source document ID**
   (same ID rules), so links and URLs that name the document keep working.
   Plan 47 extracts only the latest version; a Data Export may include all.
3. ContentDocumentLink rows, `LinkedEntityId` resolved like any reference.
   Links that already exist (the owner's automatic link) count as already
   loaded. A link whose entity didn't load is `reference-unresolved`.

A row whose binary is missing fails with `file-missing` (the dry run already
blocks on it, so this happens only with `--accept-blockers`). Hashes are
checked while the binary streams into the store; a mismatch fails the row
with `file-corrupt`.

## Values and audit fields

- Cells convert with the Plan 32 CSV rules (`bulk.CellToValue`), which
  already follow the Salesforce CSV conventions the dry run checks. A value
  that doesn't convert fails the row with Salesforce's code and message, as a
  Bulk ingest row would.
- Formula and roll-up columns are ignored (the dry run reported
  `computed-value-dropped`); SalesCompel's own derived fields compute as
  usual.
- `SystemModstamp`, `LastViewedDate`, `LastReferencedDate`, `IsDeleted` and
  other read-only system columns are ignored.
- Columns the target lacks are ignored (the dry run reported `field-absent`
  as a blocker).
- The four audit columns are written from the source as described under
  Load mode.

## Reports

`--out` holds:

- `dry-run/report.json` and `report.md`: the dry run as Plan 44 writes it.
- `load-report.json`: format `salescompel-load-report`, version 1. The run
  ID, input hash, source org, tenant, `--as` user, timestamps, accepted
  blocker counts, phase states, and per object and pass: input rows,
  loaded, already loaded, skipped (by reason), failed (by code), remapped
  IDs (by reason), unresolved references (by field), created and placeholder
  users, files and bytes stored, side effects deferred and run. Counts per
  object add up to its input row count (a test checks it).
- `load-report.md`: the same for people, leading with failures and
  warnings, then the list of created users to review, then counts.
- `errors/<Object>.csv`: one line per failed or skipped row: row number,
  source ID, code, message, and the field names involved. **No record
  values**, like the dry-run report; the operator has the input already.

The reports are rewritten at the end of each phase, so `--status` and a
crashed run still have up-to-date counts.

## Storage changes

One forward-only migration (number at merge time):

- `sc_load.runs`: tenant, ID, input hash, source org, `--as` user, options,
  accepted blocker counts, phase, state (`running`, `complete`,
  `abandoned`), timestamps. Partial unique index: one non-final run per
  tenant.
- `sc_load.steps`: run, phase, object, pass, checkpoint row, counts.
- `sc_load.id_map` as described.
- `sc_load.row_outcomes`: run, object, row number, outcome, code, fields
  (written for failures and skips only, so the error files can be rebuilt
  on resume).
- `sc_files.blobs` (+ chunks), and the record tables for Attachment,
  ContentDocument, ContentVersion and ContentDocumentLink, seeded into the
  catalog the way Plan 37 to 41 objects are.

All tables carry `tenant_id` with row-level security, and the upgrade test
covers the migration.

## Code structure

| Package | Content |
| --- | --- |
| `internal/load` (new) | Run lifecycle, the plan (graph, order, deferred fields), the streaming chunk loop, reference resolution, user mapping, files phase, reports |
| `internal/records` | Load mode on the principal; `Id`/audit/inactive-owner relaxations; hook load declarations and the `derived` phase entry points; file objects' hooks (auto document and links, blob reference) |
| `internal/files` (new) | Blob store interface and Postgres store, streaming hash check, housekeeping |
| `internal/metadata` | Seeds for the file objects; prefix adoption for custom objects |
| `internal/platform` | Store methods for the load (operator transaction helpers, catalog reload after metadata, run locking); REST blob endpoints and base64 create |
| `internal/dryrun` | `id-column-missing` check; codes shared with the load report |
| `internal/bundle` | Optional `source.orgId` manifest key |
| `internal/extract` | Writes `source.orgId` (one query; Plan 47's extractor) |
| `cmd/salescompel` | `import load` flags, progress lines, exit codes |
| `web/src` | Notes & Attachments related list and download |

The builder picks internal names and file split within the 500-line rule.

## Task 1: observation

Under `CLEAN_ROOM.md`, on the reference trial org when a session is
available (otherwise documentation, logged as a gap):

- Insert records with `CreatedDate`/`CreatedById` set, as a user with "Set
  Audit Fields upon Record Creation", and record which fields are accepted,
  what `SystemModstamp` becomes, and the error without the permission.
- Assign an inactive owner with and without "Update Records with Inactive
  Owners".
- Insert a ContentVersion without `ContentDocumentId` and record the
  document and links Salesforce creates; record `Checksum`, `FileType` for a
  note, and the `VersionData` and `Body` download responses.
- Insert an opportunity and record the `OpportunityHistory` rows created;
  insert a campaign and record its default member statuses.
- Record the key prefixes of the standard objects SalesCompel has, to pin
  the prefix test.

## Acceptance

Unit and database tests cover the plan builder (orders, deferrals,
unbreakable cycles), reference resolution, ID rules and prefix adoption,
user mapping, each hook's load declaration, the derived phase, file
storage and dedupe, and the report arithmetic.

CI acceptance steps (run in CI only, AGENTS.md), on fixtures in
`compat/fixtures/plan-45/`, synthetic, no real identifiers:

| Step | What it proves |
| --- | --- |
| `import/load-clean` | A Data Export fixture with users (one inactive, one unknown owner), self-referencing accounts, contacts, opportunities with line items and history, a campaign with statuses and members, a custom object with a source prefix, attachments, files with two versions and links, and enhanced notes loads with exit 0. Then JSforce reads records **by their source IDs**, checks audit dates, owners (including the inactive one), parent links, no generated history or default statuses beyond the source's, totals equal to the source's, and downloads a file whose bytes hash to the source's. |
| `import/load-crash` | The loader is killed with SIGKILL after its progress line reports a set number of committed chunks in the records phase, and again during the files phase; each rerun resumes (the report shows resumed steps) and ends with exit 0 and the same counts as `load-clean`. |
| `import/load-rerun` | Running the same command again after completion exits 0 with every row "already loaded" and no new rows in any table; running it with a second export of the same org (one new account, the rest the same) adds exactly one record. |
| `import/load-refusals` | Invalid input exits 3, blocked exits 2 without `--accept-blockers`, a different input during an unfinished run exits 5, and nothing is written in each case. |
| `import/files-rest` | JSforce and simple-salesforce create an Attachment and a ContentVersion with base64, query them, and download the bodies. |

A database test asserts that no load path writes outbox events, and another
asserts each object's counts add up to its input rows.

## Documentation

- `docs/compat/plan-45-data-load.md`: observation, decisions (D45-xx), the
  hook load table as built, gaps (G45-xx), evidence.
- `docs/migration/load.md`: running a load, reading the report and error
  files, resuming, the users mapping file, what to do with created users.
- `docs/migration/dry-run-codes.md` gains the new codes; a test checks every
  code has a section.
- The roadmap gets an implementation record for Plan 45; `docs/paths`
  records the Note handoff with Plan 40.

## Left to the builder

- Internal types, names and file split.
- Chunk size tuning (200 is the starting point, as in Plan 32).
- How the ID map is cached in process during a step (it must stay
  correct when the cache misses; the database is the authority).
- The exact message text for each code, in the project's documentation
  style.
- Whether `references` updates batch several rows per statement.

## Designer's calls to check

1. CLI only (`salescompel import load`), no web page to run a load.
2. Source IDs become SalesCompel record IDs when the prefix matches and the
   ID is free; custom objects adopt the source prefix when they have no
   records; otherwise IDs are remapped and reported. Old-ID translation for
   remapped rows is a gap.
3. A rerun skips already-loaded rows; it never updates them (no deltas).
4. Objects without a source `Id` column are refused, since they can't be
   made idempotent.
5. Unmatched source users are created inactive with no login; matched by
   username, then unique email; a mapping file overrides. Queues as owners
   map to the `--as` user.
6. Audit fields come from the source ("Set Audit Fields" behavior);
   provenance lives in the ID map and run tables, not in extra record
   columns.
7. Each hook declares keep, skip or defer; history rows, default campaign
   statuses and quote line mirroring are skipped; totals are deferred and
   recomputed once per parent.
8. Unresolved nillable references are nulled with a warning; unresolved
   required references fail the row.
9. Plan 45 adds Attachment, ContentDocument, ContentVersion and
   ContentDocumentLink with blob storage, blob download, base64 REST
   create and a read-only Notes & Attachments related list. Classic `Note`
   stays with Plan 40; enhanced notes come through ContentVersion.
10. A blocked dry run needs `--accept-blockers`; invalid input never loads.
11. Exit codes 0, 4, 2, 3, 5 and 1.
12. The load deploys the input's metadata first unless `--skip-metadata`.
