import assert from "node:assert/strict";
import test from "node:test";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

test("activity and note operations cite the Plan 40 compatibility record", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  for (const object of ["Task", "Event", "Note"]) {
    for (const [suffix, method, verb] of [
      ["/describe", "get", "Describe"],
      ["", "post", "Create"],
      ["/{recordId}", "get", "Read"],
      ["/{recordId}", "patch", "Update"],
      ["/{recordId}", "delete", "Delete"],
    ]) {
      const path = `/services/data/v65.0/sobjects/${object}${suffix}`;
      const operation = doc.paths[path]?.[method];
      assert.ok(operation, `${method} ${path}`);
      const campaign =
        doc.paths[`/services/data/v65.0/sobjects/Campaign${suffix}`][method];
      assert.deepEqual(operation.parameters, campaign.parameters);
      for (const key of ["responses", "requestBody"]) {
        const shape = JSON.stringify(campaign[key])?.replaceAll(
          "Campaign",
          object,
        );
        assert.deepEqual(operation[key], shape && JSON.parse(shape));
      }
      assert.equal(operation.operationId, `candidate${verb}${object}`);
      assert.equal(
        operation["x-source"],
        "docs/compat/plan-40-activities-notes.md",
      );
    }
  }
});
