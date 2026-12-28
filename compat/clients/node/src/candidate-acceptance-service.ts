import { recordRuntimeEnvironment } from "./candidate-schema.ts";
import { readFile, writeFile, mkdir } from "node:fs/promises";
import { join } from "node:path";
import { ROOT } from "./versions.ts";
import { runCommand, spawnOwned } from "./candidate-acceptance-process.ts";
import {
  availablePort,
  type GateContext,
} from "./candidate-acceptance-preflight.ts";
import { candidateRequest } from "./candidate-acceptance-fixtures.ts";
import { defaultsStep, serveFlags } from "./candidate-limits-steps.ts";
import { startSmtpSink, type SmtpSink } from "./smtp-sink.ts";
import { randomBytes } from "node:crypto";
import {
  ACCEPTANCE_BOUNCE_ADDRESS,
  startPop3Stub,
  type Pop3Stub,
} from "./pop3-stub.ts";
export type OwnedService = ReturnType<typeof spawnOwned>;
/** The loopback address the External Service steps' callout listener binds. */
export const CALLOUT_LISTENER_HOST = "127.0.0.1";
export async function prepareCandidate(c: GateContext) {
  const run = async (executable: string, argv: string[], env = c.env) => {
    const r = await runCommand(
      { executable, argv, cwd: ROOT, env },
      c.processes,
      "bindings",
    );
    if (r.exitCode !== 0 || !r.complete) throw new Error("PROCESS");
  };
  await run("go", ["build", "-o", c.binary, "./cmd/salescompel"]);
  await run("openssl", [
    "req",
    "-x509",
    "-newkey",
    "rsa:2048",
    "-nodes",
    "-days",
    "1",
    "-keyout",
    join(c.scratch, "key.pem"),
    "-out",
    join(c.scratch, "cert.pem"),
    "-subj",
    "/CN=localhost",
    "-addext",
    "subjectAltName=DNS:localhost,IP:127.0.0.1",
  ]);
  await mkdir(join(c.scratch, "sf"), { mode: 0o700 });
  Object.assign(c.env, {
    CANDIDATE_URL: c.url,
    CANDIDATE_TOKEN: c.tokens.admin,
    CANDIDATE_RESTRICTED_TOKEN: c.tokens.restricted,
    CANDIDATE_OTHER_TOKEN: c.tokens.other,
    CANDIDATE_RUN_ID: c.runId,
    CANDIDATE_FIXTURE_JOURNAL: c.fixtureJournal,
    CANDIDATE_ACCEPTANCE: "1",
    // The secret that the server and the browser test's sign-in provider share.
    CANDIDATE_SIGN_IN_SECRET: randomBytes(24).toString("hex"),
    NODE_EXTRA_CA_CERTS: join(c.scratch, "cert.pem"),
    REQUESTS_CA_BUNDLE: join(c.scratch, "cert.pem"),
    SF_STATE_FOLDER: join(c.scratch, "sf"),
    SF_USE_GENERIC_UNIX_KEYCHAIN: "true",
    CHROMIUM_PATH: c.chromium,
  });
  await writeFile(
    join(c.scratch, "principals.json"),
    JSON.stringify({
      tenants: c.tenants,
      users: ["005000000000001AAA", "005000000000002AAA"],
      retained: true,
    }),
    { flag: "wx", mode: 0o600 },
  );
  for (const [principal, tenant, role, user] of [
    ["admin", c.tenants.first, "admin", "005000000000001AAA"],
    ["restricted", c.tenants.first, "restricted", "005000000000002AAA"],
    ["other", c.tenants.other, "admin", "005000000000001AAA"],
  ] as const)
    await run(c.binary, ["provision"], {
      ...c.env,
      SALESCOMPEL_TENANT: tenant,
      SALESCOMPEL_USER: user,
      SALESCOMPEL_ROLE: role,
      SALESCOMPEL_TOKEN: c.tokens[principal],
    });
}
// One credential key per run seals Named and External Credential secrets
// (Plan 104, D104-05): random, never written down or printed, and given only
// to the metadata worker and `serve`, which must share it.
const credentialKeys = new WeakMap<GateContext, string>();
function credentialKeyList(c: GateContext): string {
  let keys = credentialKeys.get(c);
  if (!keys) {
    keys = "acceptance:" + randomBytes(32).toString("base64");
    credentialKeys.set(c, keys);
  }
  return keys;
}
// One `salescompel metadata worker` per run applies the queued Metadata API
// jobs. It needs the owner URL, which the server never holds. It outlives
// server restarts and stops with the other owned processes.
const metadataWorkers = new WeakMap<GateContext, OwnedService>();
function startMetadataWorker(c: GateContext): OwnedService {
  const running = metadataWorkers.get(c);
  if (running) return running;
  const worker = spawnOwned(
    {
      executable: c.binary,
      argv: ["metadata", "worker"],
      cwd: ROOT,
      env: {
        ...c.env,
        MIGRATION_DATABASE_URL: c.database,
        SALESCOMPEL_CREDENTIAL_KEYS: credentialKeyList(c),
      },
      timeout: Math.max(1, c.processes.deadline - Date.now()),
    },
    c.processes,
    "bindings",
  );
  metadataWorkers.set(c, worker);
  return worker;
}
// A step can replace the running candidate (see withCandidateFlags). The run
// keeps the handle it first got, so a replaced handle points to its successor
// and stopCandidate always stops the one that is running.
const successors = new WeakMap<OwnedService, OwnedService>();
const running = new WeakMap<GateContext, OwnedService>();
/** The output files of one candidate process. */
export interface CandidateOutput {
  paths: string[];
  /** Started with small throttles on purpose, so its refusals are expected. */
  throttled: boolean;
}
const outputs = new WeakMap<GateContext, CandidateOutput[]>();
/** The output files of every candidate process of the run, in start order. */
export const candidateOutputs = (c: GateContext): CandidateOutput[] =>
  outputs.get(c) ?? [];
