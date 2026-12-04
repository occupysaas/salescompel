# Plan 39 — Products and Price Books Implementation Plan

**Goal:** Let a tenant keep a product catalog with prices and put products on
an opportunity. The work covers:
- products, price books and price book entries, with one standard price book
- opportunity line items, with prices, discounts and totals
- an opportunity Amount that follows its line items
- the same rules through REST, SOQL, Composite, Collections and the app

**Brief:** [plan-39-products-price-books](../../paths/plan-39-products-price-books.md).
Issue #29. Size: Short, so there is no separate spec; the design is in this
file. The literal values and their evidence are in the
[compatibility record](../../compat/plan-39-products-price-books.md).

**Builds on:** [Plan 38](2026-12-02-plan-38-opportunities.md) (hooks, history,
opportunity access), Plan 33 (permissions), Plan 36 (app shell).

**Tech stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5, Vue 3 / TypeScript,
vue-i18n, JSforce, simple-salesforce, Salesforce CLI. No new dependency.

## Design

### Objects

- **Product2** (`01t`, `public.products`): Name, ProductCode, Description,
  IsActive, Family, StockKeepingUnit, QuantityUnitOfMeasure.
- **Pricebook2** (`01s`, `public.pricebooks`): Name, Description, IsActive, and
  the system-written IsStandard. Every tenant has exactly one standard price
  book, seeded. A partial unique index enforces "at most one".
- **PricebookEntry** (`01u`, `public.pricebook_entries`): Pricebook2Id and
  Product2Id (set on create only), UnitPrice, IsActive, UseStandardPrice, and
  the system-written Name and ProductCode copied from the product. One entry
  per product and price book.
- **OpportunityLineItem** (`00k`, `public.opportunity_line_items`):
  OpportunityId and PricebookEntryId (set on create only), Quantity, UnitPrice,
  TotalPrice, Discount, ServiceDate, Description, SortOrder, and the
  system-written Product2Id, ProductCode, Name and ListPrice.
- **Opportunity** gains Pricebook2Id and the system-written
  HasOpportunityLineItem.

UnitPrice and TotalPrice are nillable in the catalog and the database, because
either may be left out. The hooks refuse a result without a price. Both are
therefore under field-level security, and the seeded profiles get the grants.

None of the four new objects has an owner. Deletes: a product cascades to its
entries and a price book to its entries. An entry used by a line item, and a
price book used by an opportunity, refuse the delete. An opportunity cascades to
its line items.

### Price book rules

A hook per object in `internal/records`, so every path gets them.

- IsStandard is never written by a client. The standard price book can be
  renamed and deactivated, and cannot be deleted.
- Creating a custom entry, or setting it active, needs an active standard entry
  for the same product. Other updates do not.
- `UseStandardPrice = true` takes UnitPrice from the standard entry and follows
  it when the standard price changes. A UnitPrice sent for such an entry, on
  create or later, is replaced. Without UseStandardPrice, UnitPrice is required.
- UseStandardPrice on a standard entry is stored as false.
- UnitPrice cannot be negative, on entries and on line items.
- Deleting a standard entry deletes the product's custom entries. If a line item
  uses any of them, the whole delete is refused.
- Renaming a product or changing its code updates the copies on its entries and
  line items. Changing an entry's price updates ListPrice on its line items and
  never their sales price. A standard price change does both for the custom
  entries that use it, in the same transaction, because no hook runs for them.
- A lookup to Product2, Pricebook2 or PricebookEntry that a caller sends needs
  object Read on the target, on entries, line items and `Opportunity.Pricebook2Id`.
  Otherwise it is an invalid reference, like one that does not exist.

### Line item rules

- Create needs PricebookEntryId, Quantity and exactly one of UnitPrice and
  TotalPrice. Quantity cannot be zero.
- `total = UnitPrice x Quantity x (1 - Discount/100)`.
- Every sent number is first rounded to its field's scale with
  `fieldtype.Decimal`, then computed with exact rationals (`math/big`). Computed
  values are written as decimal strings, so the range checks apply to them.
- On create, a null or empty price counts as not sent. On update it is refused.
- A Quantity or Discount equal to the stored value counts as not sent. A null
  Discount equals 0.
