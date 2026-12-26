import assert from "node:assert/strict";
import test from "node:test";
import { crc32, deflateRawSync } from "node:zlib";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import {
  checkDryRun,
  checkProbe,
  checkRetrieved,
  credentialFiles,
  credentialJourney,
  credentialRun,
  credentialSteps,
  deployMembers,
  markerEntries,
  type CredentialClient,
  type CredentialRun,
  type DryItem,
  type DryReport,
} from "../src/candidate-credentials-steps.ts";
import { packageXml, storedZip } from "../src/metadata-zip.ts";

// A fixed synthetic marker, so a deflated entry's bytes are the same each run.
const MARKER = "marker-0123456789abcdef0123456789abcdef";
const RUN = credentialRun("abc123", MARKER);

/** A zip whose entries are deflated, as a server may write a retrieve. */
function deflatedZip(files: Record<string, string>): Buffer {
  const parts: Buffer[] = [];
  const central: Buffer[] = [];
  let offset = 0;
  for (const [path, text] of Object.entries(files)) {
    const name = Buffer.from(path);
    const raw = Buffer.from(text);
    const data = deflateRawSync(raw);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(8, 8);
    local.writeUInt32LE(crc32(raw), 14);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(raw.length, 22);
    local.writeUInt16LE(name.length, 26);
    const entry = Buffer.alloc(46);
    entry.writeUInt32LE(0x02014b50, 0);
    entry.writeUInt16LE(20, 4);
    entry.writeUInt16LE(20, 6);
    entry.writeUInt16LE(8, 10);
    entry.writeUInt32LE(crc32(raw), 16);
    entry.writeUInt32LE(data.length, 20);
    entry.writeUInt32LE(raw.length, 24);
    entry.writeUInt16LE(name.length, 28);
    entry.writeUInt32LE(offset, 42);
    parts.push(local, name, data);
    central.push(entry, name);
    offset += local.length + name.length + data.length;
  }
  const directory = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(central.length / 2, 8);
  end.writeUInt16LE(central.length / 2, 10);
  end.writeUInt32LE(directory.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, directory, end]);
}

/** What a retrieve of the deploy bundle answers: the files, no password. */
function retrievedFiles(r: CredentialRun, marker = "") {
  const files: Record<string, string> = {
    "unpackaged/package.xml": packageXml(deployMembers(r)),
  };
  for (const [path, text] of Object.entries(credentialFiles({ ...r, marker })))
    files["unpackaged/" + path] = text;
  return files;
}

const item = (name: string, c: string, s: string, code = ""): DryItem => ({
  area: "metadata",
  type: "NamedCredential",
  name,
  classification: c,
  severity: s,
  code,
});

function dryReport(r: CredentialRun): DryReport {
  return {
    verdict: "blocked",
    items: [
      item(
        r.dryRefused,
        "unsupported",
        "blocker",
        "credential-part-unsupported",
      ),
      item(r.dryBare, "supported", "warning", "credential-secrets-needed"),
      item(r.dryExternal, "supported", "warning", "credential-secrets-needed"),
      item(r.dryLegacy, "supported", "info"),
      { area: "data", type: "Object", name: "Account", severity: "info" },
    ],
  };
}

const REFUSED = {
  query: { refused: true, status: 400, errorCode: "INVALID_TYPE" },
  describe: { refused: true, status: 404, errorCode: "NOT_FOUND" },
};
const PROBE = {
  NamedCredential: REFUSED,
  ExternalCredential: REFUSED,
  listed: [],
  markerSeen: false,
};

