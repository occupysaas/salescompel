// Plan 32 acceptance: Bulk API 2.0 through the public JSforce, simple-
// salesforce and `sf` clients and raw HTTP. Decisions and observed client
// behaviour: docs/compat/plan-32-bulk-api.md. Every client is pinned to API
// v65.0, the only version served. A failure note holds the step, the check
// and a code only, like candidate-lifecycle.ts.
import assert from "node:assert/strict";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import {
  startBulkWorker,
  stopBulkWorker,
  withoutBulkWorkers,
} from "./candidate-acceptance-service.ts";
import { cliFlows } from "./candidate-bulk-cli.ts";
import {
  JOB_DEADLINE_MS,
  KEY_FIELD,
  bulkBase,
  bulkHttp,
  csvObjects,
  errorCode,
  failureNote,
  finished,
  idsByPrefix,
  ingest,
  bomCsv,
  results,
  sleep,
  toCsv,
  type BulkContext,
  type Row,
} from "./candidate-bulk-support.ts";

export { failureNote } from "./candidate-bulk-support.ts";

export const bulkSteps = [
  "bulk/ingest-sf-cli",
  "bulk/export-sf-cli",
  "bulk/jsforce",
  "bulk/simple-salesforce",
  "bulk/failures-and-abort",
  "bulk/standalone-worker",
];

export interface BulkOptions {
  passed: Passed;
  admin: Connection;
  sfEnv: NodeJS.ProcessEnv;
}

/** More rows than one result page (PageRows is 50,000), so paging is needed. */
const SEED_ROWS = 50_500;
const poll = { pollTimeout: JOB_DEADLINE_MS, pollInterval: 500 };

