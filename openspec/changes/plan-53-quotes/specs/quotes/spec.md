# Quotes

## ADDED Requirements

### Requirement: Quote catalog

Quote SHALL use prefix `0Q0` and expose the fields in the compatibility record: Name (required), OpportunityId (required, create-only), AccountId, Pricebook2Id, ContactId, Status, ExpirationDate, Description, Email, Phone, Fax, billing, shipping, quote-to and additional names and addresses, Tax, ShippingHandling, and the read-only QuoteNumber, IsSyncing, LineItemCount, Subtotal, Discount, TotalPrice and GrandTotal. Quote SHALL have no owner.

#### Scenario: Quote catalog

- **WHEN** a client describes Quote
- **THEN** describe returns those fields. OpportunityId is createable and not updateable, and AccountId, QuoteNumber, IsSyncing, LineItemCount, Subtotal, Discount, TotalPrice and GrandTotal are neither createable nor updateable.

### Requirement: Quote status

Quote Status SHALL be a picklist with the values Draft, Needs Review, In Review, Approved, Rejected, Presented, Accepted and Denied, defaulting to Draft.

#### Scenario: Quote status

- **WHEN** a client creates a quote without Status
- **THEN** the next read returns Draft.

### Requirement: Quote number

QuoteNumber SHALL be assigned on create from a per-tenant counter as eight zero-padded digits and SHALL never be reused.

#### Scenario: Quote number

- **WHEN** two quotes are created and the first is deleted
- **THEN** the numbers are `00000001` and `00000002`, and the next quote gets `00000003`.

### Requirement: Quote line item catalog

QuoteLineItem SHALL use prefix `0QL`, have no owner, and expose QuoteId (required, create-only), PricebookEntryId (required, create-only), Quantity (required), UnitPrice (Sales Price), Discount, Description, ServiceDate, SortOrder and the read-only Product2Id, ListPrice, Subtotal, TotalPrice, LineNumber and OpportunityLineItemId.

#### Scenario: Quote line item catalog

- **WHEN** a client describes QuoteLineItem
- **THEN** describe returns those fields, and TotalPrice, Subtotal, ListPrice, Product2Id, LineNumber and OpportunityLineItemId are not createable or updateable.

### Requirement: Read-only line totals

A request that sends TotalPrice or Subtotal for a quote line SHALL fail like any read-only field.

#### Scenario: Read-only line totals

- **WHEN** a client creates a quote line with TotalPrice
- **THEN** the request fails and no line is created.

### Requirement: Opportunity synced quote

Opportunity SHALL expose SyncedQuoteId, labelled Synced Quote, as an updateable lookup to Quote that is cleared when the quote is deleted.

#### Scenario: Opportunity synced quote

- **WHEN** a client describes Opportunity
- **THEN** describe returns SyncedQuoteId, a lookup to Quote with relationship name `SyncedQuote`.

### Requirement: Quote relationships

Quote SHALL relate to Opportunity as `Quotes`, to Pricebook2 as `Quotes` and to Contact as `Quotes`, and QuoteLineItem SHALL relate to Quote as `QuoteLineItems`, deleting with its quote.

#### Scenario: Quote relationships

- **WHEN** a client queries `SELECT Id, (SELECT Id FROM QuoteLineItems) FROM Quote` and `SELECT Id, (SELECT Id FROM Quotes) FROM Opportunity`
- **THEN** both queries run, and deleting a quote removes its lines.

### Requirement: Line pricing

A quote line SHALL compute Subtotal as UnitPrice times Quantity and TotalPrice as Subtotal less the Discount percent, using Plan 39's number rules. UnitPrice SHALL default to the entry's price when omitted and ListPrice SHALL be the entry's price.

#### Scenario: Line pricing

- **WHEN** a line is created with Quantity 3, UnitPrice 10.00 and Discount 10
- **THEN** Subtotal is 30.00 and TotalPrice is 27.00.

### Requirement: Line entry checks

A quote line SHALL name an active entry of the quote's price book. An entry of another price book SHALL fail with `FIELD_INTEGRITY_EXCEPTION` and "The price book entry is not in the quote's price book" on PricebookEntryId. A quote without a price book SHALL fail with "Choose a price book for the quote before adding products".

#### Scenario: Line entry checks

- **WHEN** a line names an entry of another price book
- **THEN** the request fails with that code, message and field.

### Requirement: Quote totals

Quote Subtotal SHALL be the sum of line Subtotal, TotalPrice the sum of line TotalPrice, Discount (Subtotal less TotalPrice) divided by Subtotal times 100 and null when Subtotal is 0, GrandTotal TotalPrice plus Tax plus ShippingHandling with nulls as 0, and LineItemCount the number of lines. They SHALL be recomputed by one function under the quote's row lock in the same transaction as every write that changes them.

