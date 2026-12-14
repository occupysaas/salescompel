# Multi-currency

## ADDED Requirements

### Requirement: Off by default

A tenant SHALL have multi-currency off until an operator enables it, and enabling SHALL NOT be reversible.

#### Scenario: Single currency

- **WHEN** a client describes Opportunity in a tenant that has not enabled multi-currency
- **THEN** there is no `CurrencyIsoCode` field, and `convertCurrency()` in a query returns `MALFORMED_QUERY`.

### Requirement: Enabling

Enabling SHALL create a corporate CurrencyType from the org's currency with rate 1, add `CurrencyIsoCode` to every object with a currency field, add `User.DefaultCurrencyIsoCode`, and stamp existing records with the corporate code.

#### Scenario: Existing records

- **WHEN** a tenant with opportunities is enabled
- **THEN** every opportunity returns the corporate code in `CurrencyIsoCode` and its amounts are unchanged.

### Requirement: Currency types

CurrencyType SHALL be creatable and updatable by a user with Modify All Data, SHALL NOT be deletable, and SHALL reject an unknown ISO code, a rate that is not positive, and a change to the corporate currency's rate.

#### Scenario: Bad rate

- **WHEN** a client creates a CurrencyType with `ConversionRate` 0
- **THEN** the response is `INVALID_CURRENCY_CONV_RATE`.

### Requirement: Record currency

A record's `CurrencyIsoCode` SHALL default to the creating user's default currency and SHALL be an active currency when written. Changing it SHALL convert the record's other currency fields at the current rates, except fields set in the same update.

#### Scenario: Default

- **WHEN** a user whose default currency is EUR creates an opportunity without a code
- **THEN** the opportunity's `CurrencyIsoCode` is EUR.

### Requirement: Parent currency

Opportunity and quote line items SHALL take their parent's currency and refuse a write to it. A quote SHALL take its opportunity's. An opportunity with line items SHALL refuse a currency change. A price book entry's currency SHALL be set only on create, and a line item's entry SHALL be in its parent's currency.

#### Scenario: Mismatched entry

- **WHEN** a client adds a line item whose price book entry is in USD to an opportunity in EUR
- **THEN** the write is refused.

### Requirement: convertCurrency

`convertCurrency(field)` SHALL be accepted in the SOQL SELECT list and the SOSL RETURNING list on a currency field and SHALL return the amount in the running user's currency. It SHALL be refused in WHERE, ORDER BY, GROUP BY and HAVING and with aggregates.

#### Scenario: Converted amount

- **WHEN** a user whose currency is USD selects `convertCurrency(Amount)` from an opportunity of 100 EUR, with EUR at 0.5 per USD
- **THEN** the value is 200.

### Requirement: Currency literals and aggregates

A WHERE comparison on a currency field SHALL accept an ISO-prefixed literal and compare by equivalent value. Aggregates on currency fields SHALL return the corporate currency.

#### Scenario: Prefixed literal

- **WHEN** a query filters `Amount > USD150` with the rates above
- **THEN** the 100 EUR opportunity matches.

### Requirement: Report totals

Report subtotals and grand totals on currency measures SHALL be in the running user's currency, and the result SHALL name that currency.

#### Scenario: Mixed currencies

- **WHEN** a report sums opportunities of 100 EUR and 100 USD for a USD user, with EUR at 0.5 per USD
- **THEN** the grand total is 300 and the currency is USD.

### Requirement: App display

The app SHALL show a record's amounts in the record's currency and, when the user's currency differs, the converted amount beside it.

#### Scenario: Different currency

- **WHEN** a USD user opens the 100 EUR opportunity
- **THEN** the Amount shows EUR 100 with USD 200 in brackets.
