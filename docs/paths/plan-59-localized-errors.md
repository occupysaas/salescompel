# Plan 59 — Localized error messages in the app

Issue: [#76](https://github.com/occupysaas/salescompel/issues/76)

## Track and dependencies

- **Track:** O — Optional (independent). It ignores track rules and doesn't count toward them.
- **Size:** Short. A good first item: it touches the web app and the message catalogs only.
- **Needs:** none open (Plans 36 and 55 have merged)
- **Gap it closes:** G36-05 in the [Plan 36 record](../compat/plan-36-application-shell.md)
- **Roadmap:** not in the first-release tiers. It merges whenever it is ready and never holds up the release.

## Why

When a save fails, most form banners in the app show the server's raw error code (for example `FIELD_INTEGRITY_EXCEPTION`) instead of a sentence in the user's language. Only the record-access denial is localized today.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- A mapping from the error codes the API returns to catalog messages, used by every form banner and inline field error in the app. The field-level message the server sends stays visible where it adds detail.
- An unknown code falls back to one generic localized message, never to a blank banner.
- New keys in `locales/messages/en_US.json` and their de, fr, pt_BR and iw translations in the same change: since Plan 55 those catalogs are `complete`, so `npm run validate` and `web/test/catalog-complete.test.ts` fail on a missing key.
- Web unit tests for the mapping and the fallback.

## Out of scope

- Localizing API error messages themselves (the API keeps Salesforce's English messages).
- The dry-run report's language (G44-11).
- New languages.

## Code areas

Likely to touch:

- `web/src/` (form state and banners)
- `locales/messages/*.json`
- `web/test/`

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: list the error codes the app can receive and where each is shown.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-59-localized-errors-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-59-localized-errors.md`
5. OpenSpec change: `openspec/changes/plan-59-localized-errors/`
6. Branch on your fork: `plan-59-localized-errors`. The pull request says `Closes #<issue>`.
