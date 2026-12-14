# Plan 60 — Formula engine

Issue: [#108](https://github.com/occupysaas/salescompel/issues/108)

## Track and dependencies

- **Track:** F — Formulas. Only one non-independent item in this track is in progress at a time.
- **Size:** Full (needs its own design before planning)
- **Needs:** none
- **Roadmap:** §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Formula fields, validation rules, default values, roll-up filters and Flow all evaluate Salesforce formula expressions. Today the candidate stores formula text and never evaluates it. One shared engine, built first, keeps every later plan from growing its own partial evaluator.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- A formula parser and type checker: literals, field references (including cross-object spans through lookups), operators, `IF`/`CASE`, and the null rules (blank as zero or blank as blank).
- A typed evaluator for the core function library: logical, text, math, date and date-time, and picklist functions (`ISPICKVAL`, `TEXT`). The design picks the exact list from the documentation and records what is left for Plan 64.
- Compile-time checks against the catalog with Salesforce-shaped error messages (unknown field, wrong type, too long), and the compiled-size limit.
- A syntax-check entry point that metadata deploy and the admin UI can call.
- Evaluation over one record in memory and, where the design chooses, translation to SQL for queries. The design decides which, because Plan 61 needs formulas in SOQL `WHERE` and `ORDER BY`.

## Out of scope

- Serving formula field values to clients (Plan 61).
- Enforcing validation rules (Plan 62).
- Globals such as `$User`, `PRIORVALUE`, `ISCHANGED`, `VLOOKUP` and `REGEX` (Plans 62 and 64).

## Code areas

Likely to touch:

- a new `internal/formula` package
- `internal/fieldtype` (`Formula` kind)
- `internal/metadata` (stored formula definitions)
- `docs/compat/plan-60-formula-engine.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Evaluate in Go, translate to SQL, or both. This decides how Plan 61 filters and sorts by formula fields.
- Numeric precision and rounding rules, and how date-time arithmetic handles the user's time zone.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation. This plan is **Full**: write its design and get it approved before planning.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-60-formula-engine-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-60-formula-engine.md`
5. OpenSpec change: `openspec/changes/plan-60-formula-engine/`
6. Branch on your fork: `plan-60-formula-engine`. The pull request says `Closes #<issue>`.
