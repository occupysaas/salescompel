# Spec: products

## Purpose

Keep a Salesforce-compatible subset of products, price books and prices, and put
products on opportunities. Literal values and their evidence are defined by the
Plan 39 compatibility record.

## ADDED Requirements

### Requirement: Catalog and upgrade
<!-- id: prod-01 -->
Every tenant SHALL have Product2, Pricebook2, PricebookEntry and
OpportunityLineItem, and exactly one standard price book. A forward-only migration
SHALL bring existing tenants to the same state with forced tenant RLS, and SHALL
NOT change access held by custom profiles or permission sets.

#### Scenario: existing tenant upgrade
- **WHEN** a tenant created before this change is upgraded
- **THEN** its catalog, standard price book, seeded grants and unedited layouts match a new tenant
- **AND** an edited layout is unchanged

### Requirement: Prices
<!-- id: prod-02 -->
A price book SHALL hold at most one entry per product. Creating or activating a custom
entry SHALL need an active standard entry for its product. An entry that uses the standard price SHALL
follow it. The standard price book SHALL NOT be created or deleted by a client.

#### Scenario: custom price without a standard price
- **WHEN** a client creates a custom entry for a product without an active standard entry
- **THEN** the write is refused and no entry exists

### Requirement: Line items
<!-- id: prod-03 -->
A line item SHALL reference an active entry of its opportunity's price book and
SHALL be created with a quantity and exactly one of UnitPrice and TotalPrice. The
other price SHALL be computed with the discount. A change of Quantity alone SHALL
hold TotalPrice.

#### Scenario: quantity change
- **WHEN** a line of 100 units at 100.00 is updated with Quantity 10 only
- **THEN** TotalPrice stays 10000.00 and UnitPrice becomes 1000.00

### Requirement: Opportunity amount
<!-- id: prod-04 -->
While an opportunity has line items, its Amount SHALL equal the rounded sum of
their unrounded totals, SHALL change in the transaction that changes a line, and
SHALL be recorded in the stage history. A client's Amount SHALL be ignored and a
change of its price book SHALL be refused.

#### Scenario: rounding
- **WHEN** an opportunity has three lines with an unrounded total of 9.995 each
- **THEN** its Amount is 29.99

### Requirement: Access
<!-- id: prod-05 -->
Line items SHALL be visible only with Read on the Opportunity object and record, on
every API and query path, and SHALL be written only with Edit on both. The Amount roll-up SHALL NOT need
permission to edit Amount, and SHALL NOT grant it.

#### Scenario: hidden opportunity
- **WHEN** a user cannot read an opportunity
- **THEN** its line items are absent from reads, queries, subqueries and aggregates

#### Scenario: line permission without opportunity permission
- **WHEN** a user has full access to line items but only Read on Opportunity
- **THEN** creating, changing and deleting a line item are refused and Amount is unchanged
