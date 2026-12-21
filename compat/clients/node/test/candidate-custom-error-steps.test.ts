import test from "node:test";
import assert from "node:assert/strict";
import {
  checkCustomErrorRows,
  customError,
} from "../src/candidate-custom-error-steps.ts";

const blocked = [
  customError("P86 blocked P86 Blocked abc"),
  customError("P86 amount needs review", "Amount"),
];
const expected = new Map([["P86 Blocked abc", blocked]]);
const names = ["P86 Blocked abc", "P86 Open abc"];
const saved = { id: "006000000000001AAA", success: true, errors: [] };
const failed = (errors: unknown[]) => [{ success: false, errors }, saved];

test("custom-error passes when only the blocked row fails with its messages", () => {
  checkCustomErrorRows(failed(blocked), names, expected);
});

test("custom-error names the row that does not match", () => {
  const [window, field] = blocked;
  const wrong: [string, unknown[]][] = [
    ["no field", failed([window, { ...field, fields: [] }])],
    ["blocked row saved", [saved, saved]],
    ["extra error", failed([...blocked, window])],
    ["missing error", failed([window])],
    ["other order", failed([field, window])],
    ["other code", failed([{ ...window, statusCode: "INVALID_FIELD" }, field])],
  ];
  for (const [what, results] of wrong)
    assert.throws(
      () => checkCustomErrorRows(results, names, expected),
      { name: "AssertionError", message: /P86 Blocked abc/ },
      what,
    );
  assert.throws(
    () =>
      checkCustomErrorRows(
        [failed(blocked)[0], { success: false, errors: [window] }],
        names,
        expected,
      ),
    { name: "AssertionError", message: /P86 Open abc/ },
  );
  assert.throws(
    () => checkCustomErrorRows([failed(blocked)[0]], names, expected),
    { name: "AssertionError", message: /one result per row/ },
  );
});
