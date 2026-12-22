import test from "node:test";
import assert from "node:assert/strict";
import {
  checkDeployed,
  checkPending,
  checkRuleListed,
  checkTask,
  workflowFile,
  workflowNames,
  workflowSteps,
} from "../src/candidate-workflow-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

const RECORD = "006000000000001AAA";
const OWNER = "005000000000001AAA";
const CREATED = "2026-12-19T10:00:00.000+0000";

test("workflow/rule is required oauth coverage after the assignment steps", () => {
  assert.deepEqual(workflowSteps, ["workflow/rule"]);
  const at = metadataFlowSteps.indexOf("workflow/rule");
  assert.equal(metadataFlowSteps[at - 1], "assignment/queue-warning");
  assert.ok(requiredCoverage.oauth.includes("workflow/rule"));
});

test("workflow names are unique to the run and fill the fixture", () => {
  const a = workflowNames("2026-12-19T10:00:00-0a1b2c3d4e5f");
  const b = workflowNames("2026-12-19T10:00:00-9f8e7d6c5b4a");
  assert.notEqual(a.rule, b.rule);
  assert.notEqual(a.prefix, b.prefix);
  assert.match(a.rule, /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/);
  const file = workflowFile(a);
  // Other steps' Opportunities must not match the rule.
  assert.ok(file.includes(`<value>${a.prefix}</value>`));
  assert.ok(file.includes(`<fullName>${a.rule}</fullName>`));
  assert.ok(file.includes("<active>true</active>"));
  const off = workflowFile(a, false);
  assert.equal(
    off,
    file.replace("<active>true</active>", "<active>false</active>"),
  );
  assert.notEqual(off, file);
});

test("every action the fixture's rule names is in the file", () => {
  const { rule } = workflowNames("run-0a1b2c3d4e5f");
  const file = workflowFile(workflowNames("run-0a1b2c3d4e5f"));
  const used = [...file.matchAll(/<actions>\s*<name>([^<]+)<\/name>/g)];
  assert.deepEqual(
    used.map((m) => m[1]),
    [`${rule}_Next_Step`, `${rule}_Call`, `${rule}_Reminder`],
  );
  for (const [, name] of used)
    assert.ok(file.includes(`<fullName>${name}</fullName>`), name);
  assert.match(
    file,
    /<timeLength>1<\/timeLength>\s*<workflowTimeTriggerUnit>H/,
  );
});

test("checkDeployed refuses a failed deploy and a Warning", () => {
  const ok = { componentType: "Workflow", fullName: "Opportunity" };
  checkDeployed({ success: true, details: { componentSuccesses: ok } });
  assert.throws(() => checkDeployed({ success: false }));
  const problem = "Workflow rule R was stored inactive";
  const componentSuccesses = [ok, { ...ok, problemType: "Warning", problem }];
  assert.throws(() =>
    checkDeployed({ success: true, details: { componentSuccesses } }),
  );
});

test("checkRuleListed finds the one whole, active rule", () => {
  const rule = {
    id: "r1",
    name: "R",
    object: "Opportunity",
    active: true,
    runs: true,
    missing: 0,
  };
  assert.equal(checkRuleListed([{ ...rule, name: "Other" }, rule], "R"), "r1");
  assert.throws(() => checkRuleListed([], "R"));
  for (const patch of [{ active: false }, { runs: false }, { missing: 1 }])
    assert.throws(() => checkRuleListed([{ ...rule, ...patch }], "R"));
});

test("checkTask wants one task with the rule's fields and the record's owner", () => {
  const task = {
    Subject: "P73 call the customer",
    Priority: "High",
    Status: "Not Started",
    OwnerId: OWNER,
    ActivityDate: "2026-12-21",
  };
  checkTask([task], OWNER);
  assert.throws(() => checkTask([], OWNER));
  assert.throws(() => checkTask([task, task], OWNER));
  for (const patch of [
    { Subject: "x" },
    { OwnerId: RECORD },
    { ActivityDate: null },
  ])
    assert.throws(() => checkTask([{ ...task, ...patch }], OWNER));
});

test("checkPending wants one untried item of the record, due later", () => {
  const item = {
    id: "i1",
    recordId: RECORD,
    state: "pending",
    dueAt: "2026-12-19T11:00:00Z",
    attempts: 0,
    error: "",
  };
  checkPending([item], RECORD, CREATED);
  assert.throws(() => checkPending([], RECORD, CREATED));
  assert.throws(() => checkPending([item, item], RECORD, CREATED));
  for (const patch of [
    { recordId: OWNER },
    { state: "failed" },
    { attempts: 1 },
    { dueAt: "2026-12-19T10:00:00Z" },
  ])
    assert.throws(() => checkPending([{ ...item, ...patch }], RECORD, CREATED));
});
