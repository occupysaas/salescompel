import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import {
  uiApiTrafficFlows,
  uiApiTrafficSteps,
  unseenUiApiOperations,
} from "../src/candidate-ui-api-http.ts";
import { setCandidateOrigin } from "../src/candidate-oauth-worker-runtime.ts";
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

test("ui-api traffic: the step runs second to last in the data gate", () => {
  assert.deepEqual(uiApiTrafficSteps, ["ui-api/traffic"]);
  assert.deepEqual(laterOauthSteps.slice(-2), [
    "ui-api/traffic",
    "ui-api/lists-traffic",
  ]);
});

// runFailing runs the traffic flow against a local server whose create
// answers createStatus and whose every other answer is 500. It returns the
// admin calls the clean-up made, the failure notes and the passed count.
async function runFailing(createStatus: number, id: string) {
  const server = createServer((req, res) => {
    const create =
      req.method === "POST" && req.url?.endsWith("/ui-api/records");
    res.statusCode = create ? createStatus : 500;
    res.setHeader("Content-Type", "application/json");
    res.end(create && createStatus === 201 ? JSON.stringify({ id }) : "[]");
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const calls: string[] = [];
  const notes: string[] = [];
  let passed = 0;
  const write = process.stderr.write;
  try {
    const url = `http://127.0.0.1:${(server.address() as { port: number }).port}`;
    setCandidateOrigin(url);
    const admin = {
      accessToken: "token",
      sobject: (object: string) => ({
        destroy: async (target: string) =>
          calls.push(`destroy ${object} ${target}`),
      }),
      soap: {
        emptyRecycleBin: async (ids: string[]) =>
          calls.push(`empty ${ids.join(",")}`),
      },
    };
    process.stderr.write = ((chunk: string) =>
      notes.push(String(chunk))) as any;
    await assert.rejects(
      uiApiTrafficFlows({ url, runId: "run" } as any, {
        admin: admin as any,
        passed: () => {
          passed++;
        },
      }),
    );
  } finally {
    process.stderr.write = write;
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
  return { calls, notes, passed };
}

test("ui-api traffic: a failed check deletes the record and empties the bin", async () => {
  const id = "001000000000002AAA";
  const { calls, notes, passed } = await runFailing(201, id);
  assert.deepEqual(calls, [`destroy Account ${id}`, `empty ${id}`]);
  assert.deepEqual(notes, ["UI API traffic check record: failed\n"]);
  assert.equal(passed, 0);
});

test("ui-api traffic: a failed create leaves nothing to clean up", async () => {
  const { calls, notes, passed } = await runFailing(500, "001000000000002AAA");
  assert.deepEqual(calls, []);
  assert.deepEqual(notes, ["UI API traffic check create: failed\n"]);
  assert.equal(passed, 0);
});
