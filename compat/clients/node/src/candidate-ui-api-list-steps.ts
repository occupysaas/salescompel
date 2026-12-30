// Plan 100 acceptance: the User Interface API lists, related lists and
// lookups through an unmodified JSforce connection (conn.request). An Account
// and two Contacts on it are created, the Account is read into the Recent
// list, then the Recent list, the object's list views, the Account's related
// lists, its Contacts page by page and a TypeAhead lookup are read. Each check
// reads one key: most are documented in REF, while the lookupResults shape
// (D100-43) and the __Recent entry among the list view summaries (D100-23)
// are assumed. The full shapes are the traffic step's
// (candidate-ui-api-lists-http.ts). Decisions:
// docs/compat/plan-100-ui-api-lists.md. A failure note holds the check, never
// a name or an id.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";

export const uiApiListSteps = ["ui-api/lists"];
const base = "/services/data/v65.0/ui-api";

type Row = Record<string, any>;

export interface UiApiListOptions {
  passed: Passed;
  admin: Connection;
}

/** The lookup body without a source record: its Id is null (D100-42). */
export const lookupBody = { sourceRecord: { fields: { Id: null } } };

/** The name of the run's account: unique to the run. */
export const uiApiListAccountName = (runId: string) => `P100 ${runId} JSforce`;

/** The record ids of a collection, in order. */
const ids = (collection: Row | undefined): string[] =>
  (collection?.records ?? []).map((r: { id: string }) => r.id);

export async function uiApiListFlows(c: GateContext, o: UiApiListOptions) {
  const conn = o.admin;
  const get = (path: string) => conn.request<Row>(base + path);
  const post = (path: string, body: Row) =>
    conn.request<Row>({
      method: "POST",
      url: base + path,
      body: JSON.stringify(body),
      headers: { "content-type": "application/json" },
    });
  // Each record is created through the UI API and journaled on its own.
  const make = (
    operationId: string,
    object: string,
    label: string,
    fields: Row,
  ) =>
    trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId,
        principal: "admin",
        object,
        names: [label],
        kind: "intent",
      },
      async () => {
        const r = await post("/records", { apiName: object, fields });
        return { id: typeof r?.id === "string" ? r.id : undefined, r };
      },
    );

  const name = uiApiListAccountName(c.runId);
  let check = "create";
  let account: string | undefined;
  const contacts: string[] = [];
  try {
    const made = await make("p100-jsforce", "Account", name, { Name: name });
    account = made.id;
    assert.ok(account, "created record id");
    assert.equal(made.r.apiName, "Account");

    check = "contacts";
    for (const n of [1, 2]) {
      const last = `${name} contact ${n}`;
      const fields = { LastName: last, AccountId: account };
      const op = `p100-jsforce-contact-${n}`;
      const one = await make(op, "Contact", last, fields);
      if (one.id) contacts.push(one.id);
      assert.ok(one.id, "created record id");
    }

    check = "recent";
    // A read with updateMru puts the Account on its Recent list.
    const read = await get(
      `/records/${account}?fields=Account.Name&updateMru=true`,
    );
    assert.equal(read.id, account);
    const recent = await get("/list-records/Account/__Recent");
    assert.ok(ids(recent).includes(account), "on the Recent list");

    check = "list-ui";
    const summaries = await get("/list-ui/Account");
    const lists: { apiName: string }[] = summaries.lists;
    assert.ok(Array.isArray(lists), "list view summaries");
    assert.ok(
      lists.some((l) => l.apiName === "__Recent"),
      "Recent list",
    );

    check = "related-info";
    const related = await get("/related-list-info/Account");
    const relatedLists: { relatedListId: string }[] = related.relatedLists;
    assert.ok(Array.isArray(relatedLists), "related lists");
    assert.ok(
      relatedLists.some((l) => l.relatedListId === "Contacts"),
      "Contacts related list",
    );

    check = "related-records";
    const path = `/related-list-records/${account}/Contacts`;
    const first = await get(`${path}?pageSize=1`);
    assert.equal(ids(first).length, 1, "one record a page");
    const token: unknown = first.nextPageToken;
    assert.ok(typeof token === "string", "next page token");
    const page = `pageToken=${encodeURIComponent(token)}&pageSize=1`;
    const second = await get(`${path}?${page}`);
    assert.equal(ids(second).length, 1, "one record a page");
    assert.equal(second.nextPageToken, null);
    const both = [...ids(first), ...ids(second)];
    assert.deepEqual(both.sort(), [...contacts].sort());

    check = "lookups";
    const q = encodeURIComponent(name);
    const lookup = `/lookups/Contact/AccountId?searchType=TypeAhead&q=${q}`;
    // The body names no source record (D100-42).
    const found = await post(lookup, lookupBody);
    assert.ok(
      ids(found.lookupResults?.Account).includes(account),
      "lookup finds the account",
    );
    // A prefix no Account name starts with finds none, so a candidate that
    // ignores q (and answers the Recent list) fails here.
    const none = await post(
      `${lookup}${encodeURIComponent(" none")}`,
      lookupBody,
    );
    const empty = none.lookupResults?.Account;
    assert.ok(Array.isArray(empty?.records), "an empty account collection");
    assert.deepEqual(ids(empty), [], "a lookup that matches nothing");
  } catch (error) {
    process.stderr.write(`UI API list check ${check}: failed\n`);
    throw error;
  } finally {
    // Delete what is left, the Contacts first, then empty the bin, as the
    // Plan 99 step does, so none of the step's records outlives it (the
    // recent-view rows of the run's user stay, and so does the use of the
    // list views it read, D100-10).
    const left = contacts.map((id) => ({ object: "Contact", id }));
    if (account) left.push({ object: "Account", id: account });
    for (const { object, id } of left) {
      await conn
        .sobject(object)
        .destroy(id)
        .catch(() => undefined);
    }
    const bin = left.map((e) => e.id);
    if (bin.length) {
      await conn.soap.emptyRecycleBin(bin).catch(() => undefined);
    }
  }
  o.passed("lists", "ui-api");
}