#### Scenario: Quote totals

- **WHEN** a line is added, changed or deleted, or Tax changes
- **THEN** the next read of the quote returns exact totals.

### Requirement: Quote price book defaults

A new quote SHALL default Pricebook2Id to its opportunity's price book, and Pricebook2Id SHALL name an active price book. A quote naming a different price book from an opportunity that has products SHALL fail on Pricebook2Id with "The quote's price book must match the opportunity's price book".

#### Scenario: Quote price book defaults

- **WHEN** a quote is created for an opportunity with a price book
- **THEN** the quote has that price book.

### Requirement: Quote price book change

Pricebook2Id SHALL change only while the quote has no lines. Otherwise the request SHALL fail on Pricebook2Id with "The price book cannot change while the quote has products".

#### Scenario: Quote price book change

- **WHEN** a quote with lines changes its price book
- **THEN** the request fails with that message.

### Requirement: Copy on New Quote

A quote created through the API SHALL have no lines. The app's New Quote action SHALL create the quote and one quote line per opportunity line item (same entry, quantity, sales price, discount, description, service date and sort order) in one all-or-none Composite request, so every ordinary quote-line check applies.

#### Scenario: API create copies nothing

- **WHEN** a quote is created through the API for an opportunity with two products
- **THEN** the quote has no lines and its totals are zero.

#### Scenario: New Quote in the app copies the products

- **WHEN** a user saves New Quote from an opportunity with two products
- **THEN** the quote has two lines equal to them and its totals match.

### Requirement: Start sync

While syncing, clearing the quote’s book SHALL fail with "The price book cannot change while the quote is syncing". Changing the opportunity’s book SHALL fail with "The price book cannot change while a quote is syncing". Both refusals use `FIELD_INTEGRITY_EXCEPTION` on Pricebook2Id (assumed).

Setting Opportunity.SyncedQuoteId to a quote of that opportunity SHALL, in one transaction, delete the opportunity's line items and recreate them from the quote's lines, set the opportunity's Pricebook2Id to the quote's, roll Amount up as in Plan 39, set the quote's IsSyncing true and any previously synced quote's false, and record each mirror in the quote line's OpportunityLineItemId. A quote with no price book SHALL fail on SyncedQuoteId with "Choose a price book for the quote before syncing".

#### Scenario: Start sync

- **WHEN** SyncedQuoteId is set to a quote with two lines
- **THEN** the opportunity has two lines equal to the quote's, Amount equals the quote's TotalPrice and IsSyncing is true.

### Requirement: Synced quote of another opportunity

SyncedQuoteId naming another opportunity's quote SHALL fail with `FIELD_INTEGRITY_EXCEPTION` on SyncedQuoteId and "The synced quote must belong to this opportunity".

#### Scenario: Synced quote of another opportunity

- **WHEN** SyncedQuoteId names another opportunity's quote
- **THEN** the request fails with that code, message and field.

### Requirement: Switching the synced quote

Starting sync with quote B while quote A is synced SHALL set A's IsSyncing false and clear its lines' OpportunityLineItemId, replace the opportunity's lines with B's and set B's IsSyncing true.

#### Scenario: Switching the synced quote

- **WHEN** SyncedQuoteId changes from A to B
- **THEN** the opportunity's lines are B's and only B is syncing.

### Requirement: Mirroring from the quote

While synced, creating, updating or deleting a quote line SHALL do the same to its mirrored opportunity line in the same transaction, mirroring the final stored Quantity, UnitPrice, Discount, ServiceDate and SortOrder (not Description), running Plan 39's entry checks on create, and failing the whole request if either side refuses.

#### Scenario: Mirroring from the quote

- **WHEN** a synced quote line's Quantity changes
- **THEN** the opportunity line has the same Quantity and Amount rolls up again.

### Requirement: Mirroring from the opportunity

While synced, creating, updating or deleting an opportunity line SHALL do the same to the matching quote line, and an opportunity line written with TotalPrice SHALL give the quote line the UnitPrice that Plan 39's rule derives.

#### Scenario: Mirroring from the opportunity

- **WHEN** an opportunity line is created on a synced opportunity
- **THEN** a matching quote line exists with equal TotalPrice and the quote's totals include it.

### Requirement: No mirror loop

A mirrored write SHALL carry a context flag so it does not mirror back, and the Amount roll-up SHALL run once at the end of the request.

#### Scenario: No mirror loop

- **WHEN** a quote line is updated while synced
- **THEN** exactly one write reaches each side.

### Requirement: Equal sides

