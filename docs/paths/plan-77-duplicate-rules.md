# Plan 77 — Duplicate and matching rules

Issue: [#125](https://github.com/occupysaas/salescompel/issues/125)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 65](plan-65-order-of-execution.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Duplicate rules stop the same lead, contact or account being entered twice. They are on by default in new Salesforce orgs, so most orgs have them, and the dry run reports them as `duplicate-rule-inactive`.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `MatchingRule` with exact and fuzzy matching methods as documented, and `DuplicateRule` with block or allow-with-alert on create and edit.
- The standard rules a new org has, seeded and active.
- The `DuplicateRuleHeader` (`allowSave`) and the documented `DUPLICATES_DETECTED` error with its match results.
- Warnings and the list of possible duplicates in the app when saving.
- Running at its documented point in the order of execution; deploy, retrieve and the dry run.

## Out of scope

- Merging duplicates, unless it already exists.

## Code areas

Likely to touch:

- a new `internal/duplicates` package, `internal/records`, `internal/metadeploy`, `internal/searchindex`
- `web/src/`
- `docs/compat/plan-77-duplicate-rules.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- How fuzzy matching is implemented without copying Salesforce's algorithms; it follows the documented behavior and records the differences.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-77-duplicate-rules-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-77-duplicate-rules.md`
5. OpenSpec change: `openspec/changes/plan-77-duplicate-rules/`
6. Branch on your fork: `plan-77-duplicate-rules`. The pull request says `Closes #<issue>`.