/** A client that answers as a working candidate does, and records calls. */
function fakeClient(r: CredentialRun, change: Partial<CredentialClient> = {}) {
  const calls: string[] = [];
  const successes: { componentType: string; fullName: string }[] = [];
  for (const [type, names] of Object.entries(deployMembers(r)))
    for (const fullName of names)
      successes.push({ componentType: type, fullName });
  const client: CredentialClient = {
    async deploy() {
      calls.push("deploy");
      return { success: true, details: { componentSuccesses: successes } };
    },
    async view(kind, name) {
      calls.push("view " + kind);
      if (kind === "namedCredentials")
        return {
          name,
          kind: "Legacy",
          protocol: "Password",
          secrets: [{ name: "Password", set: true }],
        };
      return { name, principals: [{ name: "Main", secrets: [] }] };
    },
    async retrieve() {
      calls.push("retrieve");
      return { zip: deflatedZip(retrievedFiles(r)), rest: "{}" };
    },
    async dryRun() {
      calls.push("dry-run");
      const report = JSON.stringify(dryReport(r));
      return { exit: 2, report, other: "", note: "" };
    },
    async probe() {
      calls.push("probe");
      return PROBE;
    },
    async destroy(types) {
      calls.push("destroy " + JSON.stringify(types));
    },
    ...change,
  };
  return { client, calls };
}

const DESTROY = "destroy " + JSON.stringify(deployMembers(RUN));

test("the step names are the contract's, in run order", () => {
  assert.deepEqual(credentialSteps, [
    "credentials/deploy",
    "credentials/retrieve",
    "credentials/dry-run",
    "credentials/python-hidden",
  ]);
  const oauth = requiredCoverage.oauth;
  const at = oauth.indexOf(credentialSteps[0]!);
  assert.ok(at > 0, "listed in the oauth gate");
  assert.deepEqual(
    oauth.slice(at, at + credentialSteps.length),
    credentialSteps,
  );
  assert.equal(oauth[at - 1], "process/rule", "after the metadata steps");
  assert.equal(requiredCoverage.data.includes(credentialSteps[0]!), false);
});

test("names follow the credential name rule and markers differ", () => {
  const rule = /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/;
  const run = credentialRun("0f1e2d3c4b5a");
  for (const [key, name] of Object.entries(run))
    if (key !== "marker") assert.match(name, rule, key);
  assert.match(run.marker, /^marker-[0-9a-f]{32}$/);
  assert.notEqual(credentialRun("x").marker, run.marker);
});

test("only the legacy file of the bundle carries the marker", () => {
  const files = credentialFiles(RUN);
  const holding = Object.keys(files).filter((p) => files[p]!.includes(MARKER));
  assert.deepEqual(holding, [`namedCredentials/${RUN.legacy}.namedCredential`]);
  assert.ok(files[holding[0]!]!.includes(`<password>${MARKER}</password>`));
});

test("markerEntries finds the marker in stored and deflated entries", () => {
  const files = { "a/b.namedCredential": `<x>${MARKER}</x>`, "c.xml": "<y/>" };
  assert.deepEqual(markerEntries(storedZip(files), MARKER), [
    "(zip bytes)",
    "a/b.namedCredential",
  ]);
  const deflated = deflatedZip({ ...files, "a/b.namedCredential": "<x/>" });
  assert.deepEqual(markerEntries(deflated, MARKER), []);
  const hidden = deflatedZip(files);
  assert.equal(hidden.includes(MARKER), false, "not in the raw bytes");
  assert.deepEqual(markerEntries(hidden, MARKER), ["a/b.namedCredential"]);
});

test("a retrieve of the bundle without a secret passes", () => {
  checkRetrieved(deflatedZip(retrievedFiles(RUN)), RUN);
  checkRetrieved(storedZip(retrievedFiles(RUN)), RUN);
});

test("a retrieved entry that holds the marker fails, also deflated", () => {
  const leaked = deflatedZip(retrievedFiles(RUN, MARKER));
  assert.throws(() => checkRetrieved(leaked, RUN), /hold the marker/);
  const files = retrievedFiles(RUN);
  files["unpackaged/package.xml"] += `<!-- ${MARKER} -->`;
  assert.throws(() => checkRetrieved(deflatedZip(files), RUN), /marker/);
});

test("a password element fails even without the marker", () => {
  const other = retrievedFiles(RUN, "some-other-password");
  assert.throws(() => checkRetrieved(storedZip(other), RUN), /no password/);
});

test("a missing credential or an unreadable entry fails the retrieve", () => {
  const files = retrievedFiles(RUN);
  for (const path of Object.keys(files))
    if (path.endsWith(".externalCredential")) delete files[path];
  assert.throws(() => checkRetrieved(storedZip(files), RUN), /retrieved:/);
  const broken = { ...retrievedFiles(RUN), "unpackaged/x.xml": "<a/><b/>" };
  assert.throws(() => checkRetrieved(storedZip(broken), RUN), /parses:/);
});