export async function bulkFlows(c: GateContext, o: BulkOptions) {
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const state = { step: "start", check: "start" };
  const b: BulkContext = {
    c,
    admin: o.admin,
    token,
    http: bulkHttp(c, token),
    state,
    check: (label) => {
      state.check = label;
    },
    tag: (tag) => `p32-${c.runId.toLowerCase()}-${tag}`,
  };
  const step = async (id: string, perform: () => Promise<void>) => {
    state.step = id;
    state.check = "start";
    try {
      await perform();
    } catch (error) {
      process.stderr.write(failureNote(id, state.check, error) + "\n");
      throw error;
    }
    o.passed(id.replace(/^bulk\//, ""), "bulk");
  };

  await cliFlows(b, o.sfEnv, step);
  await step("bulk/jsforce", () => jsforceFlows(b));
  await step("bulk/simple-salesforce", () => pythonFlows(b));
  await step("bulk/failures-and-abort", () => failureFlows(b));
  await step("bulk/standalone-worker", () => standaloneFlow(b));
}

/** Deletes rows by id; hard delete first, the plain delete when it is refused. */
async function purge(b: BulkContext, ids: string[]) {
  if (!ids.length) return;
  const input = ids.map((Id) => ({ Id }));
  for (const operation of ["hardDelete", "delete"] as const) {
    try {
      await b.admin.bulk2.loadAndWaitForResults({
        object: "Account",
        operation,
        input,
        ...poll,
      });
      return;
    } catch {}
  }
}

async function jsforceFlows(b: BulkContext) {
  const bulk2 = b.admin.bulk2;
  const tag = b.tag("js");
  const small = [0, 1, 2].map((i) => ({
    Name: `${tag}-${i}`,
    Description: `first ${i}`,
  }));
  let seeded: string[] = [];
  let ids: string[] = [];
  try {
    b.check("insert");
    const inserted = await bulk2.loadAndWaitForResults({
      object: "Account",
      operation: "insert",
      input: small,
      ...poll,
    });
    assert.equal(inserted.successfulResults.length, small.length);
    assert.equal(inserted.failedResults.length, 0);
    assert.equal(inserted.unprocessedRecords.length, 0);
    ids = inserted.successfulResults.map((r) => r.sf__Id as string);
    assert.ok(ids.every((id) => /^[A-Za-z0-9]{15,18}$/.test(id)));

    b.check("update");
    const updated = await bulk2.loadAndWaitForResults({
      object: "Account",
      operation: "update",
      input: ids.map((Id) => ({ Id, Description: "second" })),
      ...poll,
    });
    assert.equal(updated.successfulResults.length, ids.length);
    assert.equal(updated.failedResults.length, 0);
    const rows = await b.admin.query<Row>(
      `SELECT Description FROM Account WHERE Name LIKE '${tag}-%'`,
    );
    assert.equal(rows.totalSize, small.length);
    assert.ok(rows.records.every((r) => r.Description === "second"));

    b.check("query-small");
    const few = await (
      await bulk2.query(
        `SELECT Id, Name FROM Account WHERE Name LIKE '${tag}-%' ORDER BY Name`,
        poll,
      )
    ).toArray();
    assert.deepEqual(
      few.map((r: Row) => r.Name),
      small.map((r) => r.Name),
    );

    b.check("seed");
    const seedTag = b.tag("js-big");
    const big = await bulk2.loadAndWaitForResults({
      object: "Account",
      operation: "insert",
      input: Array.from({ length: SEED_ROWS }, (_, i) => ({
        Name: `${seedTag}-${String(i).padStart(6, "0")}`,
      })),
      ...poll,
    });
    seeded = big.successfulResults.map((r) => r.sf__Id as string);
    assert.equal(seeded.length, SEED_ROWS);
    assert.equal(big.failedResults.length, 0);

    // JSforce 3.11 joins result pages into one CSV stream, so a later page's
    // header becomes a record and toArray can fail (G32-30): the pages are
    // followed over HTTP. simple-salesforce pages through its own client.
    b.check("query-pages");
    const soql = `SELECT Id, Name FROM Account WHERE Name LIKE '${seedTag}-%'`;
    const created = await b.http("POST", `${bulkBase}/query`, {
      operation: "query",
      query: soql,
    });
    assert.equal(created.status, 200);
    const end = Date.now() + JOB_DEADLINE_MS;
    for (;;) {
      const info = await b.http("GET", `${bulkBase}/query/${created.json.id}`);
      if (info.json.state === "JobComplete") break;
      assert.ok(info.json.state !== "Failed" && Date.now() < end);
      await sleep(250);
    }
    const all: Row[] = [];
    const sizes: number[] = [];
    for (let locator = ""; ;) {
      const page = await b.http(
        "GET",
        `${bulkBase}/query/${created.json.id}/results` +
          (locator ? `?locator=${encodeURIComponent(locator)}` : ""),
      );
      assert.equal(page.status, 200);
      const rows = csvObjects(page.text);
      assert.equal(
        Number(page.headers.get("Sforce-NumberOfRecords")),
        rows.length,
      );
      sizes.push(rows.length);
      all.push(...rows);
      locator = page.headers.get("Sforce-Locator") ?? "null";
      if (locator === "null") break;
      assert.ok(sizes.length < 10, "the locator chain ends");
    }
    assert.ok(sizes.length > 1 && sizes[0]! < SEED_ROWS);
    assert.equal(all.length, SEED_ROWS);
    assert.equal(new Set(all.map((r) => r.Id)).size, SEED_ROWS);
    assert.equal(new Set(all.map((r) => r.Name)).size, SEED_ROWS);
  } finally {
    await purge(b, [...ids, ...seeded]);
  }
}

async function pythonFlows(b: BulkContext) {
  const { c } = b;
  const tag = b.tag("py");
  const file = (name: string) => join(c.scratch, `p32-py-${name}.csv`);
  const keys = [0, 1, 2].map((i) => `${tag}-k${i}`);
  b.check("files");
  await writeFile(
    file("insert"),
    toCsv(
      ["Name", "Description"],
      [0, 1, 2, 3].map((i) => [`${tag}-i${i}`, `py ${i}`]),
    ),
  );
  for (const [name, suffix] of [
    ["upsert1", ""],
    ["upsert2", "-v2"],
  ] as const)
    await writeFile(
      file(name),
      toCsv(
        [KEY_FIELD, "Name"],
        keys.map((k, i) => [k, `${tag}-u${i}${suffix}`]),
      ),
    );
  try {
    b.check("probe");
    const out = (await pythonProbe(c, b.token, "--bulk", {
      COMPAT_PROBE_BODY: JSON.stringify({
        insert: file("insert"),
        upsert1: file("upsert1"),
        upsert2: file("upsert2"),
        key: KEY_FIELD,
        soql: `SELECT Id, Name FROM Account WHERE Name LIKE '${tag}-i%' ORDER BY Name`,
        page: 2,
      }),
    })) as Row;
    assert.equal(out.error, undefined);
    b.check("insert");
    assert.equal(out.insert.processed, 4);
    assert.equal(out.insert.failed, 0);
    b.check("upsert");
    for (const [run, created] of [
      [out.upsert1, "true"],
      [out.upsert2, "false"],
    ] as const) {
      assert.equal(run.processed, keys.length);
      assert.equal(run.failed, 0);
      const ok = await results(b.http, run.job_id, "successfulResults");
      assert.deepEqual(
        ok.map((r) => r["sf__Created"]),
        keys.map(() => created),
      );
    }
    const rows = await b.admin.query<Row>(
      `SELECT Name FROM Account WHERE ${KEY_FIELD} LIKE '${tag}-k%' ORDER BY Name`,
    );
    assert.deepEqual(
      rows.records.map((r) => r.Name),
      keys.map((_, i) => `${tag}-u${i}-v2`),
    );
    b.check("query");
    assert.deepEqual(
      out.names,
      [0, 1, 2, 3].map((i) => `${tag}-i${i}`),
    );
    assert.ok(out.pages >= 2, "results arrive in pages");
  } finally {
    await purge(b, await idsByPrefix(b, tag));
  }
}

async function failureFlows(b: BulkContext) {
  const { c, http } = b;
  const tag = b.tag("fail");
  const created: string[] = [];
  try {
    b.check("partial-failure");
    const partial = await ingest(
      http,
      { object: "Account", operation: "insert" },
      toCsv(
        ["Name", "Description"],
        [
          [`${tag}-ok1`, "kept"],
          ["", "missing name"],
          [`${tag}-ok2`, "kept"],
        ],
      ),
    );
    const info = await finished(http, partial);
    assert.equal(info.state, "JobComplete");
    assert.equal(info.numberRecordsProcessed, 3);
    assert.equal(info.numberRecordsFailed, 1);
    const ok = await results(http, partial, "successfulResults");
    created.push(...ok.map((r) => r["sf__Id"]!));
    assert.deepEqual(ok.map((r) => r["Name"]).sort(), [
      `${tag}-ok1`,
      `${tag}-ok2`,
    ]);
    assert.ok(ok.every((r) => r["sf__Created"] === "true"));
    const failed = await results(http, partial, "failedResults");
    assert.equal(failed.length, 1);
    assert.match(failed[0]!["sf__Error"]!, /^REQUIRED_FIELD_MISSING:/);
    assert.equal(failed[0]!["Description"], "missing name");
    assert.equal(failed[0]!["sf__Id"], "");
    const left = await results(http, partial, "unprocessedrecords");
    assert.equal(left.length, 0);

    b.check("abort");
    const doomed = await ingest(
      http,
      { object: "Account", operation: "insert" },
      toCsv(["Name"], [[`${tag}-abort`]]),
      false,
    );
    const aborted = await http("PATCH", `${bulkBase}/ingest/${doomed}`, {
      state: "Aborted",
    });
    assert.equal(aborted.status, 200);
    assert.equal(aborted.json.state, "Aborted");
    assert.equal(
      (await http("GET", `${bulkBase}/ingest/${doomed}`)).json.state,
      "Aborted",
    );
    const reopen = await http("PATCH", `${bulkBase}/ingest/${doomed}`, {
      state: "UploadComplete",
    });
    assert.equal(reopen.status, 400);
    await sleep(1000);
    assert.equal((await idsByPrefix(b, `${tag}-abort`)).length, 0);
    const late = await http("PATCH", `${bulkBase}/ingest/${partial}`, {
      state: "Aborted",
    });
    assert.equal(late.status, 400);
    assert.equal(errorCode(late), "INVALIDJOBSTATE");

    b.check("malformed-file");
    const bad = await ingest(
      http,
      { object: "Account", operation: "insert" },
      toCsv(["Name", "Bogus__c"], [[`${tag}-bad`, "x"]]),
    );
    const failedJob = await finished(http, bad);
    assert.equal(failedJob.state, "Failed");
    assert.match(failedJob.errorMessage, /^InvalidBatch : /);
    assert.equal(failedJob.numberRecordsProcessed, 0);
    assert.equal((await idsByPrefix(b, `${tag}-bad`)).length, 0);

    b.check("bom");
    // D32-18: a leading BOM is not stripped; the first header is BOM + Name.
    const bom = await ingest(
      http,
      { object: "Account", operation: "insert" },
      bomCsv([[`${tag}-bom`, "x"]]),
    );
    const bomJob = await finished(http, bom);
    assert.equal(bomJob.state, "Failed");
    assert.equal(
      bomJob.errorMessage,
      "InvalidBatch : Field name not found : \ufeffName",
    );
    assert.equal(bomJob.numberRecordsProcessed, 0);
    assert.equal((await idsByPrefix(b, `${tag}-bom`)).length, 0);

    b.check("other-users-job");
    const mine = await ingest(
      http,
      { object: "Account", operation: "insert" },
      toCsv(["Name"], [[`${tag}-mine`]]),
      false,
    );
    const strangers = [
      ["other-user", c.tokens.restricted],
      ["other-tenant", c.tokens.other],
    ] as const;
    for (const [label, other] of strangers) {
      b.check(label);
      assert.ok(other);
      const theirs = bulkHttp(c, other);
      for (const [method, path, body] of [
        ["GET", `${bulkBase}/ingest/${mine}`],
        ["GET", `${bulkBase}/ingest/${mine}/successfulResults`],
        ["PATCH", `${bulkBase}/ingest/${mine}`, { state: "Aborted" }],
        ["DELETE", `${bulkBase}/ingest/${mine}`],
      ] as const) {
        const r = await theirs(method, path, body);
        assert.equal(r.status, 404);
        assert.equal(errorCode(r), "NOT_FOUND");
      }
    }
    b.check("owner-still-sees-job");
    const still = await http("GET", `${bulkBase}/ingest/${mine}`);
    assert.equal(still.status, 200);
    assert.equal(still.json.state, "Open");
    await http("PATCH", `${bulkBase}/ingest/${mine}`, { state: "Aborted" });
  } finally {
    await purge(b, created);
  }
}

/** With no workers in serve, a job waits; `salescompel bulk worker` runs it. */
async function standaloneFlow(b: BulkContext) {
  const { c } = b;
  const tag = b.tag("solo");
  await withoutBulkWorkers(c, async () => {
    let ids: string[] = [];
    try {
      b.check("queued-without-workers");
      const id = await ingest(
        b.http,
        { object: "Account", operation: "insert" },
        toCsv(["Name"], [[`${tag}-0`], [`${tag}-1`]]),
      );
      // Waiting longer can only make this pass, never fail.
      await sleep(2000);
      const waiting = await b.http("GET", `${bulkBase}/ingest/${id}`);
      assert.equal(waiting.status, 200);
      assert.equal(waiting.json.state, "UploadComplete");

      b.check("standalone-worker");
      const worker = startBulkWorker(c, 1);
      try {
        const done = await finished(b.http, id);
        assert.equal(done.state, "JobComplete");
        assert.equal(done.numberRecordsProcessed, 2);
        assert.equal(done.numberRecordsFailed, 0);
        ids = (await results(b.http, id, "successfulResults")).map(
          (r) => r["sf__Id"]!,
        );
        assert.equal(ids.length, 2);
      } finally {
        await stopBulkWorker(worker);
      }
    } finally {
      await purge(b, ids);
    }
  });
}
