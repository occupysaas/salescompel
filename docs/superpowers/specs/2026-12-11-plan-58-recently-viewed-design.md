# Plan 58 — Recently viewed design

Brief: [docs/paths/plan-58-recently-viewed.md](../../paths/plan-58-recently-viewed.md).
Observation, decisions and gaps: [docs/compat/plan-58-recently-viewed.md](../../compat/plan-58-recently-viewed.md).
Requirements: [openspec/changes/plan-58-recently-viewed](../../../openspec/changes/plan-58-recently-viewed/specs/recently-viewed/spec.md).

## Goal

Finish the recently-viewed surface Plan 42 started: views on create and
update, the two date fields, the `RecentlyViewed` object and
`listviews/recent`.

## The values are per user

`LastViewedDate` differs for every user, so no column on the record can hold
it. Plan 42 already stores one row per user and record in
`sc_ui.recent_views`. Everything here reads that table.

## Catalog

`metadata.LoadSnapshot` adds, after reading the stored catalog:

- `LastViewedDate` and `LastReferencedDate` on each searchable record object;
- the object `RecentlyViewed`.

Neither is stored in `sc_catalog`, so there is no catalog migration and the
seed and migration paths can't disagree. The fields are system fields (no
field-level security). `RecentlyViewed` is not recyclable, so the bin and
cascade code skip it.

## Queries

The SOQL compiler names a source for every object it reads. Profile already
uses a subquery there. Two more cases join it
(`internal/soql/source_views.go`):

- An object with the dates reads from its table left-joined to the running
  user's `recent_views` rows, which exposes the two columns. The join key is
  that table's primary key, so the database removes the join from a query
  that reads neither date.
- `RecentlyViewed` reads a union with one branch per object the user may
  read: `recent_views` joined to the object's table, under the same sharing
  predicate any query on that object gets. A branch is left out when the
  user can't read the object or its Name.

Because the source is the only thing that changes, filters, ordering,
aggregates, parent paths and child subqueries work without further code.

## Writes

`records.create` and `records.update` call `recentviews.RecordViews` for the
running user after a successful write, unless the write is a data load. That
costs one upsert and one prune per write.

## List views

`sc_ui.recent_list_views` holds one row per user and list view, with a
foreign key so deleting a list view removes its rows. The handler records a
use when it serves `describe`, `results` or the candidate `soql` resource,
and `listviews/recent` reads the rows newest first.

## Existing tests

The Plan 42 tests about `FOR VIEW` created records and then expected an
empty recent list. They now empty the list after their setup, with a comment
saying why, and keep their assertions.

## Out of scope

Referencing related records, list view rows and updates in `RecentlyViewed`,
the 90-day retention and search suggestions (gaps G58-01 to G58-06).
