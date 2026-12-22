import test from "node:test";
import assert from "node:assert/strict";
import {
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Connection } from "jsforce";
import {
  ROUNDTRIP,
  activeWarning,
  checkActiveWarning,
  checkInactive,
  fixture,
  flowNames,
  flowRoundtrip,
  flowSteps,
  flowViews,
  type Sf,
} from "../src/candidate-flow-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

type Row = Record<string, any>;
const NAME = "Compat_P66_Rt_abc123";
const TARGET = ["--target-org", "p66-test", "--api-version", "65.0"];

test("flows/* are required oauth coverage after the roll-up step", () => {
  assert.deepEqual(flowSteps, [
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
  ]);
  const at = metadataFlowSteps.indexOf("flows/versions-roundtrip");
  assert.equal(metadataFlowSteps[at - 1], "rollup-summary/calculated");
  assert.deepEqual(
    metadataFlowSteps.slice(at, at + flowSteps.length),
    flowSteps,
  );
  for (const step of flowSteps)
    assert.ok(requiredCoverage.oauth.includes(step), step);
});

test("flow names are unique to the run and never read as X-n", () => {
  const a = flowNames("2026-12-15T10:00:00-0a1b2c3d4e5f");
  const b = flowNames("2026-12-15T10:00:00-9f8e7d6c5b4a");
  assert.notEqual(a.roundtrip, b.roundtrip);
  assert.notEqual(a.active, b.active);
  assert.notEqual(a.roundtrip, a.active);
  for (const name of [...Object.values(a), ...Object.values(b)])
    assert.match(name, /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/);
});

test("the fixtures differ where the round trip needs it", () => {
  const [first, changed, replaced] = Object.values(ROUNDTRIP).map(fixture);
  assert.ok(first && changed && replaced);
  assert.ok(!first.equals(changed), "the second deploy of X changes it");
  assert.ok(!first.equals(replaced) && !changed.equals(replaced));
  const ns = '<Flow xmlns="http://soap.sforce.com/2006/04/metadata">';
  const active = fixture("flows/active.flow").toString("utf8");
  for (const file of [first, changed, replaced]) {
    assert.ok(file.toString("utf8").includes(ns));
    assert.ok(!file.toString("utf8").includes("<status>Active</status>"));
  }
  assert.ok(active.includes(ns) && active.includes("<status>Active</status>"));
  const definition = fixture("flowDefinitions/active.flowDefinition");
  const activeNumber = "<activeVersionNumber>1</activeVersionNumber>";
  assert.ok(definition.toString("utf8").includes(activeNumber));
});

/**
 * A stand-in for sf against a server that numbers flow versions. "spec"
 * follows the design; the other modes break one rule each.
 */
function fakeSf(mode: "spec" | "replace-on-bare" | "reformat" | "refuse") {
  const versions: Buffer[] = [];
  const calls: string[][] = [];
  const sf: Sf = async (args) => {
    calls.push(args);
    const at = (flag: string) => args[args.indexOf(flag) + 1]!;
    if (args[1] === "deploy") {
      if (mode === "refuse") return { exit: 1, json: { status: 1 } };
      const flows = join(at("--metadata-dir"), "flows");
      for (const file of readdirSync(flows)) {
        const body = readFileSync(join(flows, file));
        const n = /-(\d+)\.flow$/.exec(file);
        const last = versions.length - 1;
        if (n) {
          versions[Number(n[1]) - 1] = body;
        } else if (mode === "replace-on-bare" && last >= 0) {
          versions[last] = body;
        } else if (!versions[last]?.equals(body)) {
          versions.push(body);
        }
      }
      return { exit: 0, json: { status: 0, result: { status: "Succeeded" } } };
    }
    const manifest = readFileSync(at("--manifest"), "utf8");
    const out = join(at("--target-metadata-dir"), "unpackaged", "flows");
    mkdirSync(out, { recursive: true });
    const members = manifest.matchAll(/<members>([^<]+)<\/members>/g);
    for (const [, member] of members) {
      const n = /-(\d+)$/.exec(member!);
      let body = n ? versions[Number(n[1]) - 1]! : versions.at(-1)!;
      if (mode === "reformat") {
        body = Buffer.from(body.toString("utf8").replace(/\n\s+/g, "\n"));
      }
      writeFileSync(join(out, member + ".flow"), body);
    }
    return { exit: 0, json: { status: 0, result: { success: true } } };
  };
  return { sf, calls };
}

const project = () => mkdtempSync(join(tmpdir(), "p66-"));

test("versions-roundtrip passes when X is version 2 and X-1 the replacement", async () => {
  const { sf, calls } = fakeSf("spec");
  await flowRoundtrip(sf, project(), TARGET, NAME);
  assert.equal(calls.length, 4, "three deploys and one retrieve");
  for (const args of calls.slice(0, 3)) {
    assert.deepEqual(args.slice(0, 4), [
      "project",
      "deploy",
      "start",
      "--metadata-dir",
    ]);
    assert.ok(args.includes("p66-test"));
  }
  assert.ok(calls[3]!.includes("--target-metadata-dir"));
  assert.ok(calls[3]!.includes("--unzip"));
});