- On update:

  | Sent | Result |
  | --- | --- |
  | UnitPrice (with or without Quantity, Discount) | TotalPrice is computed |
  | TotalPrice (with or without Quantity, Discount) | UnitPrice is computed |
  | Quantity only | TotalPrice is held, UnitPrice is computed |
  | Discount only | UnitPrice is held, TotalPrice is computed |
  | Quantity and Discount, without a price | refused |
  | UnitPrice and TotalPrice | refused |

- At 100 percent discount the total is 0 and UnitPrice cannot be computed. A
  change of Quantity alone then keeps UnitPrice. A TotalPrice sent is refused.
- The line's Name is the opportunity's name, a space and the product's name.
  Renaming the opportunity updates it, like renaming the product.
- The entry must be active, its price book too, and it must belong to the
  opportunity's price book. An opportunity without a price book takes the
  entry's. An inactive product with an active entry can be added.
- A later change of an entry, product or price book to inactive leaves existing
  line items editable.

### Opportunity roll-up

- After a line item is created, changed or deleted, the same transaction sets
  HasOpportunityLineItem and, while lines exist, Amount. The stage history gets a
  row when Amount changed, through the code that writes it today.
- Amount is the rounded sum of the unrounded line totals. The column
  `total_exact numeric(30,8)`, which is not in the catalog, holds a line's
  unrounded total: the formula's result when TotalPrice was computed, the sent
  value when it was sent, and the old value when it was held. The formula has at
  most 8 decimals, so nothing is lost. The stored prices alone cannot tell these
  cases apart.
- The roll-up is a direct write, not an ordinary update: lock the opportunity,
  sum in a new statement, write Amount and the flag, then call `opportunityAfter`
  with the rows before and after.
- A client's Amount is ignored while lines exist. Changing Pricebook2Id then is
  refused. An opportunity update that sends either first locks the opportunity,
  and looks for lines in a later statement.
- When the last line goes, Amount keeps its value and can be edited again.

### Access

- **Products, price books and entries** follow object permissions only. The
  price book sharing settings are gap G39-01.
- **Line items** follow their opportunity. Reading one needs Read on the
  Opportunity object and the record. Creating, changing or deleting one needs Edit
  on the Opportunity object and the record. Record access alone is not enough,
  because it is open to everyone under the default sharing setting. Creating one
  also needs Read on Product2, Pricebook2 and PricebookEntry.
- **The roll-up is system-written.** It needs neither Edit on Amount nor any
  permission on the copied fields.
- **Seeded profiles:** Standard User reads products, price books and entries and
  has full access to line items. Read Only reads all four. System Administrator
  reaches them through Modify All Data. Custom profiles and permission sets get
  nothing on upgrade. HasOpportunityLineItem is not nillable, so it has no
  field-level security, and whoever reads an opportunity sees it.

### Lock order

Opportunity, price book, product, entry (by id), line item (by id).

- **Line write:** the opportunity `FOR UPDATE`; the price book, product and entry
  `FOR SHARE`; then the line.
- **Entry write:** the price book `FOR SHARE`, the product `FOR UPDATE`, then the
  entries. So the entries of one product are written one at a time.
- **Rename** of a product or an opportunity: after its own row, lock the line items
  in id order, then compute the names in a second statement. One statement would
  use a name read before it waited.
- **Deletes** run no hook for rows removed by a cascade, so each takes its locks
  first. An opportunity locks its line items in id order. A product locks its
  entries. A price book locks itself, is refused if a plain query finds an
  opportunity that uses it, and then locks its entries in id order. Without that query the foreign key check would wait
  for an opportunity that a line write holds.
- These locks come after the access check of the record itself.

This order holds for one record write, with one exception: deleting the target of a
tenant's own lookup on line items clears that lookup in storage order, without a
hook. A Composite or Collections request holds its
locks until it ends, so it can still deadlock with another request that touches the
same records in another order. In both cases PostgreSQL aborts one completely
(G39-10).

## Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D39-01 | Which fields? | The subset above. Schedules, currency, quotes, revenue and commerce fields are out. |
| D39-02 | Is the standard price book seeded? | Yes, active, named Standard Price Book. The documentation says it must be active before prices are loaded; a tenant has no setup page to activate it. |
| D39-03 | Standard User on products? | Read only. A seller uses the catalog; an administrator keeps it. `assumed`. |
| D39-04 | An opportunity without a price book? | The first line item sets it. The documentation only says that lines need one. `assumed`. |
| D39-05 | Amount after the last line? | Kept. The documentation says so for a changed price book; for deleted lines it is `assumed`. |
| D39-06 | Where do Name, ProductCode and ListPrice copies live? | In columns, kept in step by the hooks. SOQL then filters and sorts on them like on any field. |
| D39-07 | Delete hooks? | `Hook` gets `BeforeDelete` and `AfterDelete`, run after the access check. The contact-role special case in `deleteRecord` stays where it is. |
| D39-08 | Line item permissions? | Their own object permission rows, as for contact roles (Plan 38). `assumed`. |
| D39-09 | How does a hook write `total_exact`? | `Before` gets a second map for physical columns outside the catalog, passed on to the existing `extra` argument. Existing hooks ignore it. |
| D39-10 | What does the form send when only Quantity changes? | The shown sales price too, so the saved line has the price the form showed and a new total. Quantity alone would hold the total and change the price. The same for Discount. `assumed`. |
| D39-11 | How does one open a record whose related list has no name column? | An Open link at the end of the row, when the caller's object permissions allow a change. Entries and contact roles need it; history rows get none. |
| D39-12 | Which objects are searchable and have list views (Plan 42)? | Product2 and Pricebook2, as the Plan 42 design says for later track C objects. Entries and line items are not, like contact roles. The seed and the migration index the standard price book, because no backfill follows them. |

**Out of scope, each recorded as a gap:** multi-currency (roadmap §5), price book
sharing levels, archiving, product and revenue schedules, quotes,
TotalOpportunityQuantity, and choosing several products in one step in the app.

## Global constraints

- **Migration.** Forward-only with an upgrade test. `00NN` is the next free
  number at merge time. Plan 37 has an open pull request with a migration; the
  later merge renumbers.
- **RLS.** Forced on every new table, with a tenant policy and an isolation test.
- **File size.** No source file over 500 lines. `internal/records/write.go` is at
  480, so new logic goes in new files.
- **DCO.** Every commit uses `git commit -s` and carries `Refs #29`.
- **Provenance.** Literal values come from the compatibility record, never from
  memory. Each is marked `observed`, `documented` or `assumed`.
- **Salesforce orgs.** None is used until the maintainer authorizes one.
- **Local checks.** Focused Go tests, `go vet ./...`, `gofmt -l .`, the web and
  Node type checks and builds, file size, migrations and DCO. The acceptance
  script and Playwright run in CI only.
- **Existing assertions.** A test may change only where this plan makes its old
  value false. The commit message lists each one. None is removed or relaxed.

## Review focus

1. **Amount never drifts.** After any mix of concurrent line creates, updates,
   deletes and opportunity updates, Amount equals the sum of the lines. That
   includes an Amount sent just before the first line is added. (Task 4)
2. **No deadlock between single writes:** price change, line write, product or
   opportunity rename, and the deletes. (Tasks 3 and 4)
3. **No access through the back door.** A line item, its subquery, aggregates and
   semi-joins are hidden when the opportunity is. A caller who cannot read
   products cannot learn a product's name by adding a line or an entry. A caller
   without Edit on Opportunity cannot change Amount through a line. (Tasks 2 to 4)
4. **A system write is not a permission.** The roll-up works for a caller without
   Edit on Amount, and that caller still cannot write Amount. (Task 4)
5. **Exact decimals.** Prices never pass through a float. (Tasks 3 and 4)
6. **Upgraded tenants keep their access and their edited layouts.** (Task 2)

---

## Task 1: Compatibility record

**Files:** `docs/compat/plan-39-products-price-books.md`,
`docs/compat/sources.yaml`, `openspec/changes/plan-39-products-price-books/`, this
plan.

- [x] Record fields, rules, errors, prefixes, defaults, decisions and gaps, each
      with its source or the reason it is assumed.
- [x] Write the OpenSpec change.
- [x] Review by a strong model; address the findings.

## Task 2: Catalog, storage, permissions, layouts and migration

**Files:** `internal/metadata/seed_product.go` (new), `seed.go`,
`seed_opportunity.go`; `internal/migration/migrations/00NN_products.sql` (new),
`migrate.go`; `internal/policy/sharing.go`, `permissions.go`; `internal/soql/sharing.go`;
`internal/platform/runtime_privileges.go`, `sharing_admin.go`;
`internal/layout/body.go`, `seed.go`; tests beside each.

- [x] The four objects and the two Opportunity fields, for new tenants.
- [x] Tables, constraints, indexes, forced RLS and runtime grants.
- [x] The migration seeds existing tenants: catalog, standard price book, grants
      of the seeded profiles, and layouts. An edited Opportunity layout is kept.
