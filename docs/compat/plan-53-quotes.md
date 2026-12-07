# Plan 53 — Quotes: documentation review and decisions

Status: 2026-12-06. Task 1 (documentation review) of
[Plan 53](../superpowers/plans/2026-12-06-plan-53-quotes.md); design in the
[spec](../superpowers/specs/2026-12-06-plan-53-quotes-design.md). No Salesforce
org was contacted: the reference trial org is Base Edition and has no `Quote`
or `QuoteLineItem` object, no `Opportunity.SyncedQuoteId`, and refuses to
deploy `QuoteSettings` (G53-01). No row is `observed`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public pages are cited and
paraphrased; no text is copied beyond a few words.

- `documented`: a public Salesforce page states the fact.
- `assumed`: a candidate choice, an inference or an unofficial source. The row
  gives the reason, and a G53 gap says what would settle it.

A field's status here and its `x-source` in the candidate OpenAPI description
indicate whether its existence and type are documented. A detail marked
“(assumed)” in the field description records a candidate assumption, such as
a default value, a create-only restriction or an auto-number format.

## How the sources were read

The Object Reference and Field Reference pages (`developer.salesforce.com`)
refused the automated reader with HTTP 403, for the current page and for the
versioned `atlas.en-us.262.0` pages. Facts from them come from search
extracts and are marked `(extract)`; `sources.yaml` lists them as `reverify`.
Help pages loaded only through the `id=sf.…` form of the URL, and only the
first 100,000 characters of each; the `id=sales.…` form returned a "CSS Error"
shell. Help facts marked `(help)` were read from the loaded text. Third-party
pages (CData connector documentation, key-prefix lists, a consultancy blog,
Trailhead community posts) are `assumed` unless an official source says the
same. No release note was reviewed (G53-07).

## Key prefixes

| Object | Prefix | Status | Source / reason |
| --- | --- | --- | --- |
| Quote | `0Q0` | assumed | the Salesforce key-prefix list read in a mirror ([prefix list][prefix], [help 000005995][prefix-help]) has no row named Quote; the row `Quote Doc` carries `0Q0` while QuoteDocument is `0QD`. The label looks mislabelled, so `0Q0` is taken as Quote (G53-07) |
| QuoteLineItem | `0QL` | documented | [prefix list][prefix] and [help 000005995][prefix-help], read in a mirror (extract) |

## Fields

"Set" says who writes the field: the client on create and update, on create
only, or the system.

### Quote

Label and type for the formula fields come from the [Quote field reference][f-quote]
(extract) and the Help page on [quote fields][h-fields] (help).

| API name | Label | Type | Set | Status |
| --- | --- | --- | --- | --- |
| Name | Quote Name | string | client | name and required-ness assumed; the Help text calls it free-form ([blog][blog]) |
| OpportunityId | Opportunity ID | reference | create only | create-only documented: properties are Create and Filter, with no Update ([Quote][o-quote], extract; [CData][cdata-quote] marks it writable, an unofficial source that does not separate create from update) |
| AccountId | Account Name | reference | system | label and "the account of the quote's opportunity" documented, read only ([fields][h-fields], help) |
| Pricebook2Id | Price Book | reference | client | documented as a field that maps to the opportunity's price book ([sync][h-sync], help); defaulting to the opportunity's assumed |
| ContactId | Contact Name | reference | client | documented ([fields][f-quote], extract); filling it from the primary contact role is not copied (app-only behaviour, [blog][blog]) |
| Status | Status | picklist | client | values documented, see below |
| ExpirationDate | Expiration Date | date | client | documented ([blog][blog]) |
| Description | Description | textarea | client | documented ([blog][blog]) |
| Email, Phone, Fax | Email, Phone, Fax | email, phone, phone | client | documented ([blog][blog], contact details of the quote) |
| BillingName and Billing address | Bill To Name, … | string + address | client | documented ([CData][cdata-quote]); label text assumed |
| ShippingName and Shipping address | Ship To Name, … | string + address | client | documented ([CData][cdata-quote]) |
| AdditionalName and Additional address | Additional To Name, … | string + address | client | documented ([CData][cdata-quote], unofficial); label text assumed; latitude/longitude not modelled (G53-08) |
| QuoteToName and QuoteTo address | Quote To Name, … | string + address | client | documented ([CData][cdata-quote]) |
| Tax | Tax | currency | client | documented: "total taxes for the quote" ([fields][h-fields], help) |
| ShippingHandling | Shipping and Handling | currency | client | label documented ([fields][h-fields], help) |
| QuoteNumber | Quote Number | string | system | documented: system-generated, read only ([fields][h-fields], help; [Quote][o-quote], extract: defaulted on create, filterable). Format `00000001` assumed (D53-11) |
| IsSyncing | Syncing | boolean | system | documented, read only ([fields][h-fields], help; [Quote][o-quote], extract) |
| LineItemCount | Line Items | int | system | documented: label "Line Items", number of line items ([fields][h-fields], help; [Quote][o-quote], extract: int, filter, nillable) |
| Subtotal | Subtotal | currency (18,2) | system | documented, read only; sum of line items before discounts, taxes and shipping ([fields][h-fields], help) |
| Discount | Discount | percent | system | documented, read only; weighted average of line discounts ([fields][h-fields], help); formula in the next section |
| TotalPrice | Total Price | currency (18,2) | system | documented, read only; sum of line items after discounts, before taxes and shipping ([fields][h-fields], help) |
| GrandTotal | Grand Total | currency | system | documented, read only; total price plus shipping and taxes ([fields][h-fields], help; [Quote][o-quote], extract) |

