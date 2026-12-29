// Plan 105 acceptance, the parts without a server: the run's names, the
// metadata files (a Legacy Named Credential without authentication that
// points at a local listener, a Swagger 2.0 registration and an autolaunched
// flow that calls its action), the checks of the retrieve, the flow
// invocation and the dry run, and the listener. Everything is synthetic; the
// listener keeps only the method and path of each request, never a header or
// a body.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { parseXml, zipNames, type Node } from "./candidate-metadata-support.ts";
import { zipEntry } from "./candidate-validation-rules-steps.ts";
import { deployZip, wrap, type Members } from "./metadata-zip.ts";

type Row = Record<string, any>;

/** The document's basePath, which the callout puts before each path. */
export const SERVER_PATH = "/p105";
export const OPERATION = "getReply";
const BLOCKED_OPERATION = "listNotes";

/** The names of one run, and a synthetic value no dry run item may quote. */
export interface ServiceRun {
  marker: string;
  named: string;
  service: string;
  flow: string;
  replyId: string;
  dryNamed: string;
  dryService: string;
  dryBlocked: string;
}

export const newMarker = () => `p105value${randomBytes(8).toString("hex")}`;

/** A run's names from its suffix (letters and digits only). */
export function serviceRun(suffix: string, marker = newMarker()): ServiceRun {
  return {
    marker,
    named: `P105_Named_${suffix}`,
    service: `P105_Replies_${suffix}`,
    flow: `P105_Caller_${suffix}`,
    replyId: `r${suffix}`,
    dryNamed: `P105_DryNamed_${suffix}`,
    dryService: `P105_DryReplies_${suffix}`,
    dryBlocked: `P105_DryBlocked_${suffix}`,
  };
}

/**
 * The registration's document: Swagger 2.0, one GET with a path parameter
 * whose 200 answer is the object Reply. Indented, so the retrieve must keep
 * its line breaks and spaces.
 */
export function replyDocument(title = "P105 Replies"): string {
  const reply = { $ref: "#/definitions/Reply" };
  const id = { name: "id", in: "path", required: true, type: "string" };
  const doc = {
    swagger: "2.0",
    info: { title, version: "1" },
    basePath: SERVER_PATH,
    produces: ["application/json"],
    paths: {
      "/replies/{id}": {
        get: {
          operationId: OPERATION,
          parameters: [id],
          responses: { "200": { description: "One reply", schema: reply } },
        },
      },
    },
    definitions: {
      Reply: { type: "object", properties: { words: { type: "string" } } },
    },
  };
  return JSON.stringify(doc, null, 2);
}

/** A 3.0 document with a cookie parameter, which SalesCompel blocks. */
export function blockedDocument(example: string): string {
  const session = {
    name: "session",
    in: "cookie",
    schema: { type: "string", example },
  };
  const text = { "text/plain": { schema: { type: "string" } } };
  const doc = {
    openapi: "3.0.3",
    info: { title: "P105 Notes", version: "1" },
    paths: {
      "/notes": {
        get: {
          operationId: BLOCKED_OPERATION,
          parameters: [session],
          responses: { "200": { description: "ok", content: text } },
        },
      },
    },
  };
  return JSON.stringify(doc);
}

/** Text as XML element content. */
export function escapeXml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

const ENTITIES: Record<string, string> = {
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
};
const REFERENCE = /&(#x[0-9A-Fa-f]+|#[0-9]+|amp|lt|gt|quot|apos);/g;

/** Element content as text: the five entities and character references. */
export function unescapeXml(text: string): string {
  return text.replace(REFERENCE, (_, e: string) => {
    if (!e.startsWith("#")) return ENTITIES[e]!;
    const hex = e[1] === "x";
    const code = hex ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10);
    return String.fromCodePoint(code);
  });
}

const namedPath = (name: string) => `namedCredentials/${name}.namedCredential`;
export const servicePath = (name: string) =>
  `externalServiceRegistrations/${name}.externalServiceRegistration`;
const flowPath = (name: string) => `flows/${name}.flow`;

/** A Legacy credential without authentication: no secret goes out. */
export const namedFile = (label: string, endpoint: string) =>
  wrap(
    "NamedCredential",
    `<endpoint>${endpoint}</endpoint><label>${label}</label><namedCredentialType>Legacy</namedCredentialType><principalType>Anonymous</principalType><protocol>NoAuthentication</protocol>`,
  );

const operation = (name: string) =>
  `<operations><active>true</active><name>${name}</name></operations>`;

/** A Custom registration of schema with the operations given active. */
export function registrationFile(
  label: string,
  named: string,
  schema: string,
  active: string[],
) {
  const ops = active.map(operation).join("");
  return wrap(
    "ExternalServiceRegistration",
    `<label>${label}</label><namedCredential>${named}</namedCredential>${ops}<registrationProviderType>Custom</registrationProviderType><schema>${escapeXml(schema)}</schema><schemaType>OpenApi</schemaType><status>Complete</status>`,
  );
}

