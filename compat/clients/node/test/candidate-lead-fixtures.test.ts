// Offline checks of the fixture journal and cleanup for leads and the records
// that a conversion creates without a create request.
import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Connection } from "jsforce";
import {
  cleanupFixtures,
  recordFixtureEvent,
  trackConversion,
  type FixtureEvent,
} from "../src/candidate-acceptance-fixtures.ts";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";
import { convertLead } from "../src/candidate-leads.ts";

type Row = Record<string, any>;
const runId = "a".repeat(24);
const Company = "p37-company";
const LastName = "p37-prospect";
const event = {
  runId,
  operationId: "p37-convert",
  principal: "admin" as const,
};
const answer = {
  leadId: "00Q000000000001AAA",
  accountId: "001000000000001AAA",
  contactId: "003000000000001AAA",
  opportunityId: "006000000000001AAA",
  success: true,
  errors: [],
};
const intents = ["Account intent", "Contact intent", "Opportunity intent"];
const context = (path: string) =>
  ({ fixtureJournal: path, runId }) as GateContext;
async function journal(t: { after: (fn: () => unknown) => void }) {
  const dir = await mkdtemp(join(tmpdir(), "p37-fixtures-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const path = join(dir, "journal");
  await writeFile(path, "", { mode: 0o600 });
  return path;
}
const events = async (path: string) =>
  (await readFile(path, "utf8"))
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((x) => JSON.parse(x) as FixtureEvent);
const kinds = async (path: string) =>
  (await events(path)).map((e) => `${e.object} ${e.kind}`);
async function recordKnown(path: string, object: string, id: string) {
  const e: FixtureEvent = {
    schemaVersion: 1,
    runId,
    operationId: object,
    principal: "admin",
    object,
    names: ["p37-" + object],
    kind: "intent",
  };
  await recordFixtureEvent(path, e);
  await recordFixtureEvent(path, { ...e, kind: "known", id });
}

test("the journal accepts leads but no lead setup object", async (t) => {
  const path = await journal(t);
  await recordKnown(path, "Lead", answer.leadId);
  assert.deepEqual(await kinds(path), ["Lead intent", "Lead known"]);
  for (const object of ["LeadShare", "LeadStatus"])
    await assert.rejects(recordKnown(path, object, answer.leadId), /FIXTURES/);
});

test("cleanup deletes leads, opportunities and contacts before all others", async (t) => {
  const path = await journal(t);
  const objects = ["Account", "Fixture__c", "Contact", "Opportunity", "Lead"];
  for (const [i, object] of objects.entries())
    await recordKnown(path, object, `${i}`.repeat(18));
  const deleted: string[] = [];
  const result = await cleanupFixtures(
    context(path),
    async (_c, _role, url, method) => {
      if (url.includes("/query?"))
        return {
          status: 200,
          body: { totalSize: 0, records: [], done: true },
        };
      const object = url.split("/").at(-2)!;
      if (method === "DELETE") {
        deleted.push(object);
        return { status: 204, body: null };
      }
      if (deleted.includes(object)) return { status: 404, body: null };
      // The full name of a person is not the journaled last name.
      const name = "p37-" + object;
      return ["Contact", "Lead"].includes(object)
        ? { status: 200, body: { Name: "Pat " + name, LastName: name } }
        : { status: 200, body: { Name: name } };
    },
  );
  assert.deepEqual(deleted, [
    "Lead",
    "Opportunity",
    "Contact",
    "Account",
    "Fixture__c",
  ]);
  assert.equal(result.records, 5);
  assert.equal(result.verified, true);
});

for (const [title, body, owned] of [
  ["its own", { Name: "Pat p37-Lead", LastName: "p37-Lead" }, true],
  ["a foreign", { Name: "p37-Lead", LastName: "p37-foreign" }, false],
] as const)
  test(`cleanup recognizes ${title} lead by LastName`, async (t) => {
    const path = await journal(t);
    await recordKnown(path, "Lead", answer.leadId);
    const methods: string[] = [];
    const result = await cleanupFixtures(
      context(path),
      async (_c, _role, _url, method = "GET") => {
        const gone = methods.includes("DELETE");
        methods.push(method);
        if (method === "DELETE") return { status: 204, body: null };
        return gone ? { status: 404, body: null } : { status: 200, body };
      },
    );
    assert.equal(methods.includes("DELETE"), owned);
    assert.equal(result.verified, owned);
  });

// Conversion arguments, and the name of each record they will create.
const conversions: [string, Row, Row][] = [
  [
    "no arguments",
    {},
    { Account: Company, Contact: LastName, Opportunity: Company },
  ],
  [
    "an opportunity name",
    { opportunityName: "p37-deal" },
    { Account: Company, Contact: LastName, Opportunity: "p37-deal" },
  ],
  [
    "an empty opportunity name",
    { opportunityName: "" },
    { Account: Company, Contact: LastName, Opportunity: Company },
  ],
  [
    "an existing account and contact",
    { accountId: answer.accountId, contactId: answer.contactId },
    { Opportunity: Company },
  ],
  [
    "a declined opportunity",
    { doNotCreateOpportunity: true },
    { Account: Company, Contact: LastName },
  ],
  [
    "an existing account and opportunity",
    { accountId: answer.accountId, opportunityId: answer.opportunityId },
    { Contact: LastName },
  ],
];
for (const [title, args, created] of conversions)
  test(`a conversion journals exactly what it creates: ${title}`, async (t) => {
    const path = await journal(t);
    const lead = { Company, LastName };
    const settle = await trackConversion(path, event, lead, args);
    const expected = Object.entries(created).map(([object, name]) => ({
      ...event,
      schemaVersion: 1,
      operationId: `p37-convert-${object}`,
      object,
      names: [name],
      kind: "intent",
    }));
    assert.deepEqual(await events(path), expected);
    await settle(answer);
    const ids: Row = {
      Account: answer.accountId,
      Contact: answer.contactId,
      Opportunity: answer.opportunityId,
    };
    assert.deepEqual(await events(path), [
      ...expected,
      ...expected.map((e) => ({ ...e, kind: "known", id: ids[e.object] })),
    ]);
  });

test("a refused conversion leaves nothing to clean up", async (t) => {
  const path = await journal(t);
  const lead = { Company, LastName };
  const settle = await trackConversion(path, event, lead, {});
  await settle(null);
  assert.deepEqual(await kinds(path), [
    ...intents,
    "Account rejected",
    "Contact rejected",
    "Opportunity rejected",
  ]);
  const result = await cleanupFixtures(context(path), async () => {
    throw new Error("no known record");
  });
  assert.equal(result.unknownIntents, 0);
  assert.equal(result.verified, true);
});

for (const [title, partial, count] of [
  ["without an answer", undefined, 3],
  ["whose answer misses a record", { ...answer, opportunityId: null }, 1],
] as const)
  test(`cleanup reports the unknown records of a conversion ${title}`, async (t) => {
    const path = await journal(t);
    const lead = { Company, LastName };
    const settle = await trackConversion(path, event, lead, {});
    if (partial) await settle(partial);
    const result = await cleanupFixtures(context(path), async () => ({
      status: 404,
      body: null,
    }));
    assert.equal(result.unknownIntents, count);
    assert.equal(result.records, 3 - count);
    assert.equal(result.verified, false);
  });

for (const [title, outcome, settled] of [
  ["accepted", answer, "known"],
  [
    "refused",
    Object.assign(new Error("private"), { errorCode: "NOT_FOUND" }),
    "rejected",
  ],
  ["unanswered", new Error("socket hang up"), undefined],
] as const)
  test(`a JSforce conversion is journaled before its request: ${title}`, async (t) => {
    const path = await journal(t);
    const args = { convertedStatus: "Qualified" };
    const requests: unknown[] = [];
    const conn = {
      requestPost: async (url: string, body: unknown) => {
        requests.push([url, body, await kinds(path)]);
        if (outcome instanceof Error) throw outcome;
        return outcome;
      },
    } as unknown as Connection;
    const lead = { id: answer.leadId, Company, LastName };
    const run = convertLead(context(path), conn, "convert", lead, args);
    if (outcome instanceof Error)
      await assert.rejects(run, (error) => error === outcome);
    else assert.equal(await run, outcome);
    const route = `/services/data/v65.0/candidate/leads/${answer.leadId}/convert`;
    assert.deepEqual(requests, [[route, args, intents]]);
    assert.deepEqual(await kinds(path), [
      ...intents,
      ...(settled ? intents.map((k) => k.replace("intent", settled)) : []),
    ]);
  });