#### Status picklist

Documented ([fields][h-fields], help): None, Draft, Needs Review, In Review,
Approved, Rejected, Presented, Accepted, Denied. "None" is the empty choice, so
the eight values in the spec are the full list and the order matches. The same
page says an administrator sets the default for new quotes, so the default
`Draft` is `assumed`. A consultancy blog lists a shorter, older default set
(Draft, In Review, Approved, Presented, Rejected), which does not conflict.

### QuoteLineItem

| API name | Label | Type | Set | Status |
| --- | --- | --- | --- | --- |
| QuoteId | Quote ID | reference | create only | documented as a required parent, Edit on the quote needed to write lines ([QuoteLineItem][o-line], extract); create-only assumed |
| PricebookEntryId | Price Book Entry ID | reference | create only | documented: the API checks the entry belongs to the quote's price book ([QuoteLineItem][o-line], extract); create-only assumed |
| Product2Id | Product ID | reference | system | ruled read only, taken from the entry, as on OpportunityLineItem (Plan 39); assumed (G53-07). One extract says required and set on create (Contradictions 4) |
| Quantity | Quantity | double | client | documented ([CData][cdata-line]); "greater than zero" assumed, reusing Plan 39 |
| UnitPrice | Sales Price | currency | client | label documented ([field reference][f-line], extract); default to the entry price assumed |
| ListPrice | List Price | currency | system | read only documented ([CData][cdata-line]); the extract search did not show it on the official page, so the value source is assumed |
| Discount | Discount | percent | client | documented: percent, optional, set per line ([QuoteLineItem][o-line], extract) |
| Subtotal | Subtotal | currency | system | documented, read only: Quantity × UnitPrice ([QuoteLineItem][o-line], extract; [blog][blog]) |
| TotalPrice | Total Price | currency | system | documented, read only: Subtotal with the Discount applied ([QuoteLineItem][o-line], extract; [CData][cdata-line]) |
| Description | Line Item Description | string | client | label documented ([CData][cdata-line]) |
| ServiceDate | Date | date | client | label documented ([CData][cdata-line]) |
| SortOrder | Sort Order | int | client | documented: orders the lines on the quote page, int, settable on create and update ([QuoteLineItem][o-line], extract) |
| LineNumber | Line Item Number | string | system | documented, read only ([CData][cdata-line]); auto-number format assumed (Plan 39 rules) |
| OpportunityLineItemId | Opportunity Product ID | reference | system | documented: filled in by the system when a line is created and not editable ([QuoteLineItem][o-line], extract); the "mirror while synced" meaning is assumed |

### Opportunity.SyncedQuoteId

| Question | Answer | Status |
| --- | --- | --- |
| Label | "Synced Quote": the Help text names the opportunity's "Synced Quote field" ([sync][h-sync], [overview][h-overview], help). The label of the API field in the Object Reference was not read | documented (help), API label assumed |
| Relationship name | `SyncedQuote` was not found on any page read | assumed (G53-07) |
| Type and updateable | lookup to Quote; the field is the one a caller sets to start a sync, and a Trailhead answer reports setting it flips the quote's IsSyncing ([community][community]); [CData][cdata-opp] lists it writable | assumed from unofficial sources |
| Quote.OpportunityId updateable | No. Properties are Create and Filter, with no Update | documented ([Quote][o-quote], extract) |
| QuoteLineItem.TotalPrice read only | Yes | documented ([QuoteLineItem][o-line], extract; [CData][cdata-line]) |

## Formulas and rules

