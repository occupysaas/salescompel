import test from "node:test";
import assert from "node:assert/strict";
import {
  SCHEDULED,
  checkDeployed,
  checkProcessListed,
  checkScheduled,
  processFiles,
  processNames,
  processSteps,
} from "../src/candidate-process-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

const RECORD = "006000000000001AAA";
const OTHER = "006000000000002AAA";

test("process/rule is required oauth coverage after the workflow step", () => {
  assert.deepEqual(processSteps, ["process/rule"]);
  const at = metadataFlowSteps.indexOf("process/rule");
  assert.equal(metadataFlowSteps[at - 1], "workflow/rule");
  assert.ok(requiredCoverage.oauth.includes("process/rule"));
});

test("process names are unique to the run and fill the fixture", () => {
  const a = processNames("2026-12-20T10:00:00-0a1b2c3d4e5f");
  const b = processNames("2026-12-20T10:00:00-9f8e7d6c5b4a");
  for (const key of ["process", "flow", "prefix"] as const)
    assert.notEqual(a[key], b[key]);
  for (const name of [a.process, a.flow])
    assert.match(name, /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/);
  const files = processFiles(a);
  assert.deepEqual(Object.keys(files), [
    `flows/${a.process}.flow`,
    `flows/${a.flow}.flow`,
  ]);
  const file = files[`flows/${a.process}.flow`]!;
  assert.ok(file.includes(`<actionName>${a.flow}</actionName>`));
  // Every decision on the name uses the run's prefix, so that other steps'
  // Opportunities never match.
  const starts = file.match(/<operator>StartsWith<\/operator>/g);
  assert.equal(starts?.length, 3);
  assert.equal(
    file.split(`<stringValue>${a.prefix}</stringValue>`).length - 1,
    starts.length,
  );
  for (const text of Object.values(files))
    assert.ok(text.includes("<status>Active</status>"));
});

test("SCHEDULED names the fixture's wait and event", () => {
  const names = processNames("run-0a1b2c3d4e5f");
  const file = processFiles(names)[`flows/${names.process}.flow`]!;
  const [wait, event] = SCHEDULED.split(".");
  assert.match(file, new RegExp(`<waits>\\s*<name>${wait}</name>`));
  assert.match(file, new RegExp(`<waitEvents>\\s*<name>${event}</name>`));
});

test("checkDeployed refuses a failed deploy and a Warning", () => {
  const note = { fullName: "P", problemType: "Info", problem: "Stored" };
  checkDeployed({ success: true, details: { componentSuccesses: note } });
  assert.throws(() => checkDeployed({ success: false }));
  const componentSuccesses = [note, { ...note, problemType: "Warning" }];
  assert.throws(() =>
    checkDeployed({ success: true, details: { componentSuccesses } }),
  );
});

test("checkProcessListed finds the one active process", () => {
  const p = { apiName: "P", processType: "Workflow", activeVersion: 1 };
  checkProcessListed([{ ...p, apiName: "Other" }, p], "P");
  assert.throws(() => checkProcessListed([], "P"));
  for (const patch of [
    { activeVersion: null },
    { processType: "AutoLaunchedFlow" },
  ])
    assert.throws(() => checkProcessListed([{ ...p, ...patch }], "P"));
});

test("checkScheduled wants one untried action of the record, on the due date", () => {
  const item = {
    id: "i1",
    kind: "process",
    path: SCHEDULED,
    recordId: RECORD,
    state: "pending",
    dueAt: "2029-12-27T08:00:00Z",
    attempts: 0,
    error: "",
  };
  checkScheduled([item], RECORD);
  assert.throws(() => checkScheduled([], RECORD));
  assert.throws(() => checkScheduled([item, item], RECORD));
  for (const patch of [
    { kind: "path" },
    { path: "Wait_For_Close.Other" },
    { recordId: OTHER },
    { state: "failed" },
    { attempts: 1 },
    { dueAt: null },
    { dueAt: "2030-01-01T08:00:00Z" },
  ])
    assert.throws(() => checkScheduled([{ ...item, ...patch }], RECORD));
});
