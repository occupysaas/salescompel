# Plan 57 — Account hierarchy

Issue: [#74](https://github.com/occupysaas/salescompel/issues/74)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none open (Plans 38 and 45 have merged)
- **Gap it closes:** G45-18 in the [Plan 45 record](../compat/plan-45-data-load.md)
- **Roadmap:** not in the first-release tiers. It merges whenever it is ready and never holds up the release.

## Why

`Account` has no `ParentId` in SalesCompel, so an org that uses account hierarchies (parent companies, subsidiaries) gets a `field-absent` blocker in the dry run and can't load that column. Campaign already has a hierarchy, so the pattern exists.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Account.ParentId`, a lookup to Account, in the standard catalog for every tenant (migration) and in describe, with the documented relationship names (`Parent`, child relationship `ChildAccounts`).
- Writes refuse an account that is its own parent or would create a cycle, with the documented error, safely under concurrent writes (see `internal/records/campaign.go` for the Campaign hierarchy lock).
- SOQL: `Parent.Name` and other parent paths, `ParentId` filters, and the `ChildAccounts` subquery.
- The data load: `ParentId` loads as a deferred self-reference, as Campaign's does; the dry run stops reporting it as absent. Update the Plan 44 and Plan 45 fixtures or records as needed.
- The app: a Parent Account field on the account page and a child accounts related list, following [docs/ui-ux.md](../ui-ux.md).
- Acceptance: create a small hierarchy through the API and query it with a parent path and a child subquery.

## Out of scope

- The account hierarchy viewer page and hierarchy-based sharing or roll-ups.
- Other missing hierarchy fields (for example `ReportsToId` on Contact) unless they come for free; list them as gaps.

## Code areas

Likely to touch:

- `internal/migration/migrations/` (new migration; it takes its number at merge, see CONTRIBUTING.md)
- `internal/metadata` (standard catalog), `internal/records`
- `internal/load`, `internal/dryrun` fixtures and records
- `web/src/records/`
- `docs/compat/plan-57-account-hierarchy.md`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation from public documentation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-57-account-hierarchy-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-57-account-hierarchy.md`
5. OpenSpec change: `openspec/changes/plan-57-account-hierarchy/`
6. Branch on your fork: `plan-57-account-hierarchy`. The pull request says `Closes #<issue>`.
