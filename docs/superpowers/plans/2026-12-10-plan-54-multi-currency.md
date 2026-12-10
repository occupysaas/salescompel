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
Issue #61. Nothing was observed.

- [x] 0. Claim, branch, documentation review from search extracts,
  compatibility record, spec, this plan, OpenSpec change.
- [x] 1. Re-read the source pages in full where they load and correct the
  record; C54-01 settled for the API.
- [x] 2. Migration: settings flag, `sc_setup.currency_types`, user column,
  `currency_iso_code` on money tables and bin twins, price book entry
  uniqueness. Tests: bin tables match, runtime role grants.
- [x] 3. Catalog: ISO list, CurrencyType object, snapshot fields,
  `EnableMultiCurrency`, CLI command. Tests: enable twice, upgrade equals new
  tenant, single-currency describe unchanged, custom object gets the field.
- [x] 4. CurrencyType writes and User.DefaultCurrencyIsoCode. Tests: the three
  error codes, no delete, deactivation resets users.
- [x] 5. Record writes: default, validation, parent rules, price book entries,
  campaign totals. Tests per rule.
- [x] 6. SOQL: parser, binder refusals, compiler, prefixed literals,
  aggregates in corporate currency. Principal currency.
- [x] 7. SOSL RETURNING.
- [x] 8. Reports: totals in the user's currency, result currency code.
- [x] 9. Web app: amounts display in each record's own currency and report
  totals in the viewer's. The CurrencyType setup page and a currency picker
  on layouts are left as G54-14 and G54-15.
- [x] 10. API description (CurrencyType object name, report
  `currencyIsoCode`). Client acceptance steps are left as G54-16.
- [ ] 11. Full Linux acceptance, security review, documentation, roadmap and
  paths index, pull request (`Closes #61`).
