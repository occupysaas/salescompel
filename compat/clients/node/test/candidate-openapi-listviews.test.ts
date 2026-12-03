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
