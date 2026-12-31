import assert from "node:assert/strict";
import test from "node:test";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import type { Row } from "../src/candidate-bulk-support.ts";
import { zipEntry } from "../src/candidate-validation-rules-steps.ts";
import {
  DELIVERIES,
  MESSAGES,
  messageJourney,
  outboundMessageSteps,
  type MessageClient,
} from "../src/candidate-outbound-message-steps.ts";
import {
  FIELDS,
  WORKFLOW_PATH,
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
  type Exchange,
  type Received,
} from "../src/candidate-outbound-message-support.ts";
import { storedZip } from "../src/metadata-zip.ts";

const RUN = messageRun("abc123");
const USER = "p98-unit@example.invalid";
const ENDPOINT = "http://127.0.0.1:40198" + RUN.path;
const id = (prefix: string) => prefix + "0".repeat(12) + "AAA";
const MESSAGE = id("04k");
const DELIVERY = id("04l");
const RECORD = id("006");
const NAME = RUN.prefix + " paper & ink";
const VALUES = {
  Id: RECORD,
  Name: NAME,
  CloseDate: "2030-01-01",
  Amount: "1250.5",
};
const WANT = { path: RUN.path, message: MESSAGE, values: VALUES };
const TOP = [
  "OrganizationId",
  "ActionId",
  "SessionId",
  "EnterpriseUrl",
  "PartnerUrl",
  "Notification",
];

const sequence = (names: string[]) => {
  const declared = names.map((n) => `<xsd:element name="${n}" type="x"/>`);
  return `<xsd:sequence>${declared.join("\n  ")}</xsd:sequence>`;
};

/** A WSDL with the structure of the candidate's. */
function wsdlText(endpoint = ENDPOINT, fields = FIELDS.slice(1)) {
  return [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<definitions xmlns="urn:w"\n  xmlns:xsd="urn:x"><types>',
    '<xsd:schema><xsd:simpleType name="ID"/></xsd:schema>',
    `<xsd:schema><xsd:complexType name="sObject">${sequence(["Id"])}</xsd:complexType>`,
    '<xsd:complexType name="Opportunity"><xsd:complexContent><xsd:extension base="ens:sObject">',
    sequence(fields),
    "</xsd:extension></xsd:complexContent></xsd:complexType></xsd:schema>",
    `<xsd:schema><xsd:element name="notifications"><xsd:complexType>${sequence(TOP)}</xsd:complexType></xsd:element>`,
    `<xsd:complexType name="OpportunityNotification">${sequence(["Id", "sObject"])}</xsd:complexType>`,
    '<xsd:element name="notificationsResponse"/></xsd:schema></types>',
    '<message name="notificationsRequest"/><service name="S"><port name="P">',
    `<soap:address location="${endpoint}"/></port></service></definitions>`,
  ].join("\n");
}
const SHAPE = readWsdl(wsdlText());

const BODY = [
  '<?xml version="1.0" encoding="UTF-8"?>\n<soapenv:Envelope xmlns:soapenv="urn:s"><soapenv:Body><notifications xmlns="urn:o">',
  `<OrganizationId>${id("00D")}</OrganizationId><ActionId>${MESSAGE}</ActionId><SessionId xsi:nil="true"/>`,
  "<EnterpriseUrl>https://crm.example.com/c</EnterpriseUrl><PartnerUrl>https://crm.example.com/u</PartnerUrl>",
  `<Notification><Id>${DELIVERY}</Id><sObject xmlns:sf="urn:e" xsi:type="sf:Opportunity">`,
  `<sf:Id>${RECORD}</sf:Id><sf:Name>${NAME.replace("&", "&amp;")}</sf:Name>`,
  "<sf:CloseDate>2030-01-01</sf:CloseDate><sf:Amount>1250.5</sf:Amount>",
  "</sObject></Notification></notifications></soapenv:Body></soapenv:Envelope>",
].join("");
const REQUEST: Received = {
  method: "POST",
  path: RUN.path,
  contentType: "text/xml; charset=utf-8",
  action: '""',
  body: BODY,
};

const answer = (status: number, json?: unknown): Answer => ({
  status,
  text: JSON.stringify(json) ?? "",
  json,
  headers: new Headers(),
});
const wsdlAnswer = (text = wsdlText()): Answer => ({
  status: 200,
  text,
  headers: new Headers({
    "Content-Type": "text/xml; charset=UTF-8",
    "Content-Disposition": `attachment; filename="${RUN.message}.wsdl"`,
  }),
});

