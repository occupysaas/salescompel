# Plan 54 — Multi-currency: design

Brief: [Plan 54](../../paths/plan-54-multi-currency.md), issue
[#61](https://github.com/occupysaas/salescompel/issues/61). Roadmap §4, “If
ready, never waited for”. Sources, decisions D54-01 to D54-23 and gaps:
[compatibility record](../../compat/plan-54-multi-currency.md).

## Intent

An operator can turn on multiple currencies for a tenant. After that each
record with money on it says which currency it is in, an administrator keeps
the list of currencies and their rates, queries and report totals can return
amounts in the reader's currency, and the app shows both.

## Reference review (2026-12-10)

Nothing was observed. The CurrencyType, field types, OpportunityLineItem,
PricebookEntry, User, SOQL and SOSL `convertCurrency()` and enabling pages
were read in full; the rest rest on search extracts (G54-01).

## Goals

- A tenant that never enables the feature behaves exactly as today.
- `CurrencyType` with static rates, through REST, SOQL and describe.
- `CurrencyIsoCode` on every object with a currency field, with the parent
  rules for line items, quotes and price book entries.
- `User.DefaultCurrencyIsoCode`.
- `convertCurrency()` in SOQL and SOSL, ISO-prefixed literals, and aggregates
  in the corporate currency.
- Report totals in the user's currency (closes G43-06; SOSL closes G42-09).
- The web app shows the record's currency and the user's.
- Exact decimal arithmetic throughout; no floating point.

## Non-goals

Dated rates, changing the corporate currency, `FORMAT()`, the report currency
selector, converted report filters, `CurrencySettings` metadata, locale number
formats (G33-07). Each is a recorded gap.

## Constraints

- PostgreSQL row-level security on every new table; the records login gets
  only what it needs.
- One migration, numbered at merge.
- No source file over 500 lines.
- “Upgrade matches new tenant” must still hold: a new tenant and an upgraded
  one have the same catalog.

## Approaches

**A. Columns always, fields on enable (chosen).** The migration adds a
nullable `currency_iso_code char(3)` to every seeded table that has a currency
column, and to its recycle-bin twin. The catalog gets the `CurrencyIsoCode`
field definition only when the tenant enables the feature. New and upgraded
tenants stay identical, single-currency describe is unchanged, and enabling is
catalog rows plus one `UPDATE` per table.

**B. Everything on enable.** `ALTER TABLE` at enable time for seeded tables
too. Rejected: seeded tables are shared by all tenants, so one tenant's switch
would be DDL for everyone.

**C. Always on.** Every tenant gets the field with one currency. Rejected: it
changes describe for every existing client and contradicts D54-02.

Custom object tables are per tenant, so they do get their column at enable
time, through the existing `AlterRecordColumn` path.

## Design

### Storage

- `sc_catalog.settings.multi_currency boolean NOT NULL DEFAULT false`.
- `sc_setup.currency_types (tenant_id, id, iso_code, conversion_rate
  numeric(18,6), decimal_places, is_active, is_corporate, audit columns)`,
  unique on tenant and code, one corporate row per tenant by partial unique
  index, RLS by tenant.
- `sc_setup.users.default_currency_iso_code char(3)`.
- `currency_iso_code` on the seeded money tables and bin twins.
- `pricebook_entries` uniqueness becomes price book, product and
  `coalesce(currency_iso_code,'')`.

### Enabling

`salescompel currency enable --tenant …` runs one owner transaction: set the
flag, insert the corporate CurrencyType from the org's existing currency,
insert the `CurrencyIsoCode` field and its permissions on each object with a
currency field (altering custom tables), add `User.DefaultCurrencyIsoCode`,
stamp every row, bump the catalog revision. Running it twice is a no-op.

### Catalog

`internal/metadata/currency.go` holds the ISO 4217 list, the CurrencyType
object definition and `EnableMultiCurrency`. The snapshot carries
`MultiCurrency` and the active currencies, so binders and writers never query
for them per row. `CurrencyIsoCode`'s picklist values are the tenant's
currencies, read from the snapshot.

### Writes

- `internal/records/currency.go`: a hook step that defaults the code on
  create, validates it on write (D54-10 to D54-12), and applies the parent
  rules (D54-13, D54-14) inside the row locks the line-item and quote code
  already takes.
- `internal/records/setup_write_currency.go`: CurrencyType create and update
  with the three documented error codes; deactivation resets users.
- Campaign totals convert through the two rates (D54-15).

### Queries

- Parser: `convertCurrency(field)` and the prefixed literal token.
- Binder: accept in SELECT only; refuse elsewhere (D54-18), following the
  `toLabel` precedent. The principal gains `Currency`, loaded beside
  `Location`.
- Compiler: `round(amount * userRate / recordRate, userDecimals)`, with the
  two rates read by a join on `sc_setup.currency_types`. A row with no code
  uses the corporate rate. Aggregates on currency fields divide by the row's
  rate first (D54-20).
- SOSL: the RETURNING list accepts the call and reuses the binder.

### Reports

Aggregates already come back in the corporate currency from SOQL. The roll-up
multiplies each total by the user's rate with `big.Rat` and rounds once at the
end. The result gains `currencyIsoCode`.

### Web app

- Session user gains `currency` and `multiCurrency`.
- One `money` helper replaces the hard-coded `USD` and the single corporate
  code: it formats in the record's currency and adds the user's in brackets
  when they differ.
- `CurrencyIsoCode` renders as a picklist in forms. A CurrencyType list page
  under Setup lets an administrator add currencies and edit rates.
- Report and dashboard totals use the result's currency.
- New strings go into all five catalogs.

### API description and clients

`api/candidate-openapi.yaml` gains CurrencyType and the new fields. Acceptance
adds `currency/jsforce-convert`, `currency/python-types` and a browser journey.

## Testing

- Unit: parser, binder refusals, rate arithmetic at the rounding edges, ISO
  list.
- Database: enable twice; upgrade equals new tenant; line item, quote and
  price book entry rules; single-currency tenant unchanged; runtime role can
  read `currency_types`.
- Acceptance: the three steps above in the Linux run.

## Left to the builder

File splits to stay under 500 lines, test names, and the exact error messages
(recorded as assumed).
