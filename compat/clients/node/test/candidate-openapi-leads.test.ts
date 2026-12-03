import test from "node:test";
import assert from "node:assert/strict";
import { Ajv2020 } from "ajv/dist/2020.js";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

const base = "/services/data/v65.0/sobjects/";

test("Plan 37 declares exactly its supported standard object operations", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const actual = Object.entries(d.paths)
    .filter(([p]) => /\/sobjects\/Lead[A-Za-z]*(\/|$)/.test(p))
    .flatMap(([p, item]) =>
      Object.entries(item as Record<string, any>).map(([m, op]) => [
        p,
        m,
        op.operationId,
      ]),
    )
    .sort();
  const expected = [
    ...["Lead", "LeadShare", "LeadStatus"].flatMap((o) => [
      [base + o + "/describe", "get", "candidateDescribe" + o],
      [base + o + "/{recordId}", "get", "candidateRead" + o],
    ]),
    ...["Lead", "LeadShare"].flatMap((o) => [
      [base + o, "post", "candidateCreate" + o],
      [base + o + "/{recordId}", "patch", "candidateUpdate" + o],
      [base + o + "/{recordId}", "delete", "candidateDelete" + o],
    ]),
  ].sort();
  assert.equal(actual.length, 12);
  assert.deepEqual(actual, expected);
});

test("lead schemas accept the supported fields and refuse conversion fields", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const definitions = JSON.parse(
    JSON.stringify(d.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  const compile = (name: string) =>
    new Ajv2020({ strict: true, allowUnionTypes: true }).compile({
      $defs: definitions,
      $ref: "#/$defs/" + name,
    });
  const create = compile("LeadCreate"),
    patch = compile("LeadPatch"),
    read = compile("LeadRead");
  const lead = { LastName: "Prospect", Company: "Acme" };
  // Status is defaulted, and is not a restricted picklist.
  assert.equal(create(lead), true);
  assert.equal(create({ ...lead, Status: "Custom", Custom__c: "x" }), true);
  assert.equal(create({ LastName: "Prospect" }), false);
  assert.equal(create({ Company: "Acme" }), false);
  assert.equal(patch({}), true);
  for (const field of [
    "IsConverted",
    "ConvertedDate",
    "ConvertedAccountId",
    "ConvertedContactId",
    "ConvertedOpportunityId",
    "Name",
    "Address",
  ]) {
    assert.equal(create({ ...lead, [field]: null }), false, field);
    assert.equal(patch({ [field]: null }), false, field);
  }
  assert.equal(
    read({
      attributes: { type: "Lead" },
      ...lead,
      Name: "Pat Prospect",
      Status: "Qualified",
      IsConverted: true,
      ConvertedDate: "2026-12-03",
      ConvertedAccountId: "001000000000001AAA",
      ConvertedContactId: null,
      ConvertedOpportunityId: null,
    }),
    true,
  );
});
