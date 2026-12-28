import assert from "node:assert/strict";
import test from "node:test";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import { parseXml, zipNames } from "../src/candidate-metadata-support.ts";
import { zipEntry } from "../src/candidate-validation-rules-steps.ts";
import {
  checkCalls,
  checkDryRun,
  checkInvocation,
  checkRetrieved,
  checkView,
  deployMembers,
  dryRunZip,
  escapeXml,
  flowFile,
  listenerAnswer,
  replyClass,
  replyDocument,
  replyWords,
  serviceFiles,
  serviceRun,
  servicePath,
  startListener,
  unescapeXml,
  type Seen,
  type ServiceDryItem,
  type ServiceRun,
} from "../src/candidate-external-services-support.ts";
import {
  externalServiceSteps,
  refusalCodes,
  serviceJourney,
  type ServiceClient,
} from "../src/candidate-external-services-steps.ts";
import { packageXml, storedZip, wrap } from "../src/metadata-zip.ts";

// A fixed synthetic marker, so each run builds the same files.
const MARKER = "p105value0123456789abcdef";
const RUN = serviceRun("abc123", MARKER);
const ENDPOINT = "http://127.0.0.1:40105";

/** Element text escaped as Go's encoding/xml writes it in a retrieve. */
function goEscape(text: string): string {
  const refs: Record<string, string> = {
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    '"': "&#34;",
    "'": "&#39;",
    "\t": "&#x9;",
    "\n": "&#xA;",
    "\r": "&#xD;",
  };
  return text.replace(/[&<>"'\t\n\r]/g, (c) => refs[c]!);
}

/** A retrieve of the registration as the server writes it. */
function retrievedZip(r: ServiceRun, schema = replyDocument(), active = true) {
  const body = [
    "<label>P105 Replies</label>",
    `<namedCredential>${r.named}</namedCredential>`,
    `<operations><active>${active}</active><name>getReply</name></operations>`,
    "<registrationProviderType>Custom</registrationProviderType>",
    `<schema>${goEscape(schema)}</schema>`,
    "<schemaType>OpenApi</schemaType><status>Complete</status>",
    "<systemVersion>9</systemVersion>",
  ].join("");
  return storedZip({
    "unpackaged/package.xml": packageXml({
      ExternalServiceRegistration: [r.service],
    }),
    ["unpackaged/" + servicePath(r.service)]: wrap(
      "ExternalServiceRegistration",
      body,
    ),
  });
}

function view(r: ServiceRun) {
  const output = { name: "200", type: replyClass(r) };
  const op = { name: "getReply", method: "GET", active: true };
  return {
    name: r.service,
    status: "Complete",
    providerType: "Custom",
    sourceVersion: "2.0",
    namedCredential: r.named,
    operations: [{ ...op, outputs: [{ name: "responseCode" }, output] }],
  };
}

function results(r: ServiceRun, words = replyWords(r.replyId)) {
  const outputValues = {
    Flow__InterviewStatus: "Finished",
    code: 200,
    replyWords: words,
  };
  return [{ actionName: r.flow, isSuccess: true, errors: null, outputValues }];
}

const item = (
  name: string,
  c: string,
  s: string,
  code: string,
  message: string,
): ServiceDryItem => ({
  area: "metadata",
  name,
  classification: c,
  severity: s,
  code,
  message,
});

type DryReport = { verdict: string; items: ServiceDryItem[] };

function dryReport(r: ServiceRun): DryReport {
  const where = "cookie-parameter at /paths/~1notes/get/parameters/0";
  return {
    verdict: "blocked",
    items: [
      { area: "metadata", name: r.dryNamed, classification: "supported" },
      item(
        r.dryService,
        "supported",
        "info",
        "external-service-converted",
        "Converts. Source version 2.0, 1 active operation.",
      ),
      item(
        r.dryBlocked,
        "unsupported",
        "blocker",
        "external-service-blocked",
        where,
      ),
    ],
  };
}

const CALL: Seen = { method: "GET", path: `/p105/replies/${RUN.replyId}` };

/** A client that answers as a working candidate does, and records calls. */
function fakeClient(r: ServiceRun, change: Partial<ServiceClient> = {}) {
  const calls: string[] = [];
  const seen: Seen[] = [];
  const successes: { componentType: string; fullName: string }[] = [];
  for (const [type, names] of Object.entries(deployMembers(r)))
    for (const fullName of names)
      successes.push({ componentType: type, fullName });
  const client: ServiceClient = {
    async deploy() {
      calls.push("deploy");
      return { success: true, details: { componentSuccesses: successes } };
    },
    async view() {
      calls.push("view");
      return view(r);
    },
    async flowActive() {
      calls.push("flowActive");
      return true;
    },
    async retrieve() {
      calls.push("retrieve");
      return retrievedZip(r);
    },
    async invoke() {
      calls.push("invoke");
      seen.push(CALL);
      return results(r);
    },
    async dryRun() {
      calls.push("dry-run");
      const report = JSON.stringify(dryReport(r));
      return { exit: 2, report, other: "", note: "" };
    },
    async destroy(types) {
      calls.push("destroy " + JSON.stringify(types));
    },
    ...change,
  };
  return { client, calls, log: { seen: () => [...seen] }, seen };
}

const DESTROY = "destroy " + JSON.stringify(deployMembers(RUN));

test("the step names are the contract's, after the credentials steps", () => {
  assert.deepEqual(externalServiceSteps, [
    "external-services/deploy",
    "external-services/retrieve",
    "external-services/flow-callout",
    "external-services/dry-run",
  ]);
  const oauth = requiredCoverage.oauth;
  const at = oauth.indexOf(externalServiceSteps[0]!);
  assert.ok(at > 0, "listed in the oauth gate");
  assert.deepEqual(
    oauth.slice(at, at + externalServiceSteps.length),
    externalServiceSteps,
  );
  assert.equal(oauth[at - 1], "credentials/python-hidden");
  assert.equal(requiredCoverage.data.includes(externalServiceSteps[0]!), false);
});

test("names follow the developer name rule and markers differ", () => {
  const rule = /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/;
  const run = serviceRun("0f1e2d3c4b5a");
  for (const [key, name] of Object.entries(run))
    if (key !== "marker") assert.match(name, rule, key);
  assert.match(run.marker, /^p105value[0-9a-f]{16}$/);
  assert.notEqual(serviceRun("x").marker, run.marker);
});

test("XML escaping round-trips the document, Go's references included", () => {
  const doc = replyDocument();
  assert.ok(doc.includes("\n  "), "the document is indented");
  assert.equal(unescapeXml(escapeXml(doc)), doc);
  assert.equal(unescapeXml(goEscape(doc + "\t\r'<>&")), doc + "\t\r'<>&");
  assert.equal(unescapeXml("&amp;lt;"), "&lt;", "decoded once");
});

test("the bundle: a credential on the listener, the registration, the flow", () => {
  const files = serviceFiles(RUN, ENDPOINT);
  assert.deepEqual(Object.keys(files), [
    `namedCredentials/${RUN.named}.namedCredential`,
    servicePath(RUN.service),
    `flows/${RUN.flow}.flow`,
  ]);
  const named = parseXml(Object.values(files)[0]!);
  const text = (n: typeof named, name: string) =>
    n.children.find((c) => c.name === name)?.text;
  assert.equal(text(named, "endpoint"), ENDPOINT);
  assert.equal(text(named, "protocol"), "NoAuthentication");
  const service = parseXml(files[servicePath(RUN.service)]!);
  assert.equal(text(service, "namedCredential"), RUN.named);
  assert.equal(unescapeXml(text(service, "schema")!), replyDocument());
  const flow = parseXml(flowFile(RUN));
  assert.equal(flow.name, "Flow");
  const call = flow.children.find((c) => c.name === "actionCalls")!;
  assert.equal(text(call, "actionName"), `${RUN.service}.getReply`);
  assert.equal(text(call, "actionType"), "externalService");
  assert.ok(
    flowFile(RUN).includes(`<apexClass>${replyClass(RUN)}</apexClass>`),
  );
  assert.equal(replyClass(RUN), "ExternalService__P105_Replies_abc123_Reply");
});

test("the dry run bundle holds the marker only as a document value", () => {
  const zip = dryRunZip(RUN);
  const names = zipNames(zip).filter((n) => n !== "package.xml");
  const holding = names.filter((n) => zipEntry(zip, n)?.includes(MARKER));
  assert.deepEqual(holding, [
    servicePath(RUN.dryService),
    servicePath(RUN.dryBlocked),
  ]);
});

test("a retrieve with the document byte for byte passes", () => {
  checkRetrieved(retrievedZip(RUN), RUN);
});

test("a changed document, an inactive operation or a missing entry fails", () => {
  const compact = JSON.stringify(JSON.parse(replyDocument()));
  assert.throws(
    () => checkRetrieved(retrievedZip(RUN, compact), RUN),
    /byte for byte/,
  );
  const inactive = retrievedZip(RUN, replyDocument(), false);
  assert.throws(() => checkRetrieved(inactive, RUN));
  const other = serviceRun("zzz999", MARKER);
  assert.throws(() => checkRetrieved(retrievedZip(other), RUN), /retrieved:/);
});

test("the Setup view needs the active operation and its typed output", () => {
  checkView(view(RUN), RUN);
  assert.throws(() => checkView({ ...view(RUN), sourceVersion: "3.2.0" }, RUN));
  const inactive = view(RUN);
  inactive.operations[0]!.active = false;
  assert.throws(() => checkView(inactive, RUN));
});

test("the listener answers one reply and refuses everything else", () => {
  const ok = listenerAnswer("GET", "/p105/replies/r1");
  assert.deepEqual(ok, { status: 200, body: '{"words":"hello r1"}' });
  for (const [method, url] of [
    ["POST", "/p105/replies/r1"],
    ["GET", "/p105/replies/"],
    ["GET", "/p105/replies/r1?x=1"],
    ["GET", "/other/r1"],
  ])
    assert.equal(listenerAnswer(method!, url!).status, 404, `${method} ${url}`);
});

test("the listener keeps the method and path of each request", async () => {
  const listener = await startListener("127.0.0.1");
  try {
    assert.match(listener.url, /^http:\/\/127\.0\.0\.1:\d+$/);
    const answer = await fetch(listener.url + "/p105/replies/r7", {
      headers: { "X-Note": "not kept" },
    });
    assert.equal(answer.status, 200);
    assert.deepEqual(await answer.json(), { words: "hello r7" });
    const missing = await fetch(listener.url + "/nowhere", { method: "PUT" });
    assert.equal(missing.status, 404);
    await missing.arrayBuffer();
    assert.deepEqual(listener.seen(), [
      { method: "GET", path: "/p105/replies/r7" },
      { method: "PUT", path: "/nowhere" },
    ]);
  } finally {
    await listener.close();
  }
});

test("exactly one call on the expected path passes", () => {
  checkCalls([CALL], RUN);
  assert.throws(() => checkCalls([], RUN), /exactly one/);
  assert.throws(() => checkCalls([CALL, CALL], RUN), /exactly one/);
  const post = { ...CALL, method: "POST" };
  assert.throws(() => checkCalls([post], RUN), /exactly one/);
});

test("the invocation needs the listener's words and the 200", () => {
  checkInvocation(results(RUN), RUN);
  assert.throws(() => checkInvocation(results(RUN, "hello"), RUN), /words/);
  const failed = [{ ...results(RUN)[0]!, isSuccess: false }];
  failed[0]!.errors = [{ statusCode: "CALLOUT_FAILED" }] as any;
  assert.throws(() => checkInvocation(failed, RUN), /CALLOUT_FAILED/);
  assert.throws(() => checkInvocation([], RUN), /one result/);
});

test("the dry run needs each registration's own code", () => {
  checkDryRun(dryReport(RUN), RUN);
  const ready = { ...dryReport(RUN), verdict: "ready" };
  assert.throws(() => checkDryRun(ready, RUN));
  const noCode = dryReport(RUN);
  noCode.items[1] = { ...noCode.items[1]!, code: "" };
  assert.throws(() => checkDryRun(noCode, RUN));
  const elsewhere = dryReport(RUN);
  elsewhere.items[2] = { ...elsewhere.items[2]!, message: "not at the place" };
  assert.throws(() => checkDryRun(elsewhere, RUN), /code and place/);
});

test("a refused invocation reports its codes, never its messages", () => {
  const body = [{ errors: [{ statusCode: "CALLOUT_FAILED", message: "x" }] }];
  const one = { errorCode: "ERROR_HTTP_400", message: JSON.stringify(body) };
  assert.equal(refusalCodes(one), "ERROR_HTTP_400 CALLOUT_FAILED");
  const many = { errorCode: "MULTIPLE_API_ERRORS", data: [...body, ...body] };
  assert.equal(
    refusalCodes(many),
    "MULTIPLE_API_ERRORS CALLOUT_FAILED CALLOUT_FAILED",
  );
  assert.equal(refusalCodes(new Error("some text")), "failed");
});

test("the journey passes every step, then cleans up once", async () => {
  const { client, calls, log } = fakeClient(RUN);
  const passed: string[] = [];
  await serviceJourney(client, RUN, ENDPOINT, log, (s) => passed.push(s));
  assert.deepEqual(passed, ["deploy", "retrieve", "flow-callout", "dry-run"]);
  assert.deepEqual(calls, [
    "deploy",
    "view",
    "flowActive",
    "retrieve",
    "invoke",
    "dry-run",
    DESTROY,
  ]);
});

test("the cleanup runs when the deploy fails", async () => {
  const { client, calls, log } = fakeClient(RUN);
  client.deploy = async () => {
    calls.push("deploy");
    return { success: false, errorMessage: "refused" };
  };
  const passed: string[] = [];
  await assert.rejects(
    serviceJourney(client, RUN, ENDPOINT, log, (s) => passed.push(s)),
    /deploy: "refused"/,
  );
  assert.deepEqual(passed, []);
  assert.deepEqual(calls, ["deploy", DESTROY]);
});

test("a second call or a call before the flow fails the step", async () => {
  const twice = fakeClient(RUN);
  const invoke = twice.client.invoke;
  twice.client.invoke = async (flow, inputs) => {
    twice.seen.push(CALL);
    return invoke(flow, inputs);
  };
  const passed: string[] = [];
  const push = (s: string) => passed.push(s);
  await assert.rejects(
    serviceJourney(twice.client, RUN, ENDPOINT, twice.log, push),
    /exactly one/,
  );
  assert.deepEqual(passed, ["deploy", "retrieve"]);
  assert.equal(twice.calls.at(-1), DESTROY);
  const early = fakeClient(RUN);
  early.seen.push(CALL);
  await assert.rejects(
    serviceJourney(early.client, RUN, ENDPOINT, early.log, () => {}),
    /before the flow runs/,
  );
});

test("a marker in the dry run's output fails and still cleans up", async () => {
  const { client, calls, log } = fakeClient(RUN, {
    dryRun: async () => ({
      exit: 2,
      report: JSON.stringify(dryReport(RUN)),
      other: `in ${MARKER}`,
      note: "",
    }),
  });
  await assert.rejects(
    serviceJourney(client, RUN, ENDPOINT, log, () => {}),
    /quotes a value/,
  );
  assert.equal(calls.at(-1), DESTROY);
});
