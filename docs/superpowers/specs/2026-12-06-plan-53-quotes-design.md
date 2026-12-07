# SalesCompel — Design: Plan 53, quotes

Status: draft for maintainer approval (2026-12-06). Issue #60. Brief:
`docs/paths/plan-53-quotes.md`. Roadmap: §4, "If ready, never waited for"
(Short).

## Intent

A seller often sends a customer several price offers for one deal before
the customer agrees: different products, quantities or discounts.
Salesforce models each offer as a **Quote** on the opportunity, priced from
the opportunity's price book, with its own **Quote Line Items**, a subtotal,
a discount, tax, shipping and a grand total. One quote at a time can be
**synced** with its opportunity: while it is synced, the opportunity's
products and Amount mirror that quote, and a change on either side shows on
the other.

The maintainer's direction (2026-12-05, repeated for this plan): "just try
to emulate Salesforce". The maintainer is not a sales specialist and hands
over the how.

## Reference review (2026-12-06)

Quotes could not be observed. The authorized reference trial org reports
"Base Edition"; it has no `Quote` or `QuoteLineItem` object, Opportunity has
no `SyncedQuoteId`, and deploying `QuoteSettings` (`enableQuote`) failed with
"Not available for deploy for this organization". The maintainer approved
enabling Quotes; the edition does not allow it.

So, as in Plan 39, every row on the compatibility page is `documented` (a
public Salesforce page states it) or `assumed` (the candidate's choice,
with the reason and a G53 gap saying what would settle it). Task 1 of the
plan is the documentation review: Object Reference (Quote, QuoteLineItem,
Opportunity.SyncedQuoteId), Field Reference, and the Help pages on quotes
and quote syncing. Where this design states a value, Task 1 confirms or
corrects it before code is written; a correction that changes behaviour is
recorded as a decision, not silently applied.

## Goals

- **Quote** on an opportunity, with the documented fields, a quote number,
  a status, contact and address fields, tax, shipping and read-only totals.
- **QuoteLineItem** on a quote, priced from a price book entry of the
  quote's price book, with quantity, sales price, discount and read-only
  subtotal and total price, reusing Plan 39's line-item number rules.
- **Totals** on Quote kept exact in the same transaction as every write that
  changes them.
- **Syncing:** `Opportunity.SyncedQuoteId` and `Quote.IsSyncing`; start,
  stop, two-way mirroring of line items and the opportunity's Amount, all
  in one transaction.
- **The app's New Quote copies the opportunity's products** as its line
  items; a quote created through the API starts empty (documented).
- **Usable everywhere:** REST, SOQL (with `Opportunity`, `QuoteLineItems`,
  `Quotes` relationships), Composite, Collections, describe, search, the app
  and the unmodified clients.
- **App:** a Quotes related list and "New Quote" on the opportunity page, a
  quote record page with its line items, adding products to a quote, and
  Start Sync / Stop Sync.
- **Acceptance:** JSforce, simple-salesforce and the CLI steps, plus a
  browser journey (see Testing).

## Non-goals

- Quote PDF templates, generating PDFs, emailing quotes (brief: out of
  scope).
- Contracts and orders (brief: out of scope).
- Quote approval processes (Apex/Flow are excluded from the first release).
- Multi-currency on quotes (Plan 54 owns `CurrencyIsoCode`; it adds the
  field to Quote and QuoteLineItem the way it does for the others).
- `QuoteDocument`, `QuoteLineItem` schedules, custom field sync mapping
  between quote and opportunity line items (recorded as gaps).
- Reports on quotes: Plan 43's builder picks objects from the catalog; no
  quote report types are added here.

## Anti-goals

- **Opportunity lines and Amount that disagree with the synced quote**
  after any committed write, from either side, through any API path.
- **A quote that reveals a hidden opportunity.** Quotes and their lines
  follow the opportunity's access on every path.
- **Changing Plan 39 behaviour** for opportunities that have no synced
  quote: their line items, Amount and refusals stay exactly as they are.
- **Mirroring loops** or a write on one side that is refused half-way and
  leaves the other side changed.
- **Claiming compatibility without evidence.** Nothing here was observed;
  every row is documented or assumed.

## Constraints

