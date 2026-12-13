# Plan 64 — Default-value formulas, globals and remaining functions

Issue: [#112](https://github.com/occupysaas/salescompel/issues/112)

## Track and dependencies

- **Track:** F — Formulas. Only one non-independent item in this track is in progress at a time.
- **Size:** Short
- **Needs:** [Plan 61](plan-61-formula-fields.md)
- **Roadmap:** §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Plan 60 builds the core of the formula language. Real orgs also use default-value formulas, global variables such as `$User` and `$Organization`, and functions Plan 60 leaves out. Each one missing keeps a formula stored, not enforced.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Default-value formulas on create, in the API and the app.
- Global variables: `$User`, `$Profile`, `$UserRole`, `$Organization`, `$Setup` where custom settings exist, and `$Label` if custom labels are stored.
- The functions Plan 60's record lists as left over, for example `VLOOKUP`, `REGEX`, `HYPERLINK`, `IMAGE`, `GEOLOCATION`, `DISTANCE` and `INCLUDES`.
- Formula fields as list-view columns and report columns, if Plan 61 left them out.

## Out of scope

- Flow-only formula behavior (Plan 67).

## Code areas

Likely to touch:

- `internal/formula`, `internal/records`, `internal/metadata`
- `docs/compat/plan-64-formula-functions-defaults.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-64-formula-functions-defaults-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-64-formula-functions-defaults.md`
5. OpenSpec change: `openspec/changes/plan-64-formula-functions-defaults/`
6. Branch on your fork: `plan-64-formula-functions-defaults`. The pull request says `Closes #<issue>`.
