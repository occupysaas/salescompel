// Plan 99 acceptance: the User Interface API through an unmodified JSforce
// connection (conn.request). Object info and picklist values of Account, then
// an Account created, read with its layout, updated, read through record-ui
// and deleted. Each check is a key or status the reference documents, or
// the record's error code for a missing record (D99-06); the full shapes are
// the traffic step's (candidate-ui-api-http.ts). Decisions:
// docs/compat/plan-99-ui-api-records.md.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";

export const uiApiSteps = ["ui-api/object-info", "ui-api/write"];
const base = "/services/data/v65.0/ui-api";
/** The master record type id (D99-35). */
export const master = "012000000000000AAA";

type Row = Record<string, any>;

export interface UiApiOptions {
  passed: Passed;
  admin: Connection;
}

/** The name of the run's account: unique to the run. */
export const uiApiAccountName = (runId: string) => `P99 ${runId} JSforce`;

export async function uiApiFlows(c: GateContext, o: UiApiOptions) {
  const conn = o.admin;
  const get = (path: string) => conn.request<Row>(base + path);
  const send = (method: "POST" | "PATCH", path: string, body: Row) =>
    conn.request<Row>({
      method,
      url: base + path,
      body: JSON.stringify(body),
      headers: { "content-type": "application/json" },
    });

  // ui-api/object-info: the object, its Name field, the master record type,
  // and the values of a standard picklist for that record type.
  const info = await get("/object-info/Account");
  assert.equal(info.apiName, "Account");
  assert.equal(info.fields?.Name?.apiName, "Name");
  assert.equal(info.recordTypeInfos?.[master]?.master, true);
  const picklists = await get(`/object-info/Account/picklist-values/${master}`);
  const values = picklists.picklistFieldValues?.Industry?.values;
  assert.ok(Array.isArray(values) && values.length > 0, "Industry values");
  for (const v of values) {
    assert.equal(typeof v.value, "string");
    assert.equal(typeof v.label, "string");
  }
  o.passed("object-info", "ui-api");

  // ui-api/write: create, read, update, record-ui, delete, then 404.
  const name = uiApiAccountName(c.runId);
  let id: string | undefined;
  let deleted = false;
  try {
    const created = await trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId: "p99-jsforce",
        principal: "admin",
        object: "Account",
        names: [name, name + " edited"],
        kind: "intent",
      },
      async () => {
        const r = await send("POST", "/records", {
          apiName: "Account",
          fields: { Name: name },
        });
        return { id: typeof r?.id === "string" ? r.id : undefined, r };
      },
    );
    id = created.id;
    assert.ok(id, "created record id");
    assert.equal(created.r.apiName, "Account");

    const read = await get(`/records/${id}?layoutTypes=Full`);
    assert.equal(read.id, id);
    assert.equal(read.fields?.Name?.value, name);

    const updated = await send("PATCH", `/records/${id}`, {
      fields: { Name: name + " edited" },
    });
    assert.equal(updated.id, id);

    const ui = await get(`/record-ui/${id}`);
    const rec = ui.records?.[id];
    assert.equal(rec?.fields?.Name?.value, name + " edited");
    assert.equal(ui.objectInfos?.Account?.apiName, "Account");
    // Keyed by the record's own record type (null without record types).
    assert.ok(ui.layouts?.Account?.[rec.recordTypeId ?? master]?.Full?.View);

    await conn.request({ method: "DELETE", url: `${base}/records/${id}` });
    deleted = true;
    await assert.rejects(get(`/records/${id}?fields=Account.Name`), {
      errorCode: "NOT_FOUND",
    });
  } finally {
    // A failed step leaves nothing behind: delete what is left, then empty
    // the bin, as the traffic step does.
    if (id) {
      if (!deleted)
        await conn
          .sobject("Account")
          .destroy(id)
          .catch(() => undefined);
      await conn.soap.emptyRecycleBin([id]).catch(() => undefined);
    }
  }
  o.passed("write", "ui-api");
}