- Repo rules: forward-only migration with an upgrade test, numbered at merge
  time; RLS on new tables; no file over 500 lines; DCO sign-off; full Go
  suite before push; acceptance and Playwright in CI only.
- `api/candidate-openapi.yaml` gets both objects and the new Opportunity
  field with `x-source` provenance.
- UI text localized in every supported catalog.
- New tenants get the objects from the seed; existing tenants from the
  migration (Plans 37–41 pattern).
- Plan 39's lock order (opportunity, price book, product, entry, line item)
  is extended, not changed: opportunity → quote → quote line items →
  opportunity line items.
- **Plan 30** (record lifecycle, claimed): its delete/undelete of an
  opportunity or quote must keep sync state consistent; Plan 53 exposes the
  function and adds a note to the Plan 30 brief, as Plan 41 did.
- **Plan 54** (multi-currency): coordination note in its brief.

## Approaches

The maintainer handed over the how. One build approach fits, the one Plans
37–41 use:

1. **Catalog objects plus per-object hooks in `internal/records` (chosen).**
   Quote totals are stored columns recomputed by one function; sync is
   done by the hooks of both line-item objects inside the write
   transaction, with a context flag so a mirrored write does not mirror
   back. Every API path and the app already write through the records
   service.
2. **Opportunity line items as a view of the synced quote.** No copying,
   but opportunity line items need their own stable IDs, and Plan 39's
   table, rules and clients would all change. Dropped.
3. **One shared table for both kinds of line item.** Less code for pricing,
   but the objects have different fields, relationships, prefixes and
   access, and Plan 39's table would change shape. Dropped; the pricing
   functions are shared instead.

## Design

Decision IDs D53-xx, gap IDs G53-xx on the compat page. Values marked
"(assumed)" are not stated by a public Salesforce page read so far; Task 1
checks each.

### Objects and storage

