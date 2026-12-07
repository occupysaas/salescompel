import test from "node:test";
import assert from "node:assert/strict";
import { Ajv2020 } from "ajv/dist/2020.js";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

test("campaign write schemas enforce required, create-only and calculated fields", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  const defs = JSON.parse(
    JSON.stringify(doc.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  const compile = (name: string) =>
    new Ajv2020({ keywords: ["x-source"], strict: true }).compile({
      $defs: defs,
      $ref: "#/$defs/" + name,
    });
  const id = "701000000000001";
  const member = compile("CampaignMemberCreate");
  assert.ok(member({ CampaignId: id, LeadId: "00Q000000000001" }));
  assert.ok(member({ CampaignId: id, ContactId: "003000000000001" }));
  assert.equal(member({ CampaignId: id }), false);
  const patch = compile("CampaignMemberPatch");
  assert.ok(patch({ Status: "Responded" }));
  for (const key of [
    "CampaignId",
    "LeadId",
    "ContactId",
    "Email",
    "HasResponded",
  ])
    assert.equal(patch({ [key]: id }), false);
  assert.equal(compile("CampaignCreate")({}), false);
  assert.equal(compile("CampaignPatch")({ NumberOfLeads: 1 }), false);
  const status = compile("CampaignMemberStatusCreate");
  assert.ok(status({ CampaignId: id, Label: "Visited" }));
  assert.equal(status({ Label: "Visited" }), false);
  assert.equal(compile("CampaignMemberStatusPatch")({ CampaignId: id }), false);
  assert.ok(compile("OpportunityPatch")({ CampaignId: null }));
});

test("SOQL exposes the campaign parent and child relationships", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  const projections = doc.components.schemas;
  for (const [object, children] of Object.entries({
    Campaign: [
      "CampaignMembers",
      "CampaignMemberStatuses",
      "ChildCampaigns",
      "Opportunities",
    ],
    Lead: ["CampaignMembers"],
    Contact: ["CampaignMembers"],
  }))
    for (const child of children)
      assert.ok(
        projections[object + "Projection"].properties[child].anyOf.some(
          (s: Record<string, unknown>) =>
            s.$ref === "#/components/schemas/ChildResult",
        ),
      );
  for (const [object, parent] of [
    ["Campaign", "Parent"],
    ["Opportunity", "Campaign"],
    ["CampaignMember", "Lead"],
    ["CampaignMember", "Contact"],
  ])
    assert.ok(
      projections[object + "Projection"].properties[parent].anyOf.some(
        (s: Record<string, unknown>) =>
          s.$ref === "#/components/schemas/ParentObject1",
      ),
    );
});
