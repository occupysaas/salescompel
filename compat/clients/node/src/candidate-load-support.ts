// Shared helpers for the Plan 45 load acceptance steps: fixture ZIPs, the load
// command with and without a SIGKILL on a progress line, and one disposable
// tenant per scenario with its own token and JSforce connection.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { Connection } from "jsforce";
import { runCommand, spawnOwned } from "./candidate-acceptance-process.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  createPassword,
  ownerCommand,
  retainPrincipal,
  retainUser,
} from "./candidate-oauth-worker-provision.ts";
import { addSecret } from "./candidate-oauth-worker-runtime.ts";
import { storedZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const FIXTURES = join(ROOT, "compat/fixtures/plan-45");

export type Row = Record<string, any>;
export type Expected = {
  accounts: { id: string; name: string; owner: string; created: string }[];
  extraAccount: string | null;
  contact: { id: string; account: string };
  opportunities: { id: string; amount: number; lines: number }[];
  campaigns: {
    root: string;
    mid: string;
    leaf: string;
    leafStatuses: string[];
    members: number;
  };
  widgets: string[];
  users: { seller: string; leaver: string; ghost: string };
  files: {
    attachments: string[];
    attachmentSha256: string;
    document: string;
    latestVersion: string;
    latestVersionSha256: string;
    firstVersion: string;
    firstVersionSha256: string;
    note: string;
    noteSha256: string;
    documents: number;
    versions: number;
    links: number;
  };
  counts: Record<string, number>;
};

export async function readExpected(): Promise<Expected> {
  return JSON.parse(await readFile(join(FIXTURES, "expected.json"), "utf8"));
}

async function tree(root: string): Promise<Record<string, Buffer>> {
  const out: Record<string, Buffer> = {};
  const walk = async (dir: string) => {
    const entries = await readdir(dir, { withFileTypes: true });
    for (const e of entries.sort((a, b) => a.name.localeCompare(b.name))) {
      const path = join(dir, e.name);
      if (e.isDirectory()) await walk(path);
      else
        out[relative(root, path).split("\\").join("/")] = await readFile(path);
    }
  };
  await walk(root);
  return out;
}

/** The inputs of one scenario, as the files the load command takes. */
export type Inputs = {
  clean: string;
  second: string;
  invalid: string;
  blocked: string;
  metadata: string;
  users: string;
};

export async function buildInputs(dir: string): Promise<Inputs> {
  await mkdir(dir, { recursive: true });
  const zip = async (source: string, name: string) => {
    const dest = join(dir, name);
    await writeFile(dest, storedZip(await tree(join(FIXTURES, source))));
    return dest;
  };
  return {
    clean: await zip("clean", "clean.zip"),
    second: await zip("second-export", "second-export.zip"),
    invalid: await zip("refusals/invalid", "invalid.zip"),
    blocked: await zip("refusals/blocked", "blocked.zip"),
    metadata: await zip("metadata", "metadata.zip"),
    users: join(FIXTURES, "users.csv"),
  };
}

export type Loaded = {
  exit: number | null;
  complete: boolean;
  stdout: string;
  stderr: string;
};

/** Runs one binary command to the end, keeping its output in memory. */
export async function runBinary(
  c: GateContext,
  args: string[],
  env: NodeJS.ProcessEnv = {},
): Promise<Loaded> {
  let stdout = "";
  let stderr = "";
  const r = await runCommand(
    {
      executable: c.binary,
      argv: args,
      cwd: ROOT,
      env: { ...c.env, MIGRATION_DATABASE_URL: c.database, ...env },
      privateOutput: (out, err) => {
        stdout = out;
        stderr = err;
      },
    },
    c.processes,
    "oauth",
  );
  return { exit: r.exitCode, complete: r.complete, stdout, stderr };
}

export type LoadTenant = { id: string; token: string; conn: Connection };

/** loadArgs is the load command for one tenant and one input. */
export function loadArgs(
  t: LoadTenant,
  i: Inputs,
  input: string,
  out: string,
  extra: string[] = [],
) {
  return [
    "import",
    "load",
    "--tenant",
    t.id,
    "--metadata",
    i.metadata,
    "--users",
    i.users,
    "--out",
    out,
    ...extra,
    input,
  ];
}

/** Notes for a failed step: the exit code and the redacted first line only. */
export function firstLine(stderr: string) {
  const line = stderr.split("\n").find((l) => l.trim() !== "") ?? "";
  return line
    .replace(/\b\w+:\/\/\S+/g, "<redacted>")
    .replace(/\S+@\S+/g, "<redacted>")
    .slice(0, 200);
}

export async function loadOnce(
  c: GateContext,
  t: LoadTenant,
  i: Inputs,
  input: string,
  out: string,
  extra: string[] = [],
) {
  return runBinary(c, loadArgs(t, i, input, out, extra));
}

/**
 * Starts the load, SIGKILLs its process group on the first stderr line that
 * matches, and returns the exit state. A run that ends before the line
 * appears returns with `killed` false.
 */
export async function loadUntil(
  c: GateContext,
  t: LoadTenant,
  i: Inputs,
  input: string,
  out: string,
  line: RegExp,
) {
  let stderr = "";
  let killed = false;
  const owned = spawnOwned(
    {
      executable: c.binary,
      argv: loadArgs(t, i, input, out),
      cwd: ROOT,
      env: { ...c.env, MIGRATION_DATABASE_URL: c.database },
      privateOutput: () => {},
    },
    c.processes,
    "oauth",
  );
  let pending = "";
  owned.child.stderr!.on("data", (data: Buffer) => {
    pending += data.toString("utf8");
    const lines = pending.split("\n");
    pending = lines.pop() ?? "";
    for (const l of lines) {
      stderr += l + "\n";
      if (!killed && line.test(l) && owned.child.pid) {
        killed = true;
        try {
          process.kill(-owned.child.pid, "SIGKILL");
        } catch {
          // The group ended first; the exit state says so.
        }
      }
    }
  });
  const r = await owned.done;
  return { killed, exit: r.exitCode, progress: stderr };
}

/** Provisions a disposable tenant with an admin user and a static token. */
export async function provisionLoadTenant(
  c: GateContext,
  tag: string,
): Promise<LoadTenant> {
  const id = "00D" + c.runId.slice(0, 12) + "L" + tag + "A";
  // "<org id>!<token>", like the run's admin token: sf org login access-token
  // refuses any other form.
  const token = id + "!" + randomBytes(32).toString("hex");
  addSecret(token);
  const command = ownerCommand(c);
  const env = { MIGRATION_DATABASE_URL: c.database };
  await command(["provision"], {
    ...env,
    SALESCOMPEL_TENANT: id,
    SALESCOMPEL_USER: "005000000000001AAA",
    SALESCOMPEL_ROLE: "admin",
    SALESCOMPEL_TOKEN: token,
  });
  const username = `p45-${c.runId}-${tag.toLowerCase()}@example.invalid`;
  const user = await command(["user", "create"], {
    ...env,
    SALESCOMPEL_TENANT: id,
    SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: createPassword(),
    SALESCOMPEL_ROLE: "admin",
  });
  await retainPrincipal(c, "users", user);
  await retainUser(c, user, username, id);
  const conn = new Connection({
    instanceUrl: c.url,
    accessToken: token,
    version: "65.0",
  });
  return { id, token, conn };
}

export const countedObjects = [
  "Account",
  "Contact",
  "Opportunity",
  "OpportunityLineItem",
  "OpportunityHistory",
  "Campaign",
  "CampaignMember",
  "CampaignMemberStatus",
  "Widget__c",
  "Attachment",
  "ContentVersion",
  "ContentDocument",
  "ContentDocumentLink",
];

/** Row counts of every loaded object, read through the public query API. */
export async function rowCounts(t: LoadTenant) {
  const out: Record<string, number> = {};
  for (const object of countedObjects) {
    try {
      out[object] = (
        await t.conn.query(`SELECT COUNT() FROM ${object}`)
      ).totalSize;
    } catch (error) {
      // The custom object exists only after the metadata deploy.
      if (!object.endsWith("__c")) throw error;
      out[object] = 0;
    }
  }
  return out;
}

/** A blob field's bytes, as the REST endpoint streams them. */
export async function blobBytes(
  t: LoadTenant,
  object: string,
  id: string,
  field: string,
) {
  const chunks: Buffer[] = [];
  for await (const chunk of t.conn.sobject(object).record(id).blob(field))
    chunks.push(Buffer.from(chunk));
  return Buffer.concat(chunks);
}

export type ReportObject = {
  object: string;
  phase: string;
  pass: number;
  inputRows: number;
  loaded: number;
  alreadyLoaded: number;
  skipped: Record<string, number>;
  failed: Record<string, number>;
};
export type LoadReport = {
  format: string;
  version: number;
  run: string;
  state: string;
  phases: { name: string; state: string }[];
  objects: ReportObject[];
  files: { stored: number; bytes: number; deduped: number };
};

export async function readReport(out: string): Promise<LoadReport> {
  return JSON.parse(await readFile(join(out, "load-report.json"), "utf8"));
}

/** A complete report with every phase done and no failed or skipped rows. */
export function assertCleanReport(report: LoadReport, label: string) {
  assert.equal(report.format, "salescompel-load-report", label);
  assert.equal(report.version, 1, label);
  assert.equal(report.state, "complete", label);
  assert.ok(
    report.phases.every((p) => p.state === "complete"),
    `${label}: phases`,
  );
  for (const o of report.objects) {
    assert.deepEqual(o.failed, {}, `${label}: ${o.object} failed`);
    assert.deepEqual(o.skipped, {}, `${label}: ${o.object} skipped`);
    assert.equal(
      o.loaded + o.alreadyLoaded,
      o.inputRows,
      `${label}: ${o.object} counts add up`,
    );
  }
}

/** CreatedDate as a time, whatever offset notation the API used. */
export function instant(v: string) {
  return Date.parse(v.replace(/([+-]\d\d)(\d\d)$/, "$1:$2"));
}
