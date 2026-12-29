// Plan 100 acceptance: every User Interface API list, related-list and lookup
// operation over raw HTTP, so that each real answer, its 304 and its error
// answers go through the OpenAPI traffic validator (request() of
// candidate-oauth-worker-runtime.ts). Decisions:
// docs/compat/plan-100-ui-api-lists.md. A failure note holds the check, never
// a name or an id.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import type { FixtureEvent } from "./candidate-acceptance-fixtures.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { operationIds, request } from "./candidate-oauth-worker-runtime.ts";
import { uiApiListOperations } from "./candidate-openapi-ui-api-lists.ts";
import { lookupBody } from "./candidate-ui-api-list-steps.ts";

export const uiApiListTrafficSteps = ["ui-api/lists-traffic"];
const base = "/services/data/v65.0/ui-api";
/** A well-formed Account id that no tenant holds. */
const unknownAccount = "001000000000001AAA";

export interface UiApiListTrafficOptions {
  passed: Passed;
  admin: Connection;
}

/** The UI API list operations that no validated exchange has matched yet. */
export function unseenUiApiListOperations(seen: ReadonlySet<string>) {
  return uiApiListOperations
    .map(([, , operation]) => operation as string)
    .filter((operation) => !seen.has(operation));
}

type Answer = Awaited<ReturnType<typeof request>>;

/** The record ids of a collection, in order. */
const ids = (collection: Record<string, any> | undefined): string[] =>
  (collection?.records ?? []).map((r: { id: string }) => r.id);

/** The status of each entry of a batch answer, in order. */
const statuses = (r: Answer): number[] =>
  r.json?.results?.map((e: { statusCode: number }) => e.statusCode);

/** Requests to the UI API as the bearer of token, each checked for status. */
export function client(url: string, token: string) {
  const auth = { Authorization: `Bearer ${token}` };
  const send = (
    method: string,
    path: string,
    body?: Record<string, unknown>,
    headers: Record<string, string> = {},
  ) => request(url + base + path, method, body, { ...auth, ...headers });
  const get = async (expected: number, path: string) => {
    const r = await send("GET", path);
    assert.equal(r.status, expected);
    return r;
  };
  const post = async (
    expected: number,
    path: string,
    body: Record<string, unknown> = {},
  ) => {
    const r = await send("POST", path, body);
    assert.equal(r.status, expected);
    return r;
  };
  // A tagged GET answers 200 with an ETag, then 304 to that tag.
  const tagged = async (path: string) => {
    const r = await get(200, path);
    const tag = r.headers.get("ETag");
    assert.ok(tag);
    const again = await send("GET", path, undefined, { "If-None-Match": tag });
    assert.equal(again.status, 304);
    assert.equal(again.text, "");
    return r;
  };
  return { send, get, post, tagged };
}

export type Client = ReturnType<typeof client>;

