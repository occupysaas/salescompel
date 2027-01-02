import assert from "node:assert/strict";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { sfAs } from "./candidate-permissions.ts";
import { metadataJsforce } from "./candidate-metadata-jsforce.ts";
import { validationRuleFlows } from "./candidate-validation-rules-steps.ts";
import { orderFlows } from "./candidate-order-steps.ts";
import { rollupFlows } from "./candidate-rollup-steps.ts";
import { flowFlows } from "./candidate-flow-steps.ts";
import { assignmentFlows } from "./candidate-assignment-steps.ts";
import { workflowFlows } from "./candidate-workflow-steps.ts";
import { processFlows } from "./candidate-process-steps.ts";
import { credentialFlows } from "./candidate-credentials-steps.ts";
import { externalServiceFlows } from "./candidate-external-services-steps.ts";
import { outboundMessageFlows } from "./candidate-outbound-message-steps.ts";
import {
  FIXTURE,
  OBJECT,
  assertRetrievedContains,
  describeFails,
  destroy,
  emptyProject,
  cleanupMembers,
  projectCopy,
  storedProblems,
  walk,
} from "./candidate-metadata-support.ts";
import { packageXml } from "./metadata-zip.ts";
import { writeFileSync } from "node:fs";

type Options = Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv };
type Row = Record<string, any>;

