# Plan 54 — Multi-currency: documentation review and decisions

Status: 2026-12-10. Task 1 (documentation review) of
[Plan 54](../superpowers/plans/2026-12-10-plan-54-multi-currency.md); design in
the [spec](../superpowers/specs/2026-12-10-plan-54-multi-currency-design.md).
No Salesforce org was contacted. No row is `observed`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public pages are cited and
paraphrased; no text is copied beyond a few words.

- `documented`: the public Salesforce page, read in full in a browser, states the fact.
- `extract`: only a search extract of a public Salesforce page states the fact.
- `assumed`: a candidate choice or an inference. A G54 gap says what would
  settle it.

## How the sources were read

On 2026-12-10 the automated reader got HTTP 403 from `developer.salesforce.com`
and an error shell from `help.salesforce.com`, so the first draft rested on
search extracts. The same day the pages S1, S2, S3, S4, S8, S11, S12, S14 and
S16 were read in full in a browser and the rows they settle are marked
`documented`. S5, S6, S7, S9, S10, S13 and S15 were not re-read; their rows
stay `extract` (G54-01). No third-party page was used.

## CurrencyType

| Fact | Status |
|---|---|
| `IsoCode` is a required, restricted picklist of three-letter ISO 4217 codes, unique in the org. It is set on create and can't be updated. | documented (S1) |
| `ConversionRate` (required) is the rate against the corporate currency. | documented (S1) |
| `DecimalPlaces` (required) is the number of digits after the decimal point, such as 0 for JPY and 2 for USD. | documented (S1) |
| `IsActive` defaults to false when omitted, on insert and on update. Inactive currencies are not offered in picklists. | documented (S1) |
| `IsCorporate` marks the one currency all rates are measured against. It can be moved to another currency, never unset. | documented (S1) |
| Create, query, retrieve, search and update are supported. Clients can't delete. Editing needs Customize Application. The object is absent in single-currency orgs. | documented (S1) |
| A currency can be deactivated, never deleted. | documented (S8) |
| Changing the corporate currency recalculates rates and leaves record amounts alone. | extract (S10) |
| Errors: `INVALID_CURRENCY_ISO`, `INVALID_CURRENCY_CONV_RATE` (rate must be positive), `INVALID_CURRENCY_CORP_RATE` (the corporate rate can't be changed). | extract (S7) |

## CurrencyIsoCode on records

| Fact | Status |
|---|---|
| The field exists only when multi-currency is on, on every object that can have currency fields, and gives the currency of all that record's currency fields. | documented (S2, S3) |
| It is a restricted picklist of the org's CurrencyType codes. An undefined code rejects the operation. | documented (S3) |
| When omitted on create, it is the user's default currency. | extract (S6) |
| A record may keep a currency that was later deactivated. | extract (S9) |
| OpportunityLineItem: not editable, always the opportunity's. The API rejects a change to an opportunity's price book or currency while it has line items. A line item whose entry is in another currency than the opportunity is an error. | documented (S4) |
| QuoteLineItem: not editable, always the quote's. | extract (S5) |
| PricebookEntry: one entry per product, price book and currency. A custom entry using the standard price reads the standard entry with the same product and currency. | documented (S16) |
| PricebookEntry: the currency can't change after creation. | extract (S13) |
| `User.DefaultCurrencyIsoCode` is a nillable restricted picklist, the user's default currency for new records, present only with multi-currency. | documented (S14) |
| Deactivating a user's personal currency resets that user to the corporate currency. | extract (S9) |

## Queries and reports

| Fact | Status |
|---|---|
| `convertCurrency(field)` is allowed in SELECT and converts to the user's currency. It needs multi-currency. | documented (S11) |
| It is an error in WHERE, and can't be used with ORDER BY. | documented (S11, S12) |
| It can be aliased. An alias is required when the same field is selected twice. | documented (S12); SOQL page shows an alias |
| It can't be applied to an aggregate. With GROUP BY or HAVING, aggregates on currency fields return the corporate currency. A prefixed literal can't be used with an aggregate. | documented (S11) |
| A WHERE literal may carry an ISO prefix (`Amount > USD5000`). It matches by equivalent value, and the code must be active. Without a prefix the stored number is compared. | documented (S11, S12) |
| An `IN` list can't mix prefixed and plain values. | documented (S11) |
| SOSL accepts `convertCurrency(field)` in RETURNING. | documented (S12) |
| Report rows show the record's currency. Totals show the user's personal currency by default. | extract (S15) |
| Enabling multi-currency can't be undone, and existing records are stamped with a default currency code. | documented (S8) |
| Converted amounts go record → corporate → user's currency. After enabling, a custom currency field's decimal places are ignored in favour of the currency's. | documented (S8) |

## Contradictions

**C54-01. Does changing `CurrencyIsoCode` convert the amounts?** The Object
Reference (S3, read in full) says an API update of the code converts every
currency value on the record at the org's rates, and values set in the same
call are taken as already in the new currency. A Help extract (S15) says the
numbers stay. The candidate implements the API page (D54-12): it is the API
contract, and SalesCompel's app writes through the same API.

## Candidate decisions

| ID | Decision | Basis |
|---|---|---|
| D54-01 | Multi-currency is off for every tenant until an operator runs `salescompel currency enable`. It can't be turned off. | documented (S8); CLI like Plan 34's defaults |
| D54-02 | A single-currency tenant is unchanged: no `CurrencyIsoCode` field, no `CurrencyType` object in describe, `convertCurrency()` refused. | documented (S1, S2, S11) |
| D54-03 | Enabling creates one CurrencyType for the org's currency (corporate, active, rate 1), adds `CurrencyIsoCode` to every object that has a currency field, custom objects included, and stamps every existing row with the corporate code. | documented (S8) |
| D54-04 | A custom currency field added later to an object without `CurrencyIsoCode` adds the field in the same transaction. | assumed |
| D54-05 | CurrencyType has prefix `01L` and the fields IsoCode, ConversionRate, DecimalPlaces, IsActive, IsCorporate and the audit fields. | prefix assumed (G54-03) |
| D54-06 | `ConversionRate` is units of the currency per one corporate unit, stored as `numeric(18,6)`. | assumed (G54-03) |
| D54-07 | CurrencyType is created and updated through the REST record endpoints by a user with Modify All Data. It can't be deleted. IsoCode can't be changed. | documented (S1); gate assumed, since Customize Application isn't modelled |
| D54-08 | IsoCode must be one of a built-in ISO 4217 list, which also gives the default DecimalPlaces. | assumed |
| D54-09 | Moving `IsCorporate` to another currency is refused. | G54-04 |
| D54-10 | `CurrencyIsoCode` is a restricted picklist of active currencies. A missing, unknown or inactive code on write returns `INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST`; a stored inactive code may stay. | documented (S3); inactive rule extract (S9); error code assumed (G54-05) |
| D54-11 | The default on create is the user's `DefaultCurrencyIsoCode`. A principal with no user row gets the corporate currency. | extract (S6) |
| D54-12 | Changing `CurrencyIsoCode` on update converts the record's other writable currency fields at the current rates, rounded to the new currency's decimal places. A currency field set in the same update is taken as given. | documented (S3); rounding assumed |
| D54-13 | OpportunityLineItem and QuoteLineItem take the parent's code and refuse to write it. Quote takes its opportunity's. An opportunity with line items or quotes refuses a currency change. | documented (S4); QuoteLineItem extract (S5); quote rule assumed |
| D54-14 | PricebookEntry currency is set on create only. Uniqueness becomes price book, product and currency. A custom entry needs a standard entry in the same currency. A line item's entry must be in the opportunity's or quote's currency. | documented (S4, S16); create-only is extract (S13) |
| D54-15 | Campaign opportunity totals are converted into the campaign's currency. | assumed |
| D54-16 | `User.DefaultCurrencyIsoCode` appears when multi-currency is on and defaults to the corporate currency. Deactivating a currency resets its users to corporate. | documented (S14); reset extract (S9) |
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
| G54-01 | S5, S6, S7, S9, S10, S13 and S15 were not read in full. | open |
| G54-02 | The UI may keep the numbers when a record's currency changes (S15 extract); the API converts (S3). | settled for the API |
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
| G54-14 | A CurrencyType setup page in the web app. Currencies are managed through the API (`sobjects/CurrencyType`) and `salescompel currency enable`. | not built |
| G54-15 | A currency picker on record pages. `CurrencyIsoCode` is in describe and accepted by the API, but stored page layouts don't place it. | not built |
| G54-16 | Client acceptance steps (jsforce, simple-salesforce) and a browser journey. They need an acceptance tenant with multiple currencies, and enabling can't be undone. | open |
| G54-17 | Plan 46 export, load and reconcile in a multi-currency tenant are untested. A bundle exported from one carries `CurrencyIsoCode` on records and the CurrencyType rows; loading it needs a target with the same currencies enabled, and reconcile compares the codes as plain values. | open |

Closes G42-09 (SOSL `convertCurrency()`) and G43-06 (report conversion) when
implemented.

## Sources

Read 2026-12-10. S1–S4, S8, S11, S12, S14 and S16 in full in a browser; the rest through search extracts.

| ID | Page |
|---|---|
| S1 | Object Reference: CurrencyType — `developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-currencytype.html` |
| S2 | Object Reference: frequently occurring fields — `.../object-reference/guide/sforce-api-objects-fequently-occurring-fields.html` |
| S3 | Object Reference: field types — `.../object-reference/guide/field-types.html` |
| S4 | Object Reference: OpportunityLineItem — `.../standard-objects/object-opportunitylineitem.html` |
| S5 | Object Reference: QuoteLineItem — `.../standard-objects/object-quotelineitem.html` |
| S6 | API guide: getUserInfoResult — `developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-getuserinfo-getuserinforesult.html` |
| S7 | API guide: core data objects, status codes — `.../api/guide/sforce-api-calls-concepts-core-data-objects.html` |
| S8 | Help: considerations for enabling multiple currencies — `help.salesforce.com/s/articleView?type=5&id=sales.admin_enable_multicurrency_implications.htm` |
| S9 | Help: activating and deactivating currencies — `...id=activating_and_deactivating_currencies.htm` |
| S10 | Help: set your corporate currency — `...id=admin_currency_set_corporate.htm` |
| S11 | SOQL and SOSL Reference: querying currency fields — `developer.salesforce.com/docs/platform/salesforce-soql-sosl/guide/sforce-api-calls-soql-querying-currency-fields.html` |
| S12 | SOQL and SOSL Reference: SOSL currency fields — `.../guide/sforce-api-calls-sosl-querying-currency-fields.html` |
| S13 | Help knowledge article 000394461 |
| S14 | Object Reference: User — `.../standard-objects/object-user.html` |
| S15 | Help: manage multiple currencies — `...id=sales.admin_currency.htm` |
| S16 | Object Reference: PricebookEntry — `.../standard-objects/object-pricebookentry.html` |
