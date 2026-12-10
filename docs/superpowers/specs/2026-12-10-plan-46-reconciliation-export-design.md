# Plan 46 — Reconciliation and export: design

Issue: [#36](https://github.com/occupysaas/salescompel/issues/36).
Brief: [docs/paths/plan-46-reconciliation-export.md](../../paths/plan-46-reconciliation-export.md).
Roadmap: §3, Plan 46; the 2026-10-14 compatibility roadmap, "Import
procedure", step 7, and "Retain a portable SalesCompel export to prevent new
lock-in". Status: written 2026-12-10. The maintainer chose the in-process
export (approach 1 below); every other call is the designer's and is listed
at the end.

## Intent

Plan 45 loads a Salesforce export into a tenant and says what it did. Plan 46
gives the operator two more things:

1. **Proof that the load is right.** `salescompel import reconcile` compares
   the input with what the tenant now holds, record by record: counts, a
   canonical hash of each record's field values, relationships, ownership and
   file contents. Every difference is either **explained** by a documented
   load rule (a failed row, a remapped ID, a reference whose target was never
   in the input, a user who mapped to someone else, a column the load
   ignores, a change made after the load) or it is **unexplained**. The goal
   is zero unexplained differences on the fixture org, and the command's exit
   code says so.
2. **A way out.** `salescompel export --tenant` writes the tenant's data,
   metadata and files as a bundle v1, the same format `extract` writes from
   Salesforce and `import load` reads. A team that moves to SalesCompel can
   always leave again, or move to a second SalesCompel, without anything
   SalesCompel-specific in between.

The end-to-end proof joins them: load the fixture, reconcile (zero
unexplained), export, load the export into a clean tenant, reconcile again
(zero unexplained).

## Goals

- `import reconcile` reads the same inputs as `import dry-run` and
  `import load`, finds the load that consumed them, and compares every input
  row with its record in the tenant.
- The checks: per-object counts, per-record field hashes over the comparable
  fields, reference fields (relationships), `OwnerId` and the audit user
  fields (ownership), and file bytes (Attachment and ContentVersion bodies by
  SHA-256, and `ContentVersion.Checksum`).
- Every difference carries a code. Codes are either explained (named load
  rule) or unexplained. The report counts both; the exit code is 0 only when
  nothing is unexplained.
- Derived values (opportunity amounts from line items, campaign totals) are
  compared, not trusted: SalesCompel's own computation must equal the
  source's value, or a missing child row must explain the difference.
- `export --tenant` writes a bundle v1 with `source.kind` `salescompel`, by
  running the Plan 47 extractor in process against the tenant's own API.
- Reconcile also checks an export against the tenant it came from (the
  **export check**), so a bundle can be shown complete before anyone relies
  on it.
- Plan 47's file path, which waited for Plan 45 (G47-05, G47-11), is now
  exercised against SalesCompel and those gaps close.

## Non-goals

- Deltas, incremental sync and cutover (roadmap §5; the brief).
- Reconciling permissions, sharing and representative reports (roadmap
  step 7 lists them; the brief does not). Recorded as follow-ups.
- Repairing differences. Reconcile only reports; the operator fixes the
  source and reruns, or accepts the loss.
- A web page for reconcile or export. Both are operator commands, like the
  rest of `import`.
- A second export format. The bundle v1 is the portable format.
- Exporting what the API can't show: passwords, login methods, OAuth
  tokens and secrets (never), recycle-bin rows, and load provenance (the ID
  map). Each one gets a sentence in the guide; the last two are gaps.

## Anti-goals (a failure even if it technically works)

- **A difference that is "explained" by a guess.** Every explained code
  names one documented load rule that the reconciler re-derives from the
  input, the ID map and the run. If the rule would not have produced the
  value found, the difference is unexplained.
- **Values in the report.** Like the dry run and the load, reports hold
  counts, row numbers, IDs, codes and field names, never record values.
- **A credential that outlives the export or leaves the process.** The
  export's session is never printed, never written to disk, never reachable
  over a network, and is revoked when the command ends, on success or error.
- **A second read path for export.** Export reads through the same API
  handler and the same extractor code as a network extract, so the two
  can't drift.
- **Unbounded memory.** Inputs and tenant rows stream in chunks; memory is
  bounded by chunk size, not by object size.
- **A write.** Reconcile writes nothing to the database. Export writes
  nothing except its short-lived session.

## Constraints

- `CLEAN_ROOM.md`: no Salesforce tool source. This plan needs little new
  observation (see Task 1).
- No source file over 500 lines; tests follow AGENTS.md (no wall-clock
  limits; acceptance in CI only).
- The bundle format stays version 1. `source.kind` `salescompel` is already
  allowed.
- No migration is expected. If the builder finds one is needed, it is
  forward-only with an upgrade test, numbered at merge time.
- No new HTTP endpoints, so no OpenAPI change.

## Approaches

**Export** (the maintainer's choice, 2026-12-10):

1. **In-process extract (chosen).** `salescompel export` builds the platform
   HTTP handler in the same process, signs in an administrator for the
   length of the run, and hands the Plan 47 extractor an `http.Client`
   whose transport calls the handler directly. One read path, no server, no
   token for the operator to handle. It's not one database snapshot: a
   write during the export can land in some objects and not others.
   Reconcile's export check shows when that happened.
2. Direct database exporter in one snapshot transaction. Consistent, but a
   second read path that has to keep pace with the API's value formats and
   visibility rules.
3. Documentation only: point `extract` at a running server. Cheapest, but
   needs a server and a token, and labels the bundle `salesforce`.

**Reconcile** (designer's call):

1. **Re-derive the expected record (chosen).** For each input row, apply the
   load's rules (value conversion, the ID map, user mapping, ignored
   columns, the acting-user fallbacks) to compute what the record should
   hold, then compare with what it does hold. A difference is explained only
   when a named rule accounts for it.
2. Trust the load's own counts and warnings. Cheap, but it checks the loader
   against itself and can't catch a record that changed later or a rule that
   was applied wrongly. The load also keeps per-row outcomes only for failed
   and skipped rows, not for each warning.
3. Compare through a fresh export of the tenant. Uniform, but it needs the
   export first and loses the ID map, which is what explains remapped IDs.

## Export

```text
salescompel export --tenant <tenant> --out <dir> [--as <username>]
    [--objects A,B] [--no-data] [--no-metadata] [--no-files] [--force]
```

- It opens the store the way `serve` does (`DATABASE_URL`), so tenant
  isolation and permission checks are exactly the served ones.
- `--as` names an active user of the tenant who has `ViewAllData` (or
  `ModifyAllData`). Default: the tenant's first active System
  Administrator, as `import load` picks it. Anyone else is refused before
  anything is read, because a narrower user would export a silently partial
  bundle (G47-13).
- It issues an access token for that user through the built-in
  `PlatformCLI` client with a short lifetime, keeps it in memory, and
  revokes it with `RevokeToken` when the command ends.
- The extractor's client points at a fixed internal base URL that is never
  dialed; the transport serves every request with the in-process handler.
- `extract.Options` gains the source kind, so the manifest says
  `salescompel`. Org ID and edition come from the tenant's `Organization`
  row, as they do for Salesforce.
- Flags other than `--tenant` and `--as` mean what they mean for `extract`;
  output, progress lines, the summary and exit codes are `extract`'s.
- Recycle-bin rows are not exported (the extractor queries, it does not
  `queryAll`). The guide says so.

### What a SalesCompel export contains

Task 1 records it object by object and metadata type by type. Whatever the
tenant holds that the export misses (an object that is not queryable, a
setting with no metadata type, list views, reports or dashboards if their
types are not retrievable) is a gap with a number, or is fixed in this plan
if the fix is small. The guide lists these gaps first.

## Reconcile

```text
salescompel import reconcile --tenant <tenant> [--source-org <id>]
    [--metadata <zip>] [--run <id>] [--out <dir>] [--force]
    [--namespace <ns>] [--max-entry-size <bytes>] <input> [<input> ...]
```

- Inputs and `--metadata`, `--namespace`, `--max-entry-size`,
  `--source-org` mean what they mean for `import load`; the source org is
  resolved the same way (flag, manifest, `Organization.csv`, `unknown`).
- The load's input hash covers the metadata ZIP and the inputs' resolved
  paths, so reconcile is run with the same input arguments as the load.
  When the inputs have moved since (another machine, a copied export),
  `--run <id>` (from `import load --status`) names the load run instead.
  That run must be complete and in the tenant; if its input hash differs,
  the report carries an `input-hash-differs` note (not a difference), since
  every row is compared anyway.
- It uses the operator connection (`MIGRATION_DATABASE_URL`), like the other
  `import` commands, and reads in short transactions. It writes nothing to
  the database.
- `--out` (default `./reconcile-report`) receives the reports. `--force`
  overwrites an existing report folder.

### Modes

- **Load check.** `--run` names a complete load run, or the input hash
  matches a **complete** load run in the tenant. A load check always wins
  over an export check. The ID map for the run's source org maps source IDs to records;
  the run supplies the acting user and its finish time.
- **Export check.** No load run matches, and the input's source org is the
  tenant's own org ID (an export of this tenant). The mapping is identity (source ID = record ID);
  the reference time is the manifest's `createdAt`.
- Otherwise reconcile exits 5: there is nothing to compare against (no load
  of this input, or the load is unfinished; `import load --status` says
  which).

### What is compared

For each object in the input, rows are streamed in input order and numbered
from 1, as the load numbers them. Each row ends as exactly one of:

| Outcome | Meaning |
| --- | --- |
| `matched` | The record exists and every comparable field matches the expected value. |
| `differs` | The record exists; one or more fields differ. Each field difference has its own code. |
| `absent` | No live record. Explained when the run's row outcome is a failure or skip (code copied from the load), the source row was deleted (`source-deleted`), or the record is in the recycle bin (`deleted-after-load` / `deleted-after-export`, also listed with the changed records); otherwise `record-missing`. |
| `not-compared` | Objects the load does not load as records (Organization; natural-key objects: Profile, UserRole, Group, RecordType, standard Pricebook2) are checked only for a mapping, not for values. |

Counts add up to the input rows per object (a test checks it).

Then the other direction: records that map to this source org (load check)
or that exist in the tenant (export check) but are not in the input:

- load check: only ID map rows of objects this input compares by value
  are considered. Users (checked by mapping), natural-key objects and the
  aliases table (`sc_load.id_alias`: queues, skipped users, unmatched
  profiles) are never extras. A mapped record from another input of the
  same source org:
  `other-input` (info, explained). A mapped record that no longer exists:
  `deleted-after-load` (explained) when it's in the recycle bin, otherwise
  `record-missing` (unexplained).
- export check: a record of an exported object that the bundle lacks is
  `changed-after-export` when its `SystemModstamp` is at or after the
  manifest's `createdAt` (one-second precision), otherwise
  `record-not-exported` (unexplained). `SystemModstamp` is used, not
  `CreatedDate`, because loaded records keep the source's `CreatedDate`.
  A record the export missed and that was edited after it is wrongly
  explained; that is gap G46-xx, and the guide says to export from a quiet
  tenant. A queryable
  object with rows and no CSV, not named in the manifest's `inaccessible`,
  is `object-not-exported` (unexplained).

### The expected record

For each comparable field the reconciler computes the expected value from
the cell, the way the load would:

| Field kind | Expected value | Explained codes |
| --- | --- | --- |
| Plain value | the cell converted with the Plan 32 CSV rules, as the load converts it | — |
| Lookup, master-detail, polymorphic | the ID map's target for the cell's source ID; null when unmapped and nillable | `reference-unresolved` (target never loaded) |
| `OwnerId` | the mapped user; the acting user when the source user was skipped, is a queue, or is unmapped | `user-skipped`, `owner-queue-mapped`, `owner-substituted` |
| `CreatedById`, `LastModifiedById` | as `OwnerId`; blank cell gives the acting user | `audit-user-substituted` |
| `CreatedDate`, `LastModifiedDate` | the cell; blank cell is not compared | — |
| `Id` | the ID map's target; a target that is not the source ID | `id-remapped` (explained, counted) |
| Derived (opportunity amount from line items, campaign totals, quote totals) | the cell, compared with SalesCompel's computed value | `derived-child-missing` when a child row of that parent is `absent` with an explained code; otherwise `derived-differs` (unexplained) |
| Stage-derived (`Probability`, `ForecastCategoryName`, `IsClosed`, `IsWon`) | the cell when set; blank cell is not compared | — |
| Known load-rule gaps (`CampaignMember.FirstRespondedDate`, G45-15; and any other the builder finds documented in `plan-45-data-load.md`) | not compared | `load-gap` with the gap number |
| Ignored by the load (formula, roll-up, read-only system columns, columns the target lacks) | not compared; listed per object in the report | — |

A record changed after the load (load check: `SystemModstamp` later than the
run's finish) or after the export (export check: later than `createdAt`)
reports its field differences as `changed-after-load` /
`changed-after-export` (explained) instead of the codes above. The report
lists these records separately, since the operator may want to look.

Any other difference is `value-differs` (unexplained) and names the field.

### Canonical values and hashes

Values are compared in a canonical text form per field type, so that two
equal values always compare equal whatever their CSV spelling:

- text, picklist, textarea: exact, with `\r\n` read as `\n`;
- multi-select picklist: values sorted, joined with `;`;
- number, currency, percent: decimal, trailing zeros removed, at the
  field's scale;
- boolean: `true` / `false`;
- date: `YYYY-MM-DD`; datetime: UTC, millisecond precision;
- ID: 18-character form;
- empty and null are the same.

A record's **hash** is SHA-256 over its comparable fields sorted by name,
each as `name`, a unit separator, the canonical value and a record
separator. The expected hash and the actual hash are compared first; only a
mismatch costs a field-by-field comparison. The report also gives each
object a **digest**: SHA-256 over the sorted record hashes of its matched
records, so two reconcile runs (or a tenant and its export) can be compared
at a glance.

### Users and files

- **Users** are checked by mapping, not by value, since the load changes
  them on purpose (inactive, suffixed usernames, mapped profiles): every
  source user is mapped to an existing user, created, a placeholder, or
  skipped. A user with none of these is `user-unmapped` (unexplained). In an
  export check, users compare by value like any object.
- **Files**: for each Attachment and ContentVersion row the stored blob's
  SHA-256 must equal the input binary's (`file-differs`, unexplained), and
  `ContentVersion.Checksum` must be the MD5 of the stored bytes. Blob bytes
  are hashed while streaming, never held whole.

### Reports and exit codes

`--out` holds:

- `reconcile-report.json`: format `salescompel-reconcile-report`, version 1.
  Mode, tenant, source org, input hash, run ID (load check), reference time,
  timestamps, and per object: input rows, matched, differs, absent,
  not-compared, extras, differences by code (with explained or
  unexplained), ignored columns, the digest, and the first five row numbers
  per code. Totals for explained and unexplained.
- `reconcile-report.md`: the same for people, leading with unexplained
  differences, then records changed since the load or export, then explained
  differences by code, then counts.
- `differences/<Object>.csv`: one line per difference: `Row`, `SourceId`,
  `TargetId`, `Code`, `Explained`, `Fields`. No values.

| Code | Meaning |
| --- | --- |
| 0 | Reconciled: no unexplained differences |
| 4 | Unexplained differences (see the report) |
| 5 | Nothing to compare against: no complete load of this input, and the input is not an export of this tenant |
| 3 | The input is invalid (as the dry run decides) |
| 1 | Could not run (flags, database, tenant, `--out`) |

The new codes join `docs/migration/dry-run-codes.md` (or a sibling page if
the builder judges that page too long), and the existing test that every
code has a section covers them.

### Org IDs across servers

A tenant's org ID depends only on its tenant name
(`internal/migration/migrations/0008_sharing.sql`), so an export of `acme`
on one server loaded into `acme` on another has the target's own org ID as
its source org. The load check still wins (a complete run matches), so
reconcile behaves correctly; the ID-map key collision this allows is
recorded as a gap, not changed here.

## Code structure

| Package | Content |
| --- | --- |
| `internal/reconcile` (new) | Modes, the expected-record rules, canonical values and hashes, the comparison loop, the reverse pass, reports |
| `internal/load` | Small exports the reconciler needs (ID map and alias lookups, the run, row outcomes, the ignored-column rules), so the rules are shared, not copied |
| `internal/extract` | Source kind in `Options`; nothing else changes |
| `internal/platform` | In-process transport for the handler; issue and revoke the export session; reconcile store helpers |
| `cmd/salescompel` | `export` and `import reconcile` commands |

The builder picks internal names and file split within the 500-line rule.

## Task 1: observation

1. Review Salesforce release notes since Plan 45 for changes to Data Export
   or audit-field rules (log a gap if they can't be read).
2. Run `extract` (and, once it exists, `export`) against a candidate tenant
   loaded with the Plan 45 fixture, and record what the bundle holds versus
   what the tenant holds, by object and metadata type. That inventory is the
   "What a SalesCompel export contains" section of the compatibility page.
3. No trial-org probing is needed: the value conventions come from Plans 32,
   44 and 45's observations. If the builder finds one they need and it was
   not observed, it is logged as a gap, not blocking.

## Acceptance

Unit and database tests: canonical values per type, record hashes and
digests, each expected-value rule and its explained code, the
`value-differs` fallback, both modes and the exit-5 case, count arithmetic,
the reverse pass, file hashing, the export session's revocation (also on
error), and the export refusing a user without `ViewAllData`.

CI acceptance steps (CI only, AGENTS.md), on the Plan 45 fixtures in
`compat/fixtures/plan-45/`:

| Step | What it proves |
| --- | --- |
| `import/reconcile-clean` | After the `load-clean` fixture loads, reconcile exits 0 with zero unexplained differences, and every explained code the fixture triggers is listed with its count. Then one field is changed through JSforce and one record is deleted and purged directly in the database: reconcile exits 4, reports exactly the deleted record as `record-missing` and the changed field as `changed-after-load` (explained), and names no values. |
| `import/export-roundtrip` | `export` of the loaded tenant writes a bundle with `source.kind` `salescompel`, files included; the export check against that tenant exits 0. The bundle's dry run is not invalid; `import load` puts it into a fresh tenant; reconcile against the fresh tenant exits 0; JSforce reads the same records by ID from both tenants with equal values, and a file downloads with the same bytes. |
| `import/export-refusals` | A user without `ViewAllData` is refused before anything is written; the export session no longer works after the command ends. |

The Plan 47 step `import/extract-salescompel` now includes files.

## Documentation

- `docs/compat/plan-46-reconciliation-export.md`: Task 1 inventory,
  decisions (D46-xx), gaps (G46-xx), evidence (CI run).
- `docs/migration/reconcile.md`: running reconcile, the two modes, reading
  the report, every code and what to do about it.
- `docs/migration/export.md`: running an export, what it holds and what it
  doesn't (gaps first), and reloading it into another SalesCompel.
- `docs/migration/README.md`, `load.md` and `extract.md` link the new pages;
  `docs/compat/plan-47-connected-extraction.md` closes G47-05 and G47-11.
- The roadmap gets an implementation record for Plan 46.

## Left to the builder

- Internal types, names and file split.
- Chunk size and how tenant rows are fetched per chunk.
- How the reverse pass tracks seen IDs within bounded memory (a temporary
  table is fine).
- Whether the per-object digest also covers `differs` records.
- Message text for each code.

## Designer's calls to check

1. Reconcile re-derives each expected record from the load's rules; it does
   not trust the load's counts.
2. Two modes: load check (needs a complete load run of the same input) and
   export check (input's source org is the tenant's own org ID). Anything
   else exits 5.
3. Changes made after the load or export are explained, listed separately,
   and don't fail the reconcile; a purged record does.
4. Derived values are compared with the source; a missing child explains a
   difference, nothing else does.
5. Users are checked by mapping in a load check, by value in an export
   check.
6. Export needs a user with `ViewAllData`; the default is the first active
   System Administrator.
7. Export leaves out recycle-bin rows and load provenance (gaps), and never
   includes credentials.
8. Exit codes 0, 4, 5, 3, 1; reports never contain values.
9. No migration and no new endpoints.
10. Reconcile takes `--metadata` and `--run`, since the load's input hash
    depends on paths; a load check always wins over an export check.
11. A record in the recycle bin is explained (`deleted-after-load` /
    `deleted-after-export`); a purged one is not.
12. The export check uses `SystemModstamp` to tell records added after the
    export; its false-pass case is a gap.
13. The reverse pass ignores users, natural-key objects and aliases.
