import test from "node:test";
import assert from "node:assert/strict";
import {
  HEADER,
  QUEUE_FILE,
  RULES_PATH,
  UNKNOWN_RULE_ID,
  assignmentFixture,
  assignmentNames,
  assignmentSteps,
  autoAssign,
  checkInvalidJob,
  checkOwners,
  checkPythonOwner,
  checkQueueWarning,
  checkRule,
  checkUnassigned,
  fillRules,
  inactiveRules,
  xmlText,
} from "../src/candidate-assignment-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

type Row = Record<string, any>;
const RULE = "Compat_P76_abc123";
const RULE_ID = "01Q000000000001AAA";
const ASSIGNEE = "005000000000002AAA";
const RUNNER = "005000000000001AAA";

test("assignment/* are required oauth coverage after the order step", () => {
  assert.deepEqual(assignmentSteps, [
    "assignment/deploy-retrieve",
    "assignment/rest-header",
    "assignment/bulk-rule-id",
    "assignment/queue-warning",
  ]);
  const at = metadataFlowSteps.indexOf("assignment/deploy-retrieve");
  assert.equal(metadataFlowSteps[at - 1], "order/master-rule");
  assert.deepEqual(metadataFlowSteps.slice(at, at + 4), assignmentSteps);
  for (const step of assignmentSteps)
    assert.ok(requiredCoverage.oauth.includes(step), step);
});

test("names are unique to the run and valid as rule names", () => {
  const a = assignmentNames("2026-12-17T10:00:00-0a1b2c3d4e5f");
  const b = assignmentNames("2026-12-17T10:00:00-9f8e7d6c5b4a");
  assert.notEqual(a.rule, b.rule);
  assert.notEqual(a.queueRule, b.queueRule);
  assert.notEqual(a.company, b.company);
  assert.notEqual(a.rule, a.queueRule);
  for (const name of [a.rule, a.queueRule, b.rule, b.queueRule])
    assert.match(name, /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/);
  assert.match(a.company, /^[A-Za-z0-9 ]+$/, "safe in SOQL and XML");
});

test("the fixtures fill every placeholder and keep the rest byte for byte", () => {
  const values = {
    RULE,
    ASSIGNEE: "p76-run@example.invalid",
    COMPANY: "Compat P76 abc123",
  };
  const template = assignmentFixture(RULES_PATH);
  const filled = fillRules(template, values).toString("utf8");
  assert.ok(filled.includes(`<fullName>${RULE}</fullName>`));
  assert.ok(
    filled.includes("<assignedTo>p76-run@example.invalid</assignedTo>"),
  );
  assert.ok(filled.includes("<assignedToType>User</assignedToType>"));
  assert.ok(filled.includes("<field>Lead.Company</field>"));
  assert.ok(filled.includes("<value>Compat P76 abc123</value>"));
  assert.ok(filled.includes("<active>true</active>"));
  const back = Object.entries(values).reduce(
    (text, [key, value]) => text.replaceAll(value, `{{${key}}}`),
    filled,
  );
  assert.equal(back, template.toString("utf8"), "only placeholders change");
  // A missing value leaves a placeholder, which is refused.
  assert.throws(() => fillRules(template, { RULE }), /placeholder/);
  const queueValues = { RULE, COMPANY: "x" };
  const queueFile = fillRules(assignmentFixture(QUEUE_FILE), queueValues);
  const queue = queueFile.toString("utf8");
  assert.ok(queue.includes("<assignedToType>Queue</assignedToType>"));
  assert.ok(queue.includes("<active>true</active>"));
  const manifest = assignmentFixture("package.xml").toString("utf8");
  assert.ok(manifest.includes("<members>Lead</members>"));
  assert.ok(manifest.includes("<name>AssignmentRules</name>"));
});

test("values are escaped and inactive files declare no active rule", () => {
  assert.equal(xmlText(`a&b<c>"d'`), "a&amp;b&lt;c&gt;&quot;d&apos;");
  const filled = fillRules("<value>{{COMPANY}}</value>", { COMPANY: "A&B" });
  assert.equal(filled.toString("utf8"), "<value>A&amp;B</value>");
  const two = Buffer.from(
    "<a><active>true</active></a><b><active>true</active></b>",
  );
  const off = inactiveRules(two).toString("utf8");
  assert.ok(!off.includes("<active>true</active>"));
  assert.equal(off.split("<active>false</active>").length - 1, 2);
});

test("the header says FALSE, TRUE or a rule ID", () => {
  assert.equal(HEADER, "Sforce-Auto-Assign");
  assert.deepEqual(autoAssign(false), { "Sforce-Auto-Assign": "FALSE" });
  assert.deepEqual(autoAssign(true), { "Sforce-Auto-Assign": "TRUE" });
  assert.deepEqual(autoAssign(RULE_ID), { "Sforce-Auto-Assign": RULE_ID });
});

const ruleRow = (patch: Row = {}) => ({
  Id: RULE_ID,
  Name: RULE,
  Active: true,
  SobjectType: "Lead",
  ...patch,
});