/**
 * The cleanup gate's steps: fixtures and processes cleaned up, then the check
 * that the default throttles refused no client of the run.
 */
export async function cleanupSteps(
  c: GateContext,
  cleanup: { verified: boolean; processesStopped: boolean },
  serverStarted: boolean,
): Promise<string[]> {
  if (!cleanup.verified || !cleanup.processesStopped) return [];
  return [
    "cleanup/records",
    "cleanup/processes",
    ...(await defaultsStep(candidateOutputs(c), serverStarted)),
  ];
}
// One SMTP sink per run receives the candidate's mail (Plan 52). It outlives
// server restarts; flows and browser specs read its directory from
// SALESCOMPEL_ACCEPTANCE_SMTP_DIR.
const sinks = new WeakMap<GateContext, SmtpSink>();
export async function acceptanceSmtpSink(c: GateContext): Promise<SmtpSink> {
  let sink = sinks.get(c);
  if (!sink) {
    sink = await startSmtpSink(join(c.scratch, "smtp"));
    sinks.set(c, sink);
    c.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR = sink.dir;
  }
  return sink;
}
// One POP3 stub per run is the bounce mailbox the candidate polls (Plan 80).
// It outlives server restarts and stops with the sink. Steps drop delivery
// reports into the directory in SALESCOMPEL_ACCEPTANCE_POP3_DIR; the password
// is the run's own and goes only to the candidate.
const mailboxes = new WeakMap<
  GateContext,
  { stub: Pop3Stub; password: string }