/** The Apex-defined type of the document's Reply in flows. */
export const replyClass = (r: ServiceRun) =>
  `ExternalService__${r.service}_Reply`;

const AT = "<locationX>0</locationX><locationY>0</locationY>";
const variable = (name: string, type: string, rest: string) =>
  `<variables><name>${name}</name><dataType>${type}</dataType><isCollection>false</isCollection>${rest}</variables>`;
const io = (input: boolean, output: boolean) =>
  `<isInput>${input}</isInput><isOutput>${output}</isOutput>`;

/**
 * An active autolaunched flow: it calls the operation with its input
 * replyId, keeps the 200 answer in a Reply variable and the status in code,
 * then copies the answer's words into the output replyWords.
 */
export function flowFile(r: ServiceRun): string {
  const call =
    `<actionCalls><name>Call</name><label>Call</label>${AT}` +
    `<actionName>${r.service}.${OPERATION}</actionName><actionType>externalService</actionType>` +
    `<connector><targetReference>Read</targetReference></connector>` +
    `<inputParameters><name>id</name><value><elementReference>replyId</elementReference></value></inputParameters>` +
    `<outputParameters><assignToReference>reply</assignToReference><name>200</name></outputParameters>` +
    `<outputParameters><assignToReference>code</assignToReference><name>responseCode</name></outputParameters></actionCalls>`;
  const read =
    `<assignments><name>Read</name><label>Read</label>${AT}` +
    `<assignmentItems><assignToReference>replyWords</assignToReference><operator>Assign</operator>` +
    `<value><elementReference>reply.words</elementReference></value></assignmentItems></assignments>`;
  const apex = `<apexClass>${replyClass(r)}</apexClass>`;
  const parts = [
    call,
    "<apiVersion>65.0</apiVersion>",
    read,
    "<label>P105 Caller</label>",
    "<processType>AutoLaunchedFlow</processType>",
    `<start>${AT}<connector><targetReference>Call</targetReference></connector></start>`,
    "<status>Active</status>",
    variable("code", "Number", io(false, true) + "<scale>0</scale>"),
    variable("reply", "Apex", apex + io(false, false)),
    variable("replyId", "String", io(true, false)),
    variable("replyWords", "String", io(false, true)),
  ];
  return wrap("Flow", parts.join(""));
}

export const deployMembers = (r: ServiceRun): Members => ({
  NamedCredential: [r.named],
  ExternalServiceRegistration: [r.service],
  Flow: [r.flow],
});

/** The deploy bundle; endpoint is the listener's URL. */
export function serviceFiles(r: ServiceRun, endpoint: string) {
  return {
    [namedPath(r.named)]: namedFile("P105 Named", endpoint),
    [servicePath(r.service)]: registrationFile(
      "P105 Replies",
      r.named,
      replyDocument(),
      [OPERATION],
    ),
    [flowPath(r.flow)]: flowFile(r),
  };
}

/**
 * The dry run's bundle: a credential, a registration that converts and one
 * that SalesCompel blocks. Both documents hold the run's marker as a value.
 */
export function dryRunZip(r: ServiceRun): Buffer {
  const members: Members = {
    NamedCredential: [r.dryNamed],
    ExternalServiceRegistration: [r.dryService, r.dryBlocked],
  };
  return deployZip(members, {
    [namedPath(r.dryNamed)]: namedFile(
      "P105 Dry Named",
      "https://api.example.com",
    ),
    [servicePath(r.dryService)]: registrationFile(
      "P105 Dry Replies",
      r.dryNamed,
      replyDocument(r.marker),
      [OPERATION],
    ),
    [servicePath(r.dryBlocked)]: registrationFile(
      "P105 Dry Blocked",
      r.dryNamed,
      blockedDocument(r.marker),
      [BLOCKED_OPERATION],
    ),
  });
}

const childText = (n: Node, name: string) =>
  n.children.find((c) => c.name === name)?.text.trim();
const fieldsOf = (p: Node) =>
  Object.fromEntries(p.children.map((c) => [c.name, c.text.trim()]));

/** The Setup view of the deployed registration (Task 29's detail). */
export function checkView(view: Row, r: ServiceRun) {
  assert.deepEqual(
    [view.status, view.providerType, view.sourceVersion, view.namedCredential],
    ["Complete", "Custom", "2.0", r.named],
  );
  const ops: Row[] = view.operations ?? [];
  const op = ops.find((o) => o.name === OPERATION);
  assert.ok(op, "the operation " + OPERATION);
  assert.deepEqual([op.method, op.active], ["GET", true]);
  const ok = (op.outputs as Row[]).find((o) => o.name === "200");
  assert.equal(ok?.type, replyClass(r), "the 200 output's type");
}

/**
 * Checks a retrieve of the registration: its schema is the document as
 * deployed, byte for byte, and its kept fields came back.
 */
