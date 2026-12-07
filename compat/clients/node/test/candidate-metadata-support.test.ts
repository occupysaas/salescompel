import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  cleanupMembers,
  missing,
  parseXml,
  zipNames,
} from "../src/candidate-metadata-support.ts";
import { storedZip } from "../src/metadata-zip.ts";

const xml = (body: string) => `<?xml version="1.0"?><A xmlns="x">${body}</A>`;

test("contains ignores order and extra elements but not changed values", () => {
  const want = parseXml(xml("<f><n>1</n></f><f><n>2</n></f>"));
  assert.deepEqual(
    missing(want, parseXml(xml("<g/><f><n>2</n><o>9</o></f><f><n>1</n></f>"))),
    [],
  );
  assert.notDeepEqual(missing(want, parseXml(xml("<f><n>1</n></f>"))), []);
});

test("stored zips list their entries and open in an unmodified reader", () => {
  const zip = storedZip({ "package.xml": "<a/>", "objects/B.object": "<b/>" });
  assert.deepEqual(zipNames(zip), ["package.xml", "objects/B.object"]);
  const file = join(mkdtempSync(join(tmpdir(), "p35-")), "z.zip");
  writeFileSync(file, zip);
  const listing = execFileSync(
    "python3",
    [
      "-I",
      "-c",
      "import sys,zipfile;z=zipfile.ZipFile(sys.argv[1]);assert z.testzip() is None;print(','.join(z.namelist()))",
      file,
    ],
    { encoding: "utf8" },
  );
  assert.equal(listing.trim(), "package.xml,objects/B.object");
});

test("cleanup deletes the object before the layout its overlay assigns", () => {
  const [first, second] = cleanupMembers;
  assert.deepEqual(Object.keys(first!).sort(), ["CustomObject", "RecordType"]);
  assert.ok(!("Layout" in first!));
  assert.ok(second!.Layout?.length && second!.PermissionSet?.length);
});
