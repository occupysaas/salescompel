// Plan 104 acceptance: Named and External Credentials through an unmodified
// JSforce connection, the import dry run and simple-salesforce. The legacy
// credential carries a synthetic marker password, new for every run; every
// check compares against it and reports only whether it was found, never what
// held it. Registered as credentials/<name> in the oauth group, after the
// metadata steps. Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { firstLine } from "./candidate-dry-run.ts";
import {
  deployAndWait,
  destroy,
  list,
  parseXml,
  zipNames,
  type Node,
} from "./candidate-metadata-support.ts";
import { zipEntry } from "./candidate-validation-rules-steps.ts";
import { deployZip, storedZip, wrap, type Members } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const credentialSteps = [
  "credentials/deploy",
  "credentials/retrieve",
  "credentials/dry-run",
  "credentials/python-hidden",
];

const API = "/services/data/v65.0";
const PRINCIPAL = "Main";
const SECURED_URL = "https://api.example.com/v1";
const LEGACY_URL = "https://legacy.example.com";
const LEGACY_FIELDS = [
  "namedCredentialType",
  "endpoint",
  "principalType",
  "protocol",
];

type Row = Record<string, any>;

/** The names and the marker password of one run. */
export interface CredentialRun {
  marker: string;
  legacy: string;
  secured: string;
  external: string;
  dryLegacy: string;
  dryBare: string;
  dryExternal: string;
  dryRefused: string;
}

/** A synthetic password, new for every run; it is never printed. */
export const newMarker = () => `marker-${randomBytes(16).toString("hex")}`;

/** A run's credential names from its suffix (letters and digits only). */
export function credentialRun(
  suffix: string,
  marker = newMarker(),
): CredentialRun {
  return {
    marker,
    legacy: `P104_Legacy_${suffix}`,
    secured: `P104_Secured_${suffix}`,
    external: `P104_External_${suffix}`,
    dryLegacy: `P104_DryLegacy_${suffix}`,
    dryBare: `P104_DryBare_${suffix}`,
    dryExternal: `P104_DryExternal_${suffix}`,
    dryRefused: `P104_DryRefused_${suffix}`,
  };
}

const namedPath = (name: string) => `namedCredentials/${name}.namedCredential`;
const externalPath = (name: string) =>
  `externalCredentials/${name}.externalCredential`;

/** A Legacy Password credential, with a password element when one is given. */
function legacyFile(label: string, password?: string) {
  const secret = password ? `<password>${password}</password>` : "";
  return wrap(
    "NamedCredential",
    `<endpoint>${LEGACY_URL}</endpoint><label>${label}</label><namedCredentialType>Legacy</namedCredentialType>${secret}<principalType>NamedUser</principalType><protocol>Password</protocol><username>p104-user</username>`,
  );
}

/** A Basic External Credential with one named principal. */
const externalFile = (label: string) =>
  wrap(
    "ExternalCredential",
    `<authenticationProtocol>Basic</authenticationProtocol><externalCredentialParameters><parameterName>${PRINCIPAL}</parameterName><parameterType>NamedPrincipal</parameterType><sequenceNumber>1</sequenceNumber></externalCredentialParameters><label>${label}</label>`,
  );

/** A SecuredEndpoint credential that authenticates through external. */
const securedFile = (label: string, external: string) =>
  wrap(
    "NamedCredential",
    `<allowMergeFieldsInBody>false</allowMergeFieldsInBody><allowMergeFieldsInHeader>false</allowMergeFieldsInHeader><calloutStatus>Enabled</calloutStatus><generateAuthorizationHeader>true</generateAuthorizationHeader><label>${label}</label><namedCredentialParameters><parameterName>Url</parameterName><parameterType>Url</parameterType><parameterValue>${SECURED_URL}</parameterValue></namedCredentialParameters><namedCredentialParameters><externalCredential>${external}</externalCredential><parameterName>ExternalCredential</parameterName><parameterType>Authentication</parameterType></namedCredentialParameters><namedCredentialType>SecuredEndpoint</namedCredentialType>`,
  );

/** A credential of a kind SalesCompel refuses (spec, "Metadata"). */
const refusedFile = (label: string) =>
  wrap(
    "NamedCredential",
    `<label>${label}</label><namedCredentialType>PrivateEndpoint</namedCredentialType>`,
  );

