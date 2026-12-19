// Plan 76 acceptance: Lead assignment rules through unmodified clients,
// registered as assignment/<name> in the oauth group after the order step.
// Plan: docs/superpowers/plans/2026-12-17-plan-76-lead-assignment-rules.md
// (Task 11; D76-03, D76-05, D76-09, D76-10, D76-13). Everything runs against
// the candidate, never Salesforce.
import assert from "node:assert/strict";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  retainPrincipal,
  retainUser,
  type OwnerCommand,
} from "./candidate-oauth-worker-provision.ts";
import { sfAs } from "./candidate-permissions.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import {
  bulkBase,
  bulkHttp,
  JOB_DEADLINE_MS,
  type BulkHttp,
} from "./candidate-bulk-support.ts";
import {
  deployAndWait,
  destroy,
  emptyProject,
  list,
} from "./candidate-metadata-support.ts";
import { retrievedFile, sameBytes, type Sf } from "./candidate-flow-steps.ts";
import { storedZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const assignmentSteps = [
  "assignment/deploy-retrieve",
  "assignment/rest-header",
  "assignment/bulk-rule-id",
  "assignment/queue-warning",
];

export const ASSIGNMENT_FIXTURES = join(ROOT, "compat/fixtures/plan-76");
export const RULES_PATH = "assignmentRules/Lead.assignmentRules";
export const QUEUE_FILE = "queue/" + RULES_PATH;
export const assignmentFixture = (file: string) =>
  readFileSync(join(ASSIGNMENT_FIXTURES, file));

/** The REST header that chooses whether an assignment rule runs (D76-09). */
export const HEADER = "Sforce-Auto-Assign";
/** An AssignmentRule-shaped ID that names no rule. */
export const UNKNOWN_RULE_ID = "01Q" + "0".repeat(12) + "AAA";

type Row = Record<string, any>;

/** Rule names and a Company value unique to the run. */
export function assignmentNames(runId: string) {
  const suffix = runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  return {
    rule: `Compat_P76_${suffix}`,
    queueRule: `Compat_P76_Q_${suffix}`,
    company: `Compat P76 ${suffix}`,
  };
}
export type AssignmentNames = ReturnType<typeof assignmentNames>;

const escapes: Record<string, string> = {
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
  '"': "&quot;",
  "'": "&apos;",
};
export const xmlText = (value: string) =>
  value.replace(/[&<>"']/g, (ch) => escapes[ch]!);

/** A fixture with each {{KEY}} replaced by its XML-escaped value; none may stay. */
export function fillRules(
  template: Buffer | string,
  values: Record<string, string>,
): Buffer {
  let text = template.toString();
  for (const [key, value] of Object.entries(values))
    text = text.replaceAll(`{{${key}}}`, xmlText(value));
  assert.ok(!/\{\{[A-Z_]+\}\}/.test(text), "every placeholder is filled");
  return Buffer.from(text, "utf8");
}

const ACTIVE = "<active>true</active>";
const INACTIVE = "<active>false</active>";

/** The same file with every rule declared inactive. */
export function inactiveRules(file: Buffer): Buffer {
  const text = file.toString("utf8");
  return Buffer.from(text.replaceAll(ACTIVE, INACTIVE), "utf8");
}

/** The header for no rule (false), the active rule (true) or one rule's ID. */
export function autoAssign(choice: boolean | string): Record<string, string> {
  if (choice === true) return { [HEADER]: "TRUE" };
  if (choice === false) return { [HEADER]: "FALSE" };
  return { [HEADER]: choice };
}

/** A metadata zip of the fixture package.xml and one Lead rules file. */
export const rulesZip = (file: Buffer) =>
  storedZip({
    "package.xml": assignmentFixture("package.xml"),
    [RULES_PATH]: file,
  });

/** The one AssignmentRule named name, a Lead rule in the given state; its ID. */
export function checkRule(rows: Row[], name: string, active: boolean) {
  const found = rows.filter((r) => r.Name === name);
  assert.equal(found.length, 1, "one AssignmentRule named " + name);
  const row = found[0]!;
  assert.equal(row.Active, active, `${name} is ${active ? "" : "in"}active`);
  assert.equal(row.SobjectType, "Lead");
  assert.match(String(row.Id), /^01Q[A-Za-z0-9]{12}([A-Za-z0-9]{3})?$/);
  return row.Id as string;
}

/** Every row is owned by owner. */
export function checkOwners(rows: Row[], owner: string, what: string) {
  assert.ok(rows.length > 0, what + ": rows to check");
  for (const row of rows) assert.equal(row.OwnerId, owner, what);
}

/** Sforce-Auto-Assign: FALSE leaves the running user as the owner. */
export function checkUnassigned(row: Row, assignee: string) {
  assert.ok(row.CreatedById, "the creator is known");
  assert.equal(row.OwnerId, row.CreatedById, "FALSE keeps the running user");
  assert.notEqual(row.OwnerId, assignee, "FALSE runs no rule");
}

/** A declared-active queue rule deploys with one Warning and stays inactive (D76-05). */
export function checkQueueWarning(result: Row, name: string) {
  assert.equal(result.success, true, "the deploy succeeds");
  assert.equal(result.status, "Succeeded");
  assert.deepEqual(list(result.details?.componentFailures), []);
  const successes = list<Row>(result.details?.componentSuccesses);
  const warnings = successes.filter((m) => m.problemType === "Warning");
  assert.equal(warnings.length, 1, "one Warning");
  assert.equal(warnings[0]!.componentType, "AssignmentRules");
  assert.equal(warnings[0]!.fullName, "Lead");
  const problem = String(warnings[0]!.problem);
  const text = `Assignment rule ${name} was stored inactive:`;
  assert.ok(problem.includes(text), "the Warning: " + problem);
  assert.ok(problem.includes("(queue-unsupported)"), "the reason code");
}

/** An unknown assignmentRuleId refuses the job at creation (O1, D76-10). */
export function checkInvalidJob(r: { status: number; json?: any }, id: string) {
  assert.equal(r.status, 400, "an unknown rule ID is refused");
  assert.ok(Array.isArray(r.json) && r.json.length === 1, "one error");
  assert.equal(r.json[0].errorCode, "INVALIDJOB");
  const message = `InvalidJob : Invalid assignment rule id: ${id}`;
  assert.equal(r.json[0].message, message);
}

/** What probe.py --assign-header-false read through simple-salesforce. */
export function checkPythonOwner(py: Row, assignee: string) {
  assert.equal(py.error, undefined, "the probe raised nothing");
  assert.ok(py.ownerId, "the probe read an owner");
  assert.equal(py.ownerId, py.createdById, "FALSE keeps the running user");
  assert.notEqual(py.ownerId, assignee, "FALSE runs no rule");
  assert.equal(py.deleted, true, "the probe deleted its Lead");
}

export async function assignmentRules(conn: Connection) {
  const rows = await conn.query<Row>(
    "SELECT Id, Name, Active, SobjectType FROM AssignmentRule",
  );
  return rows.records;
}

/**
 * assignment/deploy-retrieve: sf deploys the active rule in metadata format,
 * retrieve gives the same bytes back, and SOQL shows the rule active.
 */
export async function deployRetrieve(
  sf: Sf,
  conn: Connection,
  project: string,
  target: string[],
  file: Buffer,
  name: string,
) {
  const dir = join(project, "p76-deploy");
  mkdirSync(join(dir, "assignmentRules"), { recursive: true });
  writeFileSync(join(dir, "package.xml"), assignmentFixture("package.xml"));
  writeFileSync(join(dir, RULES_PATH), file);
  const deploy = ["project", "deploy", "start", "--metadata-dir", dir];
  const r = await sf([...deploy, ...target, "--wait", "5"], project);
  assert.equal(r.exit, 0, "the deploy exits 0");
  assert.equal(r.json.result?.status, "Succeeded", "the deploy succeeds");

  const manifest = join(project, "p76-retrieve.xml");
  writeFileSync(manifest, assignmentFixture("package.xml"));
  const out = join(project, "p76-retrieved");
  mkdirSync(out, { recursive: true });
  const retrieve = ["project", "retrieve", "start", "--manifest", manifest];
  const into = ["--target-metadata-dir", out, "--unzip"];
  const got = await sf(
    [...retrieve, ...into, ...target, "--wait", "5"],
    project,
  );
  assert.equal(got.exit, 0, "the retrieve exits 0");
  sameBytes(retrievedFile(out, RULES_PATH), file, "Lead.assignmentRules");
  return checkRule(await assignmentRules(conn), name, true);
}

/**
 * assignment/rest-header: no header runs the active rule, FALSE runs none,
 * the rule's ID runs it (D76-09); simple-salesforce sends FALSE too.
 */
export async function restHeader(
  conn: Connection,
  names: AssignmentNames,
  assignee: string,
  ruleId: string,
  python: () => Promise<Row>,
  leads: string[],
) {
  const create = async (tag: string, headers?: Record<string, string>) => {
    const record = {
      LastName: `${names.company} ${tag}`,
      Company: names.company,
    };
    const options = headers ? { headers } : {};
    const r = await conn.sobject("Lead").create(record, options);
    assert.ok(r.success && r.id, tag + " Lead is created");
    leads.push(r.id);
    const rows = await conn.query<Row>(
      `SELECT Id, OwnerId, CreatedById FROM Lead WHERE Id = '${r.id}'`,
    );
    assert.equal(rows.records.length, 1, tag + " Lead is read");
    return rows.records[0]!;
  };
  checkOwners([await create("default")], assignee, "no header assigns");
  checkUnassigned(await create("false", autoAssign(false)), assignee);
  const byId = await create("rule", autoAssign(ruleId));
  checkOwners([byId], assignee, "the rule's ID assigns");
  checkPythonOwner(await python(), assignee);
}

/** assignment/bulk-rule-id: three Leads inserted with the rule's ID, then an unknown ID. */
export async function bulkRuleId(
  conn: Connection,
  http: BulkHttp,
  names: AssignmentNames,
  assignee: string,
  ruleId: string,
  leads: string[],
) {
  const input = [1, 2, 3].map((i) => ({
    LastName: `${names.company} bulk ${i}`,
    Company: names.company,
  }));
  const done = await conn.bulk2.loadAndWaitForResults({
    object: "Lead",
    operation: "insert",
    assignmentRuleId: ruleId,
    input,
    pollTimeout: JOB_DEADLINE_MS,
    pollInterval: 500,
  });
  assert.equal(done.failedResults.length, 0, "no row fails");
  assert.equal(done.unprocessedRecords.length, 0, "every row is processed");
  assert.equal(done.successfulResults.length, input.length);
  const ids = done.successfulResults.map((r) => r.sf__Id as string);
  leads.push(...ids);
  const rows = await conn.query<Row>(
    `SELECT Id, OwnerId FROM Lead WHERE Id IN ('${ids.join("','")}')`,
  );
  assert.equal(rows.records.length, input.length, "the inserted Leads");
  checkOwners(rows.records, assignee, "the Bulk rows are assigned");
  const refused = await http("POST", `${bulkBase}/ingest`, {
    object: "Lead",
    operation: "insert",
    assignmentRuleId: UNKNOWN_RULE_ID,
  });
  checkInvalidJob(refused, UNKNOWN_RULE_ID);
}

/** assignment/queue-warning: the queue file deploys with a Warning, inactive. */
export async function queueWarning(conn: Connection, names: AssignmentNames) {
  const file = fillRules(assignmentFixture(QUEUE_FILE), {
    RULE: names.queueRule,
    COMPANY: names.company,
  });
  const result = await deployAndWait(conn, rulesZip(file));
  checkQueueWarning(result, names.queueRule);
  checkRule(await assignmentRules(conn), names.queueRule, false);
}

interface Options {
  admin: Connection;
  passed: Passed;
  sfEnv: NodeJS.ProcessEnv;
  password: string;
  command: OwnerCommand;
}

/** The second active user, a Standard User who can read Lead (D76-13). */
async function assigneeUser(c: GateContext, o: Options) {
  const username = `p76-${c.runId}-assignee@example.invalid`;
  const id = await o.command(["user", "create"], {
    SALESCOMPEL_TENANT: c.tenants.first,
    SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: o.password,
    SALESCOMPEL_PROFILE: "Standard User",
    SALESCOMPEL_ROLE: "",
  });
  await retainPrincipal(c, "users", id);
  await retainUser(c, id, username, c.tenants.first);
  return { id, username };
}

/** assignment/*: deploy and retrieve, the header, Bulk, then the queue file. */
export async function assignmentFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const names = assignmentNames(c.runId);
  const alias = "p76-" + c.runId;
  const env = { ...o.sfEnv, SF_ACCESS_TOKEN: token };
  const sf: Sf = (args, cwd) => {
    const check = args.slice(0, 3).join("-");
    const label = { prefix: "Assignment", stage: "cli", check };
    return sfAs(c, env, args, label, cwd);
  };
  const http = bulkHttp(c, token);
  const target = ["--target-org", alias, "--api-version", "65.0"];
  const assignee = await assigneeUser(c, o);
  const values = { RULE: names.rule, COMPANY: names.company };
  const file = fillRules(assignmentFixture(RULES_PATH), {
    ...values,
    ASSIGNEE: assignee.username,
  });
  const leads: string[] = [];
  const python = () => {
    const body = JSON.stringify({
      company: names.company,
      lastName: names.company + " python",
    });
    return pythonProbe(c, token, "--assign-header-false", {
      COMPAT_PROBE_BODY: body,
    });
  };
  const wipe = async () => {
    const rows = await conn.query<Row>(
      `SELECT Id FROM Lead WHERE Company = '${names.company}'`,
    );
    const found = rows.records.map((r) => r.Id as string);
    for (const id of new Set([...leads, ...found]))
      await conn.sobject("Lead").destroy(id);
    // An active rule can't be deleted: every rule goes inactive first.
    const off = await deployAndWait(conn, rulesZip(inactiveRules(file)));
    assert.equal(off.success, true, "the inactive file deploys");
    await destroy(conn, { AssignmentRules: ["Lead"] });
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
    const project = emptyProject(c.scratch, "p76-assignment");
    const ruleId = await deployRetrieve(
      sf,
      conn,
      project,
      target,
      file,
      names.rule,
    );
    o.passed("deploy-retrieve", "assignment");
    await restHeader(conn, names, assignee.id, ruleId, python, leads);
    o.passed("rest-header", "assignment");
    await bulkRuleId(conn, http, names, assignee.id, ruleId, leads);
    o.passed("bulk-rule-id", "assignment");
    await queueWarning(conn, names);
    o.passed("queue-warning", "assignment");
  }, wipe);
}
