# Plan 61 — Formula fields calculated

Issue: [#109](https://github.com/occupysaas/salescompel/issues/109)

## Track and dependencies

- **Track:** F — Formulas (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 60](plan-60-formula-engine.md)
- **Roadmap:** §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

A formula field's definition is retained today, but copied values are never served as live results, and the dry run reports `formula-not-live`. Calculated values are what lets an org with formula fields move.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Formula field values calculated on every read: REST record reads, SOQL `SELECT`, `WHERE` and `ORDER BY`, Composite, Bulk query results, search results, and the app's record pages and list views.
- Describe reports the field as calculated (`calculated`, `calculatedFormula`, return type) as Salesforce does.
- Formula fields are read-only on every write path, with the Salesforce error.
- Field-level security applies to the formula field itself, not to the fields it reads, as documented.
- Imported formula fields become live, and the dry run stops reporting `formula-not-live` for formulas the engine accepts. Formulas it rejects stay stored, not enforced, with a reason.
- Creating and editing formula fields through Metadata API deploy and the admin UI, with the syntax check.

## Out of scope

- Default-value formulas and the remaining functions (Plan 64).
- Reports grouped by formula fields, unless the design shows it is free.

## Code areas

Likely to touch:

- `internal/formula`, `internal/records`, `internal/soql`, `internal/metadeploy` (`stored.go`)
- `internal/dryrun`, `web/src/`
- `docs/compat/plan-61-formula-fields.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-61-formula-fields-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-61-formula-fields.md`
5. OpenSpec change: `openspec/changes/plan-61-formula-fields/`
6. Branch on your fork: `plan-61-formula-fields`. The pull request says `Closes #<issue>`.