test("versions-roundtrip fails on other bytes or a refused deploy", async () => {
  // A bare deploy that rewrote the latest version: X is no longer version 2.
  await assert.rejects(
    flowRoundtrip(fakeSf("replace-on-bare").sf, project(), TARGET, NAME),
    /byte for byte/,
  );
  // The same elements with other white space are not the deployed bytes.
  await assert.rejects(
    flowRoundtrip(fakeSf("reformat").sf, project(), TARGET, NAME),
    /byte for byte/,
  );
  await assert.rejects(
    flowRoundtrip(fakeSf("refuse").sf, project(), TARGET, NAME),
    /exits 0/,
  );
});

const warned = (name: string, patch: Row = {}) => ({
  done: true,
  success: true,
  status: "Succeeded",
  details: {
    componentSuccesses: [
      { componentType: "Flow", fullName: name, problemType: "Info" },
      { componentType: "FlowDefinition", fullName: name, problemType: "Info" },
      {
        componentType: "FlowDefinition",
        fullName: name,
        problemType: "Warning",
        problem: `Version 1 of flow ${name} stays inactive. screens isn't supported in flows yet: screens Welcome.`,
        ...patch,
      },
    ],
  },
});
const stored = (name: string) => ({
  Id: "300000000000001AAA",
  ApiName: name,
  ActiveVersionId: null,
  LatestVersionId: "301000000000001AAA",
  IsActive: false,
});

function deployConn(result: Row, rows: Row[]) {
  const conn = {
    metadata: {
      deploy: async () => ({ id: "0Af000000000001AAA" }),
      checkDeployStatus: async () => result,
    },
    query: async () => ({ records: rows }),
  };
  return conn as unknown as Connection;
}

test("active-warning passes on one Warning and a flow that stays inactive", async () => {
  await activeWarning(deployConn(warned(NAME), [stored(NAME)]), NAME);
});

test("active-warning fails when the flow ran or no Warning came", async () => {
  const running = { ...stored(NAME), ActiveVersionId: "301000000000001AAA" };
  await assert.rejects(
    activeWarning(deployConn(warned(NAME), [running]), NAME),
  );
  const quiet = warned(NAME);
  quiet.details.componentSuccesses.pop();
  assert.throws(() => checkActiveWarning(quiet, NAME), /one Warning/);
  assert.throws(() =>
    checkActiveWarning(warned(NAME, { componentType: "Flow" }), NAME),
  );
  assert.throws(() =>
    checkActiveWarning({ ...warned(NAME), success: false }, NAME),
  );
  assert.throws(() => checkInactive([], NAME));
  assert.throws(() =>
    checkInactive([{ ...stored(NAME), IsActive: true }], NAME),
  );
});

const def = {
  Id: "300000000000002AAA",
  ApiName: NAME,
  ActiveVersionId: null,
  LatestVersionId: "301000000000003AAA",
  VersionNumber: 2,
};
const versions = [
  {
    Id: "301000000000003AAA",
    FlowDefinitionViewId: def.Id,
    VersionNumber: 2,
    Status: "Draft",
  },
  {
    Id: "301000000000002AAA",
    FlowDefinitionViewId: def.Id,
    VersionNumber: 1,
    Status: "Draft",
  },
];
const described = (fields: string[], patch: Row = {}) => ({
  queryable: true,
  createable: false,
  updateable: false,
  deletable: false,
  retrieveable: false,
  fields,
  ...patch,
});
const probe = (patch: Row = {}) => ({
  definitions: [{ Id: def.Id, ApiName: NAME, ActiveVersionId: null }],
  versions: versions.map((v) => ({ ...v })),
  describe: {
    FlowDefinitionView: described(["Id", "ApiName", "ActiveVersionId"]),
    FlowVersionView: described(["Id", "FlowDefinitionViewId"], patch),
  },
});

/** Answers the filtered queries; the unfiltered one as told. */
function viewsConn(unfiltered: "refused" | "answered", rows = versions) {
  const filtered = `WHERE FlowDefinitionViewId = '${def.Id}'`;
  const query = async (soql: string) => {
    if (soql.includes("FROM FlowDefinitionView")) return { records: [def] };
    if (soql.includes(filtered)) return { records: rows };
    if (unfiltered === "answered") return { records: rows };
    const refusal = new Error("a filter on a reified column is required");
    throw Object.assign(refusal, { errorCode: "MALFORMED_QUERY" });
  };
  return { query } as unknown as Connection;
}

test("views passes on filtered answers and a refused unfiltered query", async () => {
  const asked: string[] = [];
  await flowViews(viewsConn("refused"), NAME, async (apiName) => {
    asked.push(apiName);
    return probe();
  });
  assert.deepEqual(asked, [NAME]);
});

test("views fails when the unfiltered query answers or a view is writable", async () => {
  const python = async () => probe();
  await assert.rejects(
    flowViews(viewsConn("answered"), NAME, python),
    /unfiltered FlowVersionView query is refused/,
  );
  const writable = async () => probe({ createable: true });
  await assert.rejects(flowViews(viewsConn("refused"), NAME, writable));
  const running = [{ ...versions[0]!, Status: "Active" }, versions[1]!];
  await assert.rejects(flowViews(viewsConn("refused", running), NAME, python));
});
