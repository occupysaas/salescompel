# Plan 54 — Multi-currency: documentation review and decisions

Status: 2026-12-10. Task 1 (documentation review) of
[Plan 54](../superpowers/plans/2026-12-10-plan-54-multi-currency.md); design in
the [spec](../superpowers/specs/2026-12-10-plan-54-multi-currency-design.md).
No Salesforce org was contacted. No row is `observed`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public pages are cited and
paraphrased; no text is copied beyond a few words.

- `extract`: a search extract of a public Salesforce page states the fact.
- `assumed`: a candidate choice or an inference. A G54 gap says what would
  settle it.

## How the sources were read

On 2026-12-10 every `developer.salesforce.com` page refused the automated
reader with HTTP 403, and `help.salesforce.com` returned only an error shell.
**No page was read in full.** Every fact below comes from a search extract of
the official page, so none is marked `documented`, and Task 1 of the plan
is not complete until a person re-reads the pages listed under Sources
(G54-01). No third-party page was used.

## CurrencyType

| Fact | Status |
|---|---|
| `IsoCode` is a required three-letter ISO 4217 code, unique in the org. | extract (S1) |
| `ConversionRate` is the rate against the corporate currency. | extract (S1) |
| `DecimalPlaces` is the number of digits after the decimal point. | extract (S1) |
| `IsActive` defaults to false when omitted. Inactive currencies are not offered for new amounts. | extract (S1, S9) |
| `IsCorporate` marks the one currency all rates are measured against. It can be moved to another currency, never unset. | extract (S1) |
| Create, query, retrieve, search and update are supported. Delete is not. | extract (S1) |
| A currency can be deactivated, never deleted. The corporate currency can't be deactivated. | extract (S8, S9) |
| Changing the corporate currency recalculates rates and leaves record amounts alone. | extract (S10) |
| Errors: `INVALID_CURRENCY_ISO`, `INVALID_CURRENCY_CONV_RATE` (rate must be positive), `INVALID_CURRENCY_CORP_RATE` (the corporate rate can't be changed). | extract (S7) |

## CurrencyIsoCode on records

| Fact | Status |
|---|---|
| The field exists only when multi-currency is on, and gives the currency of that record's currency fields. | extract (S2) |
| It is a restricted picklist of the org's currencies. An undefined code is rejected. | extract (S3) |
| When omitted on create, it is the user's default currency. | extract (S6) |
| A record may keep a currency that was later deactivated. | extract (S9) |
| OpportunityLineItem: not editable, always the opportunity's. A price book entry in another currency is an error. An opportunity's currency can't change while it has line items. | extract (S4) |
| QuoteLineItem: not editable, always the quote's. | extract (S5) |
| PricebookEntry: the currency can't change after creation. | extract (S13) |
| `User.DefaultCurrencyIsoCode` is the user's default currency for new records. | extract (S14) |
| Deactivating a user's personal currency resets that user to the corporate currency. | extract (S9) |

## Queries and reports

| Fact | Status |
|---|---|
| `convertCurrency(field)` is allowed in SELECT and converts to the user's currency. It needs multi-currency. | extract (S11) |
| It is an error in WHERE, and can't be used with ORDER BY. | extract (S11) |
| It can be aliased. An alias is required when the same field is selected twice. | extract (S11) |
| It can't be applied to an aggregate. Aggregates on currency fields return the corporate currency. | extract (S11) |
| A WHERE literal may carry an ISO prefix (`Amount > USD5000`). It matches by equivalent value, and the code must be active. Without a prefix the stored number is compared. | extract (S11) |
| An `IN` list can't mix prefixed and plain values. | extract (S11) |
| SOSL accepts `convertCurrency(field)` in RETURNING with the same alias rule. | extract (S12) |
| Report rows show the record's currency. Totals show the user's personal currency by default. | extract (S15) |
| Enabling multi-currency can't be undone, and existing records are stamped with the default currency. | extract (S8) |
| Converted amounts go record → corporate → user's currency. | extract (S8) |

## Contradictions

**C54-01. Does changing `CurrencyIsoCode` convert the amounts?** The Object
Reference extract (S3) says an API update of the code converts the record's
currency values at the org's rates, unless the same call also sets them. The
Help extract (S15) says changing a record's currency leaves the numbers as
they are. D54-12 follows Help; G54-02 records it.

## Candidate decisions

| ID | Decision | Basis |
|---|---|---|
| D54-01 | Multi-currency is off for every tenant until an operator runs `salescompel currency enable`. It can't be turned off. | extract (S8); CLI like Plan 34's defaults |
| D54-02 | A single-currency tenant is unchanged: no `CurrencyIsoCode` field, no `CurrencyType` object in describe, `convertCurrency()` refused. | extract (S2, S11) |
| D54-03 | Enabling creates one CurrencyType for the org's currency (corporate, active, rate 1), adds `CurrencyIsoCode` to every object that has a currency field, custom objects included, and stamps every existing row with the corporate code. | extract (S8) |
| D54-04 | A custom currency field added later to an object without `CurrencyIsoCode` adds the field in the same transaction. | assumed |
| D54-05 | CurrencyType has prefix `01L` and the fields IsoCode, ConversionRate, DecimalPlaces, IsActive, IsCorporate and the audit fields. | prefix assumed (G54-03) |
| D54-06 | `ConversionRate` is units of the currency per one corporate unit, stored as `numeric(18,6)`. | assumed (G54-03) |
| D54-07 | CurrencyType is created and updated through the REST record endpoints by a user with Modify All Data. It can't be deleted. IsoCode can't be changed. | extract (S1); gate assumed, since Customize Application isn't modelled |
| D54-08 | IsoCode must be one of a built-in ISO 4217 list, which also gives the default DecimalPlaces. | assumed |
| D54-09 | Moving `IsCorporate` to another currency is refused. | G54-04 |
| D54-10 | `CurrencyIsoCode` is a restricted picklist of active currencies. A missing, unknown or inactive code on write returns `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST`; a stored inactive code may stay. | extract (S3, S9); error code assumed (G54-05) |
| D54-11 | The default on create is the user's `DefaultCurrencyIsoCode`. A principal with no user row gets the corporate currency. | extract (S6) |
| D54-12 | Changing `CurrencyIsoCode` on update keeps the stored numbers. | C54-01, G54-02 |
| D54-13 | OpportunityLineItem and QuoteLineItem take the parent's code and refuse to write it. Quote takes its opportunity's. An opportunity with line items or quotes refuses a currency change. | extract (S4, S5); quote rule assumed |
| D54-14 | PricebookEntry currency is set on create only. Uniqueness becomes price book, product and currency. A line item's entry must be in the opportunity's or quote's currency. | extract (S4, S13); uniqueness assumed |
| D54-15 | Campaign opportunity totals are converted into the campaign's currency. | assumed |
| D54-16 | `User.DefaultCurrencyIsoCode` appears when multi-currency is on and defaults to the corporate currency. Deactivating a currency resets its users to corporate. | extract (S9, S14) |
| D54-17 | `convertCurrency(field)` is accepted in the SELECT list on a currency field, with or without an alias, and returns the amount in the user's currency rounded to that currency's decimal places. | extract (S11); rounding assumed |
| D54-18 | It is refused with `MALFORMED_QUERY` in WHERE, ORDER BY, GROUP BY and HAVING, around or inside an aggregate, and when multi-currency is off. | extract (S11); message assumed |
| D54-19 | ISO-prefixed literals work in WHERE comparisons on currency fields. Mixed `IN` lists and inactive codes are `MALFORMED_QUERY`. | extract (S11) |
| D54-20 | `SUM`, `AVG`, `MIN` and `MAX` on a currency field return the corporate currency. | extract (S11) |
| D54-21 | SOSL accepts `convertCurrency(field)` in RETURNING. | extract (S12) |
| D54-22 | Report subtotals and grand totals on currency measures are in the running user's currency. Detail rows keep the record's currency. The result names the currency. | extract (S15) |
| D54-23 | The web session reports whether multi-currency is on and the user's currency. Record pages show the record's currency, with the user's currency in brackets when it differs. | extract (S8) |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G54-01 | No source page was read in full; every fact is a search extract. | open until re-read |
| G54-02 | Whether an API update of `CurrencyIsoCode` converts amounts (C54-01). | assumed |
| G54-03 | CurrencyType key prefix, rate direction and whether IsoCode is updateable. | assumed |
| G54-04 | Changing the corporate currency. | not built |
| G54-05 | Exact error codes and messages for a bad record currency and for `convertCurrency()` misuse. | assumed |
| G54-06 | Dated exchange rates (`DatedConversionRate`). | out of scope |
| G54-07 | `FORMAT()`, alone or around `convertCurrency()`. | not built (Plan 29 gap) |
| G54-08 | The report currency selector and the "(converted)" column. | not built |
| G54-09 | Report filters compare the stored number; they don't convert. | not built |
| G54-10 | `CurrencySettings` in the Metadata API and the dry run. | not built |
| G54-11 | Multi-currency fields in SOAP `getUserInfo` and the identity response. | not built |
| G54-12 | The JSON shape of a `convertCurrency()` column without an alias. The candidate returns it under the field's name. | assumed |
| G54-13 | Roll-up recalculation when a rate changes. Stored totals are per-currency, so nothing is recalculated. | assumed |

Closes G42-09 (SOSL `convertCurrency()`) and G43-06 (report conversion) when
implemented.

## Sources

All via search extracts on 2026-12-10; none loaded in full.

| ID | Page |
|---|---|
| S1 | Object Reference: CurrencyType — `developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-currencytype.html` |
| S2 | Object Reference: frequently occurring fields — `.../object-reference/guide/sforce-api-objects-fequently-occurring-fields.html` |
| S3 | Object Reference: field types — `.../object-reference/guide/field-types.html` |
| S4 | Object Reference: OpportunityLineItem — `.../standard-objects/object-opportunitylineitem.html` |
| S5 | Object Reference: QuoteLineItem — `.../standard-objects/object-quotelineitem.html` |
| S6 | API guide: getUserInfoResult — `developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-getuserinfo-getuserinforesult.html` |
| S7 | API guide: core data objects, status codes — `.../api/guide/sforce-api-calls-concepts-core-data-objects.html` |
| S8 | Help: implications of enabling multiple currencies — `help.salesforce.com/s/articleView?type=5&id=sales.admin_enable_multicurrency_implications.htm` |
| S9 | Help: activating and deactivating currencies — `...id=activating_and_deactivating_currencies.htm` |
| S10 | Help: set your corporate currency — `...id=admin_currency_set_corporate.htm` |
| S11 | SOQL and SOSL Reference: querying currency fields — `developer.salesforce.com/docs/platform/salesforce-soql-sosl/guide/sforce-api-calls-soql-querying-currency-fields.html` |
| S12 | SOQL and SOSL Reference: SOSL currency fields — `.../guide/sforce-api-calls-sosl-querying-currency-fields.html` |
| S13 | Help knowledge article 000394461 |
| S14 | Object Reference: User — `.../standard-objects/object-user.html` |
| S15 | Help: manage multiple currencies — `...id=sales.admin_currency.htm` |
