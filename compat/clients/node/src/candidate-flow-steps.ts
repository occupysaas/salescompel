// Plan 66 acceptance: flows are stored and versioned (flows/run-autolaunched,
// in candidate-flow-run-steps.ts, runs one: Plan 67), registered as
// flows/<name> in the oauth group after the roll-up step. Design:
// docs/superpowers/specs/2026-12-14-plan-66-flow-storage-activation-design.md
// ("Deploy", "Retrieve", "SOQL: FlowDefinitionView and FlowVersionView").
// Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, sep } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { sfAs } from "./candidate-permissions.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import {
  deployAndWait,
  destroy,
  emptyProject,
  list,
  walk,
} from "./candidate-metadata-support.ts";
import { deployZip, packageXml, type Members } from "./metadata-zip.ts";
import { flowBeforeSave } from "./candidate-before-save-steps.ts";
import { flowAfterSave } from "./candidate-after-save-steps.ts";
import { flowCustomError } from "./candidate-custom-error-steps.ts";
import { flowScheduledPath } from "./candidate-scheduled-steps.ts";
import { flowFailureLog, flowSubflowEmail } from "./candidate-subflow-steps.ts";
import { flowRunAutolaunched } from "./candidate-flow-run-steps.ts";
import { flowScreenRun } from "./candidate-screen-flow-steps.ts";
import { ROOT } from "./versions.ts";

export const flowSteps = [
  "flows/versions-roundtrip",
  "flows/active-warning",
  "flows/views",
  "flows/run-autolaunched",
  "flows/before-save",
  "flows/after-save",
  "flows/custom-error",
  "flows/scheduled-path",
  "flows/subflow-email",
  "flows/failure-log",
  "flows/screen-run",
];

export const FLOW_FIXTURES = join(ROOT, "compat/fixtures/plan-66");
export const fixture = (file: string) =>
  readFileSync(join(FLOW_FIXTURES, file));

/** The three files of the round trip: two of X, then one of X-1. */
export const ROUNDTRIP = {
  first: "flows/roundtrip-1.flow",
  changed: "flows/roundtrip-2.flow",
  replaced: "flows/roundtrip-replace-1.flow",
};

type Row = Record<string, any>;
export type Sf = (
  args: string[],
  cwd: string,
) => Promise<{ exit: number | null; json: Row }>;

/**
 * Flow API names unique to the run, so a rerun against a kept tenant starts
 * at version 1. Letters, digits and single underscores; no "-n" ending.
 */
export function flowNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return {
    roundtrip: `Compat_P66_Rt_${suffix}`,
    active: `Compat_P66_Act_${suffix}`,
  };
}

/** A metadata-format folder: package.xml plus the files, under dir. */
export function mdapiDir(
  dir: string,
  types: Members,
  files: Record<string, Buffer>,
) {
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "package.xml"), packageXml(types));
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, path)), { recursive: true });
    writeFileSync(join(dir, path), body);
  }
  return dir;
}

const slashed = (path: string) => "/" + path.split(sep).join("/");

/** The one file a metadata-format retrieve wrote at <any prefix>/path. */
export function retrievedFile(dir: string, path: string) {
  const wanted = "/" + path;
  const found = walk(dir).filter((p) => slashed(p).endsWith(wanted));
  assert.ok(found.length <= 1, "one retrieved file for " + path);
  return found[0] === undefined ? undefined : readFileSync(found[0]);
}

export function sameBytes(got: Buffer | undefined, want: Buffer, what: string) {
  assert.ok(got, what + " is retrieved");
  assert.ok(got.equals(want), what + " comes back byte for byte");
}

/**
 * flows/versions-roundtrip through sf in metadata format, so no client
 * conversion touches the bytes. X twice (the second a changed label) gives
 * versions 1 and 2; X-1 then replaces the inactive version 1 (Deploy). X
 * retrieves the latest version, 2; X-1 retrieves version 1 (Retrieve).
 */
