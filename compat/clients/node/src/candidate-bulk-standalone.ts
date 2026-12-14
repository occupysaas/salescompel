// Plan 32 acceptance, `salescompel bulk worker`: a job queued while the server
// runs no Bulk workers waits, then a standalone worker finishes it. The step
// restarts the candidate, which only the gate's own process owns, so it runs
// there, after the OAuth worker child (whose context is a copy). Requests
// trust the run's private CA explicitly, as that process never loaded it.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { request as httpsRequest } from "node:https";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  startBulkWorker,
  stopBulkWorker,
  withoutBulkWorkers,
} from "./candidate-acceptance-service.ts";
import {
  bulkBase,
  csvObjects,
  failureNote,
  finished,
  ingest,
  toCsv,
  type BulkHttp,
  type Row,
} from "./candidate-bulk-support.ts";

export const STANDALONE_STEP = "bulk/standalone-worker";

/**
 * The BulkHttp shape over node:https, pinned to the run's certificate. An
 * empty token sends no Authorization header.
 */
export function pinnedBulkHttp(c: GateContext, token: string): BulkHttp {
  const base = new URL(c.url);
  let ca: Promise<Buffer> | undefined;
  return async (method, path, body, headers = {}) => {
    const target = new URL(path, base);
    assert.equal(target.origin, base.origin);
    ca ??= readFile(join(c.scratch, "cert.pem"));
    const text = typeof body === "string";
    const payload =
      body === undefined ? undefined : text ? body : JSON.stringify(body);
    const res = await new Promise<{
      status: number;
      raw: string;
      headers: Headers;
    }>(async (resolve, reject) => {
      const req = httpsRequest(
        target,
        {
          method,
          ca: await ca,
          timeout: 60000,
          headers: {
            ...(token ? { Authorization: `Bearer ${token}` } : {}),
            ...(payload === undefined
              ? {}
              : { "Content-Type": text ? "text/csv" : "application/json" }),
            ...headers,
          },
        },
        (r) => {
          const chunks: Buffer[] = [];
          r.on("data", (d: Buffer) => chunks.push(d));
          r.on("end", () => {
            const h = new Headers();
            for (const [k, v] of Object.entries(r.headers))
              if (v !== undefined)
                h.set(k, Array.isArray(v) ? v.join(", ") : v);
            resolve({
              status: r.statusCode ?? 0,
              raw: Buffer.concat(chunks).toString("utf8"),
              headers: h,
            });
          });
          r.on("error", reject);
        },
      );
      req.on("timeout", () => req.destroy(new Error("TIMEOUT")));
      req.on("error", reject);
      req.end(payload);
    });
    let json: any;
    try {
      json = JSON.parse(res.raw);
    } catch {}
    return { status: res.status, text: res.raw, json, headers: res.headers };
  };
}

/** Runs the step; returns its id when it passed, throws otherwise. */
export async function standaloneWorkerStep(c: GateContext): Promise<string> {
  const http = pinnedBulkHttp(c, c.tokens.admin);
  const tag = `p32-${c.runId.toLowerCase()}-solo`;
  let check = "start";
  try {
    await withoutBulkWorkers(c, async () => {
      let ids: string[] = [];
      try {
        check = "queued-without-workers";
        const id = await ingest(
          http,
          { object: "Account", operation: "insert" },
          toCsv(["Name"], [[`${tag}-0`], [`${tag}-1`]]),
        );
        // Waiting longer can only make this pass, never fail.
        await new Promise((r) => setTimeout(r, 2000));
        const waiting = await http("GET", `${bulkBase}/ingest/${id}`);
        assert.equal(waiting.status, 200);
        assert.equal(waiting.json.state, "UploadComplete");

        check = "standalone-worker";
        const worker = startBulkWorker(c, 1);
        try {
          const done = await finished(http, id);
          assert.equal(done.state, "JobComplete");
          assert.equal(done.numberRecordsProcessed, 2);
          assert.equal(done.numberRecordsFailed, 0);
          const ok = await http(
            "GET",
            `${bulkBase}/ingest/${id}/successfulResults`,
          );
          assert.equal(ok.status, 200);
          ids = csvObjects(ok.text).map((r: Row) => r["sf__Id"] as string);
          assert.equal(ids.length, 2);
        } finally {
          await stopBulkWorker(worker);
        }
      } finally {
        for (const id of ids)
          await http(
            "DELETE",
            `/services/data/v65.0/sobjects/Account/${encodeURIComponent(id)}`,
          );
      }
    });
  } catch (error) {
    process.stderr.write(failureNote(STANDALONE_STEP, check, error) + "\n");
    throw error;
  }
  return STANDALONE_STEP;
}
