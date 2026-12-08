import { test } from "node:test";
import assert from "node:assert/strict";
import { compareReport, firstLine } from "../src/candidate-dry-run.ts";

test("firstLine keeps the first line and redacts URLs and user@host", () => {
  const stderr =
    "\nconnect postgres://u:p@db.example:5432/x failed for admin@db.example\nsecond";
  assert.equal(firstLine(stderr), "connect <redacted> failed for <redacted>");
  assert.equal(firstLine(""), "");
});

test("compareReport names codes and rows, never messages", () => {
  const expected = {
    verdict: "blocked",
    codes: ["object-absent"],
    exit: 2,
    rows: { Account: 3 },
  };
  const report = {
    verdict: "invalid",
    items: [
      { code: "", severity: "blocker", message: "secret value" },
      { code: "csv-malformed", classification: "invalid", message: "v" },
      { area: "data", type: "Object", name: "Account", rows: 2 },
    ],
  };
  assert.deepEqual(compareReport("f", expected, report), [
    "f: verdict invalid",
    "f: missing code object-absent",
    "f: unexpected undefined invalid csv-malformed",
    "f: Account rows 2",
  ]);
  const ok = {
    verdict: "blocked",
    items: [
      { code: "object-absent", severity: "blocker" },
      { area: "data", type: "Object", name: "Account", rows: 3 },
    ],
  };
  assert.deepEqual(compareReport("f", expected, ok), []);
});
