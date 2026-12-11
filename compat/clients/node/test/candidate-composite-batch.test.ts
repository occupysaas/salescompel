import assert from "node:assert/strict";
import test from "node:test";
import { candidateRequest } from "../src/candidate-acceptance-fixtures.ts";
import {
  connect,
  context,
  count,
  journal,
} from "../src/candidate-composite-acceptance-support.ts";

// Plan 51 acceptance: Composite Batch over raw HTTPS and an unmodified
// JSforce Connection.request. Every possible create is journaled as an
// intent before dispatch; returned IDs are recorded before any assertion;
// failed creates are proven absent before they are marked rejected.

const opts = { skip: process.env.RUN_CANDIDATE !== "1" };
const base = "/services/data/v65.0";
const path = base + "/composite/batch";

test("candidate/composite/batch", opts, async () => {
  const c = context();
  const j = journal(c, "batch");
  const conn = connect(c, "admin");

  for (const client of ["https", "jsforce"] as const) {
    for (const haltOnError of [false, true]) {
      const tag = client + (haltOnError ? "halt" : "run");
      // create, a failing create, create.
      const first = await j.intent("Account", tag + "a");
      const bad = await j.intent("Account", tag + "bad");
      const third = await j.intent("Account", tag + "b");
      const body = {
        haltOnError,
        batchRequests: [
          {
            method: "POST",
            url: "v65.0/sobjects/Account",
            richInput: { Name: first.names[0] },
          },
          {
            method: "POST",
            url: "v65.0/sobjects/Account",
            richInput: { Name: bad.names[0], Bogus: 1 },
          },
          {
            method: "POST",
            url: "v65.0/sobjects/Account",
            richInput: { Name: third.names[0] },
          },
        ],
      };
      let status = 0,
        res: any;
      try {
        if (client === "https") {
          const r = await candidateRequest(c, "admin", path, "POST", body);
          status = r.status;
          res = r.body;
        } else {
          res = await conn.request({
            method: "POST",
            url: path,
            body: JSON.stringify(body),
            headers: { "Content-Type": "application/json" },
          });
          status = 200;
        }
      } finally {
        // Journal every committed create before asserting the rest.
        const results = (res?.results ?? []) as any[];
        const id = (i: number) =>
          results[i]?.statusCode === 201 ? results[i].result.id : undefined;
        await j.settleAll([
          [first, id(0)],
          [bad, id(1)],
          [third, id(2)],
        ]);
      }
      assert.equal(status, 200);
      const results = res.results as any[];
      assert.equal(res.hasErrors, true);
      assert.deepEqual(
        results.map((x) => x.statusCode),
        haltOnError ? [201, 400, 412] : [201, 400, 201],
      );
      assert.equal(results[1].result[0].errorCode, "INVALID_FIELD");
      if (haltOnError)
        assert.equal(results[2].result[0].errorCode, "BATCH_PROCESSING_HALTED");
      assert.equal(await count(c, "Account", first.names[0]), 1);
      assert.equal(await count(c, "Account", bad.names[0]), 0);
      assert.equal(
        await count(c, "Account", third.names[0]),
        haltOnError ? 0 : 1,
      );
    }
  }

  // The administrator reads a real Profile, so the restricted user's 404 for
  // the same ID is a hidden object, not a missing record or object.
  const profiles = await candidateRequest(
    c,
    "admin",
    base + "/query?q=" + encodeURIComponent("SELECT Id FROM Profile LIMIT 1"),
  );
  assert.equal(profiles.status, 200);
  const profile = profiles.body!.records[0].Id as string;
  assert.match(profile, /^[A-Za-z0-9]{18}$/);
  const reads = (object: string) => ({
    method: "GET",
    url: `v65.0/sobjects/${object}/${profile}`,
  });
  const admin = await candidateRequest(c, "admin", path, "POST", {
    batchRequests: [reads("Profile")],
  });
  assert.equal(admin.status, 200);
  assert.equal(admin.body!.results[0].statusCode, 200);
  assert.equal(admin.body!.results[0].result.Id, profile);
  const restricted = await candidateRequest(c, "restricted", path, "POST", {
    batchRequests: [reads("Profile"), reads("Nope__c")],
  });
  assert.equal(restricted.status, 200);
  const [hidden, unknown] = restricted.body!.results as any[];
  assert.equal(hidden.statusCode, 404);
  assert.equal(hidden.result[0].errorCode, "NOT_FOUND");
  assert.deepEqual(hidden, unknown);
});
