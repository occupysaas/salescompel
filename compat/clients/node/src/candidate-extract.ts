// Plan 47 acceptance: the built binary extracts a bundle from the candidate
// tenant, the bundle goes through the dry run, and the tenant stays untouched.
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { firstLine } from "./candidate-dry-run.ts";
import { ROOT } from "./versions.ts";

export const extractSteps = [
  "import/extract-salescompel",
  "import/extract-read-only",
];

type Manifest = {
  files?: { path: string }[];
  inaccessible?: { object: string }[];
};
type Report = {
  verdict: string;
  items: {
    code?: string;
    classification?: string;
    type?: string;
    path?: string;
  }[];
};

// checkExtract names problems by code and object name only.
export function checkExtract(
  manifest: Manifest,
  report: Report,
  tenantObjects: string[],
): string[] {
  const notes: string[] = [];
  if (report.verdict === "invalid") {
    const codes = [...new Set(report.items.map((i) => i.code).filter(Boolean))];
    // Metadata type and file path name a component, never a record value.
    const bad = report.items
      .filter((i) => i.classification === "invalid")
      .slice(0, 5)
      .map((i) => `${i.code}:${i.type ?? ""}:${i.path ?? ""}`);
    notes.push(
      `dry run verdict invalid: ${codes.join(",")} [${bad.join(" ")}]`,
    );
  }
  const paths = new Set((manifest.files ?? []).map((f) => f.path));
  const skipped = new Set((manifest.inaccessible ?? []).map((i) => i.object));
  for (const object of tenantObjects) {
    if (skipped.has(object)) notes.push(`${object}: inaccessible`);
    if (!paths.has(`data/${object}.csv`)) {
      notes.push(`${object}: no data file`);
    }
  }
  return notes;
}

// extractFlows prints its own failure note before rethrowing. The OAuth worker
// reports only the error kind, and every note here holds only exit codes,
// redacted first lines, codes, object names and counts.
export async function extractFlows(
  c: GateContext,
  o: { passed: Passed; admin: { accessToken?: string | null } },
) {
  try {
    await extractSteps_(c, o);
  } catch (error) {
    const note = error instanceof Error ? error.message.split("\n")[0] : "";
    process.stderr.write(`Extract step failed: ${note.slice(0, 300)}\n`);
    throw error;
  }
}

async function extractSteps_(
  c: GateContext,
  o: { passed: Passed; admin: { accessToken?: string | null } },
) {
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const tenant = c.tenants.first;
  const run = async (
    args: string[],
    env: NodeJS.ProcessEnv = {},
    timeout?: number,
  ) => {
    let stdout = "";
    let stderr = "";
    const r = await runCommand(
      {
        executable: args[0],
        argv: args.slice(1),
        cwd: ROOT,
        env: { ...c.env, ...env },
        timeout,
        privateOutput: (out, err) => {
          stdout = out;
          stderr = err;
        },
      },
      c.processes,
      "oauth",
    );
    return { exit: r.exitCode, complete: r.complete, stdout, stderr };
  };
  const counts = async () => {
    const r = await run(
      ["go", "run", "./compat/schemafixture", "tenant-counts"],
      {
        MIGRATION_DATABASE_URL: c.database,
        CANDIDATE_DISPOSABLE: "yes",
        CANDIDATE_RUN_ID: c.runId,
        CANDIDATE_TENANT: tenant,
      },
    );
    assert.ok(r.complete && r.exit === 0, "extract tenant counts");
    return JSON.parse(r.stdout) as Record<string, number>;
  };

  const before = await counts();
  const base = await mkdtemp(join(c.scratch, "extract-"));
  try {
    const bundle = join(base, "bundle");
    const report = join(base, "report");
    const cert = join(c.scratch, "cert.pem");
    const got = await run(
      [
        c.binary,
        "extract",
        "--instance-url",
        c.url,
        "--out",
        bundle,
        "--no-files",
      ],
      { SALESCOMPEL_SOURCE_TOKEN: token, SSL_CERT_FILE: cert },
      600000,
    );
    assert.ok(
      got.complete && got.exit === 0,
      `extract exit ${got.exit}: ${firstLine(got.stderr)}`,
    );
    const dry = await run(
      [
        c.binary,
        "import",
        "dry-run",
        "--tenant",
        tenant,
        "--out",
        report,
        bundle,
      ],
      { MIGRATION_DATABASE_URL: c.database },
    );
    assert.ok(
      dry.complete && [0, 2, 3].includes(dry.exit ?? -1),
      `dry run exit ${dry.exit}: ${firstLine(dry.stderr)}`,
    );
    const manifest = JSON.parse(
      await readFile(join(bundle, "manifest.json"), "utf8"),
    ) as Manifest;
    const result = JSON.parse(
      await readFile(join(report, "report.json"), "utf8"),
    ) as Report;
    const notes = checkExtract(manifest, result, ["Account", "Contact"]);
    assert.equal(notes.length, 0, `extract bundle: ${notes.join("; ")}`);
  } finally {
    await rm(base, { recursive: true, force: true });
  }
  o.passed("extract-salescompel", "import");

  // Counts catch inserts and deletes only. The extract queues retrieve jobs, so
  // metadata_jobs is left out; metadata_jobs_writes still catches a deploy.
  const drop = (m: Record<string, number>) => {
    const { "sc_setup.metadata_jobs": _jobs, ...rest } = m;
    return rest;
  };
  const after = drop(await counts());
  const was = drop(before);
  const changed = Object.keys({ ...after, ...was })
    .filter((k) => after[k] !== was[k])
    .map((k) => `${k} ${was[k]}->${after[k]}`);
  assert.equal(
    changed.length,
    0,
    `extract changed tenant rows: ${changed.join("; ")}`,
  );
  o.passed("extract-read-only", "import");
}
