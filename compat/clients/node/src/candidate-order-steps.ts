import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { bulkHttp, sleep, type Row } from "./candidate-bulk-support.ts";
import { deployAndWait, destroy } from "./candidate-metadata-support.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { allReady, READY_DEADLINE_MS } from "./candidate-rollup-steps.ts";
import {
  checkRestRefusal,
  expectedErrors,
  rulesObjectXml,
} from "./candidate-validation-rules-steps.ts";
import { deployZip, wrap } from "./metadata-zip.ts";

export const orderSteps = ["order/master-rule"];
const master = "Compat_P65_Master__c";
const detail = "Compat_P65_Line__c";
const api = "/services/data/v65.0";
const rule = {
  name: "Limit_Total",
  formula: "Total__c > 100",
  field: null,
  message: "Total exceeds 100",
};
const ruleMember = { ValidationRule: [master + "." + rule.name] };
const summary = master + ".Total__c";

function object(label: string, sharing: string, fields: string) {
  return wrap(
    "CustomObject",
    `<label>${label}</label><pluralLabel>${label}s</pluralLabel>
    <nameField><label>Name</label><type>Text</type></nameField><sharingModel>${sharing}</sharingModel>${fields}`,
  );
}

export async function exerciseMasterRule(
  http: (
    method: string,
    path: string,
    body?: Row,
  ) => Promise<{ status: number; json: any }>,
  a: string,
  b: string,
) {
  const total = async (id: string) => {
    const r = await http("GET", `${api}/sobjects/${master}/${id}`);
    assert.equal(r.status, 200);
    assert.ok(Object.hasOwn(r.json, "Total__c"));
    return r.json.Total__c;
  };
  const before = await total(b);
  const line = (id: string, amount: number) => ({
    Name: "Line",
    Master__c: id,
    Amount__c: amount,
  });
  checkRestRefusal(
    await http("POST", `${api}/sobjects/${detail}`, line(b, 150)),
    [rule],
  );
  const result = await http("POST", api + "/composite/sobjects", {
    allOrNone: false,
    records: [
      { attributes: { type: detail }, ...line(a, 50) },
      { attributes: { type: detail }, ...line(b, 150) },
    ],
  });
  assert.equal(result.status, 200);
  assert.equal(result.json.length, 2);
  assert.equal(result.json[0].success, true);
  assert.ok(result.json[0].id);
  assert.equal(result.json[1].success, false);
  assert.deepEqual(result.json[1].errors, expectedErrors([rule], "statusCode"));
  assert.equal(Number(await total(a)), 50);
  assert.equal(await total(b), before);
}

export async function orderFlows(
  c: GateContext,
  o: { admin: Connection; passed: Passed },
) {
  const conn = o.admin;
  assert.ok(conn.accessToken);
  const http = bulkHttp(c, conn.accessToken);
  const wipe = async () => {
    await destroy(conn, ruleMember);
    const objects = await conn.describeGlobal();
    if (objects.sobjects.some((s) => s.name === master)) {
      const rows = await conn.query<Row>(`SELECT Id FROM ${master}`);
      for (const row of rows.records)
        await conn.sobject(master).destroy(row.Id);
    }
    await destroy(conn, { CustomField: [summary] });
    await destroy(conn, { CustomObject: [detail] });
    await destroy(conn, { CustomObject: [master] });
  };
  await wipe();
  try {
    const zip = deployZip(
      {
        CustomObject: [master, detail],
        CustomField: [detail + ".Master__c", detail + ".Amount__c", summary],
      },
      {
        [`objects/${master}.object`]: object(
          "P65 Master",
          "ReadWrite",
          `<fields><fullName>Total__c</fullName><label>Total</label><type>Summary</type>
        <summaryForeignKey>${detail}.Master__c</summaryForeignKey><summaryOperation>sum</summaryOperation>
        <summarizedField>${detail}.Amount__c</summarizedField></fields>`,
        ),
        [`objects/${detail}.object`]: object(
          "P65 Line",
          "ControlledByParent",
          `<fields><fullName>Master__c</fullName><label>Master</label><type>MasterDetail</type>
        <referenceTo>${master}</referenceTo><relationshipName>Lines</relationshipName></fields>
        <fields><fullName>Amount__c</fullName><label>Amount</label><type>Number</type>
        <precision>16</precision><scale>2</scale></fields>`,
        ),
      },
    );
    assert.equal((await deployAndWait(conn, zip)).status, "Succeeded");
    const deadline = Date.now() + READY_DEADLINE_MS;
    for (;;) {
      const r = await http(
        "GET",
        `${api}/candidate/sobjects/${master}/rollups`,
      );
      assert.equal(r.status, 200);
      if (allReady(r.json)) break;
      assert.ok(Date.now() < deadline, "Total__c becomes ready");
      await sleep(250);
    }
    const rules = deployZip(ruleMember, {
      [`objects/${master}.object`]: rulesObjectXml([rule]),
    });
    assert.equal((await deployAndWait(conn, rules)).status, "Succeeded");
    const create = async (name: string) => {
      const r = await http("POST", `${api}/sobjects/${master}`, { Name: name });
      assert.equal(r.status, 201);
      assert.ok(r.json.id);
      return r.json.id as string;
    };
    await exerciseMasterRule(http, await create("A"), await create("B"));
  } finally {
    await wipe();
  }
  o.passed("master-rule", "order");
}
