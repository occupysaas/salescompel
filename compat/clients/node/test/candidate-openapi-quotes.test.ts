import test from "node:test";
import assert from "node:assert/strict";
import { Ajv2020 } from "ajv/dist/2020.js";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

test("quote write contracts distinguish create-only and system fields", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  const defs = JSON.parse(
    JSON.stringify(doc.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  const ajv = new Ajv2020({ strict: true, keywords: ["x-source"] });
  const compile = (name: string) =>
    ajv.compile({ $defs: defs, $ref: "#/$defs/" + name });
  const id = "006000000000001";
  for (const [object, valid, required, createOnly, system] of [
    [
      "Quote",
      { Name: "Proposal", OpportunityId: id },
      ["Name", "OpportunityId"],
      ["OpportunityId"],
      [
        "AccountId",
        "QuoteNumber",
        "IsSyncing",
        "Subtotal",
        "Discount",
        "LineItemCount",
        "TotalPrice",
        "GrandTotal",
        "AdditionalAddress",
      ],
    ],
    [
      "QuoteLineItem",
      { QuoteId: id, PricebookEntryId: id, Quantity: 2 },
      ["QuoteId", "PricebookEntryId", "Quantity"],
      ["QuoteId", "PricebookEntryId"],
      [
        "Product2Id",
        "ListPrice",
        "LineNumber",
        "Subtotal",
        "TotalPrice",
        "OpportunityLineItemId",
        "total_exact",
      ],
    ],
  ] as const) {
    const create = compile(object + "Create");
    const patch = compile(object + "Patch");
    assert.ok(create(valid));
    for (const key of required)
      assert.equal(
        create(
          Object.fromEntries(Object.entries(valid).filter(([k]) => k !== key)),
        ),
        false,
        key,
      );
    for (const key of system)
      assert.equal(create({ ...valid, [key]: null }), false, key);
    for (const key of [...system, ...createOnly])
      assert.equal(patch({ [key]: id }), false, key);
  }
  const quotePatch = compile("QuotePatch");
  assert.ok(
    quotePatch({ Status: "Needs Review", AdditionalCity: "Fresno", Tax: 0 }),
  );
  assert.equal(quotePatch({ Status: "Closed Won" }), false);
  const linePatch = compile("QuoteLineItemPatch");
  assert.ok(
    linePatch({
      Quantity: 0.5,
      UnitPrice: 0,
      Discount: 100,
      ServiceDate: "2026-12-06",
      SortOrder: 2,
      Description: "Revised",
    }),
  );
  assert.equal(linePatch({ Quantity: 0 }), false);
  assert.equal(linePatch({ Discount: 101 }), false);
  const opportunityCreate = compile("OpportunityCreate");
  const opportunity = {
    Name: "Renewal",
    StageName: "Prospecting",
    CloseDate: "2026-12-31",
  };
  const quoteId = "0Q0000000000001";
  assert.ok(opportunityCreate(opportunity));
  assert.equal(
    opportunityCreate({ ...opportunity, SyncedQuoteId: quoteId }),
    false,
  );
  const opportunityPatch = compile("OpportunityPatch");
  assert.ok(opportunityPatch({ SyncedQuoteId: quoteId }));
  assert.ok(opportunityPatch({ SyncedQuoteId: null }));
});

test("quote query projections expose catalog relationships and provenance", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  const schemas = doc.components.schemas;
  for (const [object, child] of [
    ["Opportunity", "Quotes"],
    ["Account", "Quotes"],
    ["Contact", "Quotes"],
    ["Pricebook2", "Quotes"],
    ["Quote", "QuoteLineItems"],
    ["PricebookEntry", "QuoteLineItems"],
    ["Product2", "QuoteLineItems"],
  ]) {
    assert.ok(
      schemas[object + "Projection"].properties[child].anyOf.some(
        (s: Record<string, unknown>) =>
          s.$ref === "#/components/schemas/ChildResult",
      ),
    );
  }
  assert.ok(
    schemas.OpportunityProjection.properties.SyncedQuote.anyOf.some(
      (s: Record<string, unknown>) =>
        s.$ref === "#/components/schemas/ParentObject1",
    ),
  );
  for (const [object, field, source] of [
    ["Opportunity", "SyncedQuoteId", "assumed"],
    ["Quote", "Name", "assumed"],
    ["Quote", "GrandTotal", "documented"],
    ["QuoteLineItem", "Product2Id", "assumed"],
    ["QuoteLineItem", "TotalPrice", "documented"],
  ]) {
    assert.equal(
      schemas[object + "Read"].properties[field]["x-source"],
      source,
    );
  }
});
