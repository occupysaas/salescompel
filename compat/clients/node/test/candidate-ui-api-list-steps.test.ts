import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";
import {
  lookupBody,
  uiApiListAccountName,
  uiApiListFlows,
  uiApiListSteps,
} from "../src/candidate-ui-api-list-steps.ts";
import { uiApiSteps } from "../src/candidate-ui-api-steps.ts";
import { laterOauthSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

type Row = Record<string, any>;
const base = "/services/data/v65.0/ui-api";
/** A run id as the gate makes it: 24 hex digits. */
const runId = "0a1b2c3d4e5f0a1b2c3d4e5f";
const account = "001000000000002AAA";
const contacts = ["003000000000002AAA", "003000000000003AAA"];
const name = uiApiListAccountName(runId);
const related = `/related-list-records/${account}/Contacts`;
const q = encodeURIComponent(name);
const lookup = `/lookups/Contact/AccountId?searchType=TypeAhead&q=${q}`;
const noMatch = `${lookup}${encodeURIComponent(" none")}`;
/** The one failure note of a failed check: the check, never a name or id. */
const note = (check: string) => `UI API list check ${check}: failed\n`;

/** The answers of a candidate that behaves; a test replaces one of them. */
function answers(): Record<string, (body?: Row) => unknown> {
  const pending = [...contacts];
  const rows = (...ids: string[]) => ids.map((id) => ({ id, fields: {} }));
  return {
    "POST /records": (body) =>
      body?.apiName === "Account"
        ? { apiName: "Account", id: account }
        : { apiName: "Contact", id: pending.shift() },
    [`GET /records/${account}?fields=Account.Name&updateMru=true`]: () => ({
      apiName: "Account",
      id: account,
      fields: { Name: { value: name } },
    }),
    "GET /list-records/Account/__Recent": () => ({
      count: 1,
      records: rows(account),
    }),
    "GET /list-ui/Account": () => ({
      objectApiName: "Account",
      lists: [
        { apiName: "AllAccounts", id: "00B000000000001AAA" },
        { apiName: "__Recent", id: "00B000000000002AAA" },
      ],
    }),
    "GET /related-list-info/Account": () => ({
      parentObjectApiName: "Account",
      relatedLists: [{ relatedListId: "Contacts", objectApiName: "Contact" }],
    }),
    [`GET ${related}?pageSize=1`]: () => ({
      count: 1,
      nextPageToken: "1",
      records: rows(contacts[0]!),
    }),
    [`GET ${related}?pageToken=1&pageSize=1`]: () => ({
      count: 1,
      nextPageToken: null,
      records: rows(contacts[1]!),
    }),
    [`POST ${lookup}`]: () => ({
      lookupResults: { Account: { count: 1, records: rows(account) } },
    }),
    [`POST ${noMatch}`]: () => ({
      lookupResults: { Account: { count: 0, records: [] } },
    }),
  };
}

function fake(
  served: Record<string, (body?: Row) => unknown>,
  fixtureJournal = "",
) {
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
  const c = { runId, fixtureJournal } as unknown as GateContext;
  return { c, o, calls, bodies, destroyed, emptied, passed };
}

/** Runs the flow, keeping what it writes to stderr. */
async function run(f: ReturnType<typeof fake>) {
  const notes: string[] = [];
  const write = process.stderr.write;
  process.stderr.write = ((chunk: string) => notes.push(String(chunk))) as any;
  try {
    await uiApiListFlows(f.c, f.o);
    return { error: undefined, notes };
  } catch (error) {
    return { error, notes };
  } finally {
    process.stderr.write = write;
  }
}

/** Every record of the run is destroyed, Contacts first, then the bin. */
function cleanedUp(f: ReturnType<typeof fake>) {
  assert.deepEqual(f.destroyed, [
    `Contact ${contacts[0]}`,
    `Contact ${contacts[1]}`,
    `Account ${account}`,
  ]);
  assert.deepEqual(f.emptied, [[...contacts, account]]);
}

test("ui-api lists is required data coverage after the write step", () => {
  assert.deepEqual(uiApiListSteps, ["ui-api/lists"]);
  const at = laterOauthSteps.indexOf("ui-api/lists");
  assert.equal(laterOauthSteps[at - 1], uiApiSteps.at(-1));
  assert.equal(laterOauthSteps[at + 1], "ui-api/traffic");
  for (const step of uiApiListSteps)
    assert.ok(requiredCoverage.data.includes(step), step);
});

test("ui-api list account names are unique to the run", () => {
  assert.notEqual(
    uiApiListAccountName("2026-12-29T10:00:00-0a1b2c3d4e5f"),
    uiApiListAccountName("2026-12-29T10:00:00-9f8e7d6c5b4a"),
  );
});

test("ui-api lists journey: reads every list, then passes and cleans up", async () => {
  const f = fake(answers());
  const r = await run(f);
  assert.equal(r.error, undefined);
  assert.deepEqual(f.calls, [
    "POST /records",
    "POST /records",
    "POST /records",
    `GET /records/${account}?fields=Account.Name&updateMru=true`,
    "GET /list-records/Account/__Recent",
    "GET /list-ui/Account",
    "GET /related-list-info/Account",
    `GET ${related}?pageSize=1`,
    `GET ${related}?pageToken=1&pageSize=1`,
    `POST ${lookup}`,
    `POST ${noMatch}`,
  ]);
  assert.deepEqual(f.bodies, [
    { apiName: "Account", fields: { Name: name } },
    {
      apiName: "Contact",
      fields: { LastName: `${name} contact 1`, AccountId: account },
    },
    {
      apiName: "Contact",
      fields: { LastName: `${name} contact 2`, AccountId: account },
    },
    lookupBody,
    lookupBody,
  ]);
  assert.deepEqual(f.passed, ["ui-api/lists"]);
  assert.deepEqual(r.notes, []);
  cleanedUp(f);
});

test("ui-api lists journey: journals each record before and after it is made", async () => {
  const dir = await mkdtemp(join(tmpdir(), "p100-lists-fixtures-"));
  const fixtureJournal = join(dir, "journal");
  try {
    await writeFile(fixtureJournal, "", { mode: 0o600 });
    const r = await run(fake(answers(), fixtureJournal));
    assert.equal(r.error, undefined);
    const lines = (await readFile(fixtureJournal, "utf8")).trim().split("\n");
    const events = lines.map((line) => JSON.parse(line));
    const op = "p100-jsforce";
    const c1 = `${name} contact 1`;
    const c2 = `${name} contact 2`;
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

test("ui-api lists journey: a failed check deletes the records and empties the bin", async () => {
  const served = answers();
  served[`POST ${lookup}`] = () => ({
    lookupResults: { Account: { count: 0, records: [] } },
  });
  const f = fake(served);
  const r = await run(f);
  assert.ok(r.error);
  assert.deepEqual(f.passed, []);
  cleanedUp(f);
  // The note names the check only, never a name or an id.
  assert.deepEqual(r.notes, [note("lookups")]);
  for (const secret of [name, runId, account, ...contacts])
    assert.ok(!r.notes.join("").includes(secret), "note holds no name or id");
});

test("ui-api lists journey: a lookup that ignores q fails", async () => {
  const served = answers();
  served[`POST ${noMatch}`] = served[`POST ${lookup}`]!;
  const f = fake(served);
  const r = await run(f);
  assert.ok(r.error);
  assert.deepEqual(f.passed, []);
  assert.deepEqual(r.notes, [note("lookups")]);
  cleanedUp(f);
});

test("ui-api lists journey: a lookup without the target's collection fails", async () => {
  const served = answers();
  served[`POST ${noMatch}`] = () => ({ lookupResults: {} });
  const f = fake(served);
  const r = await run(f);
  assert.ok(r.error);
  assert.deepEqual(r.notes, [note("lookups")]);
  cleanedUp(f);
});

test("ui-api lists journey: a second page that is not the last fails", async () => {
  const served = answers();
  served[`GET ${related}?pageToken=1&pageSize=1`] = () => ({
    count: 1,
    nextPageToken: "2",
    records: [{ id: contacts[1] }],
  });
  const f = fake(served);
  const r = await run(f);
  assert.ok(r.error);
  assert.deepEqual(f.passed, []);
  assert.deepEqual(r.notes, [note("related-records")]);
  assert.ok(!f.calls.includes(`POST ${lookup}`));
  cleanedUp(f);
});

test("ui-api lists journey: a failed Contact create deletes what was made", async () => {
  const served = answers();
  let creates = 0;
  const create = served["POST /records"]!;
  served["POST /records"] = (body) => {
    if (++creates === 3)
      throw Object.assign(new Error("refused"), { errorCode: "INVALID_FIELD" });
    return create(body);
  };
  const f = fake(served);
  const r = await run(f);
  const error = r.error as { errorCode?: string } | undefined;
  assert.equal(error?.errorCode, "INVALID_FIELD");
  assert.deepEqual(f.passed, []);
  assert.deepEqual(r.notes, [note("contacts")]);
  assert.deepEqual(f.destroyed, [
    `Contact ${contacts[0]}`,
    `Account ${account}`,
  ]);
  assert.deepEqual(f.emptied, [[contacts[0], account]]);
});
