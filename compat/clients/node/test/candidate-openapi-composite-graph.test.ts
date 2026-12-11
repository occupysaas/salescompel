import assert from "node:assert/strict";
import test from "node:test";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import {
  loadCandidateOpenAPI,
  validateCandidateOpenAPI,
} from "../src/candidate-openapi-contract.ts";
import {
  compositeGraphOperations,
  compositeGraphPolicy,
} from "../src/candidate-openapi-composite-graph.ts";
import { ROOT } from "../src/versions.ts";

const urls = async () =>
  new Set<string>(
    parse(
      await readFile(ROOT + "/docs/compat/sources.yaml", "utf8"),
    ).sources.flatMap((s: { id: string; url: string }) => [s.url, s.id]),
  );

test("candidateCompositeGraphBatchContract", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const registered = await urls();
  await validateCandidateOpenAPI(d, registered);
  const listed = compositeGraphOperations.map(([p, m, id]) => [p, m, id]);
  const expected = [
    ["/services/data/v65.0/composite/graph", "post", "candidateCompositeGraph"],
    ["/services/data/v65.0/composite/batch", "post", "candidateCompositeBatch"],
  ];
  assert.deepEqual(listed, expected);
  const registeredUrl = [...registered][0];
  assert.ok(registeredUrl?.startsWith("https://"));
  for (const [path, method, id, statuses, label] of compositeGraphOperations) {
    const operation = d.paths[path][method];
    assert.equal(operation.operationId, id);
    assert.equal(operation["x-source"], label);
    for (const status of [...statuses, "400", "401", "403", "404", "500"])
      assert.equal(
        operation.responses[status].$ref ?? "content",
        status === "200" ? "content" : "#/components/responses/Error",
        id + " " + status,
      );
    assert.equal(
      operation.responses["405"].$ref,
      "#/components/responses/MethodError",
    );
    assert.equal(compositeGraphPolicy(path, id, operation), true);
    for (const wrong of [
      "assumed",
      "observed",
      "candidate",
      registeredUrl,
      [registeredUrl],
      undefined,
    ]) {
      const x = structuredClone(d);
      if (wrong === undefined) delete x.paths[path][method]["x-source"];
      else x.paths[path][method]["x-source"] = wrong;
      await assert.rejects(
        validateCandidateOpenAPI(x, registered),
        /^Error: candidate-openapi-contract$/,
        id + " " + JSON.stringify(wrong),
      );
    }
    const unsecured = structuredClone(d);
    unsecured.paths[path][method].security = [];
    await assert.rejects(
      validateCandidateOpenAPI(unsecured, registered),
      /^Error: candidate-openapi-contract$/,
    );
    const no403 = structuredClone(d);
    delete no403.paths[path][method].responses["403"];
    await assert.rejects(
      validateCandidateOpenAPI(no403, registered),
      /^Error: candidate-openapi-contract$/,
    );
  }
  assert.equal(
    compositeGraphPolicy(
      "/services/data/v65.0/composite",
      "candidateCompositeAtomic",
      d.paths["/services/data/v65.0/composite"].post,
    ),
    false,
  );
});

test("candidateCompositeGraphBatchSchemasClosed", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const s = d.components.schemas;
  for (const name of [
    "CompositeGraph",
    "CompositeGraphRequest",
    "CompositeGraphNodes",
    "CompositeGraphResult",
    "CompositeGraphResponse",
    "CompositeBatchSubrequest",
    "CompositeBatchRequest",
    "CompositeBatchHaltedError",
    "CompositeBatchResponse",
  ])
    assert.equal(s[name].additionalProperties, false, name);
  for (const variant of s.CompositeBatchResult.oneOf)
    assert.equal(variant.additionalProperties, false);
  assert.deepEqual(Object.keys(s.CompositeBatchSubrequest.properties).sort(), [
    "method",
    "richInput",
    "url",
  ]);
  assert.equal(s.CompositeGraphRequest.properties.graphs.maxItems, 75);
  assert.equal(s.CompositeGraph.properties.compositeRequest.maxItems, 500);
  assert.equal(s.CompositeBatchRequest.properties.batchRequests.maxItems, 25);
  assert.equal(
    s.CompositeBatchHaltedError.properties.errorCode.const,
    "BATCH_PROCESSING_HALTED",
  );
});