export async function uiApiListTrafficFlows(
  c: GateContext,
  o: UiApiListTrafficOptions,
) {
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const h = client(c.url, token);
  // Each record is created through the UI API and journaled on its own.
  const make = async (
    operationId: string,
    object: string,
    label: string,
    fields: Record<string, unknown>,
  ) => {
    const event: FixtureEvent = {
      schemaVersion: 1,
      runId: c.runId,
      operationId,
      principal: "admin",
      object,
      names: [label],
      kind: "intent",
    };
    return trackFixtureAttempt(c.fixtureJournal, event, async () => {
      const r = await h.send("POST", "/records", { apiName: object, fields });
      const id = r.json?.id;
      return { id: typeof id === "string" ? id : undefined, r };
    });
  };
  const name = `p100-${c.runId}-traffic`;
  let check = "create";
  let account: string | undefined;
  const contacts: string[] = [];
  try {
    const made = await make("p100-traffic", "Account", name, { Name: name });
    account = made.id;
    assert.equal(made.r.status, 201);
    assert.ok(account);

    check = "contacts";
    for (const n of [1, 2]) {
      const op = `p100-traffic-contact-${n}`;
      const last = `${name}-contact-${n}`;
      const fields = { LastName: last, AccountId: account };
      const one = await make(op, "Contact", last, fields);
      if (one.id) contacts.push(one.id);
      assert.equal(one.r.status, 201);
      assert.ok(one.id);
    }

    check = "recent";
    // A read with updateMru makes the Account the newest of its Recent list.
    const read = `/records/${account}?fields=Account.Name&updateMru=true`;
    await h.get(200, read);

    check = "list-records";
    const view = await listRecordChecks(h, account);
    check = "list-ui";
    await listUiChecks(h, account, view);
    check = "mru";
    await mruChecks(h, account);
    check = "related-info";
    await relatedInfoChecks(h);
    check = "related-records";
    await relatedRecordChecks(h, account, contacts);
    check = "lookups";
    await lookupChecks(h, account, `p100-${c.runId}`);

    check = "coverage";
    assert.deepEqual(unseenUiApiListOperations(operationIds()), []);
  } catch (error) {
    process.stderr.write(`UI API list traffic check ${check}: failed\n`);
    throw error;
  } finally {
    // Delete what is left, the Contacts first, then empty the bin, so none of
    // the step's records outlives it (the list view use and recent-view rows
    // of the run's user stay).
    const left = contacts.map((id) => ({ object: "Contact", id }));
    if (account) left.push({ object: "Account", id: account });
    for (const { object, id } of left) {
      await o.admin
        .sobject(object)
        .destroy(id)
        .catch(() => undefined);
    }
    const bin = left.map((e) => e.id);
    if (bin.length) {
      await o.admin.soap.emptyRecycleBin(bin).catch(() => undefined);
    }
  }
  o.passed("lists-traffic", "ui-api");
}

// list-records by name and by id, GET and POST, on the Recent list, which
// holds the Account read with updateMru. Answers the Recent list's view id.
async function listRecordChecks(h: Client, account: string) {
  const recent = await h.tagged("/list-records/Account/__Recent");
  const ref = recent.json?.listReference;
  assert.equal(ref?.type, "mru");
  assert.ok(ids(recent.json).includes(account));
  const view: unknown = ref?.id;
  assert.ok(typeof view === "string" && view.startsWith("00B"));
  const byId = await h.tagged(`/list-records/${view}`);
  assert.equal(byId.json?.listReference?.id, view);
  assert.ok(ids(byId.json).includes(account));
  // A POST answer carries no ETag (D100-45).
  const posted = await h.post(200, `/list-records/${view}`);
  assert.equal(posted.headers.get("ETag"), null);
  assert.ok(ids(posted.json).includes(account));
  const body = { fields: ["Name"] };
  const named = await h.post(200, "/list-records/Account/__Recent", body);
  assert.deepEqual(named.json?.fields, ["Account.Name"]);
  await h.get(404, "/list-records/Account/NoSuchView");
  // The Recent list is always in recency order (D100-19).
  await h.get(400, "/list-records/Account/__Recent?sortBy=Name");
  return view;
}

// list-ui: the object's list view summaries, then the Recent list by id and
// by name, as its List Info and records.
async function listUiChecks(h: Client, account: string, view: string) {
  const summaries = await h.tagged("/list-ui/Account");
  assert.equal(summaries.json?.objectApiName, "Account");
  const lists: { id: string }[] = summaries.json?.lists ?? [];
  assert.ok(lists.some((l) => l.id === view));
  const byId = await h.tagged(`/list-ui/${view}`);
  assert.equal(byId.json?.info?.listViewApiName, "__Recent");
  assert.ok(ids(byId.json?.records).includes(account));
  const byName = await h.tagged("/list-ui/Account/__Recent");
  assert.ok(ids(byName.json?.records).includes(account));
  await h.get(404, "/list-ui/NoSuchObject__c");
  // A segment with the list view prefix is a list view id (D100-07).
  await h.get(400, "/list-ui/00Bbad");
}

// The mru-list resources: the Recent list's info, its records and both.
async function mruChecks(h: Client, account: string) {
  const info = await h.tagged("/mru-list-info/Account");
  assert.equal(info.json?.listViewApiName, "__Recent");
  const records = await h.tagged("/mru-list-records/Account");
  assert.ok(ids(records.json).includes(account));
  const ui = await h.tagged("/mru-list-ui/Account");
  assert.ok(ids(ui.json?.records).includes(account));
  await h.get(404, "/mru-list-info/NoSuchObject__c");
  await h.get(400, "/mru-list-records/Account?sortBy=Name");
}

