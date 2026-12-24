# Plan 55 — Complete translations: observation, decisions and gaps

Status: 2026-12-10, implemented. Brief: [Plan 55](../paths/plan-55-translations.md);
[spec](../superpowers/specs/2026-12-10-plan-55-translations-design.md);
[plan](../superpowers/plans/2026-12-10-plan-55-translations.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). No Salesforce org was contacted
and no Salesforce text was copied. The object and tab names below are single
words or short phrases that Salesforce uses in its public translated help.
They were written from memory and not re-read for this plan, so every one is
`assumed` until a fluent speaker confirms it (G55-01).

## Observation

Before this plan, `locales/messages/en_US.json` had 369 keys.

| Catalog | Keys | Missing | Unknown |
|---|---|---|---|
| de | 314 | 55 | 0 |
| fr | 314 | 55 | 0 |
| pt_BR | 314 | 55 | 0 |
| iw | 317 | 52 | 0 |

The missing keys were the same in each catalog: 46 `preview.*` keys (the app
frame, the theme switch and the navigation labels), 6 `record.*` keys and 3
`a11y.*` announcements (iw already had those three). At run time they fell
back to English.

A missing-key check already existed: `validateCatalogs` in
`compat/clients/node/src/core.ts`, run by `npm run validate`. It reports
`<code>: missing <key>` for each catalog, but only for a language whose
`coverage` in `locales/languages.json` is `complete`. All five were `partial`,
so it reported nothing.

## Decisions

| ID | Decision |
|---|---|
| D55-01 | All four catalogs are filled in one change, since the missing keys are the same. |
| D55-02 | de, fr, pt_BR and iw are set to `coverage: "complete"`. This turns the existing check on for them, so a key added to en_US without its four translations now fails `npm run validate`. en_US stays as it was. |
| D55-03 | `web/test/catalog-complete.test.ts` repeats the check in the web test run: every catalog other than en_US must be `complete`, have exactly the en_US keys, and keep the same `{placeholders}`. It lists the problems per catalog. |
| D55-04 | New keys go in after the en_US key that precedes them. Existing keys keep their order, so the diff shows only additions and the term fixes below. |
| D55-05 | German uses Account and Opportunity, not Konto and Verkaufschance, and Inhaber for a record's owner. 14 existing strings changed. |
| D55-06 | French uses piste for a lead, not prospect. 5 existing strings changed. |
| D55-07 | Brazilian Portuguese uses “modo de exibição de lista” for a list view, not “visualização de lista”. 12 existing strings changed. |
| D55-08 | Hebrew needed no term changes. |
| D55-09 | Product names stay untranslated where Salesforce keeps them: Knowledge, Leads (de, pt_BR), Flows (de). |
| D55-10 | The registry's `status` text still says the translations await human review. Coverage says every key has a translation, not that a fluent speaker has approved it. |

## Gaps

| ID | Gap |
|---|---|
| G55-01 | No fluent speaker has reviewed the new or changed strings. The Hebrew navigation labels for Cases, Messaging Sessions, Actionable Lists and List Sends are the least certain. |
| G55-02 | The terms were not checked against a live translated Salesforce page in this plan. |
| G55-03 | pt_BR `field.FirstName` is “Nome próprio”, which reads as European Portuguese. It is unchanged, because the plain “Nome” would match `field.Name`. |
| G55-04 | Hebrew mixes two polite forms (“נסו שוב” and “יש לנסות שוב”). Unchanged. |
| G55-05 | Counted messages use no plural rules. The new `a11y.formErrors` strings are worded to read correctly for any count. |
| G55-06 | Object, field and picklist labels that come from describe are not in these catalogs and are out of scope. |

## Verification

- `web`: `npm test`, including the new catalog test.
- `compat/clients/node`: `npm run validate` reports no catalog issue. With one
  key removed from `de.json` it reports `de: missing record.edit` and fails.
- No Go code, migration or API description changed.

## Follow-up on 2026-12-22

The web session and hosted authorization page now use the shared registry
for language selection. The web app accepts regional tags and Salesforce
language keys. Browser authorization errors use translated HTML, including
malformed forms and invalid redirects. Token endpoint errors remain JSON.
Ten additional API errors have catalog messages for the web app.

G55-03 and G55-04 are addressed by using “Primeiro nome” in Brazilian
Portuguese and consistent retry instructions in Hebrew. These translations
still await fluent review. Verification used local catalogs and synthetic
HTTP requests, with no live Salesforce observations.
