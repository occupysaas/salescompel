// Plan 48 acceptance: the daily API allowance through an unmodified JSforce
// connection, and the throttles of `serve` over raw HTTPS. No refusal here
// depends on speed: each throttle is asked far more often than its bucket
// refills, so only a hang could let every request through.
import assert from "node:assert/strict";
import { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { withCandidateFlags } from "./candidate-acceptance-service.ts";
import { pinnedBulkHttp } from "./candidate-bulk-standalone.ts";
import {
  errorCode,
  failureNote,
  type BulkHttp,
} from "./candidate-bulk-support.ts";
import { limitSteps } from "./candidate-limits-steps.ts";
import { provisionLoadTenant } from "./candidate-load-support.ts";
import { ownerCommand } from "./candidate-oauth-worker-provision.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";

const [DAILY, AUTH, USER] = limitSteps as [string, string, string];
const ALLOWANCE = 5;
const SOQL = "SELECT Id FROM Account LIMIT 1";

type Check = (label: string) => void;

/** Runs one step; a failure prints the step, the check and a code only. */
async function noted(id: string, perform: (check: Check) => Promise<void>) {
  let check = "start";
  try {
    await perform((label) => {
      check = label;
    });
  } catch (error) {
    process.stderr.write(failureNote(id, check, error, "Limits") + "\n");
    throw error;
  }
  return id;
}

type Queries = Pick<Connection, "query" | "limitInfo">;

/** Queries until the tenant's allowance of ALLOWANCE requests is used up. */
export async function useUpAllowance(conn: Queries, check: Check) {
  let served = 0;
  let refusal: unknown;
  check("queries-until-refused");
  // The count starts again at midnight UTC, so a run across it is served up
  // to twice the allowance.
  while (!refusal && served <= 2 * ALLOWANCE) {
    try {
      await conn.query(SOQL);
      served++;
    } catch (error) {
      refusal = error;
    }
    const usage = conn.limitInfo.apiUsage;
    assert.equal(usage?.limit, ALLOWANCE);
    assert.equal(usage.used > ALLOWANCE, refusal !== undefined);
  }
  check("refusal");
  assert.equal(
    (refusal as { errorCode?: string } | undefined)?.errorCode,
    "REQUEST_LIMIT_EXCEEDED",
  );
  assert.ok(served >= ALLOWANCE);
}

/** Runs in the OAuth worker, whose process trusts the run's certificate. */
export async function dailyAllowanceFlow(c: GateContext, passed: Passed) {
  await noted(DAILY, async (check) => {
    check("provision");
    const tenant = await provisionLoadTenant(c, "F");
    await ownerCommand(c)(["org", "set"], {
      MIGRATION_DATABASE_URL: c.database,
      SALESCOMPEL_TENANT: tenant.id,
      SALESCOMPEL_DAILY_API_REQUESTS: String(ALLOWANCE),
    });
    await useUpAllowance(tenant.conn, check);
    check("other-tenant");
    const other = new Connection({
      instanceUrl: c.url,
      accessToken: c.tokens.other,
      version: "65.0",
    });
    await other.query(SOQL);
    assert.ok(other.limitInfo.apiUsage!.limit > ALLOWANCE);
  });
  passed(DAILY.replace(/^limits\//, ""), "limits");
}

const AUTH_BURST = 3;
/** Flags of the throttle steps: buckets so small that they must run empty. */
export const throttleFlags = [
  "--auth-rate=1", // a minute
  `--auth-burst=${AUTH_BURST}`,
  "--trusted-proxy=127.0.0.1/32",
  "--user-rate=1", // a second
  "--user-burst=1",
];
/** With one token a minute, 50 requests pass only if they take 47 minutes. */
const AUTH_REQUESTS = 50;
/**
 * Sent at once: with one token a second, all pass only over 29 seconds. Not
 * more, so that a slow machine can still answer every one in time.
 */
const USER_REQUESTS = 30;

type Answer = Awaited<ReturnType<BulkHttp>>;

function assertRetryAfter(r: Answer) {
  const value = r.headers.get("Retry-After") ?? "";
  assert.match(value, /^\d+$/);
  assert.ok(Number(value) >= 1);
}

/** Token requests of one client address until it is refused. */
export async function authThrottled(http: BulkHttp, check: Check) {
  const signIn = (forwardedFor: string) =>
    http(
      "POST",
      "/services/oauth2/token",
      new URLSearchParams({
        grant_type: "refresh_token",
        client_id: "PlatformCLI",
        refresh_token: "unknown",
      }).toString(),
      {
        "Content-Type": "application/x-www-form-urlencoded",
        "X-Forwarded-For": forwardedFor,
      },
    );
  const assertServed = (r: Answer) => {
    assert.equal(r.status, 400);
    assert.equal(r.json?.error, "invalid_grant");
  };
  check("until-refused");
  let refused: Answer | undefined;
  let served = 0;
  for (let i = 0; i < AUTH_REQUESTS && !refused; i++) {
    const r = await signIn("203.0.113.7");
    if (r.status === 429) refused = r;
    else {
      assertServed(r);
      served++;
    }
  }
  assert.ok(refused, "a token request is refused");
  assert.ok(served >= AUTH_BURST, "the burst is served first");
  check("refusal");
  assert.equal(refused.json?.error, "temporarily_unavailable");
  assertRetryAfter(refused);
  // Both come through the trusted proxy; each address has its own bucket.
  check("other-address");
  assertServed(await signIn("203.0.113.8"));
}

/** API requests of one user at once; the other users are not held up. */
export async function userThrottled(
  http: BulkHttp,
  others: BulkHttp[],
  check: Check,
) {
  const path = "/services/data/v65.0/limits";
  check("until-refused");
  const answers = await Promise.all(
    Array.from({ length: USER_REQUESTS }, () => http("GET", path)),
  );
  const refused = answers.filter((r) => r.status === 429);
  assert.ok(refused.length > 0, "a request is refused");
  check("refusal");
  for (const r of answers)
    if (r.status === 429) {
      assert.equal(errorCode(r), "REQUEST_LIMIT_EXCEEDED");
      assertRetryAfter(r);
      // Refused before it counts toward the daily allowance.
      assert.equal(r.headers.get("Sforce-Limit-Info"), null);
    } else assert.equal(r.status, 200);
  check("other-users");
  for (const other of others)
    assert.equal((await other("GET", path)).status, 200);
}

/**
 * Restarts the candidate with small throttles, which only the gate's own
 * process can do, and restores it. Returns the ids of the passed steps.
 */
export async function throttleSteps(c: GateContext): Promise<string[]> {
  return withCandidateFlags(
    c,
    throttleFlags,
    async () => [
      await noted(AUTH, (check) => authThrottled(pinnedBulkHttp(c, ""), check)),
      await noted(USER, (check) =>
        userThrottled(
          pinnedBulkHttp(c, c.tokens.admin),
          // The same tenant, then another tenant with the same user id.
          [c.tokens.restricted, c.tokens.other].map((token) =>
            pinnedBulkHttp(c, token),
          ),
          check,
        ),
      ),
    ],
    true,
  );
}
