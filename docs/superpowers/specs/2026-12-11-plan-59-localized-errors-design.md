# Plan 59 — Localized error messages design

Brief: [docs/paths/plan-59-localized-errors.md](../../paths/plan-59-localized-errors.md).
Codes, places, decisions and gaps: [docs/compat/plan-59-localized-errors.md](../../compat/plan-59-localized-errors.md).
Requirements: [openspec/changes/plan-59-localized-errors](../../../openspec/changes/plan-59-localized-errors/specs/localized-errors/spec.md).

## Goal

A failed request shows a sentence in the user's language, not a code.

## Approach

State classes keep storing the error code, as they do today, so their tests
and logic don't change. Only rendering changes:

- `web/src/error-messages.ts` holds the closed list of codes and three pure
  functions: `errorKey`, `knownError` and `isErrorCode`. It imports nothing,
  so the unit tests load it directly.
- `web/src/app/ErrorText.vue` renders a value: the sentence for a known code;
  the generic sentence plus the code for an unknown one; the value itself
  when it is a sentence the server sent.
- Templates that printed "The request failed." and the code now use
  `ErrorText`. The record form, the close-stage dialog, lead conversion and
  the list view editor pass text to the shared modal, so they call
  `t(errorKey(code))` and pass the code only when it is unknown.

## Catalogs

Keys are `error.<CODE>` plus `error.unknown`. The sentences take no
parameters and name no field, so one sentence serves as a banner and as an
inline field error. All five catalogs get every key in the same change:
since Plan 55 a missing key fails `catalog-complete.test.ts`.

## Tests

`web/test/error-messages.test.ts` checks the mapping, the fallback, and that
every code has a sentence without a code or placeholder in every catalog.
Four older unit tests and one browser spec asserted the raw code in a banner;
they now assert the sentence, and one new case covers an unknown code.

## Out of scope

Localizing the API's messages, the dry-run report and new languages.
