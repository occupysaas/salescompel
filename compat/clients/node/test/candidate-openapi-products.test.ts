import test from "node:test";
import assert from "node:assert/strict";
import { Ajv2020 } from "ajv/dist/2020.js";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

const base = "/services/data/v65.0/sobjects/";
const objects = [
  "Product2",
  "Pricebook2",
  "PricebookEntry",
  "OpportunityLineItem",
];
const id = (prefix: string) => prefix + "000000000001AAA";

async function compiler() {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const definitions = JSON.parse(
    JSON.stringify(d.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  return (name: string) =>
    new Ajv2020({
      keywords: ["x-source"],
      strict: true,
      allowUnionTypes: true,
    }).compile({
      $defs: definitions,
      $ref: "#/$defs/" + name,
    });
}

test("Plan 39 declares exactly its supported standard object operations", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const actual = Object.entries(d.paths)
    .filter(([p]) =>
      objects.some((o) => p === base + o || p.startsWith(base + o + "/")),
    )
    .flatMap(([p, item]) =>
      Object.entries(item as Record<string, any>).map(([m, op]) => [
        p,
        m,
        op.operationId,
      ]),
    )
    .sort();
  const expected = objects
    .flatMap((o) => [
      [base + o + "/describe", "get", "candidateDescribe" + o],
      [base + o + "/{recordId}", "get", "candidateRead" + o],
      [base + o, "post", "candidateCreate" + o],
      [base + o + "/{recordId}", "patch", "candidateUpdate" + o],
      [base + o + "/{recordId}", "delete", "candidateDelete" + o],
    ])
    .sort();
  assert.equal(actual.length, 20);
  assert.deepEqual(actual, expected);
});

test("product schemas refuse system fields and changed parents", async () => {
  const compile = await compiler();
  const valid: Record<string, Record<string, unknown>> = {
    Product2: { Name: "Widget", IsActive: true, Custom__c: "x" },
    Pricebook2: { Name: "Partners", Description: null },
    PricebookEntry: {
      Pricebook2Id: id("01s"),
      Product2Id: id("01t"),
      UseStandardPrice: true,
    },
    OpportunityLineItem: {
      OpportunityId: id("006"),
      PricebookEntryId: id("01u"),
      Quantity: 2,
      TotalPrice: 100,
      Discount: null,
    },
  };
  const system: Record<string, string[]> = {
    Product2: ["Id"],
    Pricebook2: ["Id", "IsStandard"],
    PricebookEntry: ["Id", "Name", "ProductCode"],
    OpportunityLineItem: [
      "Id",
      "Name",
      "ProductCode",
      "Product2Id",
      "ListPrice",
    ],
  };
  const createOnly: Record<string, string[]> = {
    PricebookEntry: ["Pricebook2Id", "Product2Id"],
    OpportunityLineItem: ["OpportunityId", "PricebookEntryId"],
  };
  const required: Record<string, string[]> = {
    Product2: ["Name"],
    Pricebook2: ["Name"],
    PricebookEntry: ["Pricebook2Id", "Product2Id"],
    OpportunityLineItem: ["OpportunityId", "PricebookEntryId", "Quantity"],
  };
  for (const o of objects) {
    const create = compile(o + "Create"),
      patch = compile(o + "Patch");
    assert.equal(create(valid[o]), true, o);
    assert.equal(patch({}), true, o);
    for (const field of required[o]!) {
      const { [field]: _, ...rest } = valid[o]!;
      assert.equal(create(rest), false, `${o} without ${field}`);
    }
    for (const field of system[o]!) {
      assert.equal(create({ ...valid[o], [field]: "x" }), false, field);
      assert.equal(patch({ [field]: "x" }), false, field);
    }
    for (const field of createOnly[o] ?? [])
      assert.equal(patch({ [field]: valid[o]![field] }), false, field);
  }
});

test("opportunity schemas carry the price book and the line item flag", async () => {
  const compile = await compiler();
  const opportunity = {
    Name: "Deal",
    StageName: "Qualify",
    CloseDate: "2026-12-31",
    Pricebook2Id: id("01s"),
  };
  assert.equal(compile("OpportunityCreate")(opportunity), true);
  const patch = compile("OpportunityPatch");
  assert.equal(patch({ Pricebook2Id: null }), true);
  assert.equal(patch({ HasOpportunityLineItem: true }), false);
  assert.equal(
    compile("OpportunityRead")({
      attributes: { type: "Opportunity" },
      ...opportunity,
      HasOpportunityLineItem: true,
    }),
    true,
  );
});

test("a query result carries line items with their parents and children", async () => {
  const validate = (await compiler())("QueryResult");
  const result = (record: Record<string, unknown>) => ({
    done: true,
    totalSize: 1,
    records: [record],
  });
  const line = {
    attributes: { type: "OpportunityLineItem" },
    Id: id("00k"),
    Name: "Deal Widget",
    Quantity: 2.5,
    UnitPrice: 19.99,
    TotalPrice: 44.98,
    ListPrice: 25,
    Discount: 10,
    SortOrder: null,
    Product2: { attributes: { type: "Product2" }, Name: "Widget" },
  };
  assert.equal(validate(result(line)), true);
  assert.equal(validate(result({ ...line, TotalExact: 44.9775 })), false);
  assert.equal(
    validate(
      result({
        attributes: { type: "Product2" },
        Id: id("01t"),
        PricebookEntries: null,
      }),
    ),
    true,
  );
});