| Rule in the spec | Status | Source / reason |
| --- | --- | --- |
| Line Subtotal = UnitPrice × Quantity | documented | [QuoteLineItem][o-line] (extract) |
| Line TotalPrice = Subtotal less Discount (percent) | documented | [QuoteLineItem][o-line] (extract); rounding rules reuse Plan 39 (assumed) |
| Quote Subtotal = sum of line Subtotal | documented | [fields][h-fields] (help) |
| Quote TotalPrice = sum of line TotalPrice | documented | [fields][h-fields], [sync][h-sync] (help) |
| Quote Discount = (Subtotal − TotalPrice) / Subtotal × 100 | documented | the field reference describes it as the difference of the line subtotal and discounted total divided by the subtotal, as a percentage ([Quote][f-quote], extract); the Help text calls it the weighted average of line discounts, which is the same number. Null when Subtotal is 0 is assumed |
| GrandTotal = TotalPrice + Tax + ShippingHandling | documented | [fields][h-fields] (help); nulls as 0 assumed |
| Quote Pricebook2Id must be active; price books, products and list prices must be active before a quote can be created | documented | [considerations][h-consider] (help) |
| One quote synced per opportunity; syncing another stops the first | documented | [sync][h-sync], [overview][h-overview] (help) |
| Opportunity Pricebook2 maps to the quote's | documented | [sync][h-sync] (help) |
| Opportunity Amount maps to the quote's TotalPrice (sum of its lines) | documented | [sync][h-sync] (help); D53-06 reaches the same number through Plan 39's roll-up |
| Line items map between sides for Quantity, UnitPrice, ServiceDate, Discount; sort order also syncs | documented | [sync][h-sync], [overview][h-overview] (help). Description is not listed; ruled not mirrored (Contradictions 2) |
| Adding or removing a line on either side adds or removes it on the other | documented | [overview][h-overview], [considerations][h-consider] (help) |
| Replacing the synced quote replaces the opportunity's line items with the new quote's | documented | [overview][h-overview] (help) |
| Starting the first sync deletes and recreates the opportunity's existing lines | assumed | Help pages read do not say; a consultancy blog says Start Sync replaces them (search extracts of [blog][blog] and [blog2][blog2], not read in full). Same result as the documented switch rule |
| Stopping sync breaks the link and leaves both sides as they are | documented | [sync][h-sync] (help): updates are no longer synced |
| Deleting either record ends the sync | documented | [overview][h-overview] (help) |
| Amount cannot be edited, even after sync stops | documented | [overview][h-overview] (help); see D53-06 |
| New quote through the New Quote action copies the opportunity's products | documented | [considerations][h-consider] (help); custom buttons and quick actions do not |
| A quote created by API does not copy the opportunity's products | documented | [considerations][h-consider] (help); ruled (Contradictions 1) |
| Custom fields do not sync | documented | [considerations][h-consider] (help); G53-04 below |
| Sync needs a price book on the quote | assumed | a vendor page says price book assignment is needed for sync ([Conga][conga]); not an official source |
| Quote access follows the opportunity | assumed | no sharing page read (G53-06) |
| Quote searchable; QuoteLineItem not | assumed | D53-12 |

## Contradictions

Documented values that differed from the first draft of the spec, and the
controller's rulings (2026-12-06). The spec and plan were updated to match.

Rulings: (1) follow the documentation: API create copies nothing; the app's
New Quote copies the lines in one all-or-none Composite request (D53-03).
(2, 3) mirror Quantity, UnitPrice, Discount, ServiceDate and SortOrder; not
Description (D53-05). (4) Product2Id stays read-only and set from the entry,
as on OpportunityLineItem in Plan 39; assumed (G53-07). (5) the Additional
name and address fields are added; address latitude/longitude and
DiscountAmount are not, as no other object here has them (G53-08).

1. **Quote create through the API copies no lines (D53-03).** The Help page
   on [considerations][h-consider] says quote line items are copied from the
   opportunity's products only when the quote is created with the New Quote
   action on the Quotes related list; custom buttons and quick actions do not,
   and for quotes created from the API line items are not generated from
   opportunity line items. The first draft copied on every create path.
   Ruled: API create copies nothing; the app's New Quote copies via one
   all-or-none Composite request.
2. **Description is not a mirrored field (D53-05).** The [sync][h-sync] page
   maps Quantity, UnitPrice, ServiceDate and Discount (plus schedule flags in
   Revenue Cloud). Description is not listed. The first draft mirrored it. Ruled: not mirrored.
