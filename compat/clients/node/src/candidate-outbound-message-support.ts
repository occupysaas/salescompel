// Plan 98 acceptance, the parts without a server: the run's names, the
// Workflow file with one rule and one outbound message, the checks of the
// steps, and a listener that keeps each request waiting until the test answers
// it. The browser journey (web/test/outbound-messages.spec.ts) uses the names,
// the file and the listener too. Everything is synthetic. An endpoint, a
// username and a value of an envelope are compared as booleans, so that no
// failure prints one.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { join } from "node:path";
import { fillRules } from "./candidate-assignment-steps.ts";
import { sleep, type Row } from "./candidate-bulk-support.ts";
import type { DeployOutcome } from "./candidate-credentials-steps.ts";
import { unescapeXml } from "./candidate-external-services-support.ts";
import {
  list,
  parseXml,
  zipNames,
  type Node,
} from "./candidate-metadata-support.ts";
import { zipEntry } from "./candidate-validation-rules-steps.ts";
import { ROOT } from "./versions.ts";

export const WORKFLOW_PATH = "workflows/Opportunity.workflow";
/** The fixture's fields in the order of the object, which the WSDL follows. */
export const FIELDS = ["Id", "Name", "CloseDate", "Amount", "NextStep"];

/** The names of one run; path is the endpoint's path on the listener. */
export interface MessageRun {
  rule: string;
  message: string;
  prefix: string;
  path: string;
}

/** A run's names from its suffix and tag (letters and digits only). */
export function messageRun(suffix: string, tag = ""): MessageRun {
  const id = tag + suffix;
  const rule = `Compat_P98_${id}`;
  const message = `${rule}_Notify`;
  return { rule, message, prefix: `P98 Deal ${id}`, path: `/p98/${id}` };
}

/** The fixture for one run, with its rule declared active or inactive. */
export function messageFile(
  r: MessageRun,
  endpoint: string,
  user: string,
  active = true,
): string {
  const template = readFileSync(
    join(ROOT, "compat/fixtures/plan-98/acceptance/Opportunity.workflow"),
  );
  const values = {
    RULE: r.rule,
    PREFIX: r.prefix,
    ENDPOINT: endpoint,
    USER: user,
  };
  const text = fillRules(template, values).toString("utf8");
  const declared = "<active>true</active>";
  assert.equal(text.split(declared).length, 2, "the file has one active rule");
  return text.replace(declared, `<active>${active}</active>`);
}

/**
 * Reads until there is a value. It counts the reads and not the time: they
 * take three minutes at least, which only a hang reaches.
 */
export async function waitFor<T>(
  what: string,
  read: () => T | undefined | Promise<T | undefined>,
  pause: (ms: number) => Promise<unknown> = sleep,
): Promise<T> {
  for (let i = 0; i < 720; i++) {
    const value = await read();
    if (value !== undefined) return value;
    await pause(250);
  }
  assert.fail("never seen: " + what);
}

/** An answer of the candidate, as bulkHttp returns it. */
export interface Answer {
  status: number;
  text: string;
  json?: any;
  headers: { get(name: string): string | null };
}

const plainHttp = "(outbound-plain-http)";

/** The deploy's one problem is the Warning about the plain http endpoint. */
export function checkDeployed(result: DeployOutcome, r: MessageRun) {
  const messages = [
    ...list(result.details?.componentSuccesses as Row[] | undefined),
    ...list(result.details?.componentFailures as Row[] | undefined),
  ].filter((m) => m.problem);
  // A problem ends with its code; the rest of it stays out of the report.
  const codes = messages.map(
    (m) => /\(([a-z-]+)\)$/.exec(String(m.problem))?.[1] ?? "other",
  );
  assert.equal(result.success, true, "the deploy succeeds: " + codes);
  assert.equal(messages.length, 1, "one problem: " + codes);
  const text = String(messages[0]!.problem);
  assert.equal(messages[0]!.problemType, "Warning");
  assert.equal(text.endsWith(plainHttp), true, "the code: " + codes);
  const named = text.startsWith(`Outbound message ${r.message}: `);
  assert.equal(named, true, "the Warning names the message");
}

/** The one message with the run's name: on, able to run and idle. Its ID. */
export function checkListed(
  rows: Row[],
  r: MessageRun,
  endpoint: string,
  user: string,
): string {
  const found = rows.filter((m) => m.name === r.message);
  assert.equal(found.length, 1, "one message with the run's name");
  const message = found[0]!;
  assert.equal(message.object, "Opportunity");
  assert.equal(message.endpoint === endpoint, true, "the endpoint");
  assert.equal(message.user === user, true, "the user to send as");
  assert.equal(message.sending, true, "on, because the deploy created it");
  assert.equal(message.runs, true, "the message can be sent");
  checkIdle(message);
  assert.match(String(message.id), /^04k[0-9A-Za-z]{15}$/, "a message ID");
  return message.id as string;
}

/** Nothing of the message is waiting or has failed. */
export function checkIdle(message: Row) {
  assert.equal(message.waiting, 0, "nothing waits");
  assert.equal(message.failed, 0, "nothing has failed");
}