export const deployMembers = (r: CredentialRun): Members => ({
  ExternalCredential: [r.external],
  NamedCredential: [r.legacy, r.secured],
});

/** The deploy bundle: the three kinds, the legacy one with the marker. */
export function credentialFiles(r: CredentialRun): Record<string, string> {
  return {
    [externalPath(r.external)]: externalFile("P104 External"),
    [namedPath(r.secured)]: securedFile("P104 Secured", r.external),
    [namedPath(r.legacy)]: legacyFile("P104 Legacy", r.marker),
  };
}

/**
 * The dry run's bundle (D104-11): a legacy credential with the marker, one
 * without its password, a Basic External Credential with a principal and a
 * refused kind.
 */
export function dryRunZip(r: CredentialRun): Buffer {
  const members: Members = {
    ExternalCredential: [r.dryExternal],
    NamedCredential: [r.dryLegacy, r.dryBare, r.dryRefused],
  };
  return deployZip(members, {
    [externalPath(r.dryExternal)]: externalFile("P104 Dry External"),
    [namedPath(r.dryLegacy)]: legacyFile("P104 Dry Legacy", r.marker),
    [namedPath(r.dryBare)]: legacyFile("P104 Dry Bare"),
    [namedPath(r.dryRefused)]: refusedFile("P104 Dry Refused"),
  });
}

/**
 * Where a zip holds marker: "(zip bytes)" for its raw bytes, then the name of
 * each entry whose stored or inflated content holds it.
 */
export function markerEntries(zip: Buffer, marker: string): string[] {
  const found = zip.includes(marker) ? ["(zip bytes)"] : [];
  for (const name of zipNames(zip))
    if (zipEntry(zip, name)?.includes(marker)) found.push(name);
  return found;
}

const childText = (n: Node, name: string) =>
  n.children.find((c) => c.name === name)?.text.trim();
const anywhere = (n: Node, name: string): boolean =>
  n.name === name || n.children.some((c) => anywhere(c, name));
const fieldsOf = (p: Node) =>
  Object.fromEntries(p.children.map((c) => [c.name, c.text.trim()]));
const params = (n: Node, element: string) =>
  n.children.filter((c) => c.name === element).map(fieldsOf);
const itemText = (i: DryItem) =>
  [i.classification, i.severity, i.code ?? ""].join(" ");
const componentId = (s: Row) => `${s.componentType}/${s.fullName}`;

/**
 * Checks a retrieve of the deploy bundle: no entry holds the marker, every
 * entry parses, and each credential came back with its kept fields and
 * without a password element.
 */
export function checkRetrieved(zip: Buffer, r: CredentialRun) {
  const leaks = markerEntries(zip, r.marker);
  assert.deepEqual(leaks, [], "retrieved entries that hold the marker");
  const entries = zipNames(zip);
  for (const entry of entries.filter((e) => !e.endsWith("/")))
    assert.doesNotThrow(
      () => parseXml(zipEntry(zip, entry) ?? ""),
      "parses: " + entry,
    );
  const read = (path: string) => {
    const found = entries.find((e) => e === path || e.endsWith("/" + path));
    assert.ok(found, "retrieved: " + path);
    return parseXml(zipEntry(zip, found) ?? "");
  };
  const legacy = read(namedPath(r.legacy));
  assert.equal(legacy.name, "NamedCredential");
  assert.equal(anywhere(legacy, "password"), false, "no password element");
  assert.deepEqual(
    LEGACY_FIELDS.map((f) => childText(legacy, f)),
    ["Legacy", LEGACY_URL, "NamedUser", "Password"],
  );
  const secured = read(namedPath(r.secured));
  assert.equal(childText(secured, "namedCredentialType"), "SecuredEndpoint");
  const kept = params(secured, "namedCredentialParameters");
  assert.ok(
    kept.some(
      (p) => p.parameterType === "Url" && p.parameterValue === SECURED_URL,
    ),
    "the Url parameter",
  );
  assert.ok(
    kept.some(
      (p) =>
        p.parameterType === "Authentication" &&
        p.externalCredential === r.external,
    ),
    "the Authentication parameter",
  );
  const external = read(externalPath(r.external));
  assert.equal(childText(external, "authenticationProtocol"), "Basic");
  assert.ok(
    params(external, "externalCredentialParameters").some(
      (p) =>
        p.parameterType === "NamedPrincipal" && p.parameterName === PRINCIPAL,
    ),
    "the named principal",
  );
}