3. **Sort order syncs.** The [overview][h-overview] says product sort order
   also syncs between the two sides. The first draft's mirrored list had no
   SortOrder, although Plan 39's OpportunityLineItem has a SortOrder field
   (writable, assumed; see the Plan 39 record). Ruled: mirror SortOrder with
   `OpportunityLineItem.SortOrder`.
4. **Product2Id on QuoteLineItem is settable (extract).** A search extract of
   the QuoteLineItem reference describes Product2Id as a required reference set
   on create, with a note that in API 39.0 and later it is nulled and the
   entry fills it in. Another extract of the CData table lacks the column. The
   spec makes it read only, taken from the entry. Low confidence: contradictory
   extracts, `reverify`. Ruled: read only, assumed (G53-07).
5. **Quote Discount wording.** The Help page calls it the weighted average of
   line discounts; the spec formula (Subtotal − TotalPrice) / Subtotal × 100 is
   the same number, so this is not a conflict. Recorded to show it was checked.
6. **Fields in the documentation the spec omits.** The CData table lists an
   `Additional` name and address group on Quote (AdditionalName, street, city,
   state, postal code, country, latitude, longitude); the Billing, Shipping and
   QuoteTo groups also have latitude and longitude. One search extract says the
   QuoteLineItem field reference has a `DiscountAmount` currency field, which
   the Object Reference extract and CData do not show. Not a conflict, an
   omission. Ruled: add the Additional name and address (now in the spec and
   the Quote table); latitude/longitude and DiscountAmount stay out (G53-08).
7. **Key prefix of Quote.** The prefix list has no Quote row and gives `0Q0`
   to "Quote Doc" (see Key prefixes). The spec's `0Q0` is consistent with
   community knowledge but is not documented; the spec now says assumed (G53-07).

## Candidate decisions

| ID | Basis | Decision |
| --- | --- | --- |
| D53-01 | assumed | Documentation only; no org observed (G53-01). |
| D53-02 | documented | Quote totals stored, recomputed by `recomputeQuote`. Formulas as above; the nulls and the zero-subtotal rule assumed. |
| D53-03 | documented (fields), assumed (mechanism) | API create copies no lines. The app's New Quote copies the opportunity's lines in one all-or-none Composite request, so ordinary checks apply (ruling on Contradictions 1). |
| D53-04 | documented (switch), assumed (first start) | Starting sync replaces the opportunity's lines from the quote. |
| D53-05 | documented (fields), assumed (mechanism) | Mirror the final stored Quantity, UnitPrice, Discount, ServiceDate and SortOrder (`OpportunityLineItem.SortOrder` on the other side); not Description (rulings on Contradictions 2 and 3). |
| D53-06 | documented | Amount is Plan 39's roll-up; equals the quote's TotalPrice. Tax, shipping and GrandTotal never feed Amount. Amount stays non-editable after stop because the lines remain. |
| D53-07 | assumed | Mirrored opportunity-line creates run Plan 39's entry checks. Start sync may change the opportunity's price book (documented mapping). |
| D53-08 | assumed | Start-sync deletes go through the ordinary delete path; new IDs. |
| D53-09 | assumed | OpportunityLineItemId nullable, SET NULL, cleared on stop. Field existence and read-only documented (extract). |
| D53-10 | assumed | Lock order opportunity, quote, quote lines, opportunity lines. |
| D53-11 | assumed | Quote number is a per-tenant counter, eight digits zero-padded, never reused. Auto-generated and read only documented; format not. |
| D53-12 | assumed | Quote searchable (Name, QuoteNumber) with All Quotes; QuoteLineItem neither. |
| Catalog labels | assumed | Keep the house “X ID” lookup labels: Quote.AccountId is “Account ID” and QuoteLineItem.OpportunityLineItemId is “Opportunity Line Item ID”. Quote.LineItemCount is “Line Item Count”. QuoteLineItem.Description and LineNumber are “Line Description” and “Line Number”. The field tables above give the documented labels. |
| Quote.AccountId | assumed | Changing or clearing the opportunity account updates AccountId on all its quotes. |
| D53-13 | assumed | Fixed `FIELD_INTEGRITY_EXCEPTION` messages for nine cases (below). No public page quotes them. |

Assumed refusal messages (D53-13):

