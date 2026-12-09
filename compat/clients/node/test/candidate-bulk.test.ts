import assert from "node:assert/strict";
import test from "node:test";
import { bulkSteps, failureNote } from "../src/candidate-bulk.ts";
import { cliRows } from "../src/candidate-bulk-cli.ts";
import {
  bomCsv,
  csvObjects,
  parseCsv,
  toCsv,
} from "../src/candidate-bulk-support.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

test("bulk steps are required coverage", () => {
  assert.equal(bulkSteps.length, 6);
  for (const step of bulkSteps)
    assert.ok(requiredCoverage.oauth.includes(step));
});

test("failure notes hold only the step, the check and a code", () => {
  const note = failureNote(
    "bulk/jsforce",
    "query-pages",
    Object.assign(new Error("p32-run-js-000001"), { errorCode: "API_ERROR" }),
  );
  assert.equal(note, "Bulk bulk/jsforce check query-pages: API_ERROR");
  assert.equal(
    failureNote("s", "c", new Error("a value")),
    "Bulk s check c: failed",
  );
  assert.equal(
    failureNote("s", "c", new Error("Acme")),
    "Bulk s check c: failed",
  );
  assert.equal(
    failureNote("s", "c", new Error("PREREQUISITE")),
    "Bulk s check c: PREREQUISITE",
  );
});

test("CSV cells with delimiters, quotes, newlines and multibyte text round-trip", () => {
  const rows = cliRows("p32-x-cli");
  const text = toCsv(["Name", "Description"], rows);
  assert.deepEqual(parseCsv(text).slice(1), rows);
  const objects = csvObjects(text);
  assert.equal(objects.length, rows.length);
  assert.equal(objects[2]!["Description"], rows[2]![1]);
});

test("the BOM CSV starts with the byte order mark and nothing else is changed", () => {
  const text = bomCsv([["a", "b"]]);
  assert.equal(text.charCodeAt(0), 0xfeff);
  assert.equal(text.slice(1), toCsv(["Name", "Description"], [["a", "b"]]));
  assert.equal(Buffer.from(text).subarray(0, 3).toString("hex"), "efbbbf");
});
