import test from "node:test";
import assert from "node:assert/strict";
import {
  DETAIL,
  MASTER,
  ROLLUPS,
  ROLLUP_MEMBERS,
  allReady,
  checkBulkInsert,
  checkDescribe,
  checkEndpoint,
  checkSaved,
  checkValues,
  detailObjectXml,
  masterObjectXml,
  rollupSteps,
} from "../src/candidate-rollup-steps.ts";
import { metadataFlowSteps } from "../src/candidate-acceptance-oauth-steps.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

const count = (text: string, part: string) => text.split(part).length - 1;
const listed = (status = "ready") => ({
  rollups: ROLLUPS.map((r) => ({
    name: r.name,
    label: r.label,
    operation: r.operation,
    status,
  })),
});

test("rollup-summary/calculated is required oauth coverage after the validation rules", () => {
  assert.deepEqual(rollupSteps, ["rollup-summary/calculated"]);
  const at = metadataFlowSteps.indexOf("rollup-summary/calculated");
  assert.equal(metadataFlowSteps[at - 1], "validation-rules/enforced");
  assert.ok(requiredCoverage.oauth.includes("rollup-summary/calculated"));
  assert.deepEqual(ROLLUP_MEMBERS, [
    `${MASTER}.Line_Count__c`,
    `${MASTER}.Won_Amount__c`,
    `${MASTER}.First_Due__c`,
    `${MASTER}.Top_Amount__c`,
  ]);
});

test("the master holds four summary fields over the detail", () => {
  const xml = masterObjectXml();
  assert.ok(xml.includes("<sharingModel>ReadWrite</sharingModel>"));
  assert.equal(count(xml, "<type>Summary</type>"), 4);
  assert.equal(
    count(xml, `<summaryForeignKey>${DETAIL}.Master__c</summaryForeignKey>`),
    4,
  );
  for (const op of ["count", "sum", "min", "max"])
    assert.ok(xml.includes(`<summaryOperation>${op}</summaryOperation>`), op);
  assert.ok(
    xml.includes(
      `<summarizedField>${DETAIL}.Amount__c</summarizedField>` +
        "<summaryFilterItems>" +
        `<field>${DETAIL}.Won__c</field>` +
        "<operation>equals</operation><value>true</value>" +
        "</summaryFilterItems>",
    ),
  );
  assert.ok(
    xml.includes(`<summarizedField>${DETAIL}.Due__c</summarizedField>`),
  );
  // Count summarizes no field.
  assert.ok(
    xml.includes("<summaryOperation>count</summaryOperation></fields>"),
  );
});

test("the detail sits under the master with the summarized fields", () => {
  const xml = detailObjectXml();
  assert.ok(xml.includes("<sharingModel>ControlledByParent</sharingModel>"));
  assert.ok(
    xml.includes(
      "<fields><fullName>Master__c</fullName><label>Master</label>" +
        `<type>MasterDetail</type><referenceTo>${MASTER}</referenceTo>` +
        "<relationshipName>Lines</relationshipName></fields>",
    ),
  );
  assert.ok(
    xml.includes(
      "<type>Currency</type><precision>16</precision><scale>2</scale>",
    ),
  );
  assert.ok(xml.includes("<fullName>Due__c</fullName>"));
  assert.ok(
    xml.includes("<type>Checkbox</type><defaultValue>false</defaultValue>"),
  );
});

test("the endpoint is ready only when every roll-up is", () => {
  assert.equal(allReady(listed()), true);
  assert.equal(allReady(listed("calculating")), false);
  assert.equal(allReady({ rollups: [] }), false);
  const mixed = listed();
  mixed.rollups[2]!.status = "calculating";
  assert.equal(allReady(mixed), false);
  assert.throws(() => allReady(listed("failed")));
  assert.throws(() => allReady({}));
  checkEndpoint(listed());
  checkEndpoint({ rollups: [...listed().rollups].reverse() });
  const missing = listed();
  missing.rollups.pop();
  assert.throws(() => checkEndpoint(missing));
  const wrongOp = listed();
  wrongOp.rollups[0]!.operation = "sum";
  assert.throws(() => checkEndpoint(wrongOp));
  const extra = listed();
  extra.rollups.push({ ...extra.rollups[0]!, name: "Other__c" });
  assert.throws(() => checkEndpoint(extra));
});

test("SOQL values compare numbers by value and dates as text", () => {
  const want = {
    count: 4,
    wonSum: 147.25,
    firstDue: "2026-01-15",
    topAmount: 250.5,
  };
  const row = {
    Line_Count__c: 4,
    Won_Amount__c: 147.25,
    First_Due__c: "2026-01-15",
    Top_Amount__c: 250.5,
  };
  checkValues(row, want);
  checkValues({ ...row, Line_Count__c: "4.0" }, want);
  assert.throws(() => checkValues({ ...row, Line_Count__c: 3 }, want));
  assert.throws(() => checkValues({ ...row, Won_Amount__c: 397.75 }, want));
  assert.throws(() =>
    checkValues({ ...row, First_Due__c: "2026-02-10" }, want),
  );
  assert.throws(() => checkValues({ ...row, Top_Amount__c: null }, want));
});

test("describe shows the roll-ups calculated and read-only", () => {
  const fields = [
    { name: "Name", type: "string", calculated: false },
    ...ROLLUPS.map((r) => ({
      name: r.name,
      type: r.type,
      calculated: true,
      createable: false,
      updateable: false,
      nillable: true,
    })),
  ];
  assert.deepEqual(
    ROLLUPS.map((r) => r.type),
    ["double", "currency", "date", "currency"],
  );
  checkDescribe(fields);
  const change = (i: number, patch: Record<string, unknown>) =>
    fields.map((f, at) => (at === i ? { ...f, ...patch } : f));
  assert.throws(() => checkDescribe(change(1, { updateable: true })));
  assert.throws(() => checkDescribe(change(2, { createable: true })));
  assert.throws(() => checkDescribe(change(3, { calculated: false })));
  assert.throws(() => checkDescribe(change(4, { type: "double" })));
  assert.throws(() => checkDescribe(fields.slice(0, 4)));
});

test("Collections and Bulk checks accept only fully saved writes", () => {
  const ok = [
    { id: "a", success: true, errors: [] },
    { id: "b", success: true, errors: [] },
  ];
  checkSaved({ status: 200, json: ok }, 2);
  assert.throws(() => checkSaved({ status: 400, json: ok }, 2));
  assert.throws(() => checkSaved({ status: 200, json: ok }, 3));
  assert.throws(() =>
    checkSaved({ status: 200, json: [ok[0], { success: false }] }, 2),
  );
  const job = {
    state: "JobComplete",
    numberRecordsProcessed: 1,
    numberRecordsFailed: 0,
  };
  checkBulkInsert(job, 1);
  assert.throws(() => checkBulkInsert({ ...job, state: "Failed" }, 1));
  assert.throws(() => checkBulkInsert({ ...job, numberRecordsFailed: 1 }, 1));
  assert.throws(() =>
    checkBulkInsert({ ...job, numberRecordsProcessed: 0 }, 1),
  );
});
