import assert from "node:assert/strict";
import test from "node:test";
import { candidateRequest } from "../src/candidate-acceptance-fixtures.ts";
import {
  connect,
  context,
  count,
  journal,
} from "../src/candidate-composite-acceptance-support.ts";

// Plan 51 acceptance: Composite Graph over raw HTTPS and an unmodified
// JSforce Connection.request. Every possible create is journaled as an
// intent before dispatch; returned IDs are recorded before any assertion;
// failed creates are proven absent before they are marked rejected.

const opts = { skip: process.env.RUN_CANDIDATE !== "1" };
const base = "/services/data/v65.0";
const path = base + "/composite/graph";

const node = (object: string, referenceId: string, body: unknown) => ({
  method: "POST",
  url: base + "/sobjects/" + object,
  referenceId,
  body,
});

test("candidate/composite/graph", opts, async () => {
  const c = context();
  const j = journal(c, "graph");

  // Two graphs: the first succeeds, the second fails on its Contact.
  const okAcct = await j.intent("Account", "okacct");
  const okCon = await j.intent("Contact", "okcon");
  const badAcct = await j.intent("Account", "badacct");
  const badCon = await j.intent("Contact", "badcon");
  let r: Awaited<ReturnType<typeof candidateRequest>> | undefined;
  const graphs: any[] = [];
  const items = (g: number) =>
    (graphs[g]?.graphResponse?.compositeResponse ?? []) as any[];
  const created = (g: number, i: number) =>
    items(g)[i]?.httpStatusCode === 201 ? items(g)[i].body.id : undefined;
  try {
    r = await candidateRequest(c, "admin", path, "POST", {
      graphs: [
        {
          graphId: "g1",
          compositeRequest: [
            node("Account", "acct", { Name: okAcct.names[0] }),
            node("Contact", "con", {
              LastName: okCon.names[0],
              AccountId: "@{acct.id}",
            }),
          ],
        },
        {
          graphId: "g2",
          compositeRequest: [
            node("Account", "acct2", { Name: badAcct.names[0] }),
            node("Contact", "con2", {
              LastName: badCon.names[0],
              AccountId: "@{acct2.id}",
              Bogus: 1,
            }),
          ],
        },
      ],
    });
    graphs.push(...((r.body?.graphs ?? []) as any[]));
  } finally {
    // Journal every committed create before asserting the rest.
    await j.settleAll([
      [okAcct, created(0, 0)],
      [okCon, created(0, 1)],
      [badAcct, created(1, 0)],
      [badCon, created(1, 1)],
    ]);
  }
  assert.equal(r!.status, 200);
  assert.deepEqual(
    graphs.map((g) => [g.graphId, g.isSuccessful]),
    [
      ["g1", true],
      ["g2", false],
    ],
  );
  assert.deepEqual(
    items(0).map((x) => x.httpStatusCode),
    [201, 201],
  );
  assert.equal(items(1)[0].body[0].errorCode, "PROCESSING_HALTED");
  assert.equal(items(1)[1].body[0].errorCode, "INVALID_FIELD");
  const contact = await candidateRequest(
    c,
    "admin",
    base + "/sobjects/Contact/" + created(0, 1),
  );
  assert.equal(contact.status, 200);
  assert.equal(contact.body!.AccountId, created(0, 0));
  assert.equal(await count(c, "Account", okAcct.names[0]), 1);
  assert.equal(await count(c, "Contact", okCon.names[0]), 1);
  assert.equal(await count(c, "Account", badAcct.names[0]), 0);

  // A reference into another graph fails the whole request.
  const xAcct = await j.intent("Account", "xacct");
  const xCon = await j.intent("Contact", "xcon");
  let cross: Awaited<ReturnType<typeof candidateRequest>>;
  try {
    cross = await candidateRequest(c, "admin", path, "POST", {
      graphs: [
        {
          graphId: "x1",
          compositeRequest: [
            node("Account", "xacct", { Name: xAcct.names[0] }),
          ],
        },
        {
          graphId: "x2",
          compositeRequest: [
            node("Contact", "xcon", {
              LastName: xCon.names[0],
              AccountId: "@{xacct.id}",
            }),
          ],
        },
      ],
    });
  } finally {
    await j.settleAll([
      [xAcct, undefined],
      [xCon, undefined],
    ]);
  }
  assert.equal(cross.status, 400);
  assert.equal(cross.body![0].errorCode, "INVALID_COMPOSITE_REQUEST");

  // The same successful graph through an unmodified JSforce client.
  const jAcct = await j.intent("Account", "jsfacct");
  const jCon = await j.intent("Contact", "jsfcon");
  const conn = connect(c, "admin");
  let res: any;
  try {
    res = await conn.request({
      method: "POST",
      url: path,
      body: JSON.stringify({
        graphs: [
          {
            graphId: "j1",
            compositeRequest: [
              node("Account", "acct", { Name: jAcct.names[0] }),
              node("Contact", "con", {
                LastName: jCon.names[0],
                AccountId: "@{acct.id}",
              }),
            ],
          },
        ],
      }),
      headers: { "Content-Type": "application/json" },
    });
  } finally {
    const jItems = (res?.graphs?.[0]?.graphResponse?.compositeResponse ??
      []) as any[];
    const id = (i: number) =>
      jItems[i]?.httpStatusCode === 201 ? jItems[i].body.id : undefined;
    await j.settleAll([
      [jAcct, id(0)],
      [jCon, id(1)],
    ]);
  }
  assert.equal(res.graphs.length, 1);
  assert.equal(res.graphs[0].graphId, "j1");
  assert.equal(res.graphs[0].isSuccessful, true);
  const jItems = res.graphs[0].graphResponse.compositeResponse as any[];
  assert.deepEqual(
    jItems.map((x) => x.httpStatusCode),
    [201, 201],
  );
  const jContact = await candidateRequest(
    c,
    "admin",
    base + "/sobjects/Contact/" + jItems[1].body.id,
  );
  assert.equal(jContact.body!.AccountId, jItems[0].body.id);
  assert.equal(await count(c, "Account", jAcct.names[0]), 1);
  assert.equal(await count(c, "Contact", jCon.names[0]), 1);
});
