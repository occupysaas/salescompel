import test from "node:test";
import assert from "node:assert/strict";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import {
  groupOf,
  includesGate,
  needsServer,
} from "../src/candidate-acceptance-groups.ts";
import {
  laterOauthSteps,
  partSteps,
} from "../src/candidate-acceptance-oauth-steps.ts";
import { limitSteps } from "../src/candidate-limits-steps.ts";

test("the api client flows are required once, in one of the two gates", () => {
  const { oauth, data } = requiredCoverage;
  assert.deepEqual([...data], laterOauthSteps);
  assert.ok(data.includes("bulk/standalone-worker"));
  assert.ok(data.includes("accounts/person-accounts"));
  for (const id of data) assert.ok(!oauth.includes(id), id);
  for (const id of [...limitSteps, "oauth/provision"])
    assert.ok(oauth.includes(id), id);
  for (const prefix of ["reports/", "metadata/", "flows/"])
    assert.ok(
      oauth.some((id) => id.startsWith(prefix)),
      prefix,
    );
  for (const prefix of ["import/", "records/", "bulk/"])
    assert.ok(
      data.some((id) => id.startsWith(prefix)),
      prefix,
    );
});

test("data is its own group with a server and no restart checks", () => {
  assert.equal(groupOf("data"), "data");
  assert.equal(groupOf("oauth"), "api");
  assert.equal(needsServer("data"), true);
  assert.equal(includesGate("group", "data", "restart"), false);
  assert.equal(includesGate("group", "api", "restart"), true);
});

test("a run of both parts divides its steps between the gates", () => {
  const steps = [
    { id: "oauth/provision", outcome: "passed" as const },
    { id: laterOauthSteps[0], outcome: "passed" as const },
    { id: limitSteps[0], outcome: "passed" as const },
  ];
  assert.deepEqual(
    partSteps(steps, "oauth").map((s) => s.id),
    ["oauth/provision", limitSteps[0]],
  );
  assert.deepEqual(
    partSteps(steps, "data").map((s) => s.id),
    [laterOauthSteps[0]],
  );
});
