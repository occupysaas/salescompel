# Plan 55 — Complete translations in existing catalogs

Issue: [#62](https://github.com/occupysaas/salescompel/issues/62)

## Track and dependencies

- **Track:** O — Optional (independent). It ignores track rules and doesn't count toward them.
- **Size:** Short
- **Needs:** None
- **Roadmap:** [§4, "If ready, never waited for"](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#4-release-tiers-and-exit-criteria). The first release ships without this item; it merges whenever it is ready.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Fill the keys missing from the de, fr, pt_BR and iw catalogs in `locales/messages/`, so each matches en_US.
- Review existing strings for consistent terms, using Salesforce's own terms in each language where they exist.
- A check that reports missing keys per catalog, if one doesn't exist yet.
- Fluent speakers welcome. One language per pull request is fine; say which you're covering when you claim.

## Out of scope

- New languages. Adding one is a maintainer decision.
- Translating record data or picklist values that come from describe.

## Code areas

Likely to touch:

- `locales/messages/*.json`
- the catalog tests under `web/test`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-55-translations-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-55-translations.md`
5. OpenSpec change: `openspec/changes/plan-55-translations/`
6. Branch on your fork: `plan-55-translations`. The pull request says `Closes #<issue>`.