export async function metadataFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token);
  const alias = "p35-" + c.runId;
  const env = { ...o.sfEnv, SF_ACCESS_TOKEN: token };
  const sf = (args: string[], cwd: string) =>
    sfAs(
      c,
      env,
      args,
      { prefix: "Metadata", stage: "cli", check: args.slice(0, 3).join("-") },
      cwd,
    );
  const target = ["--target-org", alias, "--api-version", "65.0"];
  const deploy = (cwd: string, ...more: string[]) =>
    sf(
      [
        "project",
        "deploy",
        "start",
        "--source-dir",
        "force-app",
        ...target,
        "--wait",
        "5",
        ...more,
      ],
      cwd,
    );
  const records = async () =>
    (await conn.query<{ Id: string }>(`SELECT Id FROM ${OBJECT}`)).records;
  const typeRows = async () =>
    (
      await conn.query<Row>(
        `SELECT Id, DeveloperName, Name, SobjectType, IsActive FROM RecordType WHERE SobjectType = '${OBJECT}'`,
      )
    ).records;
  const setCount = async () =>
    (
      await conn.query(
        "SELECT Id FROM PermissionSet WHERE Name = 'Compat_P35_PS'",
      )
    ).totalSize;
  const wipe = async () => {
    // Records go first: a record type in use can't be deleted.
    const rows = await records().catch(() => []);
    for (const row of rows) await conn.sobject(OBJECT).destroy(row.Id);
    for (const members of cleanupMembers) await destroy(conn, members);
  };
  const sourceFiles = (result: Row) =>
    (result.json.result?.files ?? []) as Row[];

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
    await wipe(); // leftovers of an earlier interrupted run

    // metadata/cli-dry-run: succeeds and changes nothing.
    const dry = await deploy(projectCopy(c.scratch, "p35-dry"), "--dry-run");
    assert.equal(dry.exit, 0, "dry run exits 0");
    assert.equal(dry.json.result?.success, true);
    assert.equal(dry.json.result?.checkOnly, true);
    await describeFails(conn, OBJECT);
    assert.equal(await setCount(), 0);
    o.passed("cli-dry-run", "metadata");

    // metadata/cli-deploy: ignoreWarnings stays false, so a stored
    // component's Info problem must not fail the deploy (D35-07).
    const real = await deploy(projectCopy(c.scratch, "p35-deploy"));
    assert.equal(real.exit, 0, "deploy exits 0 with ignoreWarnings=false");
    assert.equal(real.json.result?.status, "Succeeded");
    assert.equal(real.json.result?.success, true);
    const files = sourceFiles(real);
    assert.ok(files.length > 0, "files[] lists the components");
    assert.deepEqual(
      files.filter((f) => f.state === "Failed"),
      [],
    );
    const made = files.find(
      (f) => f.type === "CustomObject" && f.fullName === OBJECT,
    );
    assert.equal(made?.state, "Created");
    // Where the CLI shows the stored text, it must be an Info problem.
    for (const p of storedProblems(real.json))
      assert.equal(p.problemType, "Info");
    await assertDeployed();
    o.passed("cli-deploy", "metadata");

    // metadata/cli-retrieve: every deployed file comes back, containing what was deployed.
    const manifest = join(FIXTURE, "manifest/package.xml");
    const back = emptyProject(c.scratch, "p35-retrieve");
    const got = await sf(
      [
        "project",
        "retrieve",
        "start",
        "--manifest",
        manifest,
        ...target,
        "--wait",
        "5",
      ],
      back,
    );
    assert.equal(got.exit, 0, "retrieve exits 0");
    assertRetrievedContains(FIXTURE, back);
    // A wildcard on a type with nothing stored returns nothing and no message.
    const none = emptyProject(c.scratch, "p35-translations");
    const wild = join(none, "package.xml");
    writeFileSync(wild, packageXml({ Translations: ["*"] }));
    const empty = await sf(
      [
        "project",
        "retrieve",
        "start",
        "--manifest",
        wild,
        ...target,
        "--wait",
        "5",
      ],
      none,
    );
    assert.equal(empty.exit, 0);
    assert.deepEqual(walk(join(none, "force-app")), []);
    assert.ok(!JSON.stringify(empty.json).includes("not available"));
    // A type SalesCompel has never heard of succeeds with no files.
    const unknown = emptyProject(c.scratch, "p35-unknown");
    const unknownManifest = join(unknown, "package.xml");
    writeFileSync(unknownManifest, packageXml({ ApexClass: ["*"] }));
    const missingType = await sf(
      [
        "project",
        "retrieve",
        "start",
        "--manifest",
        unknownManifest,
        ...target,
        "--wait",
        "5",
      ],
      unknown,
    );
    assert.equal(missingType.exit, 0);
    assert.deepEqual(walk(join(unknown, "force-app")), []);
    o.passed("cli-retrieve", "metadata");

    // metadata/python-record-type: the object and its record type still exist.
    const [type] = await typeRows();
    const py = await pythonProbe(c, token, "--record-types", {
      COMPAT_PROBE_BODY: JSON.stringify({
        object: OBJECT,
        recordType: type!.Id,
        invalid: "012000000000099AAA",
      }),
    });
    assert.equal(
      py.plain.RecordTypeId,
      type!.Id,
      "omitted RecordTypeId takes the profile default",
    );
    assert.equal(py.chosen.RecordTypeId, type!.Id);
    assert.equal(py.refusal.type, "SalesforceMalformedRequest");
    assert.equal(
      py.refusal.content[0].errorCode,
      "INVALID_CROSS_REFERENCE_KEY",
    );
    assert.deepEqual(py.refusal.content[0].fields, ["RecordTypeId"]);
    o.passed("python-record-type", "metadata");

    // Back to nothing, then metadata/rest-deploy: the same deploy over REST.
    await wipe();
    await describeFails(conn, OBJECT);
    const rest = projectCopy(c.scratch, "p35-rest");
    const set = await sf(
      ["config", "set", "org-metadata-rest-deploy=true"],
      rest,
    );
    assert.equal(set.exit, 0);
    const viaRest = await deploy(rest);
    assert.equal(viaRest.exit, 0, "REST deploy exits 0");
    assert.equal(viaRest.json.result?.status, "Succeeded");
    assert.deepEqual(
      sourceFiles(viaRest).filter((f) => f.state === "Failed"),
      [],
    );
    await assertDeployed();
    o.passed("rest-deploy", "metadata");
    await wipe();

    // metadata/cli-failed-deploy: nothing from the package exists afterwards.
    const failed = await deploy(
      projectCopy(c.scratch, "p35-bad", join(FIXTURE, "bad")),
    );
    assert.equal(failed.exit, 1, "failed deploy exits 1");
    assert.ok(
      JSON.stringify(failed.json).includes(
        "Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'",
      ),
      "the observed problem text",
    );
    const account = await conn.sobject("Account").describe();
    const names = account.fields.map((f) => f.name);
    assert.ok(
      !names.includes("Compat_P35_Good__c") &&
        !names.includes("Compat_P35_Bad__c"),
    );
    await assert.rejects(
      Promise.resolve(
        conn.query("SELECT Compat_P35_Good__c FROM Account LIMIT 1"),
      ),
    );
    o.passed("cli-failed-deploy", "metadata");

    await metadataJsforce(c, o);
  }, wipe);
  // validation-rules/enforced (Plan 62) runs after the metadata steps.
  await validationRuleFlows(c, o);
  // rollup-summary/calculated (Plan 63) runs after the validation rules.
  await rollupFlows(c, o);
  // flows/* (Plan 66) run after the roll-ups.
  await flowFlows(c, o);
  await orderFlows(c, o);
  // assignment/* (Plan 76) run after the order step.
  await assignmentFlows(c, o);
  // workflow/rule (Plan 73) runs after the assignment steps.
  await workflowFlows(c, o);
  // process/rule (Plan 74) runs after the workflow step.
  await processFlows(c, o);
  // credentials/* (Plan 104) run after the process step.
  await credentialFlows(c, o);
  // external-services/* (Plan 105) run after the credentials steps.
  await externalServiceFlows(c, o);
  // outbound-messages/* (Plan 98) run after the external service steps.
  await outboundMessageFlows(c, o);

  async function assertDeployed() {
    const d = await conn.sobject(OBJECT).describe();
    const field = (n: string) => d.fields.find((f) => f.name === n);
    assert.equal(field("Compat_P35_Txt__c")?.type, "string");
    assert.equal(field("Compat_P35_Txt__c")?.length, 80);
    assert.deepEqual(
      field("Compat_P35_Pick__c")
        ?.picklistValues?.map((v) => v.value)
        .sort(),
      ["Alpha", "Beta"],
    );
    assert.ok(field("RecordTypeId"), "RecordTypeId appears with a record type");
    assert.ok(
      (d.recordTypeInfos as Row[]).some(
        (r) => r.developerName === "Compat_P35_RT",
      ),
    );
    const types = await typeRows();
    assert.equal(types.length, 1);
    assert.equal(types[0]!.DeveloperName, "Compat_P35_RT");
    assert.equal(types[0]!.IsActive, true);
    assert.equal(await setCount(), 1);
    const set = await conn.query<Row>(
      "SELECT Id FROM PermissionSet WHERE Name = 'Compat_P35_PS'",
    );
    const grants = await conn.query<Row>(
      `SELECT Field FROM FieldPermissions WHERE ParentId = '${set.records[0]!.Id}'`,
    );
    assert.ok(
      grants.records.some((g) => g.Field === `${OBJECT}.Compat_P35_Txt__c`),
    );
    const layouts = await (conn as Connection).request<Row>(
      `/services/data/v65.0/sobjects/${OBJECT}/describe/layouts`,
    );
    assert.ok(JSON.stringify(layouts).includes("Compat_P35_Txt__c"));
    assert.equal((await records()).length, 0);
  }
}
