import assert from "node:assert/strict";
import test from "node:test";
import {
  checkVisitContacts,
  checkVisitRule,
} from "../src/candidate-screen-flow-steps.ts";

test("screen-run requires the field's own validation error", () => {
  const fields = [
    {
      field: "Visitor",
      code: "RULE",
      message: "Enter at least three letters.",
    },
  ];
  const body = { errorCode: "INVALID_ANSWERS", fields };
  checkVisitRule(400, body);
  assert.throws(() => checkVisitRule(200, body));
  assert.throws(() => checkVisitRule(400, { ...body, fields: [] }));
  assert.throws(() =>
    checkVisitRule(400, {
      ...body,
      fields: [{ ...fields[0], code: "REQUIRED" }],
    }),
  );
});

test("screen-run checks both visits, their selected Account and separate Contact IDs", () => {
  const contacts = [
    { Id: "c1", AccountId: "a1", LastName: "Visitor A" },
    { Id: "c2", AccountId: "a1", LastName: "Visitor B" },
  ];
  const check = (rows: typeof contacts) =>
    checkVisitContacts(rows, "a1", ["Visitor A", "Visitor B"]);
  check(contacts);
  assert.throws(() => check(contacts.slice(1)));
  assert.throws(() => check([contacts[0]!, { ...contacts[1]!, Id: "c1" }]));
  assert.throws(() =>
    check([contacts[0]!, { ...contacts[1]!, AccountId: "a2" }]),
  );
  assert.throws(() =>
    check([contacts[0]!, { ...contacts[1]!, LastName: "Visitor A" }]),
  );
});
