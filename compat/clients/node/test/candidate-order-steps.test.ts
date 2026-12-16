import assert from "node:assert/strict";
import test from "node:test";
import { exerciseMasterRule } from "../src/candidate-order-steps.ts";

test("order/master-rule checks REST refusal and partial Collections storage", async () => {
  const detail = "Compat_P65_Line__c";
  const master = "/services/data/v65.0/sobjects/Compat_P65_Master__c/";
  const error = {
    message: "Total exceeds 100",
    fields: [],
  };
  const code = "FIELD_CUSTOM_VALIDATION_EXCEPTION";
  const calls: unknown[] = [];
  const responses = [
    { status: 200, json: { Total__c: 0 } },
    { status: 400, json: [{ ...error, errorCode: code }] },
    {
      status: 200,
      json: [
        { id: "line", success: true, errors: [] },
        { success: false, errors: [{ ...error, statusCode: code }] },
      ],
    },
    { status: 200, json: { Total__c: 50 } },
    { status: 200, json: { Total__c: 0 } },
  ];
  const run = () => {
    let next = 0;
    return exerciseMasterRule(
      async (method: string, path: string, body?: unknown) => {
        calls.push([method, path, body]);
        return responses[next++]!;
      },
      "A",
      "B",
    );
  };
  await run();
  const row = (id: string, amount: number) => ({
    Name: "Line",
    Master__c: id,
    Amount__c: amount,
  });
  assert.deepEqual(calls, [
    ["GET", master + "B", undefined],
    ["POST", "/services/data/v65.0/sobjects/" + detail, row("B", 150)],
    [
      "POST",
      "/services/data/v65.0/composite/sobjects",
      {
        allOrNone: false,
        records: ["A", "B"].map((id, i) => ({
          attributes: { type: detail },
          ...row(id, i === 0 ? 50 : 150),
        })),
      },
    ],
    ["GET", master + "A", undefined],
    ["GET", master + "B", undefined],
  ]);
  for (const [index, response] of responses.entries()) {
    responses[index] = { status: 200, json: { Total__c: 999 } };
    await assert.rejects(run);
    responses[index] = response;
  }
});
