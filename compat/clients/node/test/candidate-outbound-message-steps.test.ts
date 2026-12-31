import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import type { Row } from "../src/candidate-bulk-support.ts";
import {
  DELIVERIES,
  MESSAGES,
  messageJourney,
  outboundMessageSteps,
} from "../src/candidate-outbound-message-steps.ts";
import {
  FIELDS,
  ackReply,
  checkDeployed,
  checkDetail,
  checkEnvelope,
  checkIdle,
  checkListed,
  checkRetried,
  checkWaiting,
  checkWsdl,
  messageRun,
  readWsdl,
  type Answer,
  type Received,
} from "../src/candidate-outbound-message-support.ts";
import { ROOT } from "../src/versions.ts";
import {
  RUN,
  USER,
  ENDPOINT,
  id,
  MESSAGE,
  DELIVERY,
  RECORD,
  NAME,
  WANT,
  TOP,
  wsdlText,
  SHAPE,
  BODY,
  REQUEST,
  answer,
  wsdlAnswer,
  WARNING,
  deployed,
  LISTED,
  DETAIL,
  AT,
  WAITING,
  fakeCandidate,
} from "./helpers/outbound-message-fake.ts";

async function runJourney(fake: ReturnType<typeof fakeCandidate>) {
  const steps: string[] = [];
  const done = messageJourney(fake.client, {
    run: RUN,
    endpoint: ENDPOINT,
    user: USER,
    calls: fake.calls,
    passed: (step) => steps.push(step),
    pause: async () => {},
  });
  const error = await done.then(
    () => undefined,
    (e: unknown) => e as Error,
  );
  return { steps, error };
}

const DESTROY = 'destroy {"Workflow":["Opportunity"]}';
const CLEANUP = ["remove " + RUN.prefix, "deploy inactive", DESTROY];

test("the step names are the contract's, after the external services", () => {
  const names = ["deploy", "wsdl", "delivered", "retry", "retrieve", "delete"];
  const steps = names.map((name) => "outbound-messages/" + name);
  assert.deepEqual(outboundMessageSteps, steps);
  const oauth = requiredCoverage.oauth;
  const at = oauth.indexOf(steps[0]!);
  assert.equal(oauth[at - 1], "external-services/dry-run");
  assert.deepEqual(oauth.slice(at, at + steps.length), steps);
  assert.equal(requiredCoverage.data.includes(steps[0]!), false);
});

test("the deploy has the one Warning about plain http", () => {
  checkDeployed(deployed(WARNING), RUN);
  const refused = { problemType: "Error", problem: `No ${USER} (some-code)` };
  const failed = {
    success: false,
    details: { componentFailures: refused },
  };
  assert.throws(() => checkDeployed(failed, RUN), /succeeds: some-code$/m);
  assert.throws(() => checkDeployed(deployed(), RUN), /one problem/);
  const twice = deployed(WARNING, WARNING);
  assert.throws(() => checkDeployed(twice, RUN), /one problem/);
  const held = WARNING.problem.replace("plain-http", "held");
  const other = deployed({ ...WARNING, problem: held });
  assert.throws(() => checkDeployed(other, RUN), /outbound-held/);
  const info = deployed({ ...WARNING, problemType: "Info" });
  assert.throws(() => checkDeployed(info, RUN));
  const good = deployed(WARNING);
  const run = messageRun("zzz999");
  assert.throws(() => checkDeployed(good, run), /names the message/);
});