// related-list-info of Account: the layout's lists, the Contacts list alone
// and in a batch beside an unknown one.
async function relatedInfoChecks(h: Client) {
  const summary = await h.tagged("/related-list-info/Account");
  const lists: { relatedListId: string }[] = summary.json?.relatedLists ?? [];
  assert.ok(lists.some((l) => l.relatedListId === "Contacts"));
  const info = await h.tagged("/related-list-info/Account/Contacts");
  assert.deepEqual(info.json?.objectApiNames, ["Contact"]);
  const batch = "/related-list-info/batch/Account/Contacts,NoSuchList";
  assert.deepEqual(statuses(await h.tagged(batch)), [200, 404]);
  await h.get(404, "/related-list-info/Account/NoSuchList");
  // Columns are always the layout's (D100-30).
  const unrestricted = "?restrictColumnsToLayout=false";
  await h.get(400, `/related-list-info/Account/Contacts${unrestricted}`);
}

// related-list-records of the Account's Contacts: one row a page, following
// the next page token once, the POST form and both batch forms.
export async function relatedRecordChecks(
  h: Client,
  account: string,
  contacts: string[],
) {
  const path = `/related-list-records/${account}/Contacts`;
  const first = await h.tagged(`${path}?pageSize=1`);
  assert.equal(first.json?.count, 1);
  assert.equal(first.json?.listReference?.inContextOfRecordId, account);
  const token: unknown = first.json?.nextPageToken;
  assert.ok(typeof token === "string");
  const next = `pageSize=1&pageToken=${encodeURIComponent(token)}`;
  const second = await h.get(200, `${path}?${next}`);
  assert.equal(second.json?.nextPageToken, null);
  const both = [...ids(first.json), ...ids(second.json)];
  assert.deepEqual(both.sort(), [...contacts].sort());
  const body = { pageSize: 2, includeColumnLabels: true };
  const posted = await h.post(200, path, body);
  assert.equal(posted.json?.count, 2);
  // At least one label, in an object keyed by field (not a string or list).
  const labels: unknown = posted.json?.columnLabels;
  assert.ok(labels && typeof labels === "object" && !Array.isArray(labels));
  assert.ok(Object.keys(labels).length > 0);
  const batchPath = `/related-list-records/batch/${account}`;
  const batch = await h.tagged(`${batchPath}/Contacts,NoSuchList`);
  assert.deepEqual(statuses(batch), [200, 404]);
  assert.equal(batch.json?.results?.[0]?.result?.count, 2);
  const entries = [
    { relatedListId: "Contacts", pageSize: 1 },
    { relatedListId: "NoSuchList" },
  ];
  const many = { relatedListParameters: entries };
  const posts = await h.post(200, batchPath, many);
  assert.deepEqual(statuses(posts), [200, 404]);
  assert.equal(posts.json?.results?.[0]?.result?.count, 1);
  await h.get(404, `/related-list-records/${unknownAccount}/Contacts`);
  // A related list takes at most 1,999 rows a page (D100-17).
  await h.get(400, `${path}?pageSize=2000`);
}

// lookups on Contact.AccountId: TypeAhead on the name prefix and Recent both
// offer the Account. Each body names no source record (D100-42).
export async function lookupChecks(h: Client, account: string, prefix: string) {
  const lookup = "/lookups/Contact/AccountId";
  const typeAhead = `${lookup}?searchType=TypeAhead&q=`;
  const q = encodeURIComponent(prefix);
  const found = await h.post(200, typeAhead + q, lookupBody);
  assert.ok(ids(found.json?.lookupResults?.Account).includes(account));
  // A prefix no Account name starts with finds none, so a candidate that
  // ignores q (and answers the Recent list) fails here.
  const none = await h.post(200, `${typeAhead}${q}-none`, lookupBody);
  const empty = none.json?.lookupResults?.Account;
  assert.ok(Array.isArray(empty?.records));
  assert.deepEqual(ids(empty), []);
  const recent = await h.post(200, lookup, lookupBody);
  assert.ok(ids(recent.json?.lookupResults?.Account).includes(account));
  await h.post(404, "/lookups/Contact/NoSuchField__c", lookupBody);
  // TypeAhead needs a q of at least 3 characters (D100-40).
  await h.post(400, typeAhead + "ab", lookupBody);
}
