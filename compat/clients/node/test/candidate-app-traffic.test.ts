import test from "node:test";
import assert from "node:assert/strict";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
test("REST traffic validation compiles alongside first-party session extensions", async () => {
  const v = await createCandidateTrafficValidator(await loadCandidateOpenAPI());
  // Browser sessions have their own cookie/Origin contract and server tests.
  // They must not be silently certified by the REST traffic validator.
  const result = v.validate({
    method: "POST",
    path: "/candidate/session/token",
    request: { contentType: null },
    response: {
      status: 401,
      contentType: "application/json",
      body: Buffer.from('{"error":"no_session"}'),
    },
  });
  assert.deepEqual(result.requestIssues, ["route"]);
});
