# Plan 39 — Products and price books: evidence and decisions

Status: 2026-12-03. All tasks are implemented: the objects, their storage,
permissions and layouts, the rules for products, prices, line items and Amount, the
API description, the app and the acceptance steps. No Salesforce
org was contacted for this plan, so no row is `observed`.

Plan: [Plan 39](../superpowers/plans/2026-12-03-plan-39-products-price-books.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

- `documented`: a public Salesforce page states the fact.
- `assumed`: a candidate choice, an inference or an unofficial source. The row
  gives the reason, and a G39 gap says what would settle it.

## How the sources were read

The Object Reference and Field Reference pages refused the automated reader with
HTTP 403. Facts from them come from search extracts, as in Plan 34, and are marked
`(extract)`; `sources.yaml` lists them as `reverify`. The Help pages loaded. Four
of them, marked `(summary)`, gave navigation text and an automatic summary of the
article instead of its full text. G39-02 covers both.

No release note was reviewed for this plan yet (G39-03).

## Key prefixes

| Object | Prefix | Status | Source / reason |
| --- | --- | --- | --- |
| Product2 | `01t` | assumed | community lists agree; no official page was read (G39-04) |
| Pricebook2 | `01s` | assumed | as above |
| PricebookEntry | `01u` | assumed | as above |
| OpportunityLineItem | `00k` | assumed | as above |

## Fields

System fields keep the shared platform contract. "Set" says who writes the field:
the client on create and update, on create only, or the system.

### Product2

| API name | Label | Type | Length | Required | Set | Status |
| --- | --- | --- | --- | --- | --- | --- |
| Name | Product Name | string | 255 | yes | client | required documented ([price book import][import]); length assumed |
| ProductCode | Product Code | string | 255 | no | client | documented ([fields][f-product], extract) |
| Description | Product Description | textarea | 4000 | no | client | assumed |
| IsActive | Active | boolean | — | no | client | type and label documented ([fields][f-product], extract); default false assumed |
| Family | Product Family | picklist | 255 | no | client | documented ([fields][f-product], extract); no default values found, so the list is seeded empty |
| StockKeepingUnit | Product SKU | string | 180 | no | client | documented ([fields][f-product], extract) |
| QuantityUnitOfMeasure | Quantity Unit Of Measure | picklist | 255 | no | client | documented, with the one value `Each` ([Product2][product], extract) |

### Pricebook2

| API name | Label | Type | Length | Required | Set | Status |
| --- | --- | --- | --- | --- | --- | --- |
| Name | Price Book Name | string | 255 | yes | client | assumed |
| Description | Description | string | 255 | no | client | writable documented ([price book import][import]); length assumed |
| IsActive | Active | boolean | — | no | client | documented ([fields][f-pricebook], extract; [import][import]); default false assumed |
| IsStandard | Is Standard Price Book | boolean | — | — | system | documented ([fields][f-pricebook], extract; [import][import]) |

### PricebookEntry

| API name | Label | Type | Length | Required | Set | Status |
| --- | --- | --- | --- | --- | --- | --- |
| Pricebook2Id | Price Book ID | reference(Pricebook2) | 18 | yes | create only | required documented ([product import][product-import]); create only assumed |
| Product2Id | Product ID | reference(Product2) | 18 | yes | create only | as above |
| UnitPrice | List Price | currency | 18,2 | unless UseStandardPrice | client | required documented ([product import][product-import]); precision assumed |
| IsActive | Active | boolean | — | no | client | documented ([Product2][product], extract); default false assumed |
| UseStandardPrice | Use Standard Price | boolean | — | no | client | documented ([product import][product-import]) |
| Name | Product Name | string | 255 | — | system | assumed |
| ProductCode | Product Code | string | 255 | — | system | assumed |

### OpportunityLineItem

| API name | Label | Type | Length | Required | Set | Status |
| --- | --- | --- | --- | --- | --- | --- |
| OpportunityId | Opportunity ID | reference(Opportunity) | 18 | yes | create only | documented ([line item import][line-import]); create only assumed |
| PricebookEntryId | Price Book Entry ID | reference(PricebookEntry) | 18 | yes | create only | required documented ([integrity error][integrity]); create only assumed |
| Product2Id | Product ID | reference(Product2) | 18 | — | system | read-only documented ([line item][line], extract) |
| ProductCode | Product Code | string | 255 | — | system | documented ([line item][line] and [fields][f-line], extract) |
| Name | Opportunity Product Name | string | 376 | — | system | documented ([line item][line] and [fields][f-line], extract); the content, opportunity name, a space and product name, is assumed from 120 + 1 + 255 = 376 |
| Quantity | Quantity | double | 12,2 | yes | client | documented ([fields][f-line], extract) |
| UnitPrice | Sales Price | currency | 18,2 | this or TotalPrice | client | documented ([line item][line], extract); precision assumed |
| TotalPrice | Total Price | currency | 18,2 | this or UnitPrice | client | documented ([line item][line], extract); precision assumed |
| ListPrice | List Price | currency | 18,2 | — | system | documented ([fields][f-line], extract; [price change][price-change]) |
| Discount | Discount | percent | 5,2 | no | client | percentage documented ([line item][line], extract); 5,2 and 0 to 100 assumed |
| ServiceDate | Date | date | — | no | client | documented ([line item][line] and [fields][f-line], extract) |
| Description | Line Description | string | 255 | no | client | documented ([line item][line], extract) |
| SortOrder | Sort Order | int | 9 digits | no | client | an int documented ([line item][line], extract); writable assumed |

### Opportunity additions

| API name | Label | Type | Set | Status |
| --- | --- | --- | --- | --- |
| Pricebook2Id | Price Book ID | reference(Pricebook2) | client | documented ([line item][line], extract; [changing the price book][change-book]) |
| HasOpportunityLineItem | Has Line Item | boolean | system | set on the first line documented ([line item][line], extract); read-only and label assumed |

## Rules

### Prices

| Rule | Status | Source / reason |
| --- | --- | --- |
| A client cannot create a standard price book or write IsStandard | documented | [price book import][import] |
| The standard price book can be deactivated but not deleted | documented (summary) | [removing price books][book-remove] |
| The seeded standard price book is active | assumed | it must be active to load prices ([product import][product-import]); D39-02 |
| Creating or activating a custom entry needs an active standard entry for the product | documented (extract) | a Salesforce Help search extract covers the create; [product import][product-import] states the order. Activating is assumed |
| UseStandardPrice takes the standard entry's UnitPrice | documented | [product import][product-import] |
| A UnitPrice sent for an entry with UseStandardPrice is replaced | assumed | the page asks for the same value in both |
| UseStandardPrice on a standard entry is stored as false | assumed | the option does not exist for the standard price book ([product import][product-import]) |
| A custom entry that uses the standard price follows its changes | documented | [price change][price-change] |
| One entry per product and price book, inactive ones included | documented | [duplicate price][duplicate] |
| Deleting the standard entry removes the product from all custom price books | documented (summary) | [price book considerations][book-consider] |
| UnitPrice cannot be negative, on entries and on line items | assumed | no source found |

### Line items

| Rule | Status | Source / reason |
| --- | --- | --- |
| Exactly one of UnitPrice and TotalPrice on create | documented (extract) | [line item][line] |
| Total = (UnitPrice − UnitPrice × Discount) × Quantity | documented | [TotalPrice][total]. [Amount calculation][amount-calc] prints a formula that multiplies by the discount; it reads as loose wording |
| Quantity alone holds TotalPrice and adjusts UnitPrice | documented | [quantity change][quantity] quotes the API reference |
| Discount and Quantity together need UnitPrice or TotalPrice | documented (extract) | [line item][line] |
| Discount alone holds UnitPrice and adjusts TotalPrice | assumed | the counterpart of the Quantity rule |
| Quantity cannot be zero; it may be negative | assumed | UnitPrice = TotalPrice / Quantity needs a nonzero Quantity; no source found on negative values |
| At 100 percent discount a Quantity change keeps UnitPrice, and a TotalPrice sent is refused | assumed | UnitPrice cannot be computed from a total of 0 |
| A Quantity or Discount equal to the stored value changes no price; a null Discount is 0 | assumed | a write that changes nothing should change nothing |
| A computed UnitPrice is rounded to 2 decimals, half away from zero | assumed | the rounding mode is not stated |
| The entry belongs to the opportunity's price book | documented (summary) | [price book considerations][book-consider] |
| An inactive product with an active entry can be added | documented (summary) | [adding products][adding] |
| An entry of an inactive price book cannot be added | assumed | a deactivated item can no longer be selected ([removing products][product-remove], summary) |
| An opportunity cannot be given an inactive price book; one it already has stays when it is deactivated | assumed | the same rule for the price book itself; a stored value is not re-checked |
| ListPrice follows the entry; UnitPrice does not | documented | [price change][price-change] |
| Deactivating leaves existing line items as they are | documented (summary) | [removing products][product-remove] |

### Line item form of the app

| Rule | Status | Source / reason |
| --- | --- | --- |
| Offers the active entries of the opportunity's price book, or of every active one while it has none or the caller can't read which it has | assumed | follows from the rules above; D39-04 |
| A chosen entry fills in its list price as the sales price | assumed | candidate form behavior |
| A new Quantity or Discount is sent with the shown sales price | assumed | D39-10: the form saves the price it shows. The API rule for Quantity alone is unchanged |

### Opportunity

| Rule | Status | Source / reason |
| --- | --- | --- |
| Amount is the sum of the unrounded line totals, then rounded | documented | [amount calculation][amount-calc]: three lines of 9.995 give 29.99 |
| An Amount sent while lines exist is ignored without an error | documented (extract) | an Object Reference extract; [Amount is read-only][amount-locked] |
| Changing Pricebook2Id while lines exist is refused | documented (extract) | [line item][line]; [changing the price book][change-book] |
| The first line sets Pricebook2Id when it is empty | assumed | D39-04. The page says only that lines need a price book |
| Amount stays when the last line is deleted | assumed | D39-05. Stated only for a price book changed in the user interface ([price book considerations][book-consider], summary) |

### Deletes

| Delete | Result | Status | Source |
| --- | --- | --- | --- |
| Product or entry used by a line item | refused | documented | [duplicate price][duplicate]; [removing products][product-remove] (summary) |
| Unused product | its entries go too | documented (summary) | [removing products][product-remove] |
| Price book used by an opportunity | refused | documented (summary) | [removing price books][book-remove] |
| Unused custom price book | its entries go too | documented (summary) | [removing price books][book-remove] |
| Opportunity | its line items go too | assumed | line items have no life of their own; not stated in a page read |

### Search and list views

| Rule | Status | Source / reason |
| --- | --- | --- |
| Product2 and Pricebook2 are searchable and have the built-in list views of Plan 42 | assumed | D39-12 |
| Entries and line items are neither | assumed | D39-12. They are children, like contact roles |

## Errors

Codes are existing API status codes. No page read states which one Salesforce
returns, except where noted. Messages are the candidate's own words.

| Case | HTTP | Code | Status |
| --- | --- | --- | --- |
| Line item without PricebookEntryId | 400 | `REQUIRED_FIELD_MISSING` | assumed: the shared required-field check answers first. Salesforce shows `FIELD_INTEGRITY_EXCEPTION` ([integrity error][integrity]); G39-05 |
| Neither or both of UnitPrice and TotalPrice | 400 | `REQUIRED_FIELD_MISSING` / `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Quantity and Discount without a price; zero Quantity; Discount outside 0 to 100; TotalPrice at 100 percent discount; negative UnitPrice; null price on update | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Entry inactive or in another price book | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Opportunity given an inactive price book | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Pricebook2Id changed while lines exist | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Custom entry without an active standard entry | 400 | `STANDARD_PRICE_NOT_DEFINED` | assumed: named in community posts |
| Second entry for a product and price book | 400 | `DUPLICATE_VALUE` | assumed: the candidate's code for a unique conflict |
| Lookup, standard or custom, to a product, price book, entry or line item the caller cannot read | 400 | `INVALID_CROSS_REFERENCE_KEY` | assumed: the candidate's code for a hidden lookup target. A missing ID answers alike |
| Delete of a used or standard record | 400 | `DELETE_FAILED` | assumed: the candidate's code for a referenced record |

## Access

| Question | Decision | Status |
| --- | --- | --- |
| Price book organization-wide default | Behaves as the documented level Use: everyone with the object permission sees and uses every price book. View Only and No Access are documented ([sharing defaults][owd], summary) and not offered | assumed, G39-01 |
| Product organization-wide default | Object permissions only. Salesforce has a separate default for products (release note, extract) | assumed, G39-01 |
| Line items | Follow the opportunity's object and record access, with their own object permission rows | assumed, D39-08 |
| Copied product values | A product's Name or ProductCode change, or an entry's price change, rewrites the copies on every line item, also on opportunities the caller cannot see. These are derived values, not the caller's writes | assumed |
| Seeded profiles | Standard User: Read on products, price books and entries, full access to line items. Read Only: Read on all four | assumed, D39-03 |

## Acceptance evidence

Every row passed in its
[first CI run](https://github.com/dneidig/salescompel/actions/runs/47271790470)
on commit `5ef46d3`, with all six groups and the combined verdict. The steps are in
[candidate-products.ts](../../compat/clients/node/src/candidate-products.ts) and the
journeys in [products.spec.ts](../../web/test/products.spec.ts).

| Step or journey | What it proves |
| --- | --- |
| `products/jsforce-describe` | The four objects and the two Opportunity fields, and who may set each field |
| `products/jsforce-prices` | One active standard price book. A custom price needs a standard one, and a product has one price per price book |
| `products/jsforce-line-items` | A Standard User adds a line with a discount. It sets the total, Amount and the price book. Quantity alone holds the total, a sent Amount is ignored, and a new list price leaves the sales price alone |
| `products/python-amount` | simple-salesforce adds a line from a total, and reads its unit price and the new Amount |
| `products/cli-create` | The Salesforce CLI creates a product and queries it back |
| `products/refusals` | The refused prices, price books and deletes, and a product change by a Standard User. Amount after the lines are deleted |
| `product journey en_US`, `product journey iw` | Create a price book, a product and its two prices from the navigation, and add the product to an opportunity. The form offers only that price book and fills in the price. Amount follows and is read-only. No accessibility violation on the form and the opportunity |

Entries and line items are not in the
[fixture journal](../../compat/clients/node/src/candidate-acceptance-fixtures.ts).
They go with their product, price book or opportunity, and cleanup checks that none
is left.

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G39-01 | Sharing levels for price books and products | a later sharing plan; the levels are documented |
| G39-02 | Object Reference pages read as extracts, four Help pages as summaries | a person reads them in a browser, or a describe of an authorized org |
| G39-03 | No release note reviewed since Plan 38 | a browser review of the Winter '27 object and Sales notes |
| G39-04 | Key prefixes from community lists | a describe of an authorized org |
| G39-05 | Error codes and messages | probes on an authorized org |
| G39-06 | Archived products and price books | documented, only in Salesforce Classic; a later plan |
| G39-07 | Product and revenue schedules, quotes, TotalOpportunityQuantity | outside the brief |
| G39-08 | Multi-currency prices | roadmap §5 |
| G39-09 | Product Family has no values, and the app cannot add any | Plan 35 (metadata deploy) |
| G39-10 | A batch request can deadlock with another request that writes the same records in another order. So can the delete of a record that a tenant's custom lookup on line items points to. One request is aborted with a 500 | a retryable error code for lock conflicts, for all objects |
| G39-11 | A tenant's custom lookup that already uses a child relationship name of this plan, such as `OpportunityLineItems`, shares it after the upgrade; a subquery then finds one of the two | a check for such names in the upgrade, for all objects |
| G39-12 | A custom object that is a detail of an entry or a line item keeps its search index rows when a product, price book, standard price or opportunity is deleted. No search shows them, because every hit is read through SOQL. Plan 42 has the same gap for details of contact roles | collect the records below cascading lookups in the search package, for all objects |

## Sources

Accessed 2026-12-03. No proprietary source, client implementation or UI asset was
inspected or reused.

[product]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-product2.html
[f-product]: https://developer.salesforce.com/docs/atlas.en-us.sfFieldRef.meta/sfFieldRef/salesforce_field_reference_Product2.htm
[f-pricebook]: https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-pricebook2.html
[line]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-opportunitylineitem.html
[f-line]: https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-opportunitylineitem.html
[import]: https://help.salesforce.com/s/articleView?id=000268015&language=en_US&type=1
[product-import]: https://help.salesforce.com/s/articleView?id=000383989&language=en_US&type=1
[line-import]: https://help.salesforce.com/s/articleView?id=000382941&language=en_US&type=1
[integrity]: https://help.salesforce.com/s/articleView?id=000383141&language=en_US&type=1
[total]: https://help.salesforce.com/s/articleView?id=000390771&language=en_US&type=1
[quantity]: https://help.salesforce.com/s/articleView?id=000381172&language=en_US&type=1
[amount-calc]: https://help.salesforce.com/s/articleView?id=000385918&language=en_US&type=1
[amount-locked]: https://help.salesforce.com/s/articleView?id=000387134&language=en_US&type=1
[change-book]: https://help.salesforce.com/s/articleView?id=000387649&language=en_US&type=1
[price-change]: https://help.salesforce.com/s/articleView?id=000383411&language=en_US&type=1
[duplicate]: https://help.salesforce.com/s/articleView?id=004811124&language=en_US&type=1
[adding]: https://help.salesforce.com/s/articleView?id=sales.products_considerations_for_adding_to_opportunities.htm&language=en_US&type=5
[book-consider]: https://help.salesforce.com/s/articleView?id=sales.pricebooks_considerations_for_creating.htm&language=en_US&type=5
[product-remove]: https://help.salesforce.com/s/articleView?id=sales.products_del.htm&language=en_US&type=5
[book-remove]: https://help.salesforce.com/s/articleView?id=sales.pricebooks_delguide.htm&language=en_US&type=5
[owd]: https://help.salesforce.com/s/articleView?id=platform.sharing_model_fields.htm&language=en_US&type=5