| Case | Field | Message |
| --- | --- | --- |
| SyncedQuoteId names another opportunity's quote | SyncedQuoteId | `The synced quote must belong to this opportunity` |
| Clear a synced quote’s book | Pricebook2Id | `The price book cannot change while the quote is syncing` |
| Change a synced opportunity’s book | Pricebook2Id | `The price book cannot change while a quote is syncing` |
| SyncedQuoteId names a quote without a price book | SyncedQuoteId | `Choose a price book for the quote before syncing` |
| Quote price book differs from an opportunity that has products | Pricebook2Id | `The quote's price book must match the opportunity's price book` |
| Quote price book changes while the quote has lines | Pricebook2Id | `The price book cannot change while the quote has products` |
| Quote line entry not in the quote's price book | PricebookEntryId | `The price book entry is not in the quote's price book` |
| Quote line on a quote without a price book | PricebookEntryId | `Choose a price book for the quote before adding products` |
| Negative quote line quantity | Quantity | `Quantity must be positive` |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G53-01 | Nothing observed: the reference edition has no quotes | an org with Quotes enabled (describe, probes) |
| G53-02 | QuoteDocument and quote PDF | a later plan |
| G53-03 | Quote email | a later plan |
| G53-04 | Custom field sync mapping between quote and opportunity lines (documented as unsupported by Salesforce itself for API creates) | a later plan |
| G53-05 | Quote approval processes | Apex/Flow are outside the first release |
| G53-06 | Messages assumed for every refusal not quoted from a public page; sharing of quotes by parent rule assumed | probes on an authorized org |
| G53-07 | Object and Field Reference pages read as extracts; Help pages read to 100,000 characters; no release note reviewed. Key prefix of Quote, relationship name `SyncedQuote` and the API label of SyncedQuoteId come from unofficial sources | a person reads them in a browser, or a describe of an authorized org |
| G53-08 | Additional address group, address latitude/longitude and QuoteLineItem DiscountAmount, if present, are not modelled | a describe of an authorized org |

## Acceptance evidence

Full acceptance passed in CI on the merged plan branch ([run 47746471668](https://github.com/occupysaas/salescompel/actions/runs/47746471668), 2026-12-07). The [client steps](../../compat/clients/node/src/candidate-quotes.ts)
and [browser journeys](../../web/test/quotes.spec.ts) exercise the candidate.

| Step or journey | What it proves |
| --- | --- |
| `quotes/jsforce-lines` | API quote creation copies zero opportunity products. Adding a discounted line sets the line and quote totals, including tax and shipping. |
| `quotes/cli-sync` | Updating SyncedQuoteId starts sync. The CLI reads the replacement product, mirrored fields and opportunity Amount. |
| `quotes/python-mirror` | Updating the opportunity product changes the paired quote line and totals. Clearing SyncedQuoteId stops sync. |
| `quote journey en_US`, `quote journey iw` | New Quote copies the original product. Adding a second, discounted product updates totals. Confirming Start Sync updates the opportunity products and Amount. |

## Sources

Accessed 2026-12-06. No proprietary source, client implementation or UI asset
was read.

[o-quote]: https://developer.salesforce.com/docs/atlas.en-us.object_reference.meta/object_reference/sforce_api_objects_quote.htm
[o-line]: https://developer.salesforce.com/docs/atlas.en-us.object_reference.meta/object_reference/sforce_api_objects_quotelineitem.htm
[f-quote]: https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-quote.html
[f-line]: https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-quotelineitem.html
[h-fields]: https://help.salesforce.com/s/articleView?id=sf.quotes_fields.htm&language=en_US&type=5
[h-sync]: https://help.salesforce.com/s/articleView?id=sf.quotes_synch.htm&language=en_US&type=5
[h-overview]: https://help.salesforce.com/s/articleView?id=sf.quotes_synch_overview.htm&language=en_US&type=5
[h-consider]: https://help.salesforce.com/s/articleView?id=sf.quotes_considerations_for_creating.htm&language=en_US&type=5
[prefix-help]: https://help.salesforce.com/apex/HTViewSolution?id=000005995
[prefix]: https://www.apexhours.com/salesforce-object-key-prefix/
[cdata-quote]: https://cdn.cdata.com/help/RFJ/rssis/pg_table-quote.htm
[cdata-line]: https://cdn.cdata.com/help/RFJ/rssis/pg_table-quotelineitem.htm
[cdata-opp]: https://cdn.cdata.com/help/RFJ/rssis/pg_table-opportunity.htm
[blog]: https://www.shellblack.com/whiteboard/salesforce-quotes-part-1-overview-and-key-fields/
[blog2]: https://www.mstsolutions.com/technical/quotes-sync-in-salesforce/
[community]: https://trailhead.salesforce.com/es/trailblazer-community/feed/0D5KX00000pP7n90AC
[conga]: https://documentation.conga.com/en/cpq-for-salesforce/current/cpq-for-users/finalizing-quotes/synchronize-quotes-with-opportunities
