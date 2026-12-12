# Plan 57 — Account hierarchy design

Brief: [docs/paths/plan-57-account-hierarchy.md](../../paths/plan-57-account-hierarchy.md).
Observation, decisions and gaps: [docs/compat/plan-57-account-hierarchy.md](../../compat/plan-57-account-hierarchy.md).
Requirements: [openspec/changes/plan-57-account-hierarchy](../../../openspec/changes/plan-57-account-hierarchy/specs/account-hierarchy/spec.md).

## Goal

An org that uses parent and subsidiary accounts can load, read and edit that
structure. Today the dry run blocks on `Account.ParentId` (G45-18).

## Approach

Campaign already has a self-lookup with a cycle check, a concurrency lock and
an undelete check. Account needs the same, without the five-level limit. So
the Campaign code becomes one `hierarchy` type in
`internal/records/hierarchy.go`, and each object declares an instance:

| | Campaign | Account |
|---|---|---|
| Table | `public.campaigns` | `public.accounts` |
| Advisory lock | `campaign hierarchy` | `account hierarchy` |
| Levels | 5 | no limit |
| Cycle error | `FIELD_INTEGRITY_EXCEPTION` | `CIRCULAR_DEPENDENCY` (D57-03) |
| On a data load | skipped (statuses come from the source) | kept |

The SQL text Campaign runs is unchanged, so its lock-order test still
observes the same statements.

With no depth limit the walk up from the new parent could loop forever if a
cycle were ever stored. It keeps the set of accounts it has seen and treats a
repeat as a cycle.

## Storage and catalog

Migration 24:

- `public.accounts.parent_id`, a foreign key to the same table that a delete
  of the parent sets to null, and an index on `(tenant_id, parent_id)`.
- The same column on `sc_bin.accounts`, so a deleted account keeps its parent.
- For each tenant with a catalog: the catalog field right after `OwnerId`
  (where the seed puts it, so `TestCatalogSeedParity` holds), field
  permissions for the seeded Standard User and Read Only profiles, and the
  new default layout where the stored one is still the old default.

## What needs no code

- SOQL parent paths, filters and child subqueries come from the catalog.
- The data load already defers a nillable lookup to the same object.
- The dry run reads the tenant's catalog.
- The record page renders whatever the layout lists.

Each is covered by a test or the acceptance step instead.

## Out of scope

The hierarchy viewer page, hierarchy-based sharing, roll-ups and other
hierarchy fields such as `Contact.ReportsToId` (gaps G57-02 and G57-03).
