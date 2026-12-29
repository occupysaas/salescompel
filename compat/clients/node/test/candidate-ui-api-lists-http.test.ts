import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createServer } from "node:http";
import {
  uiApiListTrafficFlows,
  uiApiListTrafficSteps,
  unseenUiApiListOperations,
} from "../src/candidate-ui-api-lists-http.ts";
import { setCandidateOrigin } from "../src/candidate-oauth-worker-runtime.ts";
import { uiApiListOperations } from "../src/candidate-openapi-ui-api-lists.ts";
import { laterOauthSteps } from "../src/candidate-acceptance-oauth-steps.ts";

const all = uiApiListOperations.map(([, , operation]) => operation as string);
const account = "001000000000002AAA";
const contacts = ["003000000000002AAA", "003000000000003AAA"];
/** A run id as the gate makes it: 24 hex digits. */
const runId = "0a1b2c3d4e5f0a1b2c3d4e5f";
/** The one failure note of a failed check: the check, never a name or id. */
const note = (check: string) => `UI API list traffic check ${check}: failed\n`;

test("ui-api list traffic: every list operation must be seen", () => {
  assert.equal(all.length, 17);
  assert.equal(new Set(all).size, 17);
  assert.deepEqual(unseenUiApiListOperations(new Set()), all);
  assert.deepEqual(unseenUiApiListOperations(new Set(all)), []);
  // Other operations don't count; a missing operation is named.
  const seen = new Set([...all.slice(1), "uiApiRecordGet", "candidateQuery"]);
  assert.deepEqual(unseenUiApiListOperations(seen), [all[0]]);
  const last = new Set(all.slice(0, -1));
  assert.deepEqual(unseenUiApiListOperations(last), [all.at(-1)]);
});

test("ui-api list traffic: the step runs last in the data gate", () => {
  assert.deepEqual(uiApiListTrafficSteps, ["ui-api/lists-traffic"]);
  assert.equal(laterOauthSteps.at(-1), "ui-api/lists-traffic");
  const at = laterOauthSteps.indexOf("ui-api/lists-traffic");
  assert.equal(laterOauthSteps[at - 1], "ui-api/traffic");
});

// runFailing runs the list traffic flow against a local server whose creates
// answer the status given for their object, and whose every other answer is
// 500. It returns the admin calls the clean-up made, the failure notes and
// the passed count. With fixtureJournal set, the records are journaled there.
async function runFailing(
  created: Record<string, number>,
  fixtureJournal?: string,
) {
  const pending: Record<string, string[]> = {
    Account: [account],
    Contact: [...contacts],
  };
  const server = createServer((req, res) => {
    let raw = "";
    req.on("data", (chunk) => (raw += chunk));
    req.on("end", () => {
      const create =
        req.method === "POST" && req.url?.endsWith("/ui-api/records");
      const object = create ? JSON.parse(raw).apiName : "";
      const status = create ? created[object] : 500;
      const id = status === 201 ? pending[object].shift() : undefined;
      res.statusCode = status;
      res.setHeader("Content-Type", "application/json");
      res.end(id ? JSON.stringify({ id }) : "[]");
    });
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
      uiApiListTrafficFlows({ url, runId, fixtureJournal } as any, {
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

test("ui-api list traffic: a failed check deletes the records and empties the bin", async () => {
  const run = await runFailing({ Account: 201, Contact: 201 });
  // The Contacts go first, then their Account; one emptying takes all three.
  assert.deepEqual(run.calls, [
    `destroy Contact ${contacts[0]}`,
    `destroy Contact ${contacts[1]}`,
    `destroy Account ${account}`,
    `empty ${[...contacts, account].join(",")}`,
  ]);
  // The note names the check only, never a name or an id.
  assert.deepEqual(run.notes, [note("recent")]);
  assert.equal(run.passed, 0);
});

test("ui-api list traffic: a failed Contact create deletes the Account", async () => {
  const run = await runFailing({ Account: 201, Contact: 500 });
  assert.deepEqual(run.calls, [
    `destroy Account ${account}`,
    `empty ${account}`,
  ]);
  assert.deepEqual(run.notes, [note("contacts")]);
  assert.equal(run.passed, 0);
});

test("ui-api list traffic: a failed Account create leaves nothing to clean up", async () => {
  const run = await runFailing({ Account: 500, Contact: 201 });
  assert.deepEqual(run.calls, []);
  assert.deepEqual(run.notes, [note("create")]);
  assert.equal(run.passed, 0);
});

test("ui-api list traffic: journals each record before and after it is made", async () => {
  const dir = await mkdtemp(join(tmpdir(), "p100-traffic-fixtures-"));
  const fixtureJournal = join(dir, "journal");
  try {
    await writeFile(fixtureJournal, "", { mode: 0o600 });
    const run = await runFailing(
      { Account: 201, Contact: 201 },
      fixtureJournal,
    );
    assert.deepEqual(run.notes, [note("recent")]);
    const lines = (await readFile(fixtureJournal, "utf8")).trim().split("\n");
    const events = lines.map((line) => JSON.parse(line));
    const op = "p100-traffic";
    const name = `p100-${runId}-traffic`;
    const c1 = `${name}-contact-1`;
    const c2 = `${name}-contact-2`;
    assert.deepEqual(
      events.map((e) => [e.kind, e.operationId, e.object, e.names, e.id]),
      [
        ["intent", op, "Account", [name], undefined],
        ["known", op, "Account", [name], account],
        ["intent", `${op}-contact-1`, "Contact", [c1], undefined],
        ["known", `${op}-contact-1`, "Contact", [c1], contacts[0]],
        ["intent", `${op}-contact-2`, "Contact", [c2], undefined],
        ["known", `${op}-contact-2`, "Contact", [c2], contacts[1]],
      ],
    );
    for (const e of events) {
      assert.equal(e.runId, runId);
      assert.equal(e.principal, "admin");
    }
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
