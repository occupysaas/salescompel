# Plan 55 — Complete translations in existing catalogs: design

Brief: [Plan 55](../../paths/plan-55-translations.md), issue
[#62](https://github.com/occupysaas/salescompel/issues/62). Roadmap §4, “If
ready, never waited for”. Observation, decisions and gaps:
[compatibility record](../../compat/plan-55-translations.md).

## Goal

The de, fr, pt_BR and iw catalogs in `locales/messages/` have every key that
en_US has, use consistent terms, and can't fall behind again without a check
failing.

## Design

1. **Fill.** Add the 55 keys missing from de, fr and pt_BR and the 52 missing
   from iw. Each new key goes after the en_US key that precedes it. Existing
   keys keep their order.
2. **Terms.** Where Salesforce has its own word for an object in a language,
   use it everywhere in that catalog: Account, Opportunity and Inhaber in
   German, piste in French, “modo de exibição de lista” in Brazilian
   Portuguese.
3. **Check.** The validator in `compat/clients/node` already reports missing
   keys per catalog for a language marked `complete`. Mark the four languages
   `complete` in `locales/languages.json`. Add one web test that makes the same
   comparison and also compares placeholders, so the web test run catches it
   too.

## Not in this plan

- New languages.
- Labels that come from describe: objects, fields and picklist values.
- Plural rules and locale number formats (gap G33-07).
- Sign-off by fluent speakers. The registry's `status` keeps saying the
  translations await human review.

## Risks

A test that asserts a translated string would break on a term change. None
does: the changed words appear in no test.
