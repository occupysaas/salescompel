// Plan 32 acceptance, `sf`: data import, export, upsert and delete bulk. The
// CLI is pinned to API v65.0 (it would pick v68.0 otherwise). `sf` uploads the
// file in one chunked PUT. A failure note holds codes only.
import assert from "node:assert/strict";
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { sfAs } from "./candidate-permissions.ts";
import {
  KEY_FIELD,
  csvObjects,
  idsByPrefix,
  results,
  toCsv,
  type BulkContext,
  type Row,
  type Step,
} from "./candidate-bulk-support.ts";

/** Cells with quoted delimiters, newlines and multibyte text. */
export function cliRows(tag: string) {
  const plain = `${tag}-0`;
  return [
    [plain, "plain"],
    [`${tag}-1, with comma and "quotes"`, 'a,b "quoted", c'],
    [`${tag}-2`, "line one\nline two\n\nafter a blank line"],
    [`${tag}-3`, "héllo wörld 日本語 😀 ünï"],
    [`${tag}-4`, "ends with a comma,"],
  ];
}

const soqlString = (v: string) =>
  v.replaceAll("\\", "\\\\").replaceAll("'", "\\'");

export async function cliFlows(
  b: BulkContext,
  sfEnv: NodeJS.ProcessEnv,
  step: Step,
) {
  const { c } = b;
  const env = { ...sfEnv, SF_ACCESS_TOKEN: b.token };
  const alias = "p32-admin-" + c.runId;
  const run = async (args: string[]) => {
    const r = await sfAs(c, env, args, {
      prefix: "Bulk",
      stage: b.state.step,
      check: b.state.check,
    });
    assert.equal(r.exit, 0, "CLI command succeeds");
    return r.json.result as Row;
  };
  const target = ["--target-org", alias, "--api-version", "65.0"];
  const file = (name: string) => join(c.scratch, `p32-${name}.csv`);
  const names = (rows: string[][]) => rows.map((r) => r[0]!);
  const count = async (prefix: string) => (await idsByPrefix(b, prefix)).length;
  const deleteBulk = async (prefix: string) => {
    const ids = await idsByPrefix(b, prefix);
    await writeFile(
      file("ids"),
      toCsv(
        ["Id"],
        ids.map((id) => [id]),
      ),
    );
    const r = await run([
      "data",
      "delete",
      "bulk",
      ...target,
      "--sobject",
      "Account",
      "--file",
      file("ids"),
      "--wait",
      "5",
    ]);
    assert.equal(Number(r.jobInfo?.numberRecordsFailed ?? 0), 0);
    return ids.length;
  };

  const imported = cliRows(b.tag("cli-in"));
  await step("bulk/ingest-sf-cli", async () => {
    b.check("login");
    await run([
      "org",
      "login",
      "access-token",
      "--instance-url",
      c.url,
      "--alias",
      alias,
      "--no-prompt",
    ]);
    b.check("import");
    await writeFile(file("import"), toCsv(["Name", "Description"], imported));
    const r = await run([
      "data",
      "import",
      "bulk",
      ...target,
      "--sobject",
      "Account",
      "--file",
      file("import"),
      "--wait",
      "5",
    ]);
    // `data import bulk` prints counts only; the delete and upsert commands
    // print the job info.
    assert.match(String(r.jobId), /^750[A-Za-z0-9]{12,15}$/);
    assert.equal(r.processedRecords, imported.length);
    assert.equal(r.successfulRecords, imported.length);
    assert.equal(r.failedRecords, 0);
    assert.equal(await count(b.tag("cli-in")), imported.length);

    // Upsert on the external ID field, twice: creates, then updates.
    const tag = b.tag("cli-up");
    const keys = [0, 1, 2].map((i) => `${tag}-k${i}`);
    const upsert = async (label: string, suffix: string) => {
      b.check(label);
      await writeFile(
        file("upsert"),
        toCsv(
          [KEY_FIELD, "Name"],
          keys.map((k, i) => [k, `${tag}-${i}${suffix}`]),
        ),
      );
      const out = await run([
        "data",
        "upsert",
        "bulk",
        ...target,
        "--sobject",
        "Account",
        "--file",
        file("upsert"),
        "--external-id",
        KEY_FIELD,
        "--wait",
        "5",
      ]);
      const id = (out.jobInfo?.id ?? out.id) as string;
      assert.match(id, /^[A-Za-z0-9]{15,18}$/);
      assert.equal(Number(out.jobInfo?.numberRecordsFailed ?? 0), 0);
      const ok = await results(b.http, id, "successfulResults");
      assert.equal(ok.length, keys.length);
      return ok.map((r) => r["sf__Created"]);
    };
    assert.deepEqual(await upsert("upsert-creates", ""), [
      "true",
      "true",
      "true",
    ]);
    assert.deepEqual(await upsert("upsert-updates", "-v2"), [
      "false",
      "false",
      "false",
    ]);
    b.check("upsert-rows");
    const rows = await b.admin.query<Row>(
      `SELECT Name FROM Account WHERE ${KEY_FIELD} LIKE '${tag}-k%' ORDER BY Name`,
    );
    assert.deepEqual(
      rows.records.map((r) => r.Name),
      keys.map((_, i) => `${tag}-${i}-v2`),
    );
    b.check("delete");
    const removed = await deleteBulk(tag);
    assert.equal(removed, keys.length);
    assert.equal(await count(tag), 0);
  });

  await step("bulk/export-sf-cli", async () => {
    b.check("export");
    const prefix = b.tag("cli-in");
    await run([
      "data",
      "export",
      "bulk",
      ...target,
      "--query",
      `SELECT Name, Description FROM Account WHERE Name LIKE '${soqlString(prefix)}%' ORDER BY Name`,
      "--output-file",
      file("export"),
      "--result-format",
      "csv",
      "--wait",
      "5",
    ]);
    const exported = csvObjects(await readFile(file("export"), "utf8"));
    b.check("cells-equal");
    assert.equal(exported.length, imported.length);
    const byName = new Map(exported.map((r) => [r["Name"], r["Description"]]));
    for (const [name, description] of imported)
      assert.equal(byName.get(name), description);
    assert.deepEqual([...byName.keys()].sort(), names(imported).sort());
    b.check("delete");
    assert.equal(await deleteBulk(prefix), imported.length);
    assert.equal(await count(prefix), 0);
  });
}
