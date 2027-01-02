// The parts of Plan 98's acceptance that need no candidate and no fake of one:
// the names, the file, the wait, the compared retrieve and the listener. The
// other checks are in candidate-outbound-message-steps.test.ts.
import assert from "node:assert/strict";
import test from "node:test";
import { parseXml } from "../src/candidate-metadata-support.ts";
import {
  FIELDS,
  WORKFLOW_PATH,
  ackReply,
  checkRetrieved,
  messageFile,
  messageRun,
  startListener,
  waitFor,
} from "../src/candidate-outbound-message-support.ts";
import { storedZip } from "../src/metadata-zip.ts";

const RUN = messageRun("abc123");
const USER = "p98-unit@example.invalid";
const ENDPOINT = "http://127.0.0.1:40198" + RUN.path;
const FILE = messageFile(RUN, ENDPOINT, USER);

test("a run's names follow the developer name rule and differ by run", () => {
  const rule = /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/;
  const web = messageRun("0f1e2d3c4b5a", "WebenUS");
  assert.match(web.rule, rule);
  assert.match(web.message, rule);
  assert.match(web.path, /^\/p98\/[A-Za-z0-9]+$/);
  const { prefix } = messageRun("0f1e2d3c4b5a");
  assert.equal(web.prefix.startsWith(prefix), false);
});

test("the file has one rule that sends the one message", () => {
  const file = parseXml(FILE);
  const child = (name: string) => {
    const found = file.children.filter((n) => n.name === name);
    assert.equal(found.length, 1, name);
    const text = (key: string) =>
      found[0]!.children.filter((n) => n.name === key).map((n) => n.text);
    return { node: found[0]!, text };
  };
  const message = child("outboundMessages");
  assert.deepEqual(message.text("fullName"), [RUN.message]);
  assert.deepEqual(message.text("endpointUrl"), [ENDPOINT]);
  assert.deepEqual(message.text("integrationUser"), [USER]);
  assert.deepEqual(message.text("includeSessionId"), ["false"]);
  assert.deepEqual(message.text("fields"), FIELDS);
  const rule = child("rules");
  assert.deepEqual(rule.text("fullName"), [RUN.rule]);
  assert.deepEqual(rule.text("active"), ["true"]);
  assert.deepEqual(rule.text("triggerType"), ["onCreateOnly"]);
  const action = rule.node.children.find((n) => n.name === "actions")!;
  const sends = action.children.map((n) => n.text);
  assert.deepEqual(sends, [RUN.message, "OutboundMessage"]);
  const off = messageFile(RUN, ENDPOINT, USER, false);
  assert.equal(off.includes("<active>true</active>"), false);
  assert.equal(off.includes("<active>false</active>"), true);
  const escaped = messageFile(RUN, ENDPOINT + "?a=1&b=2", USER);
  assert.equal(escaped.includes("?a=1&amp;b=2<"), true);
});

test("waitFor counts its reads and names what never came", async () => {
  let reads = 0;
  const third = () => (++reads === 3 ? "here" : undefined);
  assert.equal(await waitFor("it", third, async () => {}), "here");
  let waited = 0;
  const pause = async (ms: number) => {
    waited += ms;
  };
  const never = waitFor("the thing", () => undefined, pause);
  await assert.rejects(never, /never seen: the thing/);
  assert.ok(waited >= 180_000, "only a hang reaches the end");
});

test("the retrieved message is compared element by element", () => {
  const zip = (file: string) => storedZip({ [WORKFLOW_PATH]: file });
  checkRetrieved(zip(FILE), FILE);
  const compact = FILE.replace(/>\s+</g, "><");
  const folder = "unpackaged/" + WORKFLOW_PATH;
  checkRetrieved(storedZip({ [folder]: compact }), FILE);
  const first = "<fields>Id</fields>";
  const name = "<fields>Name</fields>";
  assert.ok(compact.includes(first + name), "the test swaps two fields");
  for (const file of [
    compact.replace(first + name, name + first),
    compact.replace(name, ""),
    compact.replace("<protected>false", "<protected>true"),
    compact.replace(ENDPOINT, "https://x.example.com"),
  ])
    assert.throws(() => checkRetrieved(zip(file), FILE), /as deployed/);
  const empty = storedZip({ "package.xml": "<Package/>" });
  assert.throws(() => checkRetrieved(empty, FILE), /retrieved:/);
});

test("the listener keeps a request waiting for its answer", async () => {
  const listener = await startListener("127.0.0.1");
  try {
    assert.match(listener.url, /^http:\/\/127\.0\.0\.1:\d+$/);
    assert.throws(() => listener.release(ackReply(true)), /waits/);
    const sent = fetch(listener.url + "/p98/x", {
      method: "POST",
      headers: { "Content-Type": "text/xml; charset=utf-8", SOAPAction: '""' },
      body: "<a>\u00e9</a>",
    });
    let answered = false;
    const mark = () => {
      answered = true;
    };
    void sent.then(mark, mark);
    const request = await waitFor("the request", () => listener.seen()[0]);
    assert.deepEqual(request, {
      method: "POST",
      path: "/p98/x",
      contentType: "text/xml; charset=utf-8",
      action: '""',
      body: "<a>\u00e9</a>",
    });
    assert.equal(answered, false, "no answer before release");
    listener.release({ status: 500, body: "no" });
    const response = await sent;
    assert.equal(response.status, 500);
    assert.equal(await response.text(), "no");
  } finally {
    await listener.close();
  }
});

test("closing the listener ends a request that still waits", async () => {
  const listener = await startListener("127.0.0.1");
  const options = { method: "POST", body: "<a/>" };
  const cut = assert.rejects(fetch(listener.url, options));
  try {
    await waitFor("the request", () => listener.seen()[0]);
  } finally {
    await listener.close();
  }
  await cut;
});