export interface DryItem {
  area?: string;
  type?: string;
  name?: string;
  classification?: string;
  severity?: string;
  code?: string;
}
export interface DryReport {
  verdict: string;
  items: DryItem[];
}

/** The dry run's items for each credential of dryRunZip (D104-11). */
export function checkDryRun(report: DryReport, r: CredentialRun) {
  const of = (name: string) => {
    const mine = report.items.filter((i) => i.area === "metadata");
    return mine.filter((i) => i.name === name).map(itemText);
  };
  assert.equal(report.verdict, "blocked", "a refused part blocks");
  assert.deepEqual(of(r.dryRefused), [
    "unsupported blocker credential-part-unsupported",
  ]);
  const needed = ["supported warning credential-secrets-needed"];
  assert.deepEqual(of(r.dryBare), needed, "a legacy one without password");
  assert.deepEqual(of(r.dryExternal), needed, "a Basic one with a principal");
  const legacy = of(r.dryLegacy);
  assert.ok(legacy.length > 0, "the legacy credential with a password");
  for (const item of legacy)
    assert.doesNotMatch(item, /credential-|blocker/, "with a password");
}

const REFUSED = {
  query: { refused: true, status: 400, errorCode: "INVALID_TYPE" },
  describe: { refused: true, status: 404, errorCode: "NOT_FOUND" },
};

/** The probe's answer: no sObject and no marker in SOQL or describe. */
export function checkProbe(p: Row) {
  assert.equal(p.error, undefined, "the probe failed: " + p.error);
  assert.deepEqual(p, {
    NamedCredential: REFUSED,
    ExternalCredential: REFUSED,
    listed: [],
    markerSeen: false,
  });
}

export interface DeployOutcome {
  success: boolean;
  errorMessage?: string | null;
  details?: { componentSuccesses?: unknown; componentFailures?: unknown };
}
export interface DryRunOutput {
  exit: number | null;
  /** report.json as written, "" when absent. */
  report: string;
  /** Everything else the command wrote: report.md, stdout and stderr. */
  other: string;
  /** stderr's first line, redacted (firstLine). */
  note: string;
}
/** The calls the steps make; the unit tests pass a fake. */
export interface CredentialClient {
  deploy(zip: Buffer): Promise<DeployOutcome>;
  view(
    kind: "namedCredentials" | "externalCredentials",
    name: string,
  ): Promise<Row>;
  retrieve(types: Members): Promise<{ zip: Buffer; rest: string }>;
  dryRun(metadata: Buffer): Promise<DryRunOutput>;
  probe(marker: string): Promise<Row>;
  destroy(types: Members): Promise<void>;
}