/** The detail names the rule and the fields, and no problem. */
export function checkDetail(detail: Row, r: MessageRun) {
  const codes = (detail.problems as Row[]).map((p) => p.code);
  assert.deepEqual(codes, [], "the message has no problem");
  const rules = (detail.rules as Row[]).map((x) => [x.name, x.active]);
  assert.deepEqual(rules, [[r.rule, true]], "the one rule that sends it");
  assert.deepEqual(detail.fields, FIELDS, "the fields as deployed");
}

const START = /<([A-Za-z][^\s>/]*)((?:\s+[^\s=]+="[^"]*")+)\s*(\/?)>/g;
const ATTRIBUTE = /([^\s=]+)="([^"]*)"/g;

function lift(_: string, name: string, rest: string, end: string): string {
  const held = [...rest.matchAll(ATTRIBUTE)].map(
    ([, key, value]) => `<@${key}>${value}</@${key}>`,
  );
  return `<${name}>${held.join("")}` + (end ? `</${name}>` : "");
}

/** parseXml leaves out the attributes: here each is a first child "@name". */
const readTree = (xml: string) => parseXml(xml.replace(START, lift));

const elements = (parent: Node) =>
  parent.children.filter((x) => !x.name.startsWith("@"));
const local = (n: Node) => n.name.slice(n.name.indexOf(":") + 1);
const attribute = (n: Node, key: string) =>
  n.children.find((x) => x.name === "@" + key)?.text;

/** The element that path leads to, each step of it present once. */
function at(n: Node, ...path: string[]): Node {
  let here = n;
  for (const name of path) {
    const found = elements(here).filter((x) => local(x) === name);
    assert.equal(found.length, 1, "one element " + name);
    here = found[0]!;
  }
  return here;
}

/** What an endpoint reads from the WSDL: names only, in their order. */
export interface WsdlShape {
  endpoint: string;
  notifications: string[];
  notification: string[];
  object: string[];
}

export function readWsdl(text: string): WsdlShape {
  const root = readTree(text);
  assert.equal(local(root), "definitions", "the WSDL's root");
  const declared = elements(at(root, "types")).flatMap(elements);
  const named = (kind: string, name: string) => {
    const found = declared.filter(
      (n) => local(n) === kind && attribute(n, "name") === name,
    );
    assert.equal(found.length, 1, `one ${kind} ${name}`);
    return found[0]!;
  };
  const names = (sequence: Node) =>
    elements(sequence).map((n) => attribute(n, "name") ?? "");
  const own = ["complexContent", "extension", "sequence"];
  const address = at(root, "service", "port", "address");
  return {
    endpoint: unescapeXml(attribute(address, "location") ?? ""),
    notifications: names(
      at(named("element", "notifications"), "complexType", "sequence"),
    ),
    notification: names(
      at(named("complexType", "OpportunityNotification"), "sequence"),
    ),
    object: [
      ...names(at(named("complexType", "sObject"), "sequence")),
      ...names(at(named("complexType", "Opportunity"), ...own)),
    ],
  };
}

/** The download: XML as an attachment, for this endpoint and these fields. */
export function checkWsdl(
  answer: Answer,
  r: MessageRun,
  endpoint: string,
): WsdlShape {
  assert.equal(answer.status, 200, "the WSDL is there");
  const type = answer.headers.get("content-type") ?? "";
  assert.match(type, /^text\/xml(;|$)/, "the WSDL's content type");
  assert.equal(
    answer.headers.get("content-disposition"),
    `attachment; filename="${r.message}.wsdl"`,
  );
  const shape = readWsdl(answer.text);
  assert.equal(shape.endpoint === endpoint, true, "the endpoint's address");
  assert.deepEqual(shape.object, FIELDS, "the fields of the sObject type");
  return shape;
}

/** One request that the listener received. */
export interface Received {
  method: string;
  path: string;
  contentType: string;
  action: string;
  body: string;
}

/** What an envelope has to hold; values are the record's, by field. */
export interface Expected {
  path: string;
  message: string;
  values: Record<string, string>;
}

/**
 * One notification as the WSDL describes it: the same elements in the same
 * order, where a field without a value is left out. Returns the
 * notification's Id.
 */
export function checkEnvelope(
  request: Received,
  shape: WsdlShape,
  want: Expected,
): string {
  assert.equal(request.method, "POST");
  assert.equal(request.path === want.path, true, "the endpoint's path");
  assert.match(request.contentType, /^text\/xml;/, "the content type");
  assert.equal(request.action, '""', "an empty SOAPAction");
  const root = readTree(request.body);
  assert.equal(local(root), "Envelope", "the envelope's root");
  const top = at(root, "Body", "notifications");
  assert.deepEqual(elements(top).map(local), shape.notifications);
  const text = (n: Node) => unescapeXml(n.text);
  const org = text(at(top, "OrganizationId"));
  assert.equal(/^00D[0-9A-Za-z]{15}$/.test(org), true, "an organization");
  const action = text(at(top, "ActionId")) === want.message;
  assert.equal(action, true, "the ActionId is the message's ID");
  const session = at(top, "SessionId");
  const empty = text(session) === "" && attribute(session, "xsi:nil");
  assert.equal(empty, "true", "no SessionId is sent");
  for (const name of ["EnterpriseUrl", "PartnerUrl"])
    assert.equal(/^https?:/.test(text(at(top, name))), true, name);

  const one = at(top, "Notification");
  assert.deepEqual(elements(one).map(local), shape.notification);
  const record = at(one, "sObject");
  const type = attribute(record, "xsi:type");
  assert.equal(type, "sf:Opportunity", "the record's type");
  const filled = shape.object.filter((name) => name in want.values);
  assert.deepEqual(elements(record).map(local), filled, "the fields sent");
  for (const name of filled) {
    const same = text(at(record, name)) === want.values[name];
    assert.equal(same, true, "the value of " + name);
  }
  return text(at(one, "Id"));
}

