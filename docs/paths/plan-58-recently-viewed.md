# Plan 58 — Recently viewed

Issue: [#75](https://github.com/occupysaas/salescompel/issues/75)

## Track and dependencies

- **Track:** O — Optional (independent). It ignores track rules and doesn't count toward them.
- **Size:** Short
- **Needs:** none open (Plans 30 and 42 have merged)
- **Gaps it closes:** G42-24 to G42-27 in the [Plan 42 record](../compat/plan-42-list-views-search.md)
- **Roadmap:** not in the first-release tiers. It merges whenever it is ready and never holds up the release.

## Why

Plan 42 records views in `sc_ui.recent_views` when a query uses `FOR VIEW`, and serves `GET recent`. The rest of the recently-viewed surface that clients and the app expect is missing: new records don't show up as recent, and there is no `LastViewedDate`, no `RecentlyViewed` object and no recent list views.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Creating a record records a view for its creator, as observed in Salesforce (G42-25).
- `LastViewedDate` and `LastReferencedDate` on the objects that have them, read from the recent-view store, in describe, SOQL and REST (G42-26). Task 1 confirms which objects carry them and when `LastReferencedDate` is set.
- The `RecentlyViewed` object through SOQL, scoped to the running user, with its documented fields (G42-27).
- `GET listviews/recent` and recording list view use (G42-24).
- The app's recent items use the same store, if they don't already.

## Out of scope

- Search suggestions and scope order (G42-19).
- Changing the existing `FOR VIEW` pruning rules unless the observation shows they're wrong.

## Code areas

Likely to touch:

- `internal/platform/http.go` (`recent`), `internal/records`, `internal/soql`
- `internal/listviews`, `sc_ui.recent_views` (a migration if the store changes; it takes its number at merge)
- `web/src/`
- `docs/compat/plan-58-recently-viewed.md`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation from public documentation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-58-recently-viewed-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-58-recently-viewed.md`
5. OpenSpec change: `openspec/changes/plan-58-recently-viewed/`
6. Branch on your fork: `plan-58-recently-viewed`. The pull request says `Closes #<issue>`.