export function checkRetrieved(zip: Buffer, r: ServiceRun) {
  const path = servicePath(r.service);
  const names = zipNames(zip);
  const entry = names.find((e) => e === path || e.endsWith("/" + path));
  assert.ok(entry, "retrieved: " + path);
  const node = parseXml(zipEntry(zip, entry) ?? "");
  assert.equal(node.name, "ExternalServiceRegistration");
  const schema = node.children.find((c) => c.name === "schema");
  assert.ok(schema, "a schema element");
  // A boolean, so a failure doesn't print the whole document.
  const same = unescapeXml(schema.text) === replyDocument();
  assert.equal(same, true, "the schema as deployed, byte for byte");
  const kept = [
    "label",
    "namedCredential",
    "registrationProviderType",
    "schemaType",
    "status",
    "systemVersion",
  ];
  assert.deepEqual(
    kept.map((f) => childText(node, f)),
    ["P105 Replies", r.named, "Custom", "OpenApi", "Complete", "9"],
  );
  const ops = node.children.filter((c) => c.name === "operations");
  assert.deepEqual(ops.map(fieldsOf), [{ active: "true", name: OPERATION }]);
}

/** What the listener answers to the reply id. */
export const replyWords = (id: string) => `hello ${id}`;

/** The flow's one result: it finished with the listener's words and 200. */
export function checkInvocation(results: Row[], r: ServiceRun) {
  assert.equal(results.length, 1, "one result for one input");
  const result = results[0]!;
  const codes = (result.errors ?? []).map((e: Row) => e.statusCode);
  assert.equal(result.isSuccess, true, "the interview failed: " + codes);
  assert.equal(result.actionName, r.flow);
  assert.equal(result.errors, null);
  const out: Row = result.outputValues ?? {};
  assert.equal(out.Flow__InterviewStatus, "Finished");
  assert.equal(out.code, 200, "the response code");
  assert.equal(out.replyWords, replyWords(r.replyId), "the listener's words");
}

/** One request the listener received. */
export interface Seen {
  method: string;
  path: string;
}

/** The listener got exactly the one call the flow makes. */
export function checkCalls(seen: Seen[], r: ServiceRun) {
  const want = { method: "GET", path: `${SERVER_PATH}/replies/${r.replyId}` };
  assert.deepEqual(seen, [want], "the listener got exactly one call");
}

/** The listener's answer: the words for a GET of one reply, else 404. */
export function listenerAnswer(method: string, url: string) {
  const prefix = SERVER_PATH + "/replies/";
  const id = url.startsWith(prefix) ? url.slice(prefix.length) : "";
  if (method !== "GET" || !/^[A-Za-z0-9]+$/.test(id))
    return { status: 404, body: "{}" };
  return { status: 200, body: JSON.stringify({ words: replyWords(id) }) };
}

export interface Listener {
  url: string;
  seen(): Seen[];
  close(): Promise<void>;
}

/** A plain HTTP listener on host and a free port. */
export async function startListener(host: string): Promise<Listener> {
  const seen: Seen[] = [];
  const server = createServer((req, res) => {
    const method = req.method ?? "";
    const path = req.url ?? "";
    seen.push({ method, path });
    req.resume();
    const answer = listenerAnswer(method, path);
    res.writeHead(answer.status, { "Content-Type": "application/json" });
    res.end(answer.body);
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, host, () => resolve());
  });
  const { port } = server.address() as AddressInfo;
  function close() {
    return new Promise<void>((resolve) => {
      server.closeAllConnections();
      server.close(() => resolve());
    });
  }
  return { url: `http://${host}:${port}`, seen: () => [...seen], close };
}

export interface ServiceDryItem {
  area?: string;
  name?: string;
  classification?: string;
  severity?: string;
  code?: string;
  message?: string;
}

const itemText = (i: ServiceDryItem) =>
  [i.classification, i.severity, i.code ?? ""].join(" ");

/** The dry run's items for the two registrations of dryRunZip (D105-05). */
export function checkDryRun(
  report: { verdict: string; items: ServiceDryItem[] },
  r: ServiceRun,
) {
  const of = (name: string) =>
    report.items.filter((i) => i.area === "metadata" && i.name === name);
  assert.equal(report.verdict, "blocked", "a blocked registration blocks");
  const converted = of(r.dryService);
  assert.deepEqual(converted.map(itemText), [
    "supported info external-service-converted",
  ]);
  assert.match(
    converted[0]!.message ?? "",
    / Source version 2\.0, 1 active operation\.$/,
  );
  const blocked = of(r.dryBlocked);
  assert.deepEqual(blocked.map(itemText), [
    "unsupported blocker external-service-blocked",
  ]);
  const where = "cookie-parameter at /paths/~1notes/get/parameters/0";
  assert.ok(
    (blocked[0]!.message ?? "").startsWith(where),
    "the blocker's code and place",
  );
}
