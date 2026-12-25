// Plan 99 acceptance: every User Interface API operation over raw HTTP, so
// that each real answer, its 304 and its error answers go through the
// OpenAPI traffic validator (request() of candidate-oauth-worker-runtime.ts).
// Decisions: docs/compat/plan-99-ui-api-records.md. A failure note holds the
// check, never a name or an id.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { operationIds, request } from "./candidate-oauth-worker-runtime.ts";
import { uiApiOperations } from "./candidate-openapi-ui-api.ts";

export const uiApiTrafficSteps = ["ui-api/traffic"];
const base = "/services/data/v65.0/ui-api";
const master = "012000000000000AAA";
/** A well-formed Account id that no tenant holds. */
const unknownAccount = "001000000000001AAA";

export interface UiApiTrafficOptions {
  passed: Passed;
  admin: Connection;
}

/** The UI API operations that no validated exchange has matched yet. */
export function unseenUiApiOperations(seen: ReadonlySet<string>) {
  return uiApiOperations
    .map(([, , operation]) => operation as string)
    .filter((operation) => !seen.has(operation));
}

export async function uiApiTrafficFlows(
  c: GateContext,
  o: UiApiTrafficOptions,
) {
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const auth = { Authorization: `Bearer ${token}` };
  const send = (
    method: string,
    path: string,
    headers: Record<string, string> = {},
    body?: Record<string, unknown>,
  ) => request(c.url + base + path, method, body, { ...auth, ...headers });
  const status = async (
    expected: number,
    method: string,
    path: string,
    headers: Record<string, string> = {},
    body?: Record<string, unknown>,
  ) => {
    const r = await send(method, path, headers, body);
    assert.equal(r.status, expected);
    return r;
  };
  // A tagged GET answers 200 with an ETag, then 304 to that tag.
  const tagged = async (path: string) => {
    const r = await status(200, "GET", path);
    const tag = r.headers.get("ETag");
    assert.ok(tag);
    const again = await status(304, "GET", path, { "If-None-Match": tag });
    assert.equal(again.text, "");
    return r;
  };
  const name = `p99-${c.runId}-traffic`;
  let check = "create";
  let id: string | undefined;
  try {
    const created = await trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId: "p99-traffic",
        principal: "admin",
        object: "Account",
        names: [name, name + " edited"],
        kind: "intent",
      },
      async () => {
        const r = await send(
          "POST",
          "/records",
          {},
          {
            apiName: "Account",
            fields: { Name: name },
          },
        );
        const made = r.json?.id;
        return { id: typeof made === "string" ? made : undefined, r };
      },
    );
    assert.equal(created.r.status, 201);
    id = created.id;
    assert.ok(id);

    check = "record";
    const read = await tagged(`/records/${id}?fields=Account.Name`);
    assert.equal(read.json?.fields?.Name?.value, name);
    await status(404, "GET", `/records/${unknownAccount}?fields=Account.Name`);
    await status(400, "GET", `/records/${id}?fields=Name`);

    check = "update";
    await status(
      200,
      "PATCH",
      `/records/${id}`,
      {},
      {
        fields: { Name: name + " edited" },
      },
    );

    check = "batch";
    const batch = await tagged(
      `/records/batch/${id},${unknownAccount}?fields=Account.Name`,
    );
    assert.equal(batch.json?.hasErrors, true);
    assert.deepEqual(
      batch.json?.results?.map((e: { statusCode: number }) => e.statusCode),
      [200, 404],
    );

    check = "object-info";
    await tagged("/object-info");
    const info = await tagged("/object-info/Account");
    assert.equal(info.json?.apiName, "Account");
    await status(404, "GET", "/object-info/NoSuchObject__c");
    const infos = await tagged("/object-info/batch/Account,NoSuchObject__c");
    assert.deepEqual(
      infos.json?.results?.map((e: { statusCode: number }) => e.statusCode),
      [200, 404],
    );

    check = "picklists";
    await tagged(`/object-info/Account/picklist-values/${master}`);
    await tagged(`/object-info/Account/picklist-values/${master}/Industry`);
    await status(
      404,
      "GET",
      `/object-info/Account/picklist-values/${master}/NoSuch__c`,
    );

    check = "layout";
    const layout = await tagged("/layout/Account?mode=Edit");
    assert.equal(layout.json?.mode, "Edit");
    await status(400, "GET", "/layout/Account?mode=Clone");

    check = "record-ui";
    const ui = await tagged(`/record-ui/${id}`);
    const rec = ui.json?.records?.[id];
    assert.ok(rec);
    // Keyed by the record's own record type: the admin's default may not be
    // the master one in a tenant other steps gave record types.
    const type = rec.recordTypeId ?? master;
    assert.ok(ui.json?.layouts?.Account?.[type]?.Full?.View);
    await status(404, "GET", `/record-ui/${id},${unknownAccount}`);
    await status(400, "GET", "/record-ui/001abc");

    check = "delete";
    await status(204, "DELETE", `/records/${id}`);
    await status(404, "GET", `/records/${id}?fields=Account.Name`);
    await status(404, "DELETE", `/records/${id}`);

    check = "coverage";
    assert.deepEqual(unseenUiApiOperations(operationIds()), []);
  } catch (error) {
    process.stderr.write(`UI API traffic check ${check}: failed\n`);
    throw error;
  } finally {
    // Delete what is left, then empty the bin, so nothing outlives the step.
    if (id) {
      await o.admin
        .sobject("Account")
        .destroy(id)
        .catch(() => undefined);
      await o.admin.soap.emptyRecycleBin([id]).catch(() => undefined);
    }
  }
  o.passed("traffic", "ui-api");
}
