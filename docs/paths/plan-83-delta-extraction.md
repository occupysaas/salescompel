# Plan 83 — Delta extraction

Issue: [#145](https://github.com/occupysaas/salescompel/issues/145)

## Track and dependencies

- **Track:** D — Data in and out
- **Size:** Short
- **Needs:** none open
- **Roadmap:** §5 item 5 ([#89](https://github.com/occupysaas/salescompel/issues/89)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

A busy org can't stop for the hours a full extraction takes. Cutover needs a full copy early, then only what changed while the team kept working. Today `salescompel extract` always takes everything and starts again from the beginning after a failure (G47-14).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `salescompel extract --since <time>` (or a previous bundle) fetches only records changed or deleted since then, using `SystemModstamp`, `getUpdated` and `getDeleted`, plus their files.
- A delta bundle that names its base bundle and the time window, with deletions listed, in the bundle format (a new minor version of it).
- Resuming an interrupted extraction where it stopped.
- The dry run reads a delta bundle and reports it against its base.

## Out of scope

- Loading a delta (Plan 84).
- Bulk API extraction (G47-12), unless the design finds it needed for speed.

## Code areas

Likely to touch:

- `internal/extract`, `internal/bundle`
- `internal/dryrun`
- `cmd/salescompel/extract.go`
- `docs/migration/extract.md`, `docs/migration/bundle-format.md`
- `docs/compat/plan-83-delta-extraction.md`

## Risks

- `getDeleted` keeps about 15 days of deletions in Salesforce (G30-17): a delta older than that can miss deletions, and the extract must say so instead of producing a silently incomplete bundle.

## Decisions needed

- How the bundle format marks a delta and its deletions.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-83-delta-extraction-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-83-delta-extraction.md`
5. OpenSpec change: `openspec/changes/plan-83-delta-extraction/`
6. Branch on your fork: `plan-83-delta-extraction`. The pull request says `Closes #<issue>`.
