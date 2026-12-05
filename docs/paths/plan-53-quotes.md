# Plan 53 — Quotes

Issue: [#60](https://github.com/occupysaas/salescompel/issues/60)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 39](plan-39-products-price-books.md)
- **Roadmap:** [§4, "If ready, never waited for"](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#4-release-tiers-and-exit-criteria). The first release ships without this item; it merges whenever it is ready.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `Quote` and `QuoteLineItem` on an opportunity, priced from its price book.
- Totals, discount and syncing one quote to the opportunity's line items.
- *E2E:* browser and API.

## Out of scope

- Quote PDF templates and sending quotes by email.
- Contracts and orders.

## Code areas

Likely to touch:

- `internal/metadata` catalog, `internal/records`
- `web/src`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-53-quotes-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-53-quotes.md`
5. OpenSpec change: `openspec/changes/plan-53-quotes/`
6. Branch on your fork: `plan-53-quotes`. The pull request says `Closes #<issue>`.
