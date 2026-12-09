// Plan 30 acceptance: /limits, Sforce-Limit-Info and the conditional request
// headers over raw HTTP (the clients hide the headers). Every exchange also
// goes through the OpenAPI traffic validator. Checks name no values.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { request } from "./candidate-oauth-worker-runtime.ts";

const base = "/services/data/v65.0";

/** The used and maximum counts of an api-usage=<used>/<max> header, or undefined. */
export function usageOf(header: string | null) {
  const m = /^api-usage=(\d+)\/(\d+)$/.exec(header ?? "");
  return m ? { used: Number(m[1]), max: Number(m[2]) } : undefined;
}

/** An HTTP date one day before the given one. */
export const dayBefore = (date: string) =>
  new Date(Date.parse(date) - 86_400_000).toUTCString();

export async function lifecycleHttp(
  c: GateContext,
  conn: Connection,
  token: string,
  name: string,
  make: (
    tag: string,
    object: "Account" | "Contact",
    data: Record<string, any>,
  ) => Promise<string>,
  discard: (...ids: string[]) => Promise<void>,
  check: (label: string) => void,
) {
  const auth = { Authorization: `Bearer ${token}` };
  const send = (
    method: string,
    path: string,
    headers: Record<string, string> = {},
    body?: Record<string, unknown>,
  ) => request(c.url + base + path, method, body, { ...auth, ...headers });
  const error = (r: { json?: Record<string, any> }) =>
    (r.json as unknown as { errorCode?: string }[] | undefined)?.[0]?.errorCode;

  check("limits");
  const limits = await send("GET", "/limits");
  assert.equal(limits.status, 200);
  const daily = limits.json?.DailyApiRequests;
  assert.ok(
    daily.Max > 0 && daily.Remaining >= 0 && daily.Remaining <= daily.Max,
  );
  const first = usageOf(limits.headers.get("Sforce-Limit-Info"));
  assert.ok(first && first.max > 0 && first.used > 0);
  check("limits-through-jsforce");
  const viaRequest = await conn.request<Record<string, any>>(`${base}/limits`);
  assert.equal(viaRequest.DailyApiRequests.Max, daily.Max);
  const viaLimits = await conn.limits();
  assert.equal(viaLimits.DailyApiRequests!.Max, daily.Max);
  check("limit-info");
  const info = conn.limitInfo.apiUsage;
  assert.ok(info && info.limit === first.max && info.used >= first.used);

  const account = await make("http", "Account", { Name: name });
  try {
    check("record-headers");
    const record = await send("GET", `/sobjects/Account/${account}`);
    assert.equal(record.status, 200);
    const etag = record.headers.get("ETag");
    const modified = record.headers.get("Last-Modified");
    assert.ok(etag && modified);
    assert.ok(usageOf(record.headers.get("Sforce-Limit-Info")));
    const path = `/sobjects/Account/${account}`;
    check("get-if-none-match");
    const match = await send("GET", path, { "If-None-Match": etag });
    assert.equal(match.status, 304);
    assert.equal(match.text, "");
    assert.equal(
      (await send("GET", path, { "If-None-Match": '"other"' })).status,
      200,
    );
    check("get-if-modified-since");
    assert.equal(
      (await send("GET", path, { "If-Modified-Since": modified })).status,
      304,
    );
    assert.equal(
      (await send("GET", path, { "If-Modified-Since": dayBefore(modified) }))
        .status,
      200,
    );
    check("get-ignores-if-match");
    assert.equal(
      (await send("GET", path, { "If-Match": '"other"' })).status,
      200,
    );
    check("describe-etag");
    const describe = await send("GET", "/sobjects/Account/describe");
    const tag = describe.headers.get("ETag");
    assert.equal(describe.status, 200);
    assert.ok(tag);
    assert.equal(
      (
        await send("GET", "/sobjects/Account/describe", {
          "If-None-Match": tag,
        })
      ).status,
      304,
    );

    check("patch-if-match-fails");
    const fail = await send(
      "PATCH",
      path,
      { "If-Match": '"other"' },
      { Description: "no" },
    );
    assert.equal(fail.status, 412);
    assert.equal(error(fail), "MATCH_PRECONDITION_FAILED");
    check("patch-if-none-match-fails");
    const none = await send(
      "PATCH",
      path,
      { "If-None-Match": etag },
      { Description: "no" },
    );
    assert.equal(none.status, 412);
    assert.equal(error(none), "MATCH_PRECONDITION_FAILED");
    check("patch-if-unmodified-since-fails");
    const stale = await send(
      "PATCH",
      path,
      { "If-Unmodified-Since": dayBefore(modified) },
      { Description: "no" },
    );
    assert.equal(stale.status, 412);
    assert.equal(error(stale), "ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE");
    check("patch-bad-header");
    const bad = await send(
      "PATCH",
      path,
      { "If-Unmodified-Since": "not a date" },
      { Description: "no" },
    );
    assert.equal(bad.status, 400);
    assert.equal(error(bad), "BAD_HEADER");
    check("nothing-written");
    const unchanged = await send("GET", path);
    assert.equal(unchanged.headers.get("ETag"), etag);
    assert.equal(unchanged.json?.Description ?? null, null);

    check("patch-if-match-succeeds");
    const ok = await send(
      "PATCH",
      path,
      { "If-Match": etag },
      { Description: "yes" },
    );
    assert.equal(ok.status, 204);
    const changed = await send("GET", path);
    assert.equal(changed.json?.Description, "yes");
    assert.notEqual(changed.headers.get("ETag"), etag);

    check("delete-ignores-conditions");
    const gone = await send("DELETE", path, {
      "If-Match": '"other"',
      "If-None-Match": "*",
    });
    assert.equal(gone.status, 204);
    assert.equal((await send("GET", path)).status, 404);
  } finally {
    await discard(account);
  }
}