test("the dry run needs each credential's own code", () => {
  checkDryRun(dryReport(RUN), RUN);
  const noCode = dryReport(RUN);
  noCode.items[1] = item(RUN.dryBare, "supported", "info");
  assert.throws(() => checkDryRun(noCode, RUN));
  const flagged = dryReport(RUN);
  flagged.items[3] = item(
    RUN.dryLegacy,
    "supported",
    "warning",
    "credential-secrets-needed",
  );
  assert.throws(() => checkDryRun(flagged, RUN), /with a password/);
  const ready = { ...dryReport(RUN), verdict: "ready" };
  assert.throws(() => checkDryRun(ready, RUN));
});

test("the probe must see refusals, no credential object and no marker", () => {
  checkProbe(PROBE);
  assert.throws(() => checkProbe({ ...PROBE, markerSeen: true }));
  assert.throws(() => checkProbe({ ...PROBE, listed: ["NamedCredential"] }));
  const query = { refused: false };
  const answered = { ...PROBE, NamedCredential: { ...REFUSED, query } };
  assert.throws(() => checkProbe(answered));
  assert.throws(
    () => checkProbe({ error: "SalesforceExpiredSession" }),
    /probe failed/,
  );
});

test("the journey passes every step, then cleans up once", async () => {
  const { client, calls } = fakeClient(RUN);
  const passed: string[] = [];
  await credentialJourney(client, RUN, (step) => passed.push(step));
  assert.deepEqual(passed, ["deploy", "retrieve", "dry-run", "python-hidden"]);
  assert.deepEqual(calls, [
    "deploy",
    "view namedCredentials",
    "view externalCredentials",
    "retrieve",
    "dry-run",
    "probe",
    DESTROY,
  ]);
});

test("the cleanup runs when the deploy fails", async () => {
  const { client, calls } = fakeClient(RUN, {
    deploy: async () => {
      throw new Error("deploy refused");
    },
  });
  const passed: string[] = [];
  await assert.rejects(
    credentialJourney(client, RUN, (step) => passed.push(step)),
    /deploy refused/,
  );
  assert.deepEqual(passed, []);
  assert.deepEqual(calls, [DESTROY]);
});

test("a retrieve holding the marker fails the step and still cleans up", async () => {
  const { client, calls } = fakeClient(RUN);
  client.retrieve = async () => ({
    zip: deflatedZip(retrievedFiles(RUN, MARKER)),
    rest: "{}",
  });
  const passed: string[] = [];
  await assert.rejects(
    credentialJourney(client, RUN, (step) => passed.push(step)),
    /hold the marker/,
  );
  assert.deepEqual(passed, ["deploy"]);
  assert.equal(calls.at(-1), DESTROY);
});

test("a marker in a Setup answer or the dry run's output fails", async () => {
  const { client } = fakeClient(RUN, {
    view: async () => ({ secrets: [{ name: "Password", value: MARKER }] }),
  });
  await assert.rejects(
    credentialJourney(client, RUN, () => {}),
    /Setup answer/,
  );
  const dry = fakeClient(RUN, {
    dryRun: async () => ({
      exit: 2,
      report: JSON.stringify(dryReport(RUN)),
      other: MARKER,
      note: "",
    }),
  });
  await assert.rejects(
    credentialJourney(dry.client, RUN, () => {}),
    /dry run/,
  );
  assert.equal(dry.calls.at(-1), DESTROY);
});

test("a failed cleanup is reported with the step's failure", async () => {
  const { client } = fakeClient(RUN, {
    probe: async () => ({ ...PROBE, markerSeen: true }),
    destroy: async () => {
      throw new Error("cleanup refused");
    },
  });
  await assert.rejects(
    credentialJourney(client, RUN, () => {}),
    (e) => {
      assert.ok(e instanceof AggregateError);
      assert.equal(e.errors.length, 2);
      assert.match(String(e.errors[1]), /cleanup refused/);
      return true;
    },
  );
});
