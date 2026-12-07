import assert from "node:assert/strict";
import {
  cpSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  statSync,
} from "node:fs";
import { join, relative } from "node:path";
import type { Connection } from "jsforce";
import { destructiveZip, type Members } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const FIXTURE = join(ROOT, "compat/fixtures/plan-35");
export const OBJECT = "Compat_P35_Obj__c";
export const STORED =
  "Stored by SalesCompel and returned on retrieve; not applied.";

/**
 * Cleanup in two destructive deploys. The object goes first with its record
 * types (its layouts and assignments go with it); a layout the Admin overlay
 * assigns can't be deleted on its own. The rest follows, and members already
 * gone only warn.
 */
export const cleanupMembers: Members[] = [
  { RecordType: [`${OBJECT}.Compat_P35_RT`], CustomObject: [OBJECT] },
  {
    Layout: [`${OBJECT}-Compat_P35_Layout`],
    PermissionSet: ["Compat_P35_PS"],
    CustomObjectTranslation: [`${OBJECT}-en_US`],
    CustomLabels: ["CustomLabels"],
    CustomField: ["Account.Compat_P35_Good__c", "Account.Compat_P35_Bad__c"],
    CustomObject: ["Compat_P35_Js__c"],
  },
];

/** A throwaway copy of a fixture project, so retrieves never touch the originals. */
export function projectCopy(scratch: string, name: string, from = FIXTURE) {
  const dir = join(scratch, name);
  cpSync(from, dir, { recursive: true });
  return dir;
}

export function emptyProject(scratch: string, name: string) {
  const dir = join(scratch, name);
  mkdirSync(join(dir, "force-app"), { recursive: true });
  cpSync(join(FIXTURE, "sfdx-project.json"), join(dir, "sfdx-project.json"));
  return dir;
}

export function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((entry) => {
    const path = join(dir, entry);
    return statSync(path).isDirectory() ? walk(path) : [path];
  });
}

export interface Node {
  name: string;
  text: string;
  children: Node[];
}

/** A small tree for the machine-written metadata XML; attributes are ignored. */
export function parseXml(xml: string): Node {
  const root: Node = { name: "", text: "", children: [] };
  const stack = [root];
  const token =
    /<\?[\s\S]*?\?>|<!--[\s\S]*?-->|<\/([^>\s]+)\s*>|<([^>\s/]+)[^>]*?(\/?)>|([^<]+)/g;
  for (const m of xml.matchAll(token)) {
    const top = stack.at(-1)!;
    if (m[1]) stack.pop();
    else if (m[2]) {
      const node = { name: m[2], text: "", children: [] };
      top.children.push(node);
      if (!m[3]) stack.push(node);
    } else if (m[4]) top.text += m[4];
  }
  assert.equal(root.children.length, 1, "one root element");
  return root.children[0]!;
}

/** The "contains" rule: every expected element appears with the same value, list order ignored. */
export function missing(expected: Node, actual: Node, path = ""): string[] {
  const here = path + "/" + expected.name;
  if (expected.name !== actual.name) return [here];
  if (!expected.children.length)
    return expected.text.trim() === actual.text.trim() ? [] : [here];
  const failures: string[] = [];
  for (const want of expected.children) {
    const options = actual.children.filter((c) => c.name === want.name);
    const attempts = options.map((c) => missing(want, c, here));
    if (!attempts.some((a) => !a.length))
      failures.push(...(attempts[0] ?? [here + "/" + want.name]));
  }
  return failures;
}

/** Every file in the fixture appears in the retrieved project, containing what was deployed. */
export function assertRetrievedContains(project: string, retrieved: string) {
  const base = "force-app/main/default";
  const files = walk(join(project, base)).map((p) =>
    relative(join(project, base), p),
  );
  assert.ok(files.length >= 9, "fixture files found");
  for (const file of files) {
    const got = join(retrieved, base, file);
    let text: string;
    try {
      text = readFileSync(got, "utf8");
    } catch {
      assert.fail("retrieved file is missing: " + file);
    }
    const lost = missing(
      parseXml(readFileSync(join(project, base, file), "utf8")),
      parseXml(text),
    );
    assert.deepEqual(lost, [], "retrieved file lost elements: " + file);
  }
}

/** Entry names from a zip's central directory. */
export function zipNames(zip: Buffer): string[] {
  const names: string[] = [];
  const end = zip.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  assert.ok(end >= 0, "zip end record");
  let at = zip.readUInt32LE(end + 16);
  for (let i = zip.readUInt16LE(end + 10); i > 0; i--) {
    const length = zip.readUInt16LE(at + 28);
    names.push(zip.subarray(at + 46, at + 46 + length).toString());
    at += 46 + length + zip.readUInt16LE(at + 30) + zip.readUInt16LE(at + 32);
  }
  return names;
}

/** Problem records in a CLI or jsforce result that carry the stored-component text. */
export function storedProblems(value: unknown, found: any[] = []): any[] {
  if (Array.isArray(value)) value.forEach((v) => storedProblems(v, found));
  else if (value && typeof value === "object") {
    const o = value as Record<string, unknown>;
    if (typeof o.problem === "string" && o.problem.includes(STORED))
      found.push(o);
    Object.values(o).forEach((v) => storedProblems(v, found));
  }
  return found;
}

export function list<T>(value: T | T[] | undefined): T[] {
  return value === undefined ? [] : Array.isArray(value) ? value : [value];
}

/** Deploys a zip through jsforce and waits for the final result with details. */
export async function deployAndWait(
  conn: Connection,
  zip: Buffer,
  options = {},
) {
  const started = await conn.metadata.deploy(zip, {
    singlePackage: true,
    ...options,
  });
  for (let i = 0; i < 120; i++) {
    const result = await conn.metadata.checkDeployStatus(started.id, true);
    if (result.done) return result;
    await new Promise((r) => setTimeout(r, 1000));
  }
  assert.fail("deploy did not finish");
}

/** Deletes components through destructiveChangesPost.xml. "No T named: X found" is a Warning on a successful deploy, so success covers it. */
export async function destroy(conn: Connection, members: Members) {
  const result = await deployAndWait(conn, destructiveZip(members));
  assert.equal(
    result.success,
    true,
    "destructive deploy succeeds: " + result.errorMessage,
  );
  return result;
}

export async function describeFails(conn: Connection, object: string) {
  await assert.rejects(conn.sobject(object).describe());
}
