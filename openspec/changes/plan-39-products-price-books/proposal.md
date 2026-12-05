# Change: plan-39-products-price-books

## Why

SalesCompel can track a deal but not what is being sold. Amount is typed by hand,
and a tenant has no catalog or prices. The
[implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-39-products-price-books.md)
defines the scope and design; this package restates its requirements.

## What Changes

- Add Product2, Pricebook2, PricebookEntry and OpportunityLineItem for new and
  existing tenants, with one seeded standard price book each.
- Add Pricebook2Id and HasOpportunityLineItem to Opportunity.
- Compute line totals, and Opportunity Amount from its line items.
- Activate Products and Price Books in the app, with price and line item lists.

## Capabilities

### New Capabilities

- `products`: product catalog, prices and opportunity line items.

### Modified Capabilities

- Opportunities: price book, Amount roll-up and its history.
- Permissions and sharing: grants of the seeded profiles; line items follow
  their opportunity.

## Impact

Catalog, records service, SOQL sharing, layout seeds, public OpenAPI, Vue
application, locale catalogs and compatibility clients. One forward-only
migration takes its number at merge.

Multi-currency (roadmap §5), price book sharing levels, archiving, schedules and
quotes are outside this change.
