import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer, type IncomingMessage } from "node:http";
import {
  client,
  lookupChecks,
  relatedRecordChecks,
} from "../src/candidate-ui-api-lists-http.ts";
import { setCandidateOrigin } from "../src/candidate-oauth-worker-runtime.ts";
import { lookupBody } from "../src/candidate-ui-api-list-steps.ts";

const base = "/services/data/v65.0/ui-api";
const account = "001000000000002AAA";
const unknownAccount = "001000000000001AAA";
const contacts = ["003000000000002AAA", "003000000000003AAA"];
const prefix = "p100-0a1b2c3d4e5f0a1b2c3d4e5f";
/** The run's Account name, as uiApiListTrafficFlows makes it. */
const accountName = `${prefix}-traffic`;
/** A page token that must be encoded to survive a query string. */
const token = "a+b/c=d&e";

interface Seen {
  method: string;
  url: URL;
  body: unknown;
}
type Answer = [number, unknown?];
type Route = (s: Seen) => Answer;

// serve runs checks against a local server that answers each request with
// route. Every GET answered 200 carries an ETag, and a GET with If-None-Match
// answers 304. It returns what the server saw.
async function serve(
  route: Route,
  checks: (h: ReturnType<typeof client>) => Promise<void>,
) {
  const seen: Seen[] = [];
  const server = createServer((req: IncomingMessage, res) => {
    let raw = "";
    req.on("data", (chunk) => (raw += chunk));
    req.on("end", () => {
      const s: Seen = {
        method: req.method ?? "",
        url: new URL(req.url ?? "/", "http://candidate"),
        body: raw ? JSON.parse(raw) : undefined,
      };
      seen.push(s);
      if (s.method === "GET" && req.headers["if-none-match"]) {
        res.statusCode = 304;
        res.end();
        return;
      }
      const [status, body] = route(s);
      res.statusCode = status;
      res.setHeader("Content-Type", "application/json");
      if (s.method === "GET" && status === 200) res.setHeader("ETag", '"t1"');
      res.end(JSON.stringify(body ?? []));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  try {
    const url = `http://127.0.0.1:${(server.address() as { port: number }).port}`;
    setCandidateOrigin(url);
    await checks(client(url, "token"));
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((e) => (e ? reject(e) : resolve())),
    );
  }
  return seen;
}

const rows = (...ids: string[]) => ids.map((id) => ({ id }));

// related answers related-list-records of the Account's Contacts as the
// candidate should; labels is the POST form's columnLabels.
const related =
  (labels: unknown = { Name: "Name" }): Route =>
  ({ method, url }) => {
    const path = url.pathname.slice(base.length);
    const one = `/related-list-records/${account}/Contacts`;
    const batch = `/related-list-records/batch/${account}`;
    const q = url.searchParams;
    if (path === `/related-list-records/${unknownAccount}/Contacts`)
      return [404];
    if (path === one && method === "GET") {
      if (q.get("pageSize") === "2000") return [400];
      if (q.get("pageToken") === null)
        return [
          200,
          {
            count: 1,
            listReference: { inContextOfRecordId: account },
            nextPageToken: token,
            records: rows(contacts[0]),
          },
        ];
      // The token must arrive as it was given.
      if (q.get("pageToken") !== token) return [400];
      return [
        200,
        { count: 1, nextPageToken: null, records: rows(contacts[1]) },
      ];
    }
    if (path === one && method === "POST")
      return [
        200,
        { count: 2, columnLabels: labels, records: rows(...contacts) },
      ];
    const both = { statusCode: 200 };
    const missing = { statusCode: 404 };
    if (path === `${batch}/Contacts,NoSuchList`)
      return [200, { results: [{ ...both, result: { count: 2 } }, missing] }];
    if (path === batch && method === "POST")
      return [200, { results: [{ ...both, result: { count: 1 } }, missing] }];
    return [500];
  };

test("ui-api list checks: related records pass and send the page token encoded", async () => {
  const seen = await serve(related(), (h) =>
    relatedRecordChecks(h, account, contacts),
  );
  const tokens = seen.map((s) => s.url.searchParams.get("pageToken"));
  assert.deepEqual(
    tokens.filter((t) => t !== null),
    [token],
  );
});

test("ui-api list checks: related records need column labels keyed by field", async () => {
  for (const labels of [{}, "Name", ["Name"], null]) {
    await assert.rejects(
      serve(related(labels), (h) => relatedRecordChecks(h, account, contacts)),
      assert.AssertionError,
    );
  }
});

// lookups answers lookups on Contact.AccountId; honourQ says whether
// TypeAhead filters the Account by its name prefix or always offers it.
const lookups =
  (honourQ: boolean): Route =>
  ({ method, url }) => {
    const path = url.pathname.slice(base.length);
    if (method !== "POST") return [500];
    if (path === "/lookups/Contact/NoSuchField__c") return [404];
    if (path !== "/lookups/Contact/AccountId") return [500];
    const q = url.searchParams.get("q");
    if (url.searchParams.get("searchType") === "TypeAhead") {
      if (q === null || q.length < 3) return [400];
      const offered = !honourQ || accountName.startsWith(q);
      const records = offered ? rows(account) : [];
      return [
        200,
        { count: records.length, lookupResults: { Account: { records } } },
      ];
    }
    return [
      200,
      { count: 1, lookupResults: { Account: { records: rows(account) } } },
    ];
  };

test("ui-api list checks: lookups pass and send the documented body", async () => {
  const seen = await serve(lookups(true), (h) =>
    lookupChecks(h, account, prefix),
  );
  assert.equal(seen.length, 5);
  for (const s of seen) assert.deepEqual(s.body, lookupBody);
});

test("ui-api list checks: lookups fail when the candidate ignores q", async () => {
  await assert.rejects(
    serve(lookups(false), (h) => lookupChecks(h, account, prefix)),
    assert.AssertionError,
  );
});
