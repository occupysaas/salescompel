import { test } from "node:test";
import assert from "node:assert/strict";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { operationPolicy } from "../src/candidate-openapi-shell.ts";

test("list view resources have registered sources and candidate-only writes", async () => {
  const doc = (await loadCandidateOpenAPI()) as any;
  const root = "/services/data/v65.0/candidate/sobjects/{object}/listviews";
  assert.equal(doc.paths[root].post["x-source"], "candidate");
  assert.equal(doc.paths[root + "/{id}"].patch["x-source"], "candidate");
  assert.equal(doc.paths[root + "/{id}"].delete["x-source"], "candidate");
  assert.equal(doc.paths[root + "/{id}/soql"].get["x-source"], "candidate");
});
test("candidate source marker cannot exempt public operations", () => {
  assert.throws(() =>
    operationPolicy(
      "/services/data/v65.0/query",
      {
        operationId: "candidateQuery",
        "x-source": "candidate",
        responses: { "403": {} },
      },
      new Set(),
    ),
  );
});
test("candidate definition reads expose a closed round-trip shape without owner IDs", async () => {
  const doc = (await loadCandidateOpenAPI()) as any;
  const root = "/services/data/v65.0/candidate/sobjects/{object}/listviews";
  for (const path of [root, root + "/{id}"]) {
    assert.equal(doc.paths[path].get["x-source"], "candidate");
    assert.ok(
      doc.paths[path].get.responses["200"].content["application/json"].schema
        .$ref,
    );
  }
  const definition = doc.components.schemas.ListViewDefinition;
  assert.equal(definition.additionalProperties, false);
  assert.equal(definition.properties.ownerID, undefined);
  assert.deepEqual(definition.properties.visibility.enum, [
    "Private",
    "Everyone",
  ]);
  for (const key of [
    "ownedByMe",
    "builtin",
    "filters",
    "columns",
    "filterScope",
    "sortField",
    "sortDirection",
  ]) {
    assert.ok(definition.required.includes(key));
  }
});
test("definition traffic validates null builtins and rejects leaked owner IDs", async () => {
  const { createCandidateTrafficValidator } =
    await import("../src/candidate-openapi-traffic.ts");
  const validator = await createCandidateTrafficValidator(
    await loadCandidateOpenAPI(),
  );
  const definition = {
    id: "00B000000000000EAA",
    developerName: "Saved",
    label: "Saved",
    visibility: "Private",
    builtin: null,
    ownedByMe: true,
    filterScope: "Everything",
    filters: [],
    columns: ["Name"],
    sortField: "Name",
    sortDirection: "ASC",
  };
  for (const [suffix, body] of [
    ["", { listviews: [definition] }],
    ["/" + definition.id, definition],
  ] as const) {
    const exchange = {
      method: "GET",
      path:
        "/services/data/v65.0/candidate/sobjects/Account/listviews" + suffix,
      request: { contentType: null },
      response: {
        status: 200,
        contentType: "application/json",
        body: Buffer.from(JSON.stringify(body)),
      },
    };
    const result = validator.validate(exchange);
    assert.deepEqual(result.requestIssues, []);
    assert.deepEqual(result.responseIssues, []);
    if (suffix) {
      exchange.response.body = Buffer.from(
        JSON.stringify({ ...definition, ownerID: "private" }),
      );
      assert.deepEqual(validator.validate(exchange).responseIssues, [
        "response-schema",
      ]);
    }
  }
});