/** The four steps, then the cleanup, which also runs when a step failed. */
export async function credentialJourney(
  client: CredentialClient,
  r: CredentialRun,
  passed: (step: string) => void,
) {
  const members = deployMembers(r);
  const hidden = (value: unknown, what: string) =>
    assert.equal(JSON.stringify(value).includes(r.marker), false, what);
  const cleanup = () => client.destroy(members);
  await withReportCleanup(async () => {
    // credentials/deploy: the three kinds in one bundle; the legacy password
    // is stored as a secret and never answered.
    const bundle = deployZip(members, credentialFiles(r));
    const result = await client.deploy(bundle);
    hidden(result, "the deploy result holds the marker");
    const why = result.details?.componentFailures ?? result.errorMessage;
    assert.equal(result.success, true, "deploy: " + JSON.stringify(why));
    const successes = result.details?.componentSuccesses as Row[] | undefined;
    const applied = list(successes).map(componentId);
    for (const [type, names] of Object.entries(members))
      for (const name of names)
        assert.ok(applied.includes(`${type}/${name}`), "deployed: " + name);
    const legacy = await client.view("namedCredentials", r.legacy);
    hidden(legacy, "the legacy credential's Setup answer holds the marker");
    assert.deepEqual([legacy.kind, legacy.protocol], ["Legacy", "Password"]);
    assert.ok(
      legacy.secrets?.some((s: Row) => s.name === "Password" && s.set),
      "the password is stored",
    );
    const external = await client.view("externalCredentials", r.external);
    hidden(external, "the External Credential's Setup answer holds it");
    const principals = external.principals?.map((p: Row) => p.name);
    assert.deepEqual(principals, [PRINCIPAL]);
    passed("deploy");

    // credentials/retrieve: generated without secrets (D104-25).
    const back = await client.retrieve(members);
    assert.equal(back.rest.includes(r.marker), false, "retrieve result");
    checkRetrieved(back.zip, r);
    passed("retrieve");

    // credentials/dry-run: the D104-11 codes, without a key.
    const dry = await client.dryRun(dryRunZip(r));
    hidden([dry.report, dry.other], "the dry run's output holds the marker");
    assert.equal(dry.exit, 2, `dry run exit ${dry.exit}: ${dry.note}`);
    checkDryRun(JSON.parse(dry.report) as DryReport, r);
    passed("dry-run");

    // credentials/python-hidden: no sObject to read them through.
    checkProbe(await client.probe(r.marker));
    passed("python-hidden");
  }, cleanup);
}

/** `salescompel import dry-run` of metadata with one small Account file. */
export async function dryRun(
  c: GateContext,
  metadata: Buffer,
): Promise<DryRunOutput> {
  const dir = await mkdtemp(join(c.scratch, "p104-dry-run-"));
  try {
    const zip = join(dir, "metadata.zip");
    const inputs = join(dir, "inputs.zip");
    const out = join(dir, "report");
    await writeFile(zip, metadata);
    const csv = "Id,Name\n001000000000001AAA,P104 Dry Run\n";
    await writeFile(inputs, storedZip({ "Account.csv": csv }));
    let stdout = "";
    let stderr = "";
    const r = await runCommand(
      {
        executable: c.binary,
        argv: [
          "import",
          "dry-run",
          "--tenant",
          c.tenants.first,
          "--out",
          out,
          "--metadata",
          zip,
          inputs,
        ],
        cwd: ROOT,
        env: { ...c.env, MIGRATION_DATABASE_URL: c.database },
        privateOutput: (o, e) => {
          stdout = o;
          stderr = e;
        },
      },
      c.processes,
      "oauth",
    );
    const read = (name: string) =>
      readFile(join(out, name), "utf8").catch(() => "");
    return {
      exit: r.complete ? r.exitCode : null,
      report: await read("report.json"),
      other: [await read("report.md"), stdout, stderr].join("\n"),
      note: firstLine(stderr),
    };
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

/** The steps' calls through the admin's unmodified JSforce connection. */
function jsforceClient(
  c: GateContext,
  conn: Connection,
  token: string,
): CredentialClient {
  return {
    deploy: (zip) => deployAndWait(conn, zip),
    view: (kind, name) =>
      conn.request<Row>(`${API}/candidate/${kind}/${encodeURIComponent(name)}`),
    async retrieve(types) {
      const unpackaged = {
        types: Object.entries(types).map(([name, members]) => ({
          name,
          members,
        })),
        version: "65.0",
      };
      const result = await conn.metadata
        .retrieve({ unpackaged: unpackaged as any })
        .complete();
      assert.equal(result.success, true, "retrieve succeeds");
      const { zipFile, ...rest } = result as Row;
      return {
        zip: Buffer.from(zipFile, "base64"),
        rest: JSON.stringify(rest),
      };
    },
    dryRun: (metadata) => dryRun(c, metadata),
    probe: (marker) =>
      pythonProbe(c, token, "--credentials-hidden", {
        COMPAT_PROBE_BODY: JSON.stringify({ marker }),
      }),
    async destroy(types) {
      await destroy(conn, types);
    },
  };
}

export async function credentialFlows(
  c: GateContext,
  o: { admin: Connection; passed: Passed },
) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const run = credentialRun(c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12));
  await credentialJourney(jsforceClient(c, conn, token), run, (step) =>
    o.passed(step, "credentials"),
  );
}
