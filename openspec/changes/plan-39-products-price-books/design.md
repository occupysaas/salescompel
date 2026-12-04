# Design: plan-39-products-price-books

The full design, decisions D39-01 to D39-09 and the review focus are in the
[implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-39-products-price-books.md).
The [compatibility record](../../../docs/compat/plan-39-products-price-books.md)
holds the literal values and their evidence.

## Main choices

- The rules are hooks in the records service, so every API path and the app get
  them. Hooks can now also run around a delete.
- Product names, codes and list prices are copied into columns and kept in step in
  the transaction that changes them.
- Amount is recomputed from the line items in the transaction that changes one, as
  a system write, and recorded in the stage history.
- A single write locks opportunity, price book, product, entry and line item in that
  order.
- Each line keeps its unrounded total in a column outside the catalog.

## Validation and evidence

Focused Go, web and Node tests run locally. Acceptance and browser journeys run
only in GitHub Actions on the finished plan branch. No Salesforce org has been
observed for this plan, so no assumed value is presented as observed behavior.
