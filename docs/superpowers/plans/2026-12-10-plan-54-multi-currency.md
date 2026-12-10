# Plan 54 — Multi-currency Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A tenant can enable multiple currencies: CurrencyType with static
rates, CurrencyIsoCode on records, convertCurrency() in SOQL and SOSL, report
totals in the user's currency, and both currencies shown in the app.

**Architecture:** Storage columns exist for everyone; catalog fields appear
only when the tenant enables the feature (approach A in the spec). Rules live
in hooks in `internal/records`. Conversion is SQL arithmetic on
`numeric`, with rates from `sc_setup.currency_types`.

**Tech Stack:** Go 1.25, PostgreSQL 17 with forced RLS, pgx v5, Vue 3 /
TypeScript, vue-i18n, JSforce, simple-salesforce. No new dependency.

**Spec:** [Plan 54 design](../specs/2026-12-10-plan-54-multi-currency-design.md).
Issue #61. Nothing was observed and no source page was read in full.

- [x] 0. Claim, branch, documentation review from search extracts,
  compatibility record, spec, this plan, OpenSpec change.
- [ ] 1. Re-read the source pages S1–S15 in full and correct the record;
  settle C54-01 if a page allows.
- [ ] 2. Migration: settings flag, `sc_setup.currency_types`, user column,
  `currency_iso_code` on money tables and bin twins, price book entry
  uniqueness. Tests: bin tables match, runtime role grants.
- [ ] 3. Catalog: ISO list, CurrencyType object, snapshot fields,
  `EnableMultiCurrency`, CLI command. Tests: enable twice, upgrade equals new
  tenant, single-currency describe unchanged, custom object gets the field.
- [ ] 4. CurrencyType writes and User.DefaultCurrencyIsoCode. Tests: the three
  error codes, no delete, deactivation resets users.
- [ ] 5. Record writes: default, validation, parent rules, price book entries,
  campaign totals. Tests per rule.
- [ ] 6. SOQL: parser, binder refusals, compiler, prefixed literals,
  aggregates in corporate currency. Principal currency.
- [ ] 7. SOSL RETURNING.
- [ ] 8. Reports: totals in the user's currency, result currency code.
- [ ] 9. Web app: session, money helper, forms, CurrencyType setup page,
  reports; strings in all five catalogs.
- [ ] 10. API description, bulk and dry-run notes, acceptance steps and
  contract.
- [ ] 11. Full Linux acceptance, security review, documentation, roadmap and
  paths index, pull request (`Closes #61`).