- [x] Line items follow the opportunity's record access and object Read on every
      read path.
- [x] Tests: an upgraded tenant equals a new one; tenant isolation per table;
      custom profiles gain nothing; the runtime privilege matrix.

## Task 3: Product, price book and entry rules

**Files:** `internal/records/product.go` and `pricebook_entry.go` (new), `hooks.go`,
`write.go`, `opportunity.go`; `internal/platform/sharing_admin.go`;
`internal/policy/permissions.go`; tests in `internal/platform/product_*_test.go`.

- [x] Delete hooks and the map for physical columns (D39-07, D39-09).
- [x] Every rule under "Price book rules" for products, price books, entries and
      `Opportunity.Pricebook2Id`, each with a test that fails without it.
- [x] From the review of Task 2: the operator commands refuse a sharing default and
      an owner rule for an object without an owner, where they would do nothing. A
      line item's Modify All needs Edit on Opportunity. Tests with View All and
      Modify All on the line item object, and a runtime grant that is refused.
- [x] Concurrency: two creates of one entry; a standard price change against a
      custom entry create; a product rename against an entry create; a product
      delete against an entry create.

## Task 4: Line items and the opportunity roll-up

**Files:** `internal/records/line_item.go` and `line_item_total.go` (new),
`opportunity.go`; tests in `internal/platform/line_item_*_test.go`.

- [x] Every row of the update table, with derived decimal values. Also unchanged
      and null values, rounding before computing, 100 percent discount, and range
      overflow of a total and of Amount.
- [x] Amount from held and sent totals: ten lines of Quantity 1, Discount 33.33
      and TotalPrice 10.00 give 100.00.
- [x] A standard price change reaches ListPrice on lines of custom entries. Both
      renames reach the line names.
- [x] Roll-up, history, ignored Amount, refused price book change.
- [x] Access at each opportunity level, without Edit or Read on the Opportunity
      object, and without product permissions.
- [x] Composite, Collections and rollback leave no partial roll-up.
- [x] From the review of Task 3: a price book delete locks its entries in id order; a
      negative price is refused also where the standard price would replace it; the
      standard entry's delete races a custom entry's create; a refused delete whose
      line uses the standard entry itself leaves every entry.
- [x] Concurrency tests for Review Focus 1 and 2: Amount sent against the first
      line, price book delete against the first line, opportunity delete against a
      price change, and the two renames against each other.

## Task 5: API description

This task also adds three tests from the review of Task 4: a line create against a
product rename, a stage and an Amount sent together while lines exist, and line
writes without Read on Opportunity.

**Files:** `api/candidate-openapi.yaml`, `compat/clients/node/` (operations,
inventory, schema tests). The schemas are generated from the Go catalog.
`describe-field-types.json` covers Account and Contact only and does not change.

- [x] Describe, create, read, update and delete for the four objects, the new
      Opportunity fields and the child relationships, with `x-source`.

## Task 6: Web app

**Files:** `web/src/records/` (`line-item.ts` new; form and related lists),
`locales/messages/`, tests in `web/test/`, and `internal/platform/line_item_form_test.go`
for the queries of the form.

- [x] Products and Price Books open live lists from the existing navigation.
- [x] Related lists: entries on product and price book, products on opportunity.
- [x] The line item form offers only active entries of the opportunity's price
      book, fills in the list price, and sends only one of UnitPrice and
      TotalPrice.
- [x] A change of Quantity, of Discount or of both also sends the shown UnitPrice
      (D39-10). The server needs it when both change.
- [x] A related list without a name column links each row to its record (D39-11).
- [x] Amount is read-only in the form while the opportunity has line items.
- [x] Every new text in every locale.

## Task 7: Acceptance and documentation

**Files:** `compat/clients/node/src/candidate-products.ts` (new) and the
acceptance contract, `compat/clients/python/probe.py`, `web/test/products.spec.ts`
(new), the compatibility record, the navigation inventory and the OpenSpec tasks.
The Plan 41 brief needs no note.

- [x] JSforce, simple-salesforce and CLI steps: product, standard and custom
      price, line items, Amount, refusals.
- [x] Browser journey in `en_US` and `iw`: create a product and its prices, add it
      to an opportunity, see Amount change.
- [x] Final review of the whole branch, then the push.