export async function flowRoundtrip(
  sf: Sf,
  project: string,
  target: string[],
  name: string,
) {
  const deploy = async (label: string, member: string, file: string) => {
    const dir = mdapiDir(
      join(project, label),
      { Flow: [member] },
      { [`flows/${member}.flow`]: fixture(file) },
    );
    const r = await sf(
      [
        "project",
        "deploy",
        "start",
        "--metadata-dir",
        dir,
        ...target,
        "--wait",
        "5",
      ],
      project,
    );
    assert.equal(r.exit, 0, label + " exits 0");
    assert.equal(r.json.result?.status, "Succeeded", label + " succeeds");
  };
  await deploy("p66-deploy-1", name, ROUNDTRIP.first);
  await deploy("p66-deploy-2", name, ROUNDTRIP.changed);
  await deploy("p66-deploy-3", name + "-1", ROUNDTRIP.replaced);

  const manifest = join(project, "p66-retrieve.xml");
  writeFileSync(manifest, packageXml({ Flow: [name, name + "-1"] }));
  const out = join(project, "p66-retrieved");
  mkdirSync(out, { recursive: true });
  const got = await sf(
    [
      "project",
      "retrieve",
      "start",
      "--manifest",
      manifest,
      "--target-metadata-dir",
      out,
      "--unzip",
      ...target,
      "--wait",
      "5",
    ],
    project,
  );
  assert.equal(got.exit, 0, "retrieve exits 0");
  sameBytes(
    retrievedFile(out, `flows/${name}.flow`),
    fixture(ROUNDTRIP.changed),
    name + " (the latest version)",
  );
  sameBytes(
    retrievedFile(out, `flows/${name}-1.flow`),
    fixture(ROUNDTRIP.replaced),
    name + "-1",
  );
}

/** A declared-active deploy succeeds with one Warning, on the definition (D2). */
export function checkActiveWarning(result: Row, name: string) {
  assert.equal(result.success, true, "the deploy succeeds");
  assert.equal(result.status, "Succeeded");
  assert.deepEqual(list(result.details?.componentFailures), []);
  const successes = list<Row>(result.details?.componentSuccesses);
  const warnings = successes.filter((m) => m.problemType === "Warning");
  assert.equal(warnings.length, 1, "one Warning");
  assert.equal(warnings[0]!.componentType, "FlowDefinition");
  assert.equal(warnings[0]!.fullName, name);
  const problem = String(warnings[0]!.problem);
  const text = `Version 1 of flow ${name} stays inactive.`;
  assert.ok(problem.includes(text), "the Warning: " + problem);
  // The fixture declares an autolaunched flow, which still cannot have a screen.
  assert.ok(
    problem.includes("screens Welcome"),
    "names the screen: " + problem,
  );
}

/** The flow is stored and nothing runs. */
export function checkInactive(rows: Row[], name: string) {
  assert.equal(rows.length, 1, "one FlowDefinitionView row");
  assert.equal(rows[0]!.ApiName, name);
  assert.equal(rows[0]!.ActiveVersionId, null, "no version is active");
  assert.equal(rows[0]!.IsActive, false);
  assert.ok(rows[0]!.LatestVersionId, "version 1 is stored");
}

/** flows/active-warning: Active in the flow and in its definition, refused. */
export async function activeWarning(conn: Connection, name: string) {
  const flowFile = fixture("flows/active.flow").toString("utf8");
  const definition = fixture("flowDefinitions/active.flowDefinition");
  const zip = deployZip(
    { Flow: [name], FlowDefinition: [name] },
    {
      [`flows/${name}.flow`]: flowFile,
      [`flowDefinitions/${name}.flowDefinition`]: definition.toString("utf8"),
    },
  );
  checkActiveWarning(await deployAndWait(conn, zip), name);
  const rows = await conn.query<Row>(
    `SELECT Id, ApiName, ActiveVersionId, LatestVersionId, IsActive FROM FlowDefinitionView WHERE ApiName = '${name}'`,
  );
  checkInactive(rows.records, name);
}

/** The definition and its versions after the round trip: 1 and 2, none running. */
export function checkViews(def: Row, versions: Row[], name: string) {
  assert.equal(def.ApiName, name);
  assert.equal(def.ActiveVersionId, null, "no version is active");
  assert.equal(Number(def.VersionNumber), 2, "the latest version is 2");
  const sorted = [...versions].sort(
    (a, b) => Number(a.VersionNumber) - Number(b.VersionNumber),
  );
  const numbers = sorted.map((v) => Number(v.VersionNumber));
  assert.deepEqual(numbers, [1, 2], "versions 1 and 2");
  for (const v of sorted) {
    assert.equal(v.Status, "Draft", "no version runs");
    assert.equal(v.FlowDefinitionViewId, def.Id);
  }
  assert.equal(def.LatestVersionId, sorted[1]!.Id);
}

