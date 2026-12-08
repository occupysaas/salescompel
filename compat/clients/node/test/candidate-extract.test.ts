import { test } from "node:test";
import assert from "node:assert/strict";
import { checkExtract } from "../src/candidate-extract.ts";

const ok = {
  files: [{ path: "data/Account.csv" }, { path: "data/Contact.csv" }],
  inaccessible: [],
};

test("checkExtract passes a clean bundle", () => {
  assert.deepEqual(
    checkExtract(ok, { verdict: "ready", items: [] }, ["Account", "Contact"]),
    [],
  );
});

test("checkExtract notes an invalid verdict by code", () => {
  const notes = checkExtract(
    ok,
    { verdict: "invalid", items: [{ code: "csv-malformed" }] },
    [],
  );
  assert.equal(notes.length, 1);
  assert.match(notes[0]!, /csv-malformed/);
});

test("checkExtract fails an inaccessible object", () => {
  const notes = checkExtract(
    { ...ok, inaccessible: [{ object: "Contact" }] },
    { verdict: "ready", items: [] },
    ["Account", "Contact"],
  );
  assert.deepEqual(notes, ["Contact: inaccessible"]);
});

test("checkExtract names an object with no data file", () => {
  const notes = checkExtract(
    { files: [], inaccessible: [] },
    { verdict: "ready", items: [] },
    ["Account"],
  );
  assert.deepEqual(notes, ["Account: no data file"]);
});
