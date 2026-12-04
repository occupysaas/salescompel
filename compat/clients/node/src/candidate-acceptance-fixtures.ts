import { open, readFile, lstat } from "node:fs/promises";
import { request as httpsRequest } from "node:https";
import { join } from "node:path";
import type { CandidateExchange } from "./candidate-openapi-model.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
export interface FixtureEvent {
  schemaVersion: 1;
  runId: string;
  operationId: string;
  principal: "admin" | "restricted" | "other";
  object: string;
  resource?: "listview";
  names: string[];
  kind: "intent" | "known" | "deleted" | "absent" | "rejected";
  id?: string;
}
/** Open JSON object returned by a candidate endpoint; shape varies by operation. */
export type JsonRecord = Record<string, any>;
export interface Response {
  status: number;
  body: JsonRecord | null;
  exchange?: CandidateExchange;
}
export type Requester = (
  c: GateContext,
  role: FixtureEvent["principal"],
  path: string,
  method?: string,
  body?: unknown,
) => Promise<Response>;
export async function candidateRequest(
  c: Pick<GateContext, "url" | "scratch" | "tokens">,
  role: FixtureEvent["principal"],
  path: string,
  method = "GET",
  body?: unknown,
): Promise<Response> {
  if (!path.startsWith("/services/")) throw new Error("RESULT");
  const url = new URL(c.url);
  if (
    url.protocol !== "https:" ||
    !["localhost", "127.0.0.1"].includes(url.hostname)
  )
    throw new Error("SOURCE");
  const ca = await readFile(join(c.scratch, "cert.pem"));
  return new Promise((resolve, reject) => {
    const req = httpsRequest(
      new URL(path, url),
      {
        method,
        ca,
        headers: {
          Authorization: `Bearer ${c.tokens[role]}`,
          "Content-Type": "application/json",
        },
        timeout: 15000,
      },
      (res) => {
        const chunks: Buffer[] = [];
        let size = 0;
        res.on("data", (d) => {
          size += d.length;
          if (size > 8 * 1024 * 1024) req.destroy(new Error("RESULT"));
          else chunks.push(d);
        });
        res.on("end", () => {
          try {
            const text = Buffer.concat(chunks).toString("utf8");
            resolve({
              status: res.statusCode ?? 0,
              body: text ? JSON.parse(text) : null,
              exchange: {
                method,
                path,
                request: {
                  contentType: body === undefined ? null : "application/json",
                  ...(body === undefined
                    ? {}
                    : { body: Buffer.from(JSON.stringify(body)) }),
                },
                response: {
                  status: res.statusCode ?? 0,
                  contentType: res.headers["content-type"] ?? null,
                  body: Buffer.concat(chunks),
                },
              },
            });
          } catch {
            reject(new Error("RESULT"));
          }
        });
        res.on("error", () => reject(new Error("PROCESS")));
      },
    );
    req.on("timeout", () => req.destroy(new Error("TIMEOUT")));
    req.on("error", () => reject(new Error("PROCESS")));
    req.end(body === undefined ? undefined : JSON.stringify(body));
  });
}
export async function recordFixtureEvent(path: string, e: FixtureEvent) {
  if (
    e.schemaVersion !== 1 ||
    !/^[a-f0-9]{24}$/.test(e.runId) ||
    !e.operationId ||
    (e.resource !== undefined && e.resource !== "listview") ||
    !/^(Account|Contact|Lead|Opportunity|[A-Za-z][A-Za-z0-9_]*__c)$/.test(
      e.object,
    ) ||
    !["admin", "restricted", "other"].includes(e.principal) ||
    !["intent", "known", "deleted", "absent", "rejected"].includes(e.kind) ||
    !e.names.length ||
    e.names.some((n) => typeof n !== "string" || n.length > 255) ||
    (e.id && !/^[a-zA-Z0-9]{18}$/.test(e.id))
  )
    throw new Error("FIXTURES");
  const info = await lstat(path);
  if (!info.isFile() || info.isSymbolicLink() || info.mode & 0o077)
    throw new Error("FIXTURES");
  const f = await open(path, "a");
  try {
    await f.writeFile(JSON.stringify(e) + "\n");
    await f.sync();
  } finally {
    await f.close();
  }
}
/** The field whose value cleanup compares with the journaled names. */
export function fixtureNameField(object: string) {
  return ["Contact", "Lead"].includes(object) ? "LastName" : "Name";
}
export async function cleanupFixtures(
  c: GateContext,
  request: Requester = candidateRequest,
) {
  let unknownIntents = 0,
    records = 0,
    verified = true;
  try {
    const text = await readFile(c.fixtureJournal, "utf8");
    if (text && !text.endsWith("\n")) throw new Error("FIXTURES");
    const states = new Map<string, FixtureEvent>();

    for (const raw of text.trim().split("\n").filter(Boolean)) {
      const e = JSON.parse(raw) as FixtureEvent;
      if (e.runId !== c.runId) throw new Error("FIXTURES");
      const prev = states.get(e.operationId);
      if (e.kind === "intent") {
        if (prev) throw new Error("FIXTURES");
        states.set(e.operationId, e);
      } else {
        if (
          !prev ||
          e.object !== prev.object ||
          e.resource !== prev.resource ||
          e.principal !== prev.principal ||
          JSON.stringify(e.names) !== JSON.stringify(prev.names) ||
          (e.kind === "rejected"
            ? !!e.id || prev.kind !== "intent"
            : !e.id || !/^[A-Za-z0-9]{18}$/.test(e.id)) ||
          (prev.id && prev.id !== e.id)
        )
          throw new Error("FIXTURES");
        states.set(e.operationId, e);
      }
    }
    // A converted lead goes before the records it names, and children go before
    // their parents.
    const first = ["Lead", "Opportunity", "Contact"];
    const priority = (object: string) =>
      first.includes(object) ? first.indexOf(object) : first.length;
    for (const e of [...states.values()].sort(
      (a, b) => priority(a.object) - priority(b.object),
    )) {
      if (e.kind === "rejected") continue;
      if (!e.id) {
        unknownIntents++;
        verified = false;
        continue;
      }
      records++;
      const suffix = `${e.object}/${e.resource === "listview" ? "listviews/" : ""}${e.id}`;
      const path = `/services/data/v65.0/sobjects/${suffix}`;
      try {
        let r = await request(c, e.principal, path);
        if (r.status !== 404) {
          const nameValue = r.body?.[
            e.resource === "listview" ? "label" : fixtureNameField(e.object)
          ] as string | undefined;
          if (r.status !== 200 || !e.names.some((n) => n === nameValue))
            throw new Error("FIXTURES");
          // Static restricted tokens own nothing, so they can't delete
          // (Plan 34, D34-32); the tenant's admin token can.
          const deleter = e.principal === "restricted" ? "admin" : e.principal;
          const deletePath =
            e.resource === "listview"
              ? `/services/data/v65.0/candidate/sobjects/${suffix}`
              : path;
          r = await request(c, deleter, deletePath, "DELETE");
          if (![204, 404].includes(r.status)) throw new Error("CLEANUP");
          await recordFixtureEvent(c.fixtureJournal, { ...e, kind: "deleted" });
        }
        const absent = await request(c, e.principal, path);
        if (absent.status !== 404) throw new Error("CLEANUP");
        await recordFixtureEvent(c.fixtureJournal, { ...e, kind: "absent" });
        if (e.object === "Opportunity" && !e.resource) {
          // Children are system-written or unnamed; their journaled parent owns cleanup.
          for (const child of [
            "OpportunityContactRole",
            "OpportunityHistory",
          ]) {
            const q = `SELECT Id FROM ${child} WHERE OpportunityId = '${e.id}'`;
            const rows = await request(
              c,
              "admin",
              `/services/data/v65.0/query?q=${encodeURIComponent(q)}`,
            );
            if (
              rows.status !== 200 ||
              rows.body?.totalSize !== 0 ||
              !Array.isArray(rows.body?.records) ||
              rows.body.records.length !== 0 ||
              rows.body.done !== true
            )
              verified = false;
          }
        }
      } catch {
        verified = false;
      }
    }
  } catch {
    verified = false;
    unknownIntents++;
  }
  return {
    verified,
    records,
    unknownIntents,
    retainedPrincipals: true as const,
    processesStopped: false,
  };
}
export async function createFixture(
  c: GateContext,
  operationId: string,
  object: FixtureEvent["object"],
  data: Record<string, any>,
  names: string[],
  principal: FixtureEvent["principal"] = "admin",
) {
  const e: FixtureEvent = {
    schemaVersion: 1,
    runId: c.runId,
    operationId,
    principal,
    object,
    names,
    kind: "intent",
  };
  await recordFixtureEvent(c.fixtureJournal, e);
  const r = await candidateRequest(
    c,
    principal,
    `/services/data/v65.0/sobjects/${object}`,
    "POST",
    data,
  );
  if (r.status !== 201 || !r.body?.success || typeof r.body.id !== "string")
    throw new Error("ASSERTION");
  await recordFixtureEvent(c.fixtureJournal, {
    ...e,
    kind: "known",
    id: r.body.id,
  });
  return r.body.id as string;
}

