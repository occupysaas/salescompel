// Plan 32 acceptance helpers: failure notes, CSV, and raw HTTP for the Bulk
// API 2.0 jobs. Decisions: docs/compat/plan-32-bulk-api.md. Nothing here
// prints a record value, a name or an id.
import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";

export type Row = Record<string, any>;
export const bulkBase = "/services/data/v65.0/jobs";
/** Generous: only a hang reaches it. */
export const JOB_DEADLINE_MS = 180_000;

/** The note printed when a step fails: static labels and codes only. */
export function failureNote(
  step: string,
  check: string,
  error: unknown,
  area = "Bulk",
) {
  const e = (error ?? {}) as Row;
  const safe = (v: unknown) =>
    typeof v === "number" ||
    (typeof v === "string" && /^[A-Za-z0-9_]{1,64}$/.test(v))
      ? String(v)
      : "";
  // A bare Error("PROCESS") carries its code word as the message; any other
  // message may hold a value and stays out.
  const word =
    typeof e.message === "string" && /^[A-Z_]{2,32}$/.test(e.message)
      ? e.message
      : "";
  const codes = [e.errorCode, e.statusCode, e.code, e.exit, word]
    .map(safe)
    .filter(Boolean);
  return `${area} ${step} check ${check}: ${codes.join(" ") || "failed"}`;
}

const quoted = /[",\n\r]/;
export const cell = (value: string) =>
  quoted.test(value) ? `"${value.replaceAll('"', '""')}"` : value;
export const toCsv = (header: string[], rows: string[][]) =>
  [header, ...rows].map((r) => r.map(cell).join(",")).join("\n") + "\n";

/** A Name,Description CSV that starts with a UTF-8 byte order mark. */
export const bomCsv = (rows: string[][]) =>
  "\ufeff" + toCsv(["Name", "Description"], rows);

/** A small RFC 4180 reader: quoted cells hold commas, quotes and newlines. */
export function parseCsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let value = "";
  let inside = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!;
    if (inside) {
      if (ch === '"' && text[i + 1] === '"') {
        value += '"';
        i++;
      } else if (ch === '"') inside = false;
      else value += ch;
    } else if (ch === '"') inside = true;
    else if (ch === ",") {
      row.push(value);
      value = "";
    } else if (ch === "\n" || ch === "\r") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      row.push(value);
      rows.push(row);
      row = [];
      value = "";
    } else value += ch;
  }
  if (value !== "" || row.length) {
    row.push(value);
    rows.push(row);
  }
  return rows;
}

/** Rows keyed by header, from a CSV with a header line. */
export function csvObjects(text: string): Row[] {
  const [header, ...rows] = parseCsv(text);
  assert.ok(header, "header line");
  return rows.map((r) => Object.fromEntries(header.map((h, i) => [h, r[i]])));
}

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Raw Bulk requests as one principal. The body is JSON, CSV text, or none. */
export function bulkHttp(c: GateContext, token: string) {
  return async (
    method: string,
    path: string,
    body?: Row | string,
    headers: Record<string, string> = {},
  ) => {
    const url = new URL(c.url);
    const target = new URL(path, url);
    assert.equal(target.origin, url.origin);
    const text = typeof body === "string";
    const response = await fetch(target, {
      method,
      redirect: "manual",
      headers: {
        Authorization: `Bearer ${token}`,
        ...(body === undefined
          ? {}
          : { "Content-Type": text ? "text/csv" : "application/json" }),
        ...headers,
      },
      body: body === undefined ? undefined : text ? body : JSON.stringify(body),
    });
    const raw = await response.text();
    let json: any;
    try {
      json = JSON.parse(raw);
    } catch {}
    return {
      status: response.status,
      text: raw,
      json,
      headers: response.headers,
    };
  };
}
export type BulkHttp = ReturnType<typeof bulkHttp>;

export const errorCode = (r: { json?: any }) =>
  (r.json as { errorCode?: string }[] | undefined)?.[0]?.errorCode;

/** Creates an ingest job, uploads once, closes it; returns the job id. */
export async function ingest(
  http: BulkHttp,
  job: Row,
  csv: string,
  close = true,
) {
  const created = await http("POST", `${bulkBase}/ingest`, {
    columnDelimiter: "COMMA",
    lineEnding: "LF",
    ...job,
  });
  assert.equal(created.status, 200);
  const id = created.json.id as string;
  const put = await http("PUT", `${bulkBase}/ingest/${id}/batches`, csv);
  assert.equal(put.status, 201);
  if (close) {
    const closed = await http("PATCH", `${bulkBase}/ingest/${id}`, {
      state: "UploadComplete",
    });
    assert.equal(closed.status, 200);
  }
  return id;
}

/** Polls until the job reaches a final state, or the deadline passes. */
export async function finished(http: BulkHttp, id: string) {
  const end = Date.now() + JOB_DEADLINE_MS;
  for (;;) {
    const info = await http("GET", `${bulkBase}/ingest/${id}`);
    assert.equal(info.status, 200);
    if (["JobComplete", "Failed", "Aborted"].includes(info.json.state))
      return info.json as Row;
    assert.ok(Date.now() < end, "job finishes before the deadline");
    await sleep(250);
  }
}

export async function results(
  http: BulkHttp,
  id: string,
  kind: "successfulResults" | "failedResults" | "unprocessedrecords",
) {
  const r = await http("GET", `${bulkBase}/ingest/${id}/${kind}`);
  assert.equal(r.status, 200);
  return csvObjects(r.text);
}

/** What every journey shares. `check` names the current check for the failure note. */
export interface BulkContext {
  c: GateContext;
  admin: import("jsforce").Connection;
  token: string;
  http: BulkHttp;
  state: { step: string; check: string };
  check: (label: string) => void;
  /** A run-unique name prefix, lower case: `p32-<run>-<tag>`. */
  tag: (tag: string) => string;
}
export type Step = (id: string, perform: () => Promise<void>) => Promise<void>;

/** The external ID field the upsert journeys use: Account's seeded Compat_Key__c. */
export const KEY_FIELD = "Compat_Key__c";

/** Ids of the Account rows whose Name starts with the prefix. */
export async function idsByPrefix(b: BulkContext, prefix: string) {
  const rows = await b.admin.query<Row>(
    `SELECT Id FROM Account WHERE Name LIKE '${prefix}%'`,
  );
  const ids = rows.records.map((r) => r.Id as string);
  let page = rows;
  while (!page.done && page.nextRecordsUrl) {
    page = await b.admin.queryMore<Row>(page.nextRecordsUrl);
    ids.push(...page.records.map((r) => r.Id as string));
  }
  return ids;
}