test("the list has the message on, able to run and idle", () => {
  const check = (change: Row) =>
    checkListed([{ ...LISTED, ...change }], RUN, ENDPOINT, USER);
  assert.equal(check({}), MESSAGE);
  const cases: [Row, RegExp][] = [
    [{ name: "Other" }, /one message with the run's name/],
    [{ object: "Account" }, /'Account'/],
    [{ endpoint: ENDPOINT + "/x" }, /^the endpoint/],
    [{ user: "other@example.invalid" }, /^the user to send as/],
    [{ sending: false }, /^on, because/],
    [{ runs: false }, /can be sent/],
    [{ waiting: 1 }, /nothing waits/],
    [{ failed: 1 }, /nothing has failed/],
    [{ id: DELIVERY }, /a message ID/],
  ];
  for (const [change, message] of cases)
    assert.throws(() => check(change), { name: "AssertionError", message });
  const twice = [LISTED, LISTED];
  assert.throws(() => checkListed(twice, RUN, ENDPOINT, USER), /one message/);
});

test("the detail names the rule and the fields and has no problem", () => {
  checkDetail(DETAIL, RUN);
  const inactive = [{ name: RUN.rule, active: false }];
  for (const change of [
    { problems: [{ code: "outbound-incomplete", message: "x" }] },
    { rules: [] },
    { rules: inactive },
    { fields: ["Id", "Name"] },
  ])
    assert.throws(() => checkDetail({ ...DETAIL, ...change }, RUN));
  assert.throws(() => checkIdle({ waiting: 0, failed: 1 }), /failed/);
  assert.throws(() => checkIdle({ waiting: 1, failed: 0 }), /waits/);
});

test("the WSDL is read: the address, the envelope and the fields", () => {
  const shape = checkWsdl(wsdlAnswer(), RUN, ENDPOINT);
  assert.deepEqual(shape.notifications, TOP);
  assert.deepEqual(shape.notification, ["Id", "sObject"]);
  assert.deepEqual(shape.object, FIELDS);
  const query = readWsdl(wsdlText("https://x.example.com/?a=1&amp;b=&#34;"));
  assert.equal(query.endpoint, 'https://x.example.com/?a=1&b="');
});

test("another status, type, name, address or field fails the WSDL", () => {
  const check = (a: Answer) => () => checkWsdl(a, RUN, ENDPOINT);
  const good = wsdlAnswer();
  assert.throws(check({ ...good, status: 409 }), /the WSDL is there/);
  const headers = (type: string, name: string) =>
    new Headers({
      "Content-Type": type,
      "Content-Disposition": `attachment; filename="${name}"`,
    });
  const html = headers("text/html", RUN.message + ".wsdl");
  assert.throws(check({ ...good, headers: html }), /content type/);
  const named = headers("text/xml", "other.wsdl");
  assert.throws(check({ ...good, headers: named }));
  const elsewhere = wsdlText("https://x.example.com");
  assert.throws(check(wsdlAnswer(elsewhere)), /address/);
  const fewer = wsdlText(ENDPOINT, ["Name", "CloseDate"]);
  assert.throws(check(wsdlAnswer(fewer)), /fields of the sObject/);
  const swapped = wsdlText(ENDPOINT, ["CloseDate", "Name"]);
  assert.throws(check(wsdlAnswer(swapped)), /fields of the sObject/);
  const bare = wsdlText().replace('name="notifications"', 'name="n"');
  assert.throws(check(wsdlAnswer(bare)), /one element notifications/);
});

test("an envelope with the WSDL's elements and the values passes", () => {
  assert.equal(checkEnvelope(REQUEST, SHAPE, WANT), DELIVERY);
});

test("every difference in a request fails and prints no value", () => {
  const change = (from: string, to: string) => {
    assert.ok(BODY.includes(from), "the test changes something");
    return { ...REQUEST, body: BODY.replace(from, to) };
  };
  const date = "<sf:CloseDate>2030-01-01</sf:CloseDate>";
  const amount = "<sf:Amount>1250.5</sf:Amount>";
  const cases: Record<string, Received> = {
    method: { ...REQUEST, method: "GET" },
    path: { ...REQUEST, path: "/other" },
    type: { ...REQUEST, contentType: "application/soap+xml" },
    action: { ...REQUEST, action: "" },
    root: change("<soapenv:Envelope", "<soapenv:Other"),
    organization: change(id("00D"), "00D1"),
    message: change(MESSAGE, id("04x")),
    session: change('<SessionId xsi:nil="true"/>', "<SessionId>x</SessionId>"),
    nil: change('<SessionId xsi:nil="true"/>', "<SessionId/>"),
    missing: change('<SessionId xsi:nil="true"/>', ""),
    url: change("https://crm.example.com/u", ""),
    object: change("sf:Opportunity", "sf:Account"),
    record: change(RECORD, id("001")),
    name: change("paper &amp; ink", "paper"),
    order: change(date + amount, amount + date),
    absent: change(amount, ""),
    empty: change(amount, amount + "<sf:NextStep></sf:NextStep>"),
    amount: change("1250.5", "1250.50"),
    second: change("</Notification>", "</Notification><Notification/>"),
  };
  for (const [name, request] of Object.entries(cases))
    assert.throws(
      () => checkEnvelope(request, SHAPE, WANT),
      (e: Error) => {
        const hidden = [RECORD, MESSAGE, "crm.example.com", RUN.path, "paper"];
        for (const value of hidden)
          assert.equal(e.message.includes(value), false, name);
        return e instanceof assert.AssertionError;
      },
      name,
    );
});

test("a waiting delivery after an answer without acknowledgment", () => {
  assert.equal(checkWaiting([WAITING], MESSAGE, RECORD), DELIVERY);
  for (const change of [
    { messageId: id("04x") },
    { recordId: id("001") },
    { state: "failed" },
    { attempts: 2 },
    { lastError: "status" },
    { lastStatus: 500 },
    { dueAt: AT },
  ]) {
    const item = { ...WAITING, ...change };
    assert.throws(() => checkWaiting([item], MESSAGE, RECORD));
  }
  assert.throws(() => checkWaiting([], MESSAGE, RECORD), /one waiting/);
});

test("Retry makes the same delivery due at once and nothing else", () => {
  const due = { ...WAITING, dueAt: AT };
  checkRetried(answer(200, due), DELIVERY);
  assert.throws(() => checkRetried(answer(409, due), DELIVERY), /accepted/);
  for (const change of [
    { id: id("04x") },
    { state: "sending" },
    { attempts: 2 },
    { lastError: "" },
    { dueAt: WAITING.dueAt },
  ]) {
    const retried = answer(200, { ...due, ...change });
    assert.throws(() => checkRetried(retried, DELIVERY));
  }
});

test("the journey passes its steps in order and cleans up once", async () => {
  const fake = fakeCandidate();
  const { steps, error } = await runJourney(fake);
  assert.equal(error, undefined);
  const names = steps.map((step) => "outbound-messages/" + step);
  assert.deepEqual(names, outboundMessageSteps);
  assert.deepEqual(fake.log, [
    "deploy active",
    "create " + JSON.stringify(NAME),
    'PATCH {"sending":false}',
    "release false",
    'POST ""',
    'PATCH {"sending":true}',
    "release true",
    'retrieve {"Workflow":["Opportunity"]}',
    "deploy inactive",
    DESTROY,
    "remove " + RUN.prefix,
  ]);
});

test("a failed step stops the journey, cleans up and stays the error", async () => {
  const fake = fakeCandidate({
    async retrieve() {
      throw new Error("no retrieve");
    },
  });
  const { steps, error } = await runJourney(fake);
  assert.equal(error?.message, "no retrieve");
  assert.deepEqual(steps, ["deploy", "wsdl", "delivered", "retry"]);
  assert.deepEqual(fake.log.slice(-3), CLEANUP);
});

test("a second request, a kept delivery or message fails its step", async () => {
  const again = fakeCandidate();
  const release = again.calls.release;
  const extra: Received[] = [];
  const seen = again.calls.seen;
  again.calls.seen = () => [...seen(), ...extra];
  again.calls.release = (reply) => {
    release(reply);
    extra.push(REQUEST);
  };
  const repeated = await runJourney(again);
  assert.match(repeated.error!.message, /one request before Retry/);
  assert.deepEqual(repeated.steps, ["deploy", "wsdl"]);

  const kept = fakeCandidate();
  const acknowledge = kept.calls.release;
  kept.calls.release = () => acknowledge(ackReply(false));
  const waiting = await runJourney(kept);
  assert.match(waiting.error!.message, /never seen: the end of/);
  assert.deepEqual(waiting.steps, ["deploy", "wsdl", "delivered"]);

  const left = fakeCandidate({ async destroy() {} });
  const listed = await runJourney(left);
  assert.match(listed.error!.message, /no longer listed/);
  assert.equal(listed.steps.includes("delete"), false);
});

/** The fake with other answers to the requests that change picks. */
function answering(
  change: (method: string, path: string, was: Answer) => Answer | undefined,
) {
  const fake = fakeCandidate();
  const http = fake.client.http;
  fake.client.http = async (method, path, body) => {
    const was = await http(method, path, body);
    return change(method, path, was) ?? was;
  };
  return fake;
}

test("a request with another Id, or one too many, fails its step", async () => {
  const other = { ...REQUEST, body: BODY.replace(DELIVERY, id("04x")) };
  const cases: [number, RegExp, string[]][] = [
    [0, /its Id is the delivery's/, ["deploy", "wsdl"]],
    [1, /the same notification Id/, ["deploy", "wsdl", "delivered"]],
  ];
  for (const [changed, message, steps] of cases) {
    const fake = fakeCandidate();
    const seen = fake.calls.seen;
    fake.calls.seen = () => seen().map((r, i) => (i === changed ? other : r));
    const result = await runJourney(fake);
    assert.match(result.error!.message, message);
    assert.deepEqual(result.steps, steps);
  }

  const after = fakeCandidate();
  const { seen, release } = after.calls;
  const extra: Received[] = [];
  after.calls.seen = () => [...seen(), ...extra];
  after.calls.release = (reply) => {
    release(reply);
    if (reply.body === ackReply(true).body) extra.push(REQUEST);
  };
  const result = await runJourney(after);
  assert.match(result.error!.message, /one request per attempt/);
  assert.deepEqual(result.steps, ["deploy", "wsdl", "delivered"]);
});

test("a Retry that sends, though the message is off, fails", async () => {
  const fake = fakeCandidate();
  const { seen } = fake.calls;
  const http = fake.client.http;
  const extra: Received[] = [];
  fake.calls.seen = () => [...seen(), ...extra];
  fake.client.http = async (method, path, body) => {
    if (method === "POST") extra.push(REQUEST);
    return http(method, path, body);
  };
  const { steps, error } = await runJourney(fake);
  assert.match(error!.message, /Retry itself sends nothing/);
  assert.deepEqual(steps, ["deploy", "wsdl", "delivered"]);
});

test("a failed delivery, a message left or a refused switch fails", async () => {
  const failed = answering((_, path) =>
    path === `${DELIVERIES}?state=failed`
      ? answer(200, { items: [{ ...WAITING, state: "failed" }] })
      : undefined,
  );
  const first = await runJourney(failed);
  assert.match(first.error!.message, /the delivery hasn't failed/);
  assert.deepEqual(first.steps, ["deploy", "wsdl", "delivered"]);

  const found = answering((_, path, was) =>
    path === `${MESSAGES}/${MESSAGE}` && was.status === 404
      ? answer(200, DETAIL)
      : undefined,
  );
  const second = await runJourney(found);
  assert.match(second.error!.message, /the message's ID is unknown/);
  assert.deepEqual(second.steps.slice(-1), ["retrieve"]);

  const cases: [Answer, RegExp][] = [
    [answer(403), /the switch is accepted/],
    [answer(200, { ...DETAIL, sending: true }), /the switch is stored/],
  ];
  for (const [refused, message] of cases) {
    const fake = answering((method) =>
      method === "PATCH" ? refused : undefined,
    );
    const { steps, error } = await runJourney(fake);
    assert.match(error!.message, message);
    assert.deepEqual(steps, ["deploy", "wsdl"]);
  }
});

test("records that stay don't keep the rule, and no error is lost", async () => {
  const stuck = fakeCandidate({
    async retrieve() {
      throw new Error("no retrieve");
    },
    async removeRecords() {
      throw new Error("no delete");
    },
  });
  const both = await runJourney(stuck);
  assert.deepEqual(stuck.log.slice(-2), ["deploy inactive", DESTROY]);
  const errors = (both.error as AggregateError).errors as Error[];
  const messages = errors.map((e) => e.message);
  assert.deepEqual(messages, ["no retrieve", "no delete"]);

  const late = fakeCandidate({
    async removeRecords() {
      throw new Error("no delete");
    },
  });
  const { steps, error } = await runJourney(late);
  assert.equal(error?.message, "no delete");
  assert.equal(steps.length, outboundMessageSteps.length);
  assert.equal(late.log.filter((entry) => entry === DESTROY).length, 1);
});

// internal/outbound/sample_test.go keeps the two files equal to what the Go
// code writes, for the names and values of the fake.
const sample = (name: string) =>
  readFileSync(join(ROOT, "compat/fixtures/plan-98", name), "utf8");

test("the checks accept what the Go code writes", () => {
  const wsdl = wsdlAnswer(sample("notification.wsdl"));
  const shape = checkWsdl(wsdl, RUN, ENDPOINT);
  assert.deepEqual(shape, SHAPE);
  const body = sample("notification.xml");
  assert.equal(checkEnvelope({ ...REQUEST, body }, shape, WANT), DELIVERY);
  const changed = body.replace("1250.5<", "1250.6<");
  assert.notEqual(changed, body);
  const other = { ...REQUEST, body: changed };
  assert.throws(() => checkEnvelope(other, shape, WANT), /value of Amount/);
});