/** A delivery after an answer that acknowledged nothing. */
export function checkWaiting(items: Row[], message: string, record: string) {
  assert.equal(items.length, 1, "one waiting delivery");
  const item = items[0]!;
  assert.equal(item.messageId === message, true, "the delivery's message");
  assert.equal(item.recordId === record, true, "the delivery's record");
  assert.equal(item.state, "pending");
  assert.equal(item.attempts, 1, "one attempt");
  assert.equal(item.lastError, "ack");
  assert.equal(item.lastStatus, 200);
  // Both times are the server's, so a slow machine changes nothing.
  const later = Date.parse(item.dueAt) > Date.parse(item.updatedAt);
  assert.equal(later, true, "due some time after the attempt");
  return item.id as string;
}

/** The answer to Retry: due at the moment of the request, nothing else new. */
export function checkRetried(answer: Answer, delivery: string) {
  assert.equal(answer.status, 200, "Retry is accepted");
  const item = answer.json as Row;
  assert.equal(item.id === delivery, true, "the same delivery");
  assert.equal(item.state, "pending");
  assert.equal(item.attempts, 1, "Retry is no attempt");
  assert.equal(item.lastError, "ack", "the last error stays");
  assert.equal(item.dueAt === item.updatedAt, true, "due at once");
}

/** Name, text and children of an element, without its attributes. */
const plain = (n: Node): unknown =>
  n.children.length
    ? [n.name, n.children.map(plain)]
    : [n.name, unescapeXml(n.text).trim()];

function messageElement(file: string): unknown {
  const root = parseXml(file);
  const found = root.children.filter((n) => n.name === "outboundMessages");
  assert.equal(found.length, 1, "one outboundMessages element");
  return plain(found[0]!);
}

/** The retrieved message is the deployed one, element by element. */
export function checkRetrieved(zip: Buffer, deployed: string) {
  const entry = zipNames(zip).find(
    (name) => name === WORKFLOW_PATH || name.endsWith("/" + WORKFLOW_PATH),
  );
  assert.ok(entry, "retrieved: " + WORKFLOW_PATH);
  const back = messageElement(zipEntry(zip, entry) ?? "");
  const want = messageElement(deployed);
  const same = JSON.stringify(back) === JSON.stringify(want);
  assert.equal(same, true, "the outboundMessages element as deployed");
}

export interface Reply {
  status: number;
  body: string;
}

/** A SOAP answer that acknowledges the notifications, or doesn't. */
export const ackReply = (acknowledged: boolean): Reply => ({
  status: 200,
  body:
    '<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body>' +
    `<notificationsResponse xmlns="http://soap.sforce.com/2005/09/outbound"><Ack>${acknowledged}</Ack></notificationsResponse>` +
    "</soapenv:Body></soapenv:Envelope>",
});

/** What the listener received so far, and the answers to it. */
export interface Exchange {
  seen(): Received[];
  /** Answers the oldest request that still waits. */
  release(reply: Reply): void;
}

export interface Listener extends Exchange {
  url: string;
  close(): Promise<void>;
}

/**
 * A plain HTTP listener on host and a free port. Each request waits for
 * release, so a test can turn the message off before the first answer, and the
 * worker's own next attempt doesn't come in between. The worker gives up on a
 * request after a minute, so only a stall that long changes that.
 */
export async function startListener(host: string): Promise<Listener> {
  const seen: Received[] = [];
  const held: ServerResponse[] = [];
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => chunks.push(chunk));
    req.on("end", () => {
      seen.push({
        method: req.method ?? "",
        path: req.url ?? "",
        contentType: req.headers["content-type"] ?? "",
        action: String(req.headers["soapaction"] ?? ""),
        body: Buffer.concat(chunks).toString("utf8"),
      });
      held.push(res);
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, host, () => resolve());
  });
  const { port } = server.address() as AddressInfo;
  return {
    url: `http://${host}:${port}`,
    seen: () => [...seen],
    release(reply) {
      const res = held.shift();
      assert.ok(res, "a request waits for its answer");
      res.writeHead(reply.status, { "Content-Type": "text/xml" });
      res.end(reply.body);
    },
    close: () =>
      new Promise<void>((resolve) => {
        server.close(() => resolve());
        server.closeAllConnections();
      }),
  };
}
