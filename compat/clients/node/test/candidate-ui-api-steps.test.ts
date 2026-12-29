import { test } from "node:test";
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";
import {
  master,
  uiApiAccountName,
  uiApiFlows,
  uiApiSteps,
} from "../src/candidate-ui-api-steps.ts";
import { laterOauthSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

type Row = Record<string, any>;
const base = "/services/data/v65.0/ui-api";
const runId = "2026-12-23T10:00:00-0a1b2c3d4e5f";
const id = "001000000000002AAA";
const name = uiApiAccountName(runId);

const notFound = () =>
  Object.assign(new Error("not found"), { errorCode: "NOT_FOUND" });

/** The answers of a candidate that behaves; a test replaces one of them. */
function answers(): Record<string, (body?: Row) => unknown> {
  let current = name;
  let gone = false;
  const record = () => {
    if (gone) throw notFound();
    return { apiName: "Account", id, fields: { Name: { value: current } } };
  };
  return {
    "GET /object-info/Account": () => ({
      apiName: "Account",
      fields: { Name: { apiName: "Name", dataType: "String" } },
      recordTypeInfos: { [master]: { master: true } },
    }),
    [`GET /object-info/Account/picklist-values/${master}`]: () => ({
      picklistFieldValues: {
        Industry: { values: [{ value: "Energy", label: "Energy" }] },
      },
    }),
    "POST /records": () => record(),
    [`GET /records/${id}?layoutTypes=Full`]: record,
    [`PATCH /records/${id}`]: (body) => {
      current = body?.fields?.Name;
      return record();
    },
    [`GET /record-ui/${id}`]: () => ({
      records: { [id]: { ...record(), recordTypeId: null } },
      objectInfos: { Account: { apiName: "Account" } },
      layouts: { Account: { [master]: { Full: { View: {} } } } },
    }),
    [`DELETE /records/${id}`]: () => {
      gone = true;
      return undefined;
    },
    [`GET /records/${id}?fields=Account.Name`]: record,
  };
}

function fake(served: Record<string, (body?: Row) => unknown>) {
  const calls: string[] = [];
  const bodies: Row[] = [];
  const destroyed: string[] = [];
  const emptied: string[][] = [];
  const conn = {
    async request(
      info: string | { method: string; url: string; body?: string },
    ) {
      const { method, url, body } =
        typeof info === "string" ? { method: "GET", url: info } : info;
      assert.ok(url.startsWith(base), url);
      const key = `${method} ${url.slice(base.length)}`;
      calls.push(key);
      const parsed = body === undefined ? undefined : JSON.parse(body);
      if (parsed) bodies.push(parsed);
      const answer = served[key];
      assert.ok(answer, "unexpected request " + key);
      return answer(parsed);
    },
    sobject: (object: string) => ({
      destroy: async (target: string) => {
        destroyed.push(`${object} ${target}`);
      },
    }),
    soap: {
      emptyRecycleBin: async (ids: string[]) => {
        emptied.push(ids);
      },
    },
  };
  const passed: string[] = [];
  const o = {
    admin: conn as unknown as Connection,
    passed: (step: string, group?: boolean | string) =>
      passed.push(`${group}/${step}`),
  };
  const c = { runId, fixtureJournal: "" } as unknown as GateContext;
  return { c, o, calls, bodies, destroyed, emptied, passed };
}

test("ui-api steps are required data coverage before the traffic step", () => {
  assert.deepEqual(uiApiSteps, ["ui-api/object-info", "ui-api/write"]);
  const at = laterOauthSteps.indexOf("ui-api/object-info");
  assert.equal(laterOauthSteps[at - 1], "accounts/person-accounts");
  assert.deepEqual(laterOauthSteps.slice(at), [
    ...uiApiSteps,
    "ui-api/lists",
    "ui-api/traffic",
    "ui-api/lists-traffic",
  ]);
  for (const step of uiApiSteps)
    assert.ok(requiredCoverage.data.includes(step), step);
});

test("ui-api account names are unique to the run", () => {
  assert.notEqual(
    uiApiAccountName("2026-12-23T10:00:00-0a1b2c3d4e5f"),
    uiApiAccountName("2026-12-23T10:00:00-9f8e7d6c5b4a"),
  );
});

test("ui-api journey: reads, writes and deletes, then passes both steps", async () => {
  const f = fake(answers());
  await uiApiFlows(f.c, f.o);
  assert.deepEqual(f.calls, [
    "GET /object-info/Account",
    `GET /object-info/Account/picklist-values/${master}`,
    "POST /records",
    `GET /records/${id}?layoutTypes=Full`,
    `PATCH /records/${id}`,
    `GET /record-ui/${id}`,
    `DELETE /records/${id}`,
    `GET /records/${id}?fields=Account.Name`,
  ]);
  assert.deepEqual(f.bodies, [
    { apiName: "Account", fields: { Name: name } },
    { fields: { Name: name + " edited" } },
  ]);
  assert.deepEqual(f.passed, ["ui-api/object-info", "ui-api/write"]);
  // Deleted through the UI API: only the bin is emptied afterwards.
  assert.deepEqual(f.destroyed, []);
  assert.deepEqual(f.emptied, [[id]]);
});

test("ui-api journey: a failed write step deletes what it created", async () => {
  const served = answers();
  served[`PATCH /records/${id}`] = () => {
    throw Object.assign(new Error("refused"), { errorCode: "INVALID_FIELD" });
  };
  const f = fake(served);
  await assert.rejects(uiApiFlows(f.c, f.o), { errorCode: "INVALID_FIELD" });
  assert.deepEqual(f.passed, ["ui-api/object-info"]);
  assert.deepEqual(f.destroyed, [`Account ${id}`]);
  assert.deepEqual(f.emptied, [[id]]);
});

test("ui-api journey: a record still readable after its delete fails the step", async () => {
  const served = answers();
  served[`GET /records/${id}?fields=Account.Name`] = () => ({ id });
  const f = fake(served);
  await assert.rejects(uiApiFlows(f.c, f.o));
  assert.deepEqual(f.passed, ["ui-api/object-info"]);
  assert.deepEqual(f.emptied, [[id]]);
});

test("ui-api journey: a wrong object info fails before any write", async () => {
  const served = answers();
  served[`GET /object-info/Account/picklist-values/${master}`] = () => ({
    picklistFieldValues: { Industry: { values: [] } },
  });
  const f = fake(served);
  await assert.rejects(uiApiFlows(f.c, f.o));
  assert.deepEqual(f.passed, []);
  assert.ok(!f.calls.includes("POST /records"));
  assert.deepEqual(f.destroyed, []);
});
