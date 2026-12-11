import assert from "node:assert/strict";
import { dirname } from "node:path";
import { Connection } from "jsforce";
import {
  candidateRequest,
  recordFixtureEvent,
  type FixtureEvent,
} from "./candidate-acceptance-fixtures.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";

const base = "/services/data/v65.0";
export type Role = FixtureEvent["principal"];
export type Obj = "Account" | "Contact" | "Opportunity";

export function context() {
  const runId = process.env.CANDIDATE_RUN_ID!,
    journal = process.env.CANDIDATE_FIXTURE_JOURNAL!;
  assert.ok(
    /^[a-f0-9]{24}$/.test(runId) && journal,
    "owned fixture context required",
  );
  const c = {
    runId,
    fixtureJournal: journal,
    url: process.env.CANDIDATE_URL!,
    scratch: dirname(process.env.NODE_EXTRA_CA_CERTS!),
    tokens: {
      admin: process.env.CANDIDATE_TOKEN!,
      restricted: process.env.CANDIDATE_RESTRICTED_TOKEN!,
      other: process.env.CANDIDATE_OTHER_TOKEN!,
    },
  } as GateContext;
  const url = new URL(c.url);
  assert.ok(
    url.protocol === "https:" &&
      ["localhost", "127.0.0.1"].includes(url.hostname),
    "owned HTTPS candidate required",
  );
  return c;
}

export function journal(c: GateContext, label: string) {
  let n = 0;
  const marker = (ref: string) => `p31-${c.runId}-${label}-${ref}`;
  async function intent(
    object: Obj,
    ref: string,
    principal: Role = "admin",
  ): Promise<FixtureEvent> {
    const e: FixtureEvent = {
      schemaVersion: 1,
      runId: c.runId,
      operationId: `p31-${label}-${ref}-${++n}`,
      principal,
      object,
      names: [marker(ref)],
      kind: "intent",
    };
    await recordFixtureEvent(c.fixtureJournal, e);
    return e;
  }
  async function known(e: FixtureEvent, id: string) {
    assert.match(id, /^[A-Za-z0-9]{18}$/);
    await recordFixtureEvent(c.fixtureJournal, { ...e, kind: "known", id });
  }
  // Prove a failed create left no record, then mark it rejected.
  async function absent(e: FixtureEvent) {
    const field = e.object === "Contact" ? "LastName" : "Name";
    const q = `SELECT Id FROM ${e.object} WHERE ${field} = '${e.names[0]}'`;
    const r = await candidateRequest(
      c,
      e.principal,
      base + "/query?q=" + encodeURIComponent(q),
    );
    assert.equal(r.status, 200);
    for (const row of r.body!.records as { Id: string }[]) {
      const recovered = {
        ...e,
        operationId: e.operationId + "__recovered_" + row.Id,
      };
      await recordFixtureEvent(c.fixtureJournal, recovered);
      await known(recovered, row.Id);
    }
    assert.equal(r.body!.records.length, 0, "failed create persisted");
    await recordFixtureEvent(c.fixtureJournal, { ...e, kind: "rejected" });
  }
  async function settle(e: FixtureEvent, id: unknown) {
    if (typeof id === "string" && id) await known(e, id);
    else await absent(e);
  }
  // Settle every intent, even after one fails, then report the first error.
  async function settleAll(pairs: [FixtureEvent, unknown][]) {
    const errors: unknown[] = [];
    for (const [e, id] of pairs)
      await settle(e, id).catch((err: unknown) => errors.push(err));
    if (errors.length) throw errors[0];
  }
  return { marker, intent, known, absent, settle, settleAll };
}

export function connect(c: GateContext, role: Role) {
  return new Connection({
    instanceUrl: c.url,
    accessToken: c.tokens[role],
    version: "65.0",
  });
}

export async function count(c: GateContext, object: Obj, name: string) {
  const field = object === "Contact" ? "LastName" : "Name";
  const r = await candidateRequest(
    c,
    "admin",
    base +
      "/query?q=" +
      encodeURIComponent(`SELECT Id FROM ${object} WHERE ${field} = '${name}'`),
  );
  assert.equal(r.status, 200);
  return (r.body!.records as unknown[]).length;
}