After every committed write from either side, the mirrored lines SHALL have equal Quantity, UnitPrice, Discount and TotalPrice, and Amount SHALL equal Plan 39's roll-up of the opportunity's lines, including for concurrent writes to both sides.

#### Scenario: Equal sides

- **WHEN** two transactions update a quote line and its mirror at once
- **THEN** both end equal with no deadlock.

### Requirement: Amount

Amount SHALL be Plan 39's roll-up only. Tax, ShippingHandling and GrandTotal SHALL NOT feed it. Starting sync with a quote without lines SHALL leave the opportunity without lines and Amount unchanged, and stopping sync SHALL NOT change Amount.

#### Scenario: Amount

- **WHEN** a quote with Tax 5 and two lines is synced
- **THEN** Amount equals the sum of the lines.

### Requirement: Stop sync

Clearing SyncedQuoteId SHALL leave both sets of lines as they are, set IsSyncing false and clear OpportunityLineItemId on the quote's lines.

#### Scenario: Stop sync

- **WHEN** SyncedQuoteId is cleared
- **THEN** later writes to one side do not reach the other.

### Requirement: Delete of a synced quote

Deleting the synced quote SHALL clear SyncedQuoteId and leave the opportunity's lines. Deleting an opportunity line SHALL delete its mirrored quote line while synced, and deleting a quote line SHALL delete its opportunity line.

#### Scenario: Delete of a synced quote

- **WHEN** the synced quote is deleted
- **THEN** the opportunity keeps its lines and has no synced quote.

### Requirement: Opportunities without a synced quote

Opportunities with no synced quote SHALL keep Plan 39's line items, Amount and refusals unchanged.

#### Scenario: Opportunities without a synced quote

- **WHEN** an opportunity with no quote has a line written
- **THEN** the result is as before this plan.

### Requirement: Quote access

Quote read SHALL need read on its opportunity, and create, edit and delete SHALL need edit on it. QuoteLineItem SHALL follow its quote. A hidden opportunity's quotes and lines SHALL answer like unknown records on every path.

#### Scenario: Quote access

- **WHEN** a user cannot read an opportunity
- **THEN** its quotes are absent from SOQL, subqueries, counts, search and REST, and GET returns 404 `NOT_FOUND`.

### Requirement: Quote lookups

OpportunityId, Pricebook2Id, ContactId and SyncedQuoteId SHALL be checked as lookups, and a hidden record SHALL answer like an unknown one.

#### Scenario: Quote lookups

- **WHEN** a quote names a hidden contact
- **THEN** the request fails as for an unknown contact.

### Requirement: Quote permissions

Standard User SHALL get create, read, edit and delete on Quote and QuoteLineItem and read and edit on their fields and on Opportunity.SyncedQuoteId. Read Only SHALL get read, Minimum Access nothing, and System Administrator everything through Modify All Data.

#### Scenario: Quote permissions

- **WHEN** a Read Only user creates a quote
- **THEN** the request is refused.

### Requirement: Quote search and list views

Quote SHALL be searchable by Name and QuoteNumber and have an All Quotes list view. QuoteLineItem SHALL have neither.

#### Scenario: Quote search and list views

- **WHEN** a user searches for a quote name
- **THEN** the quote is found and no quote line is.

### Requirement: Tenant upgrade

New tenants SHALL get both objects and the new Opportunity field from the seed, and existing tenants from a forward-only migration, with row-level security on the new tables.

#### Scenario: Tenant upgrade

- **WHEN** an existing tenant is upgraded
- **THEN** Quote, QuoteLineItem and SyncedQuoteId exist and existing data is unchanged.

### Requirement: Quote pages

The opportunity page SHALL show a Quotes related list and a New Quote action, and the quote page SHALL show its sections, a Quote Line Items related list, product adding limited to active entries of the quote's price book, and Start Sync and Stop Sync. Start Sync SHALL ask for confirmation because it replaces the opportunity's products. All text SHALL be localized.

#### Scenario: Quote pages

- **WHEN** a user opens a quote
- **THEN** the page shows those parts in the user's language.

### Requirement: API description and clients

`api/candidate-openapi.yaml` SHALL describe both objects and SyncedQuoteId with `x-source` provenance, and JSforce, simple-salesforce and the CLI SHALL work with them unmodified.

#### Scenario: API description and clients

- **WHEN** a client creates a quote, adds lines, starts sync and reads the opportunity
- **THEN** the lines and Amount are as above.

### Requirement: Compatibility record

The compatibility record SHALL mark every field, default, picklist value, prefix, formula and sync rule `documented` or `assumed`, list contradictions with the documentation, and record decisions D53-01 to D53-13 and gaps G53-01 to G53-08.

#### Scenario: Compatibility record

- **WHEN** the record is read
- **THEN** no row is marked observed.