const notWritable = ["createable", "updateable", "deletable", "retrieveable"];

/** What the Python probe read through simple-salesforce (probe.py --flow-views). */
export function checkPythonViews(py: Row, def: Row, versions: Row[]) {
  assert.equal(py.error, undefined, "the probe raised nothing");
  assert.deepEqual(
    py.definitions.map((d: Row) => [d.Id, d.ActiveVersionId]),
    [[def.Id, null]],
  );
  assert.deepEqual(
    py.versions.map((v: Row) => v.Id).sort(),
    versions.map((v) => v.Id).sort(),
  );
  for (const view of ["FlowDefinitionView", "FlowVersionView"]) {
    const d = py.describe[view];
    assert.equal(d.queryable, true, view + " is queryable");
    for (const flag of notWritable)
      assert.equal(d[flag], false, `${view} ${flag}`);
  }
  const definitionFields: string[] = py.describe.FlowDefinitionView.fields;
  const versionFields: string[] = py.describe.FlowVersionView.fields;
  assert.ok(definitionFields.includes("ActiveVersionId"));
  assert.ok(versionFields.includes("FlowDefinitionViewId"));
}

/**
 * flows/views: both views answer a filtered query, through JSforce and
 * Python; FlowVersionView without a filter on a reified column is refused.
 */
export async function flowViews(
  conn: Connection,
  name: string,
  python: (apiName: string) => Promise<Row>,
) {
  const defs = await conn.query<Row>(
    `SELECT Id, ApiName, ActiveVersionId, LatestVersionId, VersionNumber FROM FlowDefinitionView WHERE ApiName = '${name}'`,
  );
  assert.equal(defs.records.length, 1, "one FlowDefinitionView row");
  const def = defs.records[0]!;
  const versions = (
    await conn.query<Row>(
      `SELECT Id, FlowDefinitionViewId, VersionNumber, Status FROM FlowVersionView WHERE FlowDefinitionViewId = '${def.Id}'`,
    )
  ).records;
  checkViews(def, versions, name);
  await assert.rejects(
    Promise.resolve(conn.query("SELECT Id FROM FlowVersionView")),
    { errorCode: "MALFORMED_QUERY" },
    "an unfiltered FlowVersionView query is refused",
  );
  checkPythonViews(await python(name), def, versions);
}

interface Options {
  admin: Connection;
  passed: Passed;
  sfEnv: NodeJS.ProcessEnv;
}

/** flows/*: the round trip, the refused activation, then the views. */
export async function flowFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const names = flowNames(c.runId);
  const alias = "p66-" + c.runId;
  const env = { ...o.sfEnv, SF_ACCESS_TOKEN: token };
  const sf: Sf = (args, cwd) =>
    sfAs(
      c,
      env,
      args,
      { prefix: "Flows", stage: "cli", check: args.slice(0, 3).join("-") },
      cwd,
    );
  const target = ["--target-org", alias, "--api-version", "65.0"];
  const python = (apiName: string) => {
    const body = JSON.stringify({ apiName });
    return pythonProbe(c, token, "--flow-views", { COMPAT_PROBE_BODY: body });
  };
  const wipe = async () => {
    await destroy(conn, {
      FlowDefinition: [names.active],
      Flow: [names.roundtrip, names.active],
    });
  };
  await withReportCleanup(async () => {
    const login = await sf(
      [
        "org",
        "login",
        "access-token",
        "--instance-url",
        c.url,
        "--alias",
        alias,
        "--no-prompt",
      ],
      c.scratch,
    );
    assert.equal(login.exit, 0);
    const project = emptyProject(c.scratch, "p66-flows");
    await flowRoundtrip(sf, project, target, names.roundtrip);
    o.passed("versions-roundtrip", "flows");
    await activeWarning(conn, names.active);
    o.passed("active-warning", "flows");
    await flowViews(conn, names.roundtrip, python);
    o.passed("views", "flows");
  }, wipe);
  await flowRunAutolaunched(c, o);
  await flowBeforeSave(c, o);
  await flowAfterSave(c, o);
  await flowCustomError(c, o);
  await flowScheduledPath(c, o);
  await flowSubflowEmail(c, o);
  await flowFailureLog(c, o);
  await flowScreenRun(c, o);
}
