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
type Report = { verdict: string; items: { code?: string }[] };

// checkExtract names problems by code and object name only.
export function checkExtract(
  manifest: Manifest,
  report: Report,
  tenantObjects: string[],
): string[] {
  const notes: string[] = [];
  if (report.verdict === "invalid") {
    const codes = [...new Set(report.items.map((i) => i.code).filter(Boolean))];
    notes.push(`dry run verdict invalid: ${codes.join(",")}`);
  }
  const paths = new Set((manifest.files ?? []).map((f) => f.path));
  const skipped = new Set((manifest.inaccessible ?? []).map((i) => i.object));
  for (const object of tenantObjects) {
    if (!paths.has(`data/${object}.csv`) && !skipped.has(object)) {
      notes.push(`${object}: no data file and not inaccessible`);
    }
  }
  return notes;
}

export async function extractFlows(
  c: GateContext,
  o: { passed: Passed; admin: { accessToken?: string | null } },
) {
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const tenant = c.tenants.first;
  const run = async (args: string[], env: NodeJS.ProcessEnv = {}) => {
    let stdout = "";
    let stderr = "";
    const r = await runCommand(
      {
        executable: args[0],
        argv: args.slice(1),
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
  };
  const counts = async () => {
    const r = await run(
      ["go", "run", "./compat/schemafixture", "tenant-counts"],
      {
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
    );
    assert.ok(
      got.complete && got.exit === 0,
      `extract exit ${got.exit}: ${firstLine(got.stderr)}`,
    );
    const dry = await run([
      c.binary,
      "import",
      "dry-run",
      "--tenant",
      tenant,
      "--out",
      report,
      bundle,
    ]);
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
    assert.deepEqual(
      checkExtract(manifest, result, ["Account", "Contact"]),
      [],
      "extract bundle",
    );
  } finally {
    await rm(base, { recursive: true, force: true });
  }
  o.passed("extract-salescompel", "import");

  assert.deepEqual(await counts(), before, "extract changed tenant rows");
  o.passed("extract-read-only", "import");
}