>();
export async function acceptanceBounceMailbox(c: GateContext) {
  let box = mailboxes.get(c);
  if (!box) {
    const password = randomBytes(18).toString("hex");
    const stub = await startPop3Stub({
      user: "bounces",
      password,
      dir: join(c.scratch, "pop3"),
    });
    box = { stub, password };
    mailboxes.set(c, box);
    c.env.SALESCOMPEL_ACCEPTANCE_POP3_DIR = stub.dir;
  }
  return box;
}
export async function stopAcceptanceSmtpSink(c: GateContext) {
  await sinks.get(c)?.close();
  sinks.delete(c);
  await mailboxes.get(c)?.stub.close();
  mailboxes.delete(c);
}
/** Starts `serve` with its defaults and the run's sign-in budget, plus `flags`. */
export async function startCandidate(
  c: GateContext,
  flags: string[] = [],
  throttled = false,
): Promise<OwnedService> {
  await availablePort(c.port);
  const worker = startMetadataWorker(c);
  const sink = await acceptanceSmtpSink(c);
  const mailbox = await acceptanceBounceMailbox(c);
  const owned = spawnOwned(
    {
      executable: c.binary,
      argv: [
        "serve",
        ...serveFlags(flags),
        "--public-url",
        c.url,
        "-addr",
        `127.0.0.1:${c.port}`,
        "-tls-cert",
        join(c.scratch, "cert.pem"),
        "-tls-key",
        join(c.scratch, "key.pem"),
        "-assets",
        join(ROOT, "web/dist"),
      ],
      cwd: ROOT,
      // With a bounce mailbox, tracked mail leaves with a one-time return
      // address below ACCEPTANCE_BOUNCE_ADDRESS (D80-08, D80-09).
      env: {
        ...recordRuntimeEnvironment(c),
        SALESCOMPEL_SMTP_URL: sink.url,
        SALESCOMPEL_BOUNCE_ADDRESS: ACCEPTANCE_BOUNCE_ADDRESS,
        SALESCOMPEL_BOUNCE_MAILBOX_URL: mailbox.stub.url,
        SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD: mailbox.password,
        // For the sign-in provider that the browser test starts (Plan 124); it
        // answers with the run's own certificate.
        SALESCOMPEL_AUTH_SECRET_ZEROAUTHY: c.env.CANDIDATE_SIGN_IN_SECRET,
        // The metadata worker's key, so Setup opens what a deploy sealed.
        SALESCOMPEL_CREDENTIAL_KEYS: credentialKeyList(c),
        // Flow callouts may reach the External Service steps' listener, which
        // binds a free port on this address (Plan 105). Ports below 1024 stay
        // closed to callouts whatever the list says. The /32 opens every port
        // from 1024 up on this address, not only the listener's: a setting
        // for this throwaway acceptance candidate, never for a deployment.
        SALESCOMPEL_CALLOUT_ALLOW: CALLOUT_LISTENER_HOST + "/32",
        SSL_CERT_FILE: join(c.scratch, "cert.pem"),
      },
    },
    c.processes,
    "bindings",
  );
  outputs.set(c, [...candidateOutputs(c), { paths: owned.outputs, throttled }]);
  for (let i = 0; i < 100; i++) {
    // A worker that exited would otherwise surface as a 120 s deploy timeout.
    if (
      owned.child.exitCode !== null ||
      owned.child.signalCode ||
      worker.child.exitCode !== null ||
      worker.child.signalCode
    )
      throw new Error("PROCESS");
    let ready = false;
    try {
      const r = await candidateRequest(c, "admin", "/services/oauth2/userinfo");
      ready = r.status === 200 && r.body?.organization_id === c.tenants.first;
    } catch {}
    if (ready) {
      if (worker.child.exitCode !== null || worker.child.signalCode)
        throw new Error("PROCESS");
      running.set(c, owned);
      return owned;
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("PROCESS");
}
export async function stopCandidate(handle: OwnedService) {
  let s = handle;
  for (let next = successors.get(s); next; next = successors.get(s)) s = next;
  s.child.kill("SIGTERM");
  const force = setTimeout(() => s.terminate(), 10000);
  try {
    const r = await s.done;
    if (r.exitCode !== 0) throw new Error("PROCESS");
  } finally {
    clearTimeout(force);
  }
}
export async function restartCandidate(c: GateContext, s: OwnedService) {
  const pid = s.child.pid;
  await stopCandidate(s);
  const next = await startCandidate(c);
  if (next.child.pid === pid) throw new Error("ASSERTION");
  return next;
}
/**
 * Runs `work` with the candidate restarted with extra `serve` flags, then
 * restores the default candidate, so later steps are unaffected.
 */
export async function withCandidateFlags<T>(
  c: GateContext,
  flags: string[],
  work: () => Promise<T>,
  throttled = false,
): Promise<T> {
  const before = running.get(c);
  if (!before) throw new Error("PREREQUISITE");
  await stopCandidate(before);
  const changed = await startCandidate(c, flags, throttled);
  successors.set(before, changed);
  try {
    return await work();
  } finally {
    await stopCandidate(changed);
    successors.set(changed, await startCandidate(c));
  }
}
export const withoutBulkWorkers = <T>(c: GateContext, work: () => Promise<T>) =>
  withCandidateFlags(c, ["--bulk-workers=0"], work);
/** `salescompel bulk worker`, started as an owned process. Stop it with stopBulkWorker. */
export function startBulkWorker(c: GateContext, workers = 1): OwnedService {
  return spawnOwned(
    {
      executable: c.binary,
      argv: ["bulk", "worker", "--workers", String(workers)],
      cwd: ROOT,
      env: recordRuntimeEnvironment(c),
      timeout: Math.max(1, c.processes.deadline - Date.now()),
    },
    c.processes,
    "bindings",
  );
}
export async function stopBulkWorker(s: OwnedService) {
  s.child.kill("SIGTERM");
  const force = setTimeout(() => s.terminate(), 10000);
  try {
    await s.done;
  } finally {
    clearTimeout(force);
  }
}
