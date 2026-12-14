import assert from "node:assert/strict";
import test from "node:test";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";
import {
  newProcessContext,
  spawnOwned,
  stopOwnedProcesses,
} from "../src/candidate-acceptance-process.ts";
import type { BulkHttp } from "../src/candidate-bulk-support.ts";
import {
  DEFAULTS_STEP,
  defaultsStep,
  limitSteps,
  RUN_SIGN_IN_BUDGET,
  serveFlags,
  throttleLines,
} from "../src/candidate-limits-steps.ts";
import {
  authThrottled,
  throttleFlags,
  userThrottled,
  useUpAllowance,
} from "../src/candidate-limits.ts";

const check = () => {};

test("limit steps are required coverage", () => {
  assert.equal(limitSteps.length, 3);
  for (const step of limitSteps)
    assert.ok(requiredCoverage.oauth.includes(step));
  assert.ok(requiredCoverage.cleanup.includes(DEFAULTS_STEP));
});

test("the run has its own sign-in budget, and a step's flags win", () => {
  // Go's flag package keeps the last value of a flag that is given twice.
  const last = (argv: string[], name: string) =>
    argv.filter((a) => a.startsWith(`${name}=`)).at(-1);
  assert.equal(RUN_SIGN_IN_BUDGET, "--auth-burst=10000");
  assert.deepEqual(serveFlags([]), [RUN_SIGN_IN_BUDGET]);
  assert.equal(last(serveFlags([]), "--auth-burst"), "--auth-burst=10000");
  // Only the address burst: the rate and the user throttle keep their defaults.
  for (const name of ["--auth-rate", "--user-rate", "--user-burst"])
    assert.equal(last(serveFlags([]), name), undefined);
  assert.equal(
    last(serveFlags(throttleFlags), "--auth-burst"),
    "--auth-burst=3",
  );
  assert.deepEqual(serveFlags(["--bulk-workers=0"]), [
    RUN_SIGN_IN_BUDGET,
    "--bulk-workers=0",
  ]);
});

test("a default throttle that refused a client fails the run", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p48-outputs-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const file = async (name: string, text: string) => {
    await writeFile(join(dir, name), text);
    return join(dir, name);
  };
  const empty = await file("out", "");
  const started = "2026/12/12 10:00:00 SalesCompel candidate listening on x\n";
  const quiet = await file("quiet", started);
  const tripped = await file(
    "tripped",
    started + "2026/12/12 10:00:01 throttle: auth\n",
  );
  const normal = { paths: [empty, quiet], throttled: false };
  const small = { paths: [empty, tripped], throttled: true };
  const refused = { paths: [empty, tripped], throttled: false };

  assert.deepEqual(await defaultsStep([normal], true), [DEFAULTS_STEP]);
  assert.deepEqual(await defaultsStep([normal, small], true), [DEFAULTS_STEP]);
  assert.deepEqual(await defaultsStep([normal, small, refused], true), []);
  assert.deepEqual(await throttleLines([normal, small, refused]), [
    "candidate process 3: throttle: auth",
  ]);
  const missing = { paths: [join(dir, "missing")], throttled: false };
  assert.deepEqual(await defaultsStep([normal, missing], true), []);
  // No process with the defaults proves nothing where a server was started.
  assert.deepEqual(await defaultsStep([], true), []);
  assert.deepEqual(await defaultsStep([small], true), []);
  assert.deepEqual(await defaultsStep([], false), [DEFAULTS_STEP]);
});

test("a process names its output files while it still runs", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "p48-process-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const c = newProcessContext("a".repeat(24), dir, Date.now() + 60_000);
  const owned = spawnOwned(
    {
      executable: process.execPath,
      argv: ["-e", 'console.log("to-out");console.error("to-err")'],
      cwd: dir,
      env: {},
    },
    c,
    "bindings",
  );
  const [out, err] = owned.outputs;
  const r = await owned.done;
  assert.equal(r.resultPath, out);
  assert.equal(await readFile(out!, "utf8"), "to-out\n");
  assert.equal(await readFile(err!, "utf8"), "to-err\n");
  await stopOwnedProcesses(c);
});

