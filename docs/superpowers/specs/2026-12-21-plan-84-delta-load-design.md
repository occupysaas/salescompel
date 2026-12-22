# Plan 84 — Delta load: design

Issue: [#146](https://github.com/occupysaas/salescompel/issues/146).
Brief: [docs/paths/plan-84-delta-load.md](../../paths/plan-84-delta-load.md).
Roadmap: §5 item 5 ([#89](https://github.com/occupysaas/salescompel/issues/89)),
scheduled by the [2026-12-15 cutover design](2026-12-15-sales-cutover-paths-design.md).
Needs Plan 83 (delta extraction, merged 2026-12-22 in
[#172](https://github.com/occupysaas/salescompel/pull/172)). Status: written
2026-12-21. The maintainer left every choice to the designer, so each decision
below is the designer's call; they are listed at the end for review.

## Intent

A team loaded a full Salesforce bundle into a tenant days ago. Salesforce kept
running in the meantime. On cutover weekend they freeze Salesforce, run
`salescompel extract --since ./base-bundle`, and then run one more command:

```sh
salescompel import load --tenant acme ./delta-1
```

The tenant then holds what Salesforce holds. Changed records are updated, new
records are inserted, deleted records are in the recycle bin, and files and
links follow. Record IDs, owners and audit dates are kept as the full load
keeps them. `salescompel import reconcile` then confirms the tenant equals
base plus delta.

Today the only way to take in later changes is a new tenant and a full
reload, because a rerun of `import load` skips every row it loaded before
(D45-03) and refuses a delta bundle outright.

One rule matters more than the rest. If someone edited a record in SalesCompel
after the base load (a test edit during a rehearsal, an early user), the
delta never overwrites that edit silently. The load keeps the SalesCompel
version, names the record in its report and exits 4. The operator decides,
and can rerun with `--on-conflict overwrite`.

## Goals

- `import load` accepts a delta bundle (Plan 83 format 1.1) for the tenant
  that holds its base. It applies the changed, new and deleted records in
  dependency order, then files, links and derived values.
- Deltas apply in order: the load refuses a delta whose base isn't the
  tenant's last completed load from that source org.
- The ID map is used across loads, so a delta's references to rows remapped
  by an earlier load resolve. This also closes G45-05: the old-ID lookup for
  remapped rows.
- Records changed in SalesCompel since the load last wrote them are detected
  and reported. They are kept unless `--on-conflict overwrite` is given.
- Deletions go to the recycle bin, so they can be restored.
- What a delta says it could not cover (Plan 83's deletion gaps) is carried
  into the load report and reconcile, never dropped.
- `import reconcile` checks a delta against the tenant. With the bundles it
  continues, it also checks the combined base-plus-delta view.
- Stop and resume work as for a full load.

## Non-goals

- Two-way sync, or running SalesCompel and Salesforce side by side longer than
  a cutover (brief, out of scope).
- Field-by-field merge of a record changed on both sides.
- Updating existing users from a delta. New users are created or mapped as in
  Plan 45; changes to a user that is already mapped are reported, not applied
  (G84-03).
- A web page for loads (G45-11 stands).
- Loading a delta into a tenant that never had its base loaded. Load the full
  bundle there instead.

## Anti-goals (a failure even if it technically works)

- A SalesCompel edit overwritten without a report line naming the record.
- A record deleted in Salesforce left in the tenant without a report line, or
  a record deleted in the tenant that Salesforce still has.
- A delta applied out of order, or twice, so an older value lands on top of a
  newer one.
- Automation (workflow, flows, assignment rules, duplicate rules) firing
  because a load now updates and deletes. Load mode already turns these off;
  the update and delete paths keep it that way.
- Plan 83's 15-minute overlap producing conflicts: a repeated row that matches
  the tenant changes nothing and is never reported as a conflict.

## Constraints

- Clean room (CLEAN_ROOM.md): Salesforce behavior comes from observation or
  public documentation only.
- No source file over 500 lines.
- The one migration this needs takes its number at merge time
  (CONTRIBUTING.md, "Migration numbers").
- No timing assertions in tests (AGENTS.md).
- Plan 78 (person accounts) is in progress. Person account rows in a delta go
  through the same write path the full load uses; if Plan 78 merges first, its
  load code is extended, not duplicated.

## Approaches

Three ways to apply a delta were considered.

1. **Apply the delta in place, in load mode (chosen).** The delta becomes a
   new load run in the existing pipeline. The records phase gains an update
   path and a delete path next to its insert path. References, files and the
   derived recompute run as they do now, over what the delta touched. This
   reuses load mode's relaxations, hook behaviors, the ID map, resume and the
   reports. It costs a change to the records phase and a per-record stamp to
   detect SalesCompel edits.
2. **Merge base and delta into one virtual bundle and reload.** Simple to
   reason about, but a reload of everything still meets every record already
   in the tenant. It needs the same update path anyway, and it is slow on the
   weekend when time matters most.
3. **A separate "apply delta" command over the REST/Bulk APIs.** It would run
   with normal permissions and automation, so audit fields, inactive owners
   and history rows would not survive. It would duplicate the ID map logic
   outside `internal/load`.

Approach 1 is the only one that keeps Plan 45's guarantees (same IDs, audit
dates, no automation) without loading everything again.

## Command

`salescompel import load` takes a delta bundle with the same flags as a full
load, plus:

| Flag | Meaning |
| --- | --- |
| `--on-conflict keep` | Default. A record changed in SalesCompel since the load last wrote it is left as it is and reported as `delta-conflict-kept`. |
| `--on-conflict overwrite` | Apply the delta to those records too, and report each as `delta-conflict-overwritten`. |
| `--base-run <run id>` | Name the completed run the delta continues when the tenant can't tell (see "Order"). |

`--status` and `--abandon` work as today. The command prints a one-line
summary of the delta: updated, inserted, deleted, unchanged, conflicts, and
deletions the delta could not list.

## Order

Each completed run records the SHA-256 of its input's `manifest.json` in
`sc_load.runs.options` (key `manifestSha256`; no schema change). Plan 83
writes the base's manifest hash into a delta's `delta.base.manifestSha256`.

Before the dry run, a delta load checks the chain:

- The base hash must equal the hash recorded on the tenant's **last completed
  run** for the delta's source org. If not, the load refuses with exit 3 and
  names both bundles by creation time.
- A delta started from a time (`--since <time>`, no `base`), or a base run
  from before this plan (no recorded hash), needs `--base-run <id>`. The
  operator then asserts the order; the run records it.
- A delta whose own manifest hash is already recorded on a completed run of
  the tenant is refused as already loaded (exit 0, nothing changed). This
  catches running the same delta twice.

A delta loaded into a tenant with an unfinished run follows the existing rule:
exit 5 for another input's unfinished run.

## Run lifecycle

A delta load is a run like any other, with the same phases:

1. `dry-run`: Plan 83's delta classification. Its blockers (a malformed
   `deleted/` file, for example) gate the load as today.
2. `metadata`: a delta carries full metadata (D83-09) and deploys it unless
   `--skip-metadata`.
3. `users`: new source users are mapped or created inactive as in Plan 45.
4. `records`: per object in plan order, the update or insert of each row,
   then the deletions (see below).
5. `references`: deferred lookups of the rows this run wrote.
6. `files`: Attachment, ContentVersion, ContentDocumentLink rows of the delta.
7. `derived`: one recompute per parent the run touched, including parents of
   deleted children.
8. `complete`.

Resume, checkpoints and the tenant lock are unchanged.

## Applying a row

Each data row of a delta is a whole record, as in a full bundle (D83-02). For
each row the records phase looks the source ID up in the ID map:

| Case | Action | Outcome code |
| --- | --- | --- |
| Not mapped | Insert, exactly as a full load does (ID kept or remapped) | `inserted` |
| Mapped, target in the tenant, every column equal | Nothing | `unchanged` |
| Mapped, target changed in SalesCompel since the load wrote it (see "Conflicts") | Keep, or update with `--on-conflict overwrite` | `delta-conflict-kept` / `delta-conflict-overwritten` |
| Mapped, target in the tenant | Update with every writable column of the row | `updated` |
| Mapped, target in the recycle bin | Undelete, then update (an undelete in Salesforce shows up as a change) | `restored` |
| Mapped, target gone and purged | Insert under the target ID | `inserted` |

Update rules:

- An empty cell sets the field to null. A delta row is the whole record, so
  an empty value is the source's value. A full load's insert already reads
  empty as null; the update path must not treat empty as "leave unchanged".
- Load mode on update accepts `LastModifiedDate` and `LastModifiedById` from
  the source, so a report on last-modified dates shows Salesforce's values.
  `CreatedDate` and `CreatedById` are not changed. This is a new load-mode
  relaxation and is added to the list in `internal/records/load_mode.go`.
- Owners, inactive owners and unresolved references follow Plan 45 (D45-05,
  D45-08).
- Hooks keep their declared load behavior on update too: history rows are
  skipped (the delta brings Salesforce's own `OpportunityHistory` rows as
  data), and totals and roll-ups are deferred to the derived phase.
- Deferred lookups of an updated row are set in the references phase as for
  an insert.

## Deletions

For each `deleted/<Object>.csv` row, the load looks up the source ID:

| Case | Action | Outcome code |
| --- | --- | --- |
| Not mapped (never loaded, or loaded and failed) | Nothing | `delete-not-loaded` |
| Mapped, already deleted in the tenant | Nothing | `delete-already-deleted` |
| Mapped, changed in SalesCompel since the load wrote it | Keep, or delete with `--on-conflict overwrite` | `delta-conflict-kept` / `delta-conflict-overwritten` |
| Mapped | Delete into the recycle bin, in load mode | `deleted` |

- Deletes run after every object's updates and inserts, children before
  parents (reverse plan order), so a reparented child is not taken by its old
  parent's cascade.
- A delete cascades as any SalesCompel delete does (Plan 30). Salesforce lists
  the cascaded children in their own `deleted/` files, so they come out as
  `delete-already-deleted`. Task 1 confirms this.
- Delete hooks run in load mode. Derived work they would do (campaign
  recounts, opportunity totals) is deferred to the derived phase.
- Records go to the recycle bin, not hard-deleted, so a wrong delta can be
  undone within the bin's retention. A hard-delete option is not offered.

### What the delta could not list

- Each `delta.deletionGaps` entry becomes a report item
  `delta-deletions-incomplete` for its object (warning, with the reason and
  `availableFrom`). Records deleted in Salesforce may still be in the tenant.
- For an object in `delta.fullObjects` (no modification stamp, copied whole),
  mapped records of that object that are missing from the copy were probably
  deleted. They are listed as `delta-maybe-deleted` and not deleted. The
  operator removes them after checking.
- Objects in `delta.objectSince` need nothing special: their rows are applied
  like any others.

## Conflicts

A record "changed in SalesCompel since the load wrote it" means its
`SystemModstamp` is later than the time the load last wrote it.

- **The stamp.** `sc_load.id_map` gains `written_at timestamptz`. Every load
  write to a mapped record sets it to the record's new `SystemModstamp` in the
  same transaction: the insert, the references phase, the files phase, the
  derived recompute, and a delta's update, restore or delete. `loaded_at`
  keeps its meaning (first load).
- **Backfill.** The migration sets `written_at` to the finishing time of the
  run that wrote the row (`runs.finished_at`). Any later `SystemModstamp`
  means a SalesCompel edit. Rows of unfinished runs keep null, which means "no
  conflict check".
- **What counts.** Any SalesCompel write that moved `SystemModstamp` counts,
  including a roll-up recomputed after a user edited a child. This errs toward
  reporting. Automation does not run in load mode, so the load's own writes
  never count.
- **Repeats.** A row equal to the tenant's values is `unchanged` before the
  conflict check, so Plan 83's overlap and a SalesCompel edit that matches the
  source never raise a conflict.
- **Kept conflicts** are listed in the report and in
  `conflicts/<Object>.csv`: source ID, target ID, the time of the SalesCompel
  edit, and the columns that differ (names only, no values). The run exits 4.
  Rerunning the same delta with `--on-conflict overwrite` is allowed: it opens
  a new run of the same input for the kept rows only.

## The ID map across loads

- Lookup already spans runs (the map is per tenant and source org). A delta
  row whose reference names a source ID loaded by any earlier run resolves to
  its target.
- **G45-05, old-ID lookup:** a remapped row keeps answering to its source ID
  in the API. A REST `GET sobjects/<Object>/<old id>` that finds no record
  looks the ID up in `sc_load.id_map`. If the ID was remapped, the request
  answers 404 `NOT_FOUND` with the message
  `The requested resource does not exist. This record was migrated as <new id>`.
  It does not redirect, because Salesforce never redirects a record ID. The
  load's own references already resolve through the map; this is for
  integrations that stored the old ID.

## Files and links

- A changed Attachment row updates the record and stores the new body if its
  hash changed.
- A ContentVersion row not in the map is a new version: it is inserted with
  its `ContentDocumentId`, and the document's latest version moves (the hook's
  kept behavior). Old versions of a Salesforce source stay out (G83-07).
- ContentDocumentLink rows are applied like records, and their deletions come
  from `deleted/ContentDocumentLink.csv`. Plan 83 asks for links of every
  document, so a new link to an old document arrives.

## Reconcile

`salescompel import reconcile` with a delta:

- **Without `--base`:** it compares each delta row with the tenant, as load
  mode compares a full input. It also checks that each listed deletion is
  absent from the tenant or in the recycle bin. Kept conflicts, `not-loaded`
  deletions and deletion gaps are explained differences, with their codes.
  The reverse check (records in the tenant missing from the input) is skipped,
  since a delta is not a whole org.
- **With `--base <bundle>` (repeatable, oldest first):** it builds the
  combined view: the base, each delta's rows over it by ID, and each delta's
  deletions removed. It then runs the full load-mode comparison, reverse check
  included. This is "the tenant matches base plus delta".
- The chain is checked as the load checks it (manifest hashes in order).

## Storage changes

One migration:

- `ALTER TABLE sc_load.id_map ADD COLUMN written_at timestamptz`, backfilled
  from `sc_load.runs.finished_at`.

`sc_load.row_outcomes.outcome` takes the new codes. The column is text, so no
schema change is needed. Run options gain `manifestSha256`, `delta` and
`onConflict` (jsonb).

## Reports

The load report (Markdown and JSON) gains a delta section: the window, the
base run, and counts of updated, inserted, restored, unchanged, deleted,
`delete-not-loaded`, `delete-already-deleted`, kept and overwritten
conflicts, `delta-maybe-deleted` and the deletion gaps. Exit codes stay those
of D45-11: 0, or 4 when anything was kept, skipped, failed, maybe-deleted or
not listable. Every new code gets a line in `docs/migration/load.md`.

## Code structure

- `internal/load`: `delta.go` (the chain check, run options), `delta_rows.go`
  (the row decision table), `delta_delete.go` (deletions, maybe-deleted),
  `conflict.go` (the stamp and the check). `records.go` routes a delta row to
  the decision table instead of the "already loaded" skip.
- `internal/records`: the load-mode update relaxation for last-modified audit
  fields; a load-mode delete that defers derived work; undelete for load mode.
- `internal/reconcile`: delta mode and the `--base` chain view.
- `internal/platform`: the old-ID 404 message.
- `cmd/salescompel/import_load.go`, `import_reconcile.go`: the flags.

## Task 1: observation

On the reference trial org (expires 2027-01-03), with raw REST requests:

1. Delete an Account that has Contacts and Opportunities. Check that
   `Contact/deleted` and `Opportunity/deleted` list the children.
2. Merge two Accounts. Check what `Account/deleted` and the reparented
   Contacts' `SystemModstamp` show.
3. Undelete a record. Check that its `SystemModstamp` moves, so the next delta
   holds it as a change.
4. Change an Opportunity's stage. Check that the new `OpportunityHistory` row
   is returned by a `SystemModstamp` query.

If the org has expired, the rows are marked `documented` or `assumed` with a
gap each, as Plan 83 did (G83-01).

## Acceptance

- A base load, then a delta with an update, an insert, a delete (with a
  cascaded child), a reparented child, a new file version and a new link,
  leaves the tenant equal to base plus delta. `import reconcile --base` exits
  0.
- A record edited in SalesCompel between the loads is kept and reported, with
  exit 4. A rerun with `--on-conflict overwrite` applies it.
- A row repeated by the overlap and equal to the tenant is `unchanged`.
- A delta out of order, a delta loaded twice, and a time-based delta without
  `--base-run` are refused with the documented exits.
- Deletion gaps and full-object copies appear in the report as warnings, and
  nothing is deleted for them.
- No workflow, flow, assignment or duplicate rule runs during a delta load.
- A delta load stopped mid-way resumes to the same result.
- `GET` of a remapped source ID answers 404 with the new ID in the message.

## Documentation

- `docs/migration/load.md`: a "Loading a delta" section, the new flags and
  outcome codes, and the order and conflict rules. The "No deltas" line goes.
- `docs/migration/reconcile.md`: delta mode and `--base`.
- `docs/compat/plan-84-delta-load.md`: observation, decisions D84-xx, gaps.
- `docs/compatibility.md` and the Plan 45 record: D45-03 and G45-05 updated.

## Gaps known now

- G84-01: Field-level merge of a record changed on both sides.
- G84-02: `delta-maybe-deleted` records of full-copied objects are not
  deleted automatically.
- G84-03: Changes to existing users in a delta are reported, not applied.
- G84-04: Any SalesCompel write counts as a conflict, including a recomputed
  roll-up. A record whose only SalesCompel change is derived is still kept.

## Left to the builder

- Chunk sizes for updates and deletes, and how the decision table batches its
  lookups.
- The exact wording of each report line, within the codes above.
- Whether `conflicts/<Object>.csv` and the existing `failed/<Object>.csv`
  share a writer.

## Designer's calls to check

1. **Conflicts:** keep the SalesCompel version and report it (exit 4).
   `--on-conflict overwrite` applies the delta.
2. **Deletions:** recycle bin only, no hard delete.
3. **Order:** refuse a delta whose base isn't the last completed run;
   `--base-run` to assert it; refuse a delta already loaded.
4. **Conflict detection:** a new `id_map.written_at` stamp, backfilled from
   the run's finish time; any `SystemModstamp` after it is a conflict.
5. **Empty cell on update means null.**
6. **Last-modified audit fields from the source on update** (a new load-mode
   relaxation).
7. **Undelete then update** a record that is in the recycle bin.
8. **Full-copied objects:** report missing records as maybe-deleted, never
   delete them.
9. **Users:** new users only; changes to mapped users are reported.
10. **Old-ID lookup (G45-05):** a 404 naming the new ID, never a redirect.
11. **Reconcile:** delta alone by default, the combined view with `--base`.
