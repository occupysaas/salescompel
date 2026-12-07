# Plan 54 — Multi-currency

Issue: [#61](https://github.com/occupysaas/salescompel/issues/61)

## Track and dependencies

- **Track:** O — Optional (independent). It ignores track rules and doesn't count toward them.
- **Size:** Full
- **Needs:** [Plan 38](plan-38-opportunities.md), [Plan 43](plan-43-reports-dashboards.md). Coordinate with [Plan 39](plan-39-products-price-books.md) if it is still open.
- **Roadmap:** [§4, "If ready, never waited for"](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#4-release-tiers-and-exit-criteria). The first release ships without this item; it merges whenever it is ready.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Turning on multiple currencies per tenant, `CurrencyType` with conversion rates, and `CurrencyIsoCode` on records with currency fields.
- `convertCurrency()` in SOQL and SOSL, and currency-aware report totals (closes gaps G42-09 and G43-06).
- Display in the user's currency in the web app.
- *E2E:* browser and API.

## Out of scope

- Dated exchange rates (advanced currency management). Record as a gap unless Task 1 shows it is cheap.
- Locale-based number formatting (gap G33-07).

## Code areas

Likely to touch:

- `internal/metadata`, `internal/fieldtype`, `internal/records`
- `internal/soql`, `internal/search`, `internal/reports`
- a migration
- `web/src`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-54-multi-currency-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-54-multi-currency.md`
5. OpenSpec change: `openspec/changes/plan-54-multi-currency/`
6. Branch on your fork: `plan-54-multi-currency`. The pull request says `Closes #<issue>`.

## Quotes (Plan 53)

Add `CurrencyIsoCode` to Quote and QuoteLineItem. A quote's currency follows
its opportunity, and a quote line's follows its quote.
