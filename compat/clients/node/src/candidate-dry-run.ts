// Plan 44 acceptance: every dry-run fixture through the real binary, and a
// check that the runs left the tenant untouched. The command exits 2 and 3 on
// purpose, so the exit code is compared, not required to be zero.
import assert from "node:assert/strict";
import {
  mkdir,
  mkdtemp,
  readdir,
  readFile,
  rm,
  writeFile,
} from "node:fs/promises";
import { join, relative } from "node:path";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { storedZip } from "./metadata-zip.ts";
import { ROOT } from "./versions.ts";

export const dryRunSteps = [
  "import/dry-run-fixtures",
  "import/dry-run-read-only",
];

type Fixture = {
  args: { namespace: string; zipInputs: boolean };
  expected: {
    verdict: string;
    codes: string[];
    exit: number;
    rows?: Record<string, number>;
  };
};
type Item = {
  area?: string;
  type?: string;
  name?: string;
  rows?: number | null;
  code?: string;
  severity?: string;
  classification?: string;
};
type Report = { verdict: string; items: Item[] };

// firstLine keeps the first stderr line for a failure note, with anything
// that looks like a URL or user@host replaced, so no connection detail leaks.
export function firstLine(stderr: string) {
  const line = stderr.split("\n").find((l) => l.trim() !== "") ?? "";
  return line
    .replace(/\b\w+:\/\/\S+/g, "<redacted>")
    .replace(/\S+@\S+/g, "<redacted>")
    .slice(0, 200);
}

// compareReport names the differences between a report and expected.json by
// code, object name and count only, never by message or value.
export function compareReport(
  name: string,
  f: Fixture["expected"],
  report: Report,
) {
  const failures: string[] = [];
  if (report.verdict !== f.verdict) {
    failures.push(`${name}: verdict ${report.verdict}`);
  }
  const got = new Set(report.items.map((i) => i.code).filter(Boolean));
  for (const code of f.codes) {
    if (!got.has(code)) failures.push(`${name}: missing code ${code}`);
  }
  for (const item of report.items) {
    if (!item.code) continue;
    const hard =
      item.severity === "blocker" || item.classification === "invalid";
    if (hard && !f.codes.includes(item.code)) {
      failures.push(
        `${name}: unexpected ${item.severity} ${item.classification} ${item.code}`,
      );
    }
  }
  for (const [object, want] of Object.entries(f.rows ?? {})) {
    const item = report.items.find(
      (i) =>
        i.area === "data" &&
        i.type === "Object" &&
        i.name === object &&
        typeof i.rows === "number",
    );
    const rows = item?.rows ?? -1;
    if (rows !== want) failures.push(`${name}: ${object} rows ${rows}`);
  }
  return failures;
}

const FIXTURES = join(ROOT, "compat/fixtures/plan-44");

async function files(root: string): Promise<Record<string, Buffer>> {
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

async function zipTree(root: string, dest: string) {
  await writeFile(dest, storedZip(await files(root)));
}

async function exists(path: string) {
  return readdir(path).then(
    () => true,
    () => false,
  );
}

// Inputs mirror the Go fixture loader: one ZIP of inputs/, or one ZIP per
// sub-folder when inputs/ holds only folders; with zipInputs off, every entry
// is passed as it is.
async function inputsFor(dir: string, f: Fixture, tmp: string) {
  const root = join(dir, "inputs");
  const entries = await readdir(root, { withFileTypes: true });
  if (!f.args.zipInputs) return entries.map((e) => join(root, e.name));
  if (entries.some((e) => !e.isDirectory())) {
    const dest = join(tmp, "inputs.zip");
    await zipTree(root, dest);
    return [dest];
  }
  const out: string[] = [];
  for (const e of entries) {
    const dest = join(tmp, e.name + ".zip");
    await zipTree(join(root, e.name), dest);
    out.push(dest);
  }
  return out;
}

export async function dryRunFlows(c: GateContext, o: { passed: Passed }) {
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
    assert.ok(r.complete && r.exit === 0, "dry-run tenant counts");
    return JSON.parse(r.stdout) as Record<string, number>;
  };

  const before = await counts();
  const base = await mkdtemp(join(c.scratch, "dry-run-"));
  const failures: string[] = [];
  try {
    const names = (await readdir(FIXTURES, { withFileTypes: true }))
      .filter((e) => e.isDirectory() && e.name !== "types")
      .map((e) => e.name)
      .sort();
    assert.ok(names.length >= 28, `found ${names.length} dry-run fixtures`);
    for (const name of names) {
      const dir = join(FIXTURES, name);
      const f: Fixture = {
        args: JSON.parse(await readFile(join(dir, "args.json"), "utf8")),
        expected: JSON.parse(
          await readFile(join(dir, "expected.json"), "utf8"),
        ),
      };
      const tmp = join(base, name);
      await mkdir(tmp);
      const argv = [
        c.binary,
        "import",
        "dry-run",
        "--tenant",
        tenant,
        "--out",
        join(tmp, "report"),
      ];
      if (await exists(join(dir, "metadata"))) {
        const metadata = join(tmp, "metadata.zip");
        await zipTree(join(dir, "metadata"), metadata);
        argv.push("--metadata", metadata);
      }
      if (f.args.namespace) argv.push("--namespace", f.args.namespace);
      argv.push(...(await inputsFor(dir, f, tmp)));
      const r = await run(argv);
      const reportPath = join(tmp, "report", "report.json");
      const report = await readFile(reportPath, "utf8")
        .then((b) => JSON.parse(b) as Report)
        .catch(() => undefined);
      if (!r.complete || r.exit !== f.expected.exit) {
        const note = `${name}: exit ${r.exit}, want ${f.expected.exit}`;
        if (r.complete && [0, 2, 3].includes(r.exit ?? -1) && report) {
          failures.push(note, ...compareReport(name, f.expected, report));
        } else {
          failures.push(`${note}: ${firstLine(r.stderr)}`);
        }
        continue;
      }
      if (!report) {
        failures.push(`${name}: no report.json`);
        continue;
      }
      failures.push(...compareReport(name, f.expected, report));
    }
  } finally {
    await rm(base, { recursive: true, force: true });
  }
  // Fixture names, codes, object names and counts only: the failures never
  // carry record values or report messages.
  assert.deepEqual(failures, [], "dry-run fixtures");
  o.passed("dry-run-fixtures", "import");

  assert.deepEqual(await counts(), before, "dry run changed tenant rows");
  o.passed("dry-run-read-only", "import");
}
