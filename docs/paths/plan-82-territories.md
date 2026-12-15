# Plan 82 — Enterprise Territory Management

Issue: [#144](https://github.com/occupysaas/salescompel/issues/144)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 4 ([#88](https://github.com/occupysaas/salescompel/issues/88)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Larger sales teams divide accounts by territory, and territories grant access. An imported org's territories are stored and not enforced today, so users see fewer records than in Salesforce, and the dry run reports `object-absent:Territory2`.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Territory2Model` (with one active model), `Territory2Type`, `Territory2` and its hierarchy.
- `UserTerritory2Association` and `ObjectTerritory2Association` for accounts, through the API, the Metadata API and the app.
- Territory assignment rules that place accounts by their fields, run on demand and on account writes.
- Access through territories: users in a territory get the configured access to its accounts and their opportunities and contacts, in every query and write path.
- The dry run and load for territories, so imported ones are enforced instead of reported.

## Out of scope

- Forecasts by territory (Plan 81's follow-up).
- Territory planning and the legacy (original) territory management.

## Code areas

Likely to touch:

- `internal/policy`, `internal/records` (sharing), `internal/soql`
- `internal/metadeploy`, `internal/mdapi`, `internal/metadata`
- `internal/load`, `internal/dryrun`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-82-territories.md`
- a migration (it takes its number at merge)

## Risks

- Territory access joins the sharing model from Plan 34: every read path must apply it, and a missed path either hides records or leaks them. The design lists them, and access fails closed where territories can't be evaluated.
- The reference trial org expires on 2027-01-03; Territory Management may need an Enterprise or Developer Edition org.

## Decisions needed

- Whether access through territories is computed into the existing share rows or checked separately.
- Which assignment-rule criteria the first plan supports.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-82-territories-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-82-territories.md`
5. OpenSpec change: `openspec/changes/plan-82-territories/`
6. Branch on your fork: `plan-82-territories`. The pull request says `Closes #<issue>`.