- **Quote** — table `public.quotes`, standard, searchable (Name,
  QuoteNumber), ownerless; access comes from the opportunity (Salesforce
  documents quote sharing as controlled by the parent opportunity).
  - Fields: Name (required), OpportunityId (required, create-only, lookup,
    child relationship `Quotes`, cascade on opportunity delete), AccountId
    (read-only, the opportunity's account), Pricebook2Id (lookup; defaults
    to the opportunity's price book), ContactId (lookup to Contact), Status
    (picklist: Draft, Needs Review, In Review, Approved, Rejected,
    Presented, Accepted, Denied; default Draft), ExpirationDate,
    Description, Email, Phone, Fax, BillingName and Billing address,
    ShippingName and Shipping address, QuoteToName and QuoteTo address,
    AdditionalName and Additional address,
    Tax, ShippingHandling (currency), and read-only QuoteNumber
    (auto-number, `00000001` format, per tenant), IsSyncing, LineItemCount,
    Subtotal, Discount (percent), TotalPrice, GrandTotal.
  - Totals (D53-02): Subtotal = sum of line Subtotal; TotalPrice = sum of
    line TotalPrice; Discount = (Subtotal − TotalPrice) / Subtotal × 100,
    null when Subtotal is 0; GrandTotal = TotalPrice + Tax +
    ShippingHandling (nulls as 0); LineItemCount = number of lines.
- **QuoteLineItem** — table `public.quote_line_items`, ownerless, cascade
  with its quote.
  - Fields: QuoteId (required, create-only), PricebookEntryId (required,
    create-only, must be an active entry of the quote's price book),
    Product2Id (read-only, from the entry), Quantity (required, > 0),
    UnitPrice ("Sales Price", required; defaults to the entry's price when
    omitted (assumed)), ListPrice (read-only, the entry's price), Discount
    (percent 0–100), Subtotal (read-only, UnitPrice × Quantity), TotalPrice
    (read-only, Subtotal less Discount), Description, ServiceDate,
    SortOrder, LineNumber (read-only auto-number), OpportunityLineItemId
    (read-only, the mirrored opportunity line while synced (assumed)).
  - Unlike OpportunityLineItem, TotalPrice cannot be sent (documented as
    read-only on QuoteLineItem); sending it fails like any read-only field.
  - Number rules (precision, rounding, Discount range message) reuse Plan
    39's functions in `line_item_total.go`, moved behind a shared helper
    where needed.
- **Opportunity.SyncedQuoteId** — lookup to Quote, updateable, `SetNull`
  when the quote is deleted. Readable and editable where Opportunity is.
- Key prefixes: QuoteLineItem `0QL` (documented, key-prefix list); Quote
  `0Q0` (assumed: the list has no Quote row and shows `0Q0` as "Quote Doc";
  G53-07).

### Rules (hooks)

- **Quote create:** Pricebook2Id defaults to the opportunity's. The API
  copies no lines (documented). The app's New Quote action copies the
  opportunity's lines (same entry, quantity, sales price, discount,
  description, service date, sort order) by sending the quote and its lines
  in one all-or-none Composite request (D53-03, documented for the New
  Quote action).
  Pricebook2Id must be active; a quote may not name a price book different
  from one already on an opportunity with line items (assumed message).
- **Quote update:** Pricebook2Id can change only while the quote has no
  lines (assumed, mirrors Plan 39's opportunity rule). Tax and
  ShippingHandling changes recompute GrandTotal.
- **QuoteLineItem writes:** entry check, pricing, then `recomputeQuote`
  (one function, D53-02) under the quote's row lock.
- **Starting sync (D53-04):** setting `Opportunity.SyncedQuoteId` to a quote
  of that opportunity (another opportunity's quote fails
  `FIELD_INTEGRITY_EXCEPTION`, assumed message). In the same transaction:
  the opportunity's line items are deleted and recreated from the quote's
  lines; the opportunity's Pricebook2Id becomes the quote's; Amount rolls up
  as in Plan 39; the quote gets IsSyncing true and any previously synced
  quote of the opportunity gets false; each quote line records its mirror
  in OpportunityLineItemId. A quote with no price book cannot be synced.
- **While synced:** a create, update or delete of a quote line does the
  same to its mirrored opportunity line, and the reverse: an opportunity
  line written directly creates, updates or deletes the matching quote
  line. Mirrored fields: Quantity, UnitPrice, Discount, ServiceDate and
  SortOrder (the target is Plan 39's `OpportunityLineItem.SortOrder`; not
  Description; PricebookEntryId on create). A context flag marks the
  mirrored write so it does not mirror back. Refusals on either side
  (e.g. Discount out of range) fail the whole request.
- **Stopping sync:** clearing SyncedQuoteId leaves both sets of lines as
  they are and sets IsSyncing false. Deleting the synced quote clears
  SyncedQuoteId (SetNull) and leaves the opportunity's lines.
- **Lookups:** OpportunityId, Pricebook2Id, ContactId and SyncedQuoteId go
  through `checkLookups`; a hidden record answers like an unknown one.

### Sync details (my calls, settled after the builder check)

- **Mirrored values (D53-05):** the mirror copies the side's final stored
  Quantity, UnitPrice and Discount, plus ServiceDate and SortOrder, never
  the raw request. Description is not mirrored (documented field mapping).
  Start sync creates the opportunity lines with the same fields. An opportunity line written with TotalPrice gets its
  UnitPrice from Plan 39's rule first; the quote line receives that
  UnitPrice. Both sides compute the total with the same shared function, so
  their TotalPrice is always equal; tests assert equality after every
  mirrored write.
- **Amount (D53-06):** exactly Plan 39's roll-up of the opportunity's lines.
  Tax, ShippingHandling and GrandTotal never feed Amount. Starting sync with
  a quote that has no lines leaves the opportunity with no lines and
  Amount unchanged (D39-05). Stopping sync does not touch Amount.
- **Plan 39 checks (D53-07):** a mirrored opportunity-line create runs Plan
  39's entry checks (active entry, in the price book) and fails the whole
  request if they refuse. Starting sync may change the opportunity's price
  book even when it has lines, because those lines are deleted first in the
  same transaction; Salesforce documents that syncing replaces the
  opportunity's products, and API callers get no warning, as there. No
  closed-opportunity restriction is added (Plan 39 has none).
- **Start-sync deletes (D53-08):** the opportunity's old lines are deleted
  through the ordinary delete path (so Plan 30's delete tracking sees them)
  and recreated with new IDs. The context flag only stops mirroring; the
  Amount roll-up runs once at the end.
- **Copy on New Quote (D53-03):** the app sends ordinary quote-line
  creates, so the normal checks apply; a line whose entry has become
  inactive fails the whole request with Plan 39's message. A quote naming a
  different price book from an opportunity that has lines is refused, so
  copied entries always fit the quote's price book.
- **OpportunityLineItemId (D53-09):** a nullable reference with `SET NULL`
  when the opportunity line is deleted; cleared on every line of the quote
  when sync stops or the synced quote is deleted.
- **Price book of a synced quote:** the "no lines" rule still applies; if a
  synced quote with no lines changes its price book, the opportunity's
  follows in the same transaction.
- **Lock order (D53-10):** every quote-line write locks the opportunity
  first (synced or not), then the quote, then quote lines, then
  opportunity lines. Opportunity-line writes already start at the
  opportunity and look up the synced quote after it.

### Access

- **Quote:** read needs read on the opportunity; create, edit and delete
  need edit on the opportunity. `soql.SharingClause` and `recordAccess` get
  this parent rule, as Plan 41 did for campaign statuses.
- **QuoteLineItem:** follows its quote.
- **Profiles:** Standard User gets full CRUD on Quote and QuoteLineItem and
  Read/Edit on their editable fields and on Opportunity.SyncedQuoteId; Read
  Only gets Read; Minimum Access nothing; System Administrator via Modify
  All Data (Plan 33 pattern).

### Web app

- Navigation: `quotes` becomes live under Sales, with the Plan 42 list view
  (All Quotes).
- Opportunity page: Quotes related list (Quote Number, Name, Status,
  Syncing, Grand Total, Expiration Date) and a "New Quote" action that opens
  the quote form with the opportunity filled in.
- Quote record page (seeded layout): Quote Information, Totals (Subtotal,
  Discount, Total Price, Tax, Shipping and Handling, Grand Total, Line Item
  Count), Prepared For (contact, email, phone, fax), Address Information;
  related list Quote Line Items (Product, Quantity, Sales Price, Discount,
  Total Price).
- Adding a product to a quote reuses Plan 39's add-product form: it offers
  only active entries of the quote's price book and fills in the price.
- "Start Sync" / "Stop Sync" on the quote page. Start Sync asks for
  confirmation, because it replaces the opportunity's products. The
  opportunity page shows which quote is synced.
- All text localized; keyboard and screen-reader usable, existing style.

### API description and compat

- `api/candidate-openapi.yaml`: two objects and the new field.
- `docs/compat/plan-53-quotes.md`: the documentation review (no org was
  observed), decisions D53-01…, gaps G53-01…, evidence.
- Gaps to record: G53-01 nothing observed (edition lacks quotes); G53-02
  QuoteDocument and PDF; G53-03 quote email; G53-04 custom field sync
  mapping; G53-05 approvals; G53-06 messages assumed for every refusal not
  quoted from a public page; G53-07 Object and Field Reference pages read
  as extracts only, and the Quote prefix `0Q0`, the `SyncedQuote`
  relationship name, the SyncedQuoteId API label and Product2Id read-only
  are assumed; G53-08 address latitude/longitude and QuoteLineItem
  DiscountAmount not modelled.

## Testing

- Go unit/DB tests (`internal/records`, `internal/platform`): pricing and
  totals for every write; API create copies nothing and the New Quote request copies the lines; start sync replaces
  opportunity lines and Amount; mirrored create, update, delete from both
  sides; no mirroring when not synced; stop sync and synced-quote delete;
  another opportunity's quote refused; concurrent writes to both sides of a
  synced pair keep them equal; parent-rule access through SOQL root,
  subquery, relationship and REST; upgrade test for an existing tenant.
- Acceptance (CI only): `clients` and `api` steps through JSforce,
  simple-salesforce and the CLI (create a quote, add lines, read totals,
  start sync and read the opportunity's lines and Amount, change a line on
  each side); browser journey in en_US and iw: from an opportunity with a
  product, create a quote, add a product with a discount, check the totals,
  start sync, see the opportunity's products and Amount follow.

## Left to the builder

- Table/column names, index names, migration layout.
- Exact file split in `internal/records` (stay under 500 lines) and how the
  shared pricing helper is factored out of Plan 39's code.
- QuoteNumber sequence storage, as long as numbers are unique per tenant
  and never reused.
- Component structure for the quote page actions, within existing
  patterns.
