import { test } from "node:test";
import assert from "node:assert/strict";
import {
  uiApiTrafficSteps,
  unseenUiApiOperations,
} from "../src/candidate-ui-api-http.ts";
import { uiApiOperations } from "../src/candidate-openapi-ui-api.ts";
import { laterOauthSteps } from "../src/candidate-acceptance-oauth-steps.ts";

const all = uiApiOperations.map(([, , operation]) => operation as string);

test("ui-api traffic: every UI API operation must be seen", () => {
  assert.equal(all.length, 12);
  assert.deepEqual(unseenUiApiOperations(new Set()), all);
  assert.deepEqual(unseenUiApiOperations(new Set(all)), []);
  // Other operations don't count; one missing operation is named.
  const seen = new Set([...all.slice(1), "candidateQuery"]);
  assert.deepEqual(unseenUiApiOperations(seen), [all[0]]);
});

test("ui-api traffic: the step runs last in the data gate", () => {
  assert.deepEqual(uiApiTrafficSteps, ["ui-api/traffic"]);
  assert.equal(laterOauthSteps.at(-1), "ui-api/traffic");
});
