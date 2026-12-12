# Plan 40 — Activities and notes

Issue: [#30](https://github.com/occupysaas/salescompel/issues/30)

Plan 40 is implemented on branch `plan-40-activities-notes`, pending CI and maintainer merge. Plan 52 ([#59](https://github.com/occupysaas/salescompel/issues/59)) becomes unblocked when Plan 40 merges. [Decisions, gaps and evidence](../compat/plan-40-activities-notes.md).

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short (from the roadmap). It can be planned straight from this brief after Task 1.
- **Needs:** [Plan 36](plan-36-application-shell.md)
- **Roadmap:** [§3, Plan 40](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#3-plans)

## Scope

Restated from the roadmap. If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Tasks and events.
- Notes. Classic `Note` loads through Plan 45's data loader once it is defined here; the loader needs no change.
- Polymorphic `WhoId` and `WhatId`.
- Email sending only if ready.
- *E2E:* browser and API.

## Out of scope

- Email deliverability (roadmap §5).

## Code areas

Likely to touch:

- `internal/metadata` catalog
- `internal/records`
- `internal/soql` (polymorphic fields)
- `web/src`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-40-activities-notes-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-40-activities-notes.md`
5. OpenSpec change: `openspec/changes/plan-40-activities-notes/`
6. Branch on your fork: `plan-40-activities-notes`. The pull request says `Closes #<issue>`.

## Campaign activities (Plan 41)

Campaign may be a Task or Event `WhatId` target. Plan 40 owns that relationship.