export async function trackFixtureAttempt<T extends { id?: string }>(
  path: string | undefined,
  event: FixtureEvent,
  perform: () => Promise<T>,
  rejectedCodes: string[] = [],
): Promise<T> {
  if (path) await recordFixtureEvent(path, event);
  try {
    const result = await perform();
    if (path && result.id)
      await recordFixtureEvent(path, {
        ...event,
        kind: "known",
        id: result.id,
      });
    return result;
  } catch (error: unknown) {
    const err = error as { errorCode?: string } | null | undefined;
    if (
      path &&
      typeof err?.errorCode === "string" &&
      rejectedCodes.includes(err.errorCode)
    )
      await recordFixtureEvent(path, { ...event, kind: "rejected" });
    throw error;
  }
}

/** The records that the answer to a lead conversion names. */
export interface ConvertedRecords {
  accountId: string;
  contactId: string;
  opportunityId: string | null;
}
/**
 * Journals the records a lead conversion creates, which no create request
 * names. The intents are written before the request. Call the returned function
 * with the answer, or with null when the server refused. Without an answer,
 * don't call it: the intents then stay unknown, and cleanup reports them.
 */
export async function trackConversion(
  path: string,
  event: Pick<FixtureEvent, "runId" | "operationId" | "principal">,
  lead: { Company: string; LastName: string },
  args: Record<string, unknown>,
) {
  const intents = new Map<keyof ConvertedRecords, FixtureEvent>();
  const intend = (key: keyof ConvertedRecords, object: string, name: string) =>
    intents.set(key, {
      schemaVersion: 1,
      runId: event.runId,
      operationId: `${event.operationId}-${object}`,
      principal: event.principal,
      object,
      names: [name],
      kind: "intent",
    });
  if (!args.accountId) intend("accountId", "Account", lead.Company);
  if (!args.contactId) intend("contactId", "Contact", lead.LastName);
  if (!args.doNotCreateOpportunity && !args.opportunityId)
    intend(
      "opportunityId",
      "Opportunity",
      String(args.opportunityName || lead.Company),
    );
  for (const e of intents.values()) await recordFixtureEvent(path, e);
  return async (result: ConvertedRecords | null) => {
    for (const [key, e] of intents) {
      if (!result) {
        await recordFixtureEvent(path, { ...e, kind: "rejected" });
        continue;
      }
      // A record the answer does not name stays unknown.
      const id = result[key];
      if (id) await recordFixtureEvent(path, { ...e, kind: "known", id });
    }
  };
}
