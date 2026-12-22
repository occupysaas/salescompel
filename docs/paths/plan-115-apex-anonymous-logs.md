# Plan 115 — Anonymous Apex and debug logs

Issue: [#211](https://github.com/occupysaas/salescompel/issues/211)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Admins run scripts with `sf apex run` and the Developer Console, and debug with logs. Both are how people find out what their code does.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `executeAnonymous` through the Tooling REST and SOAP APIs, and `sf apex run`.
- Debug logs: `ApexLog`, trace flags and debug levels, log bodies with the common event lines, and `sf apex get log` / `tail log`.
- Log size and retention limits.

## Out of scope

- The Developer Console UI.

## Code areas

Likely to touch:

- `internal/apex`, `internal/platform`
- `docs/compat/plan-115-apex-anonymous-logs.md`
- a migration (it takes its number at merge)

## Decisions needed

- Which log event lines are written in the first cut.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Log formatting, levels and size limits run in memory, with a lowered size limit.
- Pass a clock for retention. Test `tail log` with one CLI journey in acceptance.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-115-apex-anonymous-logs-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-115-apex-anonymous-logs.md`
5. OpenSpec change: `openspec/changes/plan-115-apex-anonymous-logs/`
6. Branch on your fork: `plan-115-apex-anonymous-logs`. The pull request says `Closes #<issue>`.
