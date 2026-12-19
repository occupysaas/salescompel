import test from "node:test";
import assert from "node:assert/strict";
import {
  RECIPIENT,
  checkFailure,
  parentFlow,
  subflowFixture,
  subflowNames,
} from "../src/candidate-subflow-steps.ts";

test("subflow step names are unique to the run and meet the entry conditions", () => {
  const a = subflowNames("2026-12-18T10:00:00-0a1b2c3d4e5f");
  const b = subflowNames("2026-12-18T10:00:00-9f8e7d6c5b4a");
  const all = [...Object.values(a), ...Object.values(b)];
  assert.equal(new Set(all).size, all.length);
  for (const name of [a.parent, a.child, a.failing])
    assert.match(name, /^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$/);
  // A failing flow must not touch the records of other steps.
  for (const [fixture, record] of [
    ["P71_Parent", a.mail],
    ["P71_Failing", a.fail],
  ] as const) {
    const filter =
      /<field>Name<\/field><operator>StartsWith<\/operator><value><stringValue>([^<]+)</.exec(
        subflowFixture(fixture),
      );
    assert.ok(filter, fixture + " filters on Name");
    assert.ok(record.startsWith(filter[1]!), fixture);
  }
});

test("the parent calls the run's child and passes the sink's address", () => {
  const { child } = subflowNames("run-0a1b2c3d4e5f");
  const xml = parentFlow(child);
  assert.ok(xml.includes(`<flowName>${child}</flowName>`));
  assert.ok(!xml.includes("<flowName>P71_Child</flowName>"));
  assert.ok(xml.includes(`<stringValue>${RECIPIENT}</stringValue>`));
});

test("failure-log fails when the entry names another element or sent no email", () => {
  const entry = {
    id: "0IF000000000001AAA",
    flow: "F",
    version: 1,
    element: "Create_Contact",
    elementKind: "recordCreates",
    code: "REQUIRED_FIELD_MISSING",
    message: "Required fields are missing: [LastName].",
    source: "after-save",
    recordId: "",
    interviewGuid: "guid",
    emailStatus: "queued",
  };
  checkFailure(entry, "F");
  for (const patch of [
    { flow: "G" },
    { element: "" },
    { source: "api" },
    { emailStatus: "off" },
  ])
    assert.throws(() => checkFailure({ ...entry, ...patch }, "F"));
});