/** A connection whose tenant is served `allowance` requests, then refused. */
function connection(allowance: number, code = "REQUEST_LIMIT_EXCEEDED") {
  const conn = {
    limitInfo: {} as { apiUsage?: { used: number; limit: number } },
    sent: 0,
    async query() {
      conn.sent++;
      conn.limitInfo = { apiUsage: { used: conn.sent, limit: 5 } };
      if (conn.sent > allowance)
        throw Object.assign(new Error("refused"), { errorCode: code });
    },
  };
  return conn;
}
const asQueries = (conn: ReturnType<typeof connection>) =>
  conn as unknown as Parameters<typeof useUpAllowance>[0];

test("the allowance check needs the refusal, its code and the count", async () => {
  const conn = connection(5);
  await useUpAllowance(asQueries(conn), check);
  assert.equal(conn.sent, 6);
  await assert.rejects(useUpAllowance(asQueries(connection(4)), check));
  await assert.rejects(useUpAllowance(asQueries(connection(99)), check));
  await assert.rejects(
    useUpAllowance(asQueries(connection(5, "INVALID_SESSION_ID")), check),
  );
});

type Reply = { status: number; json?: unknown; headers?: HeadersInit };
const http = (
  reply: (headers: Record<string, string>) => Reply,
): BulkHttp & { sent: number } => {
  const send = async (
    _method: string,
    _path: string,
    _body?: unknown,
    headers: Record<string, string> = {},
  ) => {
    fake.sent++;
    const r = reply(headers);
    return { ...r, text: "", headers: new Headers(r.headers) };
  };
  const fake = Object.assign(send, { sent: 0 }) as BulkHttp & { sent: number };
  return fake;
};

test("the address throttle check needs a 429 for one address only", async () => {
  const served = { status: 400, json: { error: "invalid_grant" } };
  const refusal = {
    status: 429,
    json: { error: "temporarily_unavailable" },
    headers: { "Retry-After": "60" },
  };
  const buckets = (
    refused: Reply,
    key: (address: string) => string,
    burst = 3,
  ) => {
    const seen = new Map<string, number>();
    return http((headers) => {
      const k = key(headers["X-Forwarded-For"]!);
      seen.set(k, (seen.get(k) ?? 0) + 1);
      return seen.get(k)! > burst ? refused : served;
    });
  };
  const good = buckets(refusal, (address) => address);
  await authThrottled(good, check);
  assert.equal(good.sent, 5);
  // Never refused, one bucket for all, and answers without a usable wait.
  const never = http(() => served);
  await assert.rejects(authThrottled(never, check));
  assert.equal(never.sent, 50);
  await assert.rejects(
    authThrottled(
      buckets(refusal, () => "all"),
      check,
    ),
  );
  // Refused before the burst of three is served.
  await assert.rejects(
    authThrottled(
      buckets(refusal, (address) => address, 2),
      check,
    ),
  );
  for (const headers of [{}, { "Retry-After": "0" }, { "Retry-After": "soon" }])
    await assert.rejects(
      authThrottled(
        buckets({ ...refusal, headers } as Reply, (address) => address),
        check,
      ),
    );
});

test("the user throttle check needs a 429 that is not counted", async () => {
  const served = { status: 200 };
  const refusal = {
    status: 429,
    json: [{ errorCode: "REQUEST_LIMIT_EXCEEDED" }],
    headers: { "Retry-After": "1" } as Record<string, string>,
  };
  const oneThen = (r: Reply) => {
    let sent = 0;
    return http(() => (sent++ === 0 ? served : r));
  };
  const other = () => http(() => served);
  await userThrottled(oneThen(refusal), [other(), other()], check);
  await assert.rejects(userThrottled(other(), [other()], check));
  await assert.rejects(
    userThrottled(oneThen(refusal), [other(), http(() => refusal)], check),
  );
  await assert.rejects(
    userThrottled(
      oneThen({
        ...refusal,
        headers: { ...refusal.headers, "Sforce-Limit-Info": "api-usage=1/5" },
      }),
      [other()],
      check,
    ),
  );
  await assert.rejects(
    userThrottled(oneThen({ status: 503 }), [other()], check),
  );
});