test("checkRule finds the one Lead rule in the expected state", () => {
  const other = ruleRow({ Id: "01Q000000000009AAA", Name: "Other" });
  assert.equal(checkRule([other, ruleRow()], RULE, true), RULE_ID);
  assert.equal(checkRule([ruleRow({ Active: false })], RULE, false), RULE_ID);
  assert.throws(() => checkRule([], RULE, true), /one AssignmentRule/);
  assert.throws(() => checkRule([ruleRow(), ruleRow()], RULE, true));
  assert.throws(() => checkRule([ruleRow({ Active: false })], RULE, true));
  assert.throws(() => checkRule([ruleRow()], RULE, false));
  const caseRule = ruleRow({ SobjectType: "Case" });
  assert.throws(() => checkRule([caseRule], RULE, true));
  const badId = ruleRow({ Id: "00Q000000000001AAA" });
  assert.throws(() => checkRule([badId], RULE, true));
});

test("owners: assigned rows and a FALSE header that keeps the runner", () => {
  checkOwners([{ OwnerId: ASSIGNEE }, { OwnerId: ASSIGNEE }], ASSIGNEE, "x");
  assert.throws(() => checkOwners([], ASSIGNEE, "x"), /rows to check/);
  assert.throws(() =>
    checkOwners([{ OwnerId: ASSIGNEE }, { OwnerId: RUNNER }], ASSIGNEE, "x"),
  );
  checkUnassigned({ OwnerId: RUNNER, CreatedById: RUNNER }, ASSIGNEE);
  assert.throws(() =>
    checkUnassigned({ OwnerId: ASSIGNEE, CreatedById: RUNNER }, ASSIGNEE),
  );
  // The assignee created it and still owns it: no proof that nothing ran.
  assert.throws(() =>
    checkUnassigned({ OwnerId: ASSIGNEE, CreatedById: ASSIGNEE }, ASSIGNEE),
  );
  assert.throws(() => checkUnassigned({ OwnerId: RUNNER }, ASSIGNEE));
});

test("the probe's FALSE create keeps the runner and deletes its Lead", () => {
  const py = { ownerId: RUNNER, createdById: RUNNER, deleted: true };
  checkPythonOwner(py, ASSIGNEE);
  assert.throws(() => checkPythonOwner({ error: "SalesforceError" }, ASSIGNEE));
  const moved = { ...py, ownerId: ASSIGNEE };
  assert.throws(() => checkPythonOwner(moved, ASSIGNEE));
  assert.throws(() => checkPythonOwner({ ...py, deleted: false }, ASSIGNEE));
});

const warned = (patch: Row = {}) => ({
  done: true,
  success: true,
  status: "Succeeded",
  details: {
    componentSuccesses: [
      {
        componentType: "AssignmentRules",
        fullName: "Lead",
        problemType: "Info",
      },
      {
        componentType: "AssignmentRules",
        fullName: "Lead",
        problemType: "Warning",
        problem: `Assignment rule ${RULE} was stored inactive: entry 1 assigns to a queue ("Compat_P76_Queue"), which SalesCompel can't assign to yet (queue-unsupported).`,
        ...patch,
      },
    ],
  },
});

test("the queue deploy succeeds with one Warning naming queue-unsupported", () => {
  checkQueueWarning(warned(), RULE);
  const quiet = warned();
  quiet.details.componentSuccesses.pop();
  assert.throws(() => checkQueueWarning(quiet, RULE), /one Warning/);
  const failed = { ...warned(), success: false };
  assert.throws(() => checkQueueWarning(failed, RULE));
  assert.throws(() =>
    checkQueueWarning(warned({ componentType: "AssignmentRule" }), RULE),
  );
  assert.throws(() => checkQueueWarning(warned({ fullName: "Case" }), RULE));
  const otherReason = warned({
    problem: `Assignment rule ${RULE} was stored inactive: entry 1 assigns to "x", which names no user (user-not-found).`,
  });
  assert.throws(() => checkQueueWarning(otherReason, RULE), /reason code/);
  assert.throws(() => checkQueueWarning(warned(), "Another_Rule"));
});

test("an unknown assignmentRuleId is a 400 INVALIDJOB with the observed text", () => {
  const message = `InvalidJob : Invalid assignment rule id: ${UNKNOWN_RULE_ID}`;
  const refused = { status: 400, json: [{ errorCode: "INVALIDJOB", message }] };
  checkInvalidJob(refused, UNKNOWN_RULE_ID);
  assert.match(UNKNOWN_RULE_ID, /^01Q[A-Za-z0-9]{15}$/);
  assert.throws(() =>
    checkInvalidJob({ ...refused, status: 200 }, UNKNOWN_RULE_ID),
  );
  const other = [{ errorCode: "INVALIDJOB", message: "InvalidJob : other" }];
  assert.throws(() =>
    checkInvalidJob({ status: 400, json: other }, UNKNOWN_RULE_ID),
  );
  const code = [{ errorCode: "INVALID_FIELD", message }];
  assert.throws(() =>
    checkInvalidJob({ status: 400, json: code }, UNKNOWN_RULE_ID),
  );
  assert.throws(() => checkInvalidJob({ status: 400 }, UNKNOWN_RULE_ID));
});