const WARNING = {
  problemType: "Warning",
  problem: `Outbound message ${RUN.message}: The endpoint uses http (outbound-plain-http)`,
};
const deployed = (...problems: Row[]) => ({
  success: true,
  details: { componentSuccesses: [{ fullName: "Opportunity" }, ...problems] },
});

const LISTED = {
  id: MESSAGE,
  object: "Opportunity",
  name: RUN.message,
  endpoint: ENDPOINT,
  user: USER,
  sending: true,
  runs: true,
  waiting: 0,
  failed: 0,
};
const DETAIL = {
  ...LISTED,
  fields: FIELDS,
  problems: [],
  rules: [{ id: "r1", name: RUN.rule, active: true }],
};
const AT = "2030-01-01T10:00:00.5Z";
const WAITING = {
  id: DELIVERY,
  messageId: MESSAGE,
  recordId: RECORD,
  state: "pending",
  attempts: 1,
  dueAt: "2030-01-01T10:01:00.5Z",
  updatedAt: AT,
  lastError: "ack",
  lastStatus: 200,
};

/** A small model of the candidate, its worker and the listener. */
function fakeCandidate(change: Partial<MessageClient> = {}) {
  const log: string[] = [];
  const seen: Received[] = [];
  const state = { there: false, sending: false, file: "" };
  let delivery: Row | undefined;
  const work = () => {
    if (!delivery || !state.sending || delivery.state !== "pending") return;
    if (delivery.dueAt !== delivery.updatedAt) return;
    delivery = { ...delivery, state: "sending" };
    seen.push(REQUEST);
  };
  const calls: Exchange = {
    seen: () => [...seen],
    release(reply) {
      log.push("release " + reply.body.includes("<Ack>true</Ack>"));
      const attempts = (delivery?.attempts ?? 0) + 1;
      if (reply.body.includes("<Ack>true</Ack>")) delivery = undefined;
      else delivery = { ...WAITING, attempts };
    },
  };
  const message = () => ({
    ...DETAIL,
    sending: state.sending,
    waiting: delivery ? 1 : 0,
  });
  const client: MessageClient = {
    async deploy(zip) {
      const file = zipEntry(zip, WORKFLOW_PATH)!;
      const active = file.includes("<active>true</active>");
      log.push("deploy " + (active ? "active" : "inactive"));
      if (!state.there) state.sending = true;
      Object.assign(state, { there: true, file });
      return deployed(WARNING);
    },
    async retrieve(types) {
      log.push("retrieve " + JSON.stringify(types));
      return storedZip({ ["unpackaged/" + WORKFLOW_PATH]: state.file });
    },
    async destroy(types) {
      log.push("destroy " + JSON.stringify(types));
      state.there = false;
      delivery = undefined;
    },
    async http(method, path, body) {
      const sent = JSON.stringify(body ?? "");
      if (method !== "GET") log.push(method + " " + sent);
      if (path === MESSAGES)
        return answer(200, { items: state.there ? [message()] : [] });
      const waiting = path === `${DELIVERIES}?state=waiting`;
      if (waiting || path === `${DELIVERIES}?state=failed`)
        return answer(200, { items: waiting && delivery ? [delivery] : [] });
      if (path === `${DELIVERIES}/${DELIVERY}/retry` && delivery) {
        delivery = { ...delivery, dueAt: AT };
        const retried = answer(200, delivery);
        work();
        return retried;
      }
      if (!state.there) return answer(404);
      if (path === `${MESSAGES}/${MESSAGE}/wsdl`) return wsdlAnswer();
      assert.equal(path, `${MESSAGES}/${MESSAGE}`);
      if (method === "PATCH") state.sending = body!.sending;
      work();
      return answer(200, message());
    },
    async create(fields) {
      log.push("create " + JSON.stringify(fields.Name));
      delivery = { ...WAITING, attempts: 0, dueAt: AT };
      work();
      return RECORD;
    },
    async removeRecords(prefix) {
      log.push("remove " + prefix);
    },
    ...change,
  };
  return { client, calls, log };
}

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
  for (const change of [
    { name: "Other" },
    { object: "Account" },
    { endpoint: ENDPOINT + "/x" },
    { user: "other@example.invalid" },
    { sending: false },
    { runs: false },
    { waiting: 1 },
    { failed: 1 },
    { id: DELIVERY },
  ])
    assert.throws(() => check(change), Object.keys(change)[0]);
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
