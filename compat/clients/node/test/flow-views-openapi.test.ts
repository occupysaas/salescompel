import assert from "node:assert/strict";
import test from "node:test";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
import type { CandidateExchange } from "../src/candidate-openapi-model.ts";

// Plan 66: FlowDefinitionView and FlowVersionView describe as queryable,
// read-only and retrieveable false (D3, D4, O1), and that describe passes
// the candidate contract. The bodies are built here in the server's shape
// (internal/metadata/flow_views.go).

const base = "/services/data/v65.0";
const bytes = (v: unknown) => Buffer.from(JSON.stringify(v));
const exchange = (path: string, body: unknown): CandidateExchange => ({
  method: "GET",
  path,
  request: { contentType: null },
  response: {
    status: 200,
    contentType: "application/json",
    body: bytes(body),
  },
});

type Kind = "id" | "text" | "textarea" | "int" | "checkbox";
const kinds: Record<Kind, [string, string]> = {
  id: ["id", "tns:ID"],
  text: ["string", "xsd:string"],
  textarea: ["textarea", "xsd:string"],
  int: ["int", "xsd:int"],
  checkbox: ["boolean", "xsd:boolean"],
};

const field = (name: string, kind: Kind) => {
  const [type, soapType] = kinds[kind];
  return {
    name,
    label: name,
    type,
    soapType,
    nillable: kind !== "id" && kind !== "checkbox",
    createable: false,
    updateable: false,
    externalId: false,
    length: kind === "int" || kind === "checkbox" ? 0 : 18,
    precision: 0,
    scale: 0,
    digits: kind === "int" ? 9 : 0,
    referenceTo: [],
    relationshipName: null,
    relationshipOrder: null,
    cascadeDelete: false,
    restrictedDelete: false,
    picklistValues: [],
    restrictedPicklist: false,
    dependentPicklist: false,
    autoNumber: false,
    calculated: false,
    defaultValue: kind === "checkbox" ? false : null,
    defaultedOnCreate: kind === "checkbox",
    nameField: false,
    compoundFieldName: null,
    htmlFormatted: false,
    filterable: true,
    sortable: true,
    groupable: kind !== "int" && kind !== "textarea",
    unique: false,
  };
};

const view = (
  name: string,
  fields: [string, Kind][],
): Record<string, unknown> => ({
  name,
  label: name,
  labelPlural: name,
  fields: fields.map(([n, k]) => field(n, k)),
  childRelationships: [],
  createable: false,
  updateable: false,
  deletable: false,
  searchable: false,
  queryable: true,
  replicateable: false,
  undeletable: false,
  retrieveable: false,
});

const definitionView = view("FlowDefinitionView", [
  ["Id", "id"],
  ["DurableId", "text"],
  ["ApiName", "text"],
  ["Label", "text"],
  ["Description", "textarea"],
  ["ActiveVersionId", "text"],
  ["LatestVersionId", "text"],
  ["IsActive", "checkbox"],
  ["IsOutOfDate", "checkbox"],
  ["ProcessType", "text"],
  ["TriggerType", "text"],
  ["RecordTriggerType", "text"],
  ["TriggerOrder", "int"],
  ["VersionNumber", "int"],
  ["ApiVersion", "text"],
]);
const versionView = view("FlowVersionView", [
  ["Id", "id"],
  ["DurableId", "text"],
  ["FlowDefinitionViewId", "id"],
  ["VersionNumber", "int"],
  ["Status", "text"],
  ["Label", "text"],
  ["Description", "textarea"],
  ["ProcessType", "text"],
  ["RunInMode", "text"],
  ["ApiVersion", "text"],
]);

const describeGlobal = (sobjects: unknown[]) =>
  exchange(base + "/sobjects", {
    sobjects,
    encoding: "UTF-8",
    maxBatchSize: 1,
  });

test("flow views describe globally within the candidate contract", async () => {
  const v = await createCandidateTrafficValidator(await loadCandidateOpenAPI());
  const r = v.validate(describeGlobal([definitionView, versionView]));
  assert.equal(r.operationId, "candidateDescribeGlobal");
  assert.deepEqual([r.requestIssues, r.responseIssues], [[], []]);
  // retrieveable stays optional: an entry without it still passes.
  const { retrieveable, ...plain } = versionView;
  assert.equal(retrieveable, false);
  assert.deepEqual(
    v.validate(describeGlobal([definitionView, plain])).responseIssues,
    [],
  );
  // The contract still refuses a wrong type and an unlisted object name.
  for (const bad of [
    { ...versionView, retrieveable: "no" },
    { ...versionView, name: "FlowInterview" },
  ])
    assert.deepEqual(
      v.validate(describeGlobal([definitionView, bad])).responseIssues,
      ["response-schema"],
    );
});
