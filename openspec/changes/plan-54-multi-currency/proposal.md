# Multi-currency

## Why

A company that sells in several currencies records each deal in its own currency and still needs totals it can compare. Today every amount in a tenant is in one currency.

## What Changes

Let an operator turn on multiple currencies for a tenant. Add CurrencyType with static conversion rates, `CurrencyIsoCode` on every object with a currency field, `User.DefaultCurrencyIsoCode`, `convertCurrency()` in SOQL and SOSL, ISO-prefixed currency literals, aggregates in the corporate currency, report totals in the user's currency, and both currencies in the app.

## Impact

A tenant that does not enable the feature is unchanged. Enabling can't be undone. One migration adds a nullable column to the money tables. Dated rates, changing the corporate currency, `FORMAT()` and the report currency selector are outside this change. The [compatibility record](../../../docs/compat/plan-54-multi-currency.md) gives the documentation review (search extracts only; no page read in full, no org observed), the decisions D54-01 to D54-23 and the gaps G54-01 to G54-13.
