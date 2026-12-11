import assert from "node:assert/strict";
import { mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { candidateUsers } from "./candidate-oauth-worker-provision.ts";
import {
  assertCleanReport,
  blobBytes,
  buildInputs,
  loadOnce,
  provisionLoadTenant,
  readExpected,
  readReport,
  runBinary,
  type Loaded,
  type LoadTenant,
} from "./candidate-load-support.ts";

export const reconcileSteps = [
  "import/reconcile-clean",
  "import/export-roundtrip",
  "import/export-refusals",
];

function exit(r: Loaded, expected: number[]) {
  if (!r.complete || !expected.includes(r.exit ?? -1))
    throw new Error(`command exit ${r.exit}`);
}

type Report = {
  mode: string;
  unexplained: number;
  explained: number;
  objects: {
    object: string;
    codes: Record<string, number> | null;
    explainedCodes: Record<string, number> | null;
  }[];
};

// Read all differences to verify the counted codes and scan the private
// reports for fixture values without putting those values in a failure note.
async function check(
  c: GateContext,
  t: LoadTenant,
  input: string,
  out: string,
  mode: string,
  unexplained: number,
  extra: string[] = [],
  privateValues: string[] = [],
) {
  const result = await runBinary(c, [
    "import",
    "reconcile",
    "--tenant",
    t.id,
    "--out",
    out,
    ...extra,
    input,
  ]);
  exit(result, [unexplained ? 4 : 0]);
  const json = await readFile(join(out, "reconcile-report.json"), "utf8");
  const report: Report = JSON.parse(json);
  const codes = report.objects
    .filter((o) => o.codes && Object.keys(o.codes).length)
    .map((o) => `${o.object} ${JSON.stringify(o.codes)}`)
    .join("; ");
  assert.ok(report.mode === mode, `mode ${report.mode}`);
  assert.equal(report.unexplained, unexplained, `unexplained: ${codes}`);
  const texts = [
    json,
    result.stdout,
    await readFile(join(out, "reconcile-report.md"), "utf8"),
  ];
  const rows = [];
  let total = 0;
  for (const obj of report.objects) {
    const counts: Record<string, number> = {};
    const dir = join(out, "differences");
    if ((await readdir(dir)).includes(obj.object + ".csv")) {
      const csv = await readFile(join(dir, obj.object + ".csv"), "utf8");
      texts.push(csv);
      for (const line of csv.trimEnd().split("\n").slice(1)) {
        const [, id, , code, explained, fields] = line.split(",");
        rows.push({ object: obj.object, id, code, explained, fields });
        if (explained === "true") {
          counts[code] = (counts[code] ?? 0) + 1;
          total++;
        }
      }
    }
    assert.deepEqual(counts, obj.explainedCodes ?? {}, `${obj.object} codes`);
  }
  assert.equal(total, report.explained, "explained total");
  assert.ok(
    privateValues.every((v) => texts.every((s) => !s.includes(v))),
    "report contains a record value",
  );
  return rows;
}

// libpq expands a connection URL only when it is passed as the database
// argument, never from PGDATABASE. Split it into the standard variables so
// the password stays out of argv.
function pgEnv(url: string): NodeJS.ProcessEnv {
  const u = new URL(url);
  const env: NodeJS.ProcessEnv = {
    PGHOST: decodeURIComponent(u.hostname),
    PGPORT: u.port || "5432",
    PGUSER: decodeURIComponent(u.username),
    PGPASSWORD: decodeURIComponent(u.password),
    PGDATABASE: decodeURIComponent(u.pathname.slice(1)),
  };
  const sslmode = u.searchParams.get("sslmode");
  if (sslmode) env.PGSSLMODE = sslmode;
  return env;
}

// Keep the operator URL in the environment and quote psql variables as SQL literals.
async function scalar(
  c: GateContext,
  base: string,
  sql: string,
  tenant: string,
  id = "",
) {
  const file = join(base, "operator.sql");
  await writeFile(file, sql);
  let value = "";
  const r = await runCommand(
    {
      executable: "psql",
      argv: [
        "-XAtq",
        "-v",
        "ON_ERROR_STOP=1",
        "-v",
        "tenant=" + tenant,
        "-v",
        "id=" + id,
        "-f",
        file,
      ],
      cwd: base,
      env: { ...c.env, ...pgEnv(c.database) },
      privateOutput: (stdout) => {
        value = stdout.trim();
      },
    },
    c.processes,
    "oauth",
  );
  assert.ok(r.complete && r.exitCode === 0, `operator exit ${r.exitCode}`);
  return value;
}

const tokenSql =
  "SELECT count(*) FROM oauth_access_tokens t JOIN users u ON u.id=t.user_id WHERE u.tenant_id=:'tenant' AND t.client_id='PlatformCLI';";

// reconcileFlows prints its own failure note before rethrowing, as
// extractFlows does. Notes hold only the stage, exit codes, object names,
// codes and counts, never record values.
export async function reconcileFlows(c: GateContext, passed: Passed) {
  const stage = { name: "setup" };
  try {
    await reconcileSteps_(c, passed, stage);
  } catch (error) {
    const note = error instanceof Error ? error.message.split("\n")[0] : "";
    process.stderr.write(
      `Reconcile step failed at ${stage.name}: ${note.slice(0, 300)}\n`,
    );
    throw error;
  }
}

async function reconcileSteps_(
  c: GateContext,
  passed: Passed,
  stage: { name: string },
) {
  const base = await mkdtemp(join(c.scratch, "reconcile-"));
  const path = (name: string) => join(base, name);
  try {
    const inputs = await buildInputs(base);
    const expected = await readExpected();
    const t = await provisionLoadTenant(c, "D");
    exit(await loadOnce(c, t, inputs, inputs.clean, path("loaded")), [0]);
    assertCleanReport(await readReport(path("loaded")), "fixture");
    const extra = ["--metadata", inputs.metadata];
    const account = expected.accounts[0];
    const edited = "Reconciliation fixture edit";
    const values = [account.name, edited];
    stage.name = "clean check";
    await check(c, t, inputs.clean, path("clean"), "load", 0, extra, values);
    stage.name = "edit";
    assert.ok(
      (await t.conn.sobject("Account").update({ Id: account.id, Name: edited }))
        .success,
    );
    // The last fixture contact has no dependent campaign members.
    const contact = (
      await t.conn.query("SELECT Id FROM Contact ORDER BY Id DESC LIMIT 1")
    ).records[0].Id!;
    assert.ok((await t.conn.sobject("Contact").destroy(contact)).success);
    assert.equal(
      await scalar(
        c,
        base,
        "DELETE FROM sc_bin.contacts WHERE tenant_id=:'tenant' AND id=:'id' RETURNING 1;",
        t.id,
        contact,
      ),
      "1",
    );
    stage.name = "edited check";
    const rows = await check(
      c,
      t,
      inputs.clean,
      path("edited"),
      "load",
      1,
      extra,
      values,
    );
    assert.ok(
      rows.some(
        (r) =>
          r.object === "Contact" &&
          r.id === contact &&
          r.code === "record-missing" &&
          r.explained === "false",
      ),
    );
    assert.ok(
      rows.some(
        (r) =>
          r.object === "Account" &&
          r.id === account.id &&
          r.code === "changed-after-load" &&
          r.explained === "true" &&
          r.fields === "Name",
      ),
    );
    passed("reconcile-clean", "import");

    stage.name = "export";
    const bundle = path("bundle");
    const runtime = {
      DATABASE_URL: c.env.TEST_RECORDS_URL,
      AUTH_DATABASE_URL: c.env.TEST_IDENTITY_URL,
    };
    exit(
      await runBinary(
        c,
        ["export", "--tenant", t.id, "--out", bundle],
        runtime,
      ),
      [0],
    );
    const manifest = JSON.parse(
      await readFile(join(bundle, "manifest.json"), "utf8"),
    );
    assert.ok(manifest.source.kind === "salescompel");
    assert.ok(
      manifest.files.some(
        (f: { path: string }) =>
          f.path === "files/" + expected.files.attachmentSha256,
      ),
    );
    stage.name = "export check";
    await check(c, t, bundle, path("export-check"), "export", 0);
    stage.name = "restore load";
    const dest = await provisionLoadTenant(c, "E");
    exit(
      await runBinary(c, [
        "import",
        "dry-run",
        "--tenant",
        dest.id,
        "--out",
        path("dry"),
        bundle,
      ]),
      [0, 2],
    );
    exit(
      await runBinary(c, [
        "import",
        "load",
        "--tenant",
        dest.id,
        "--accept-blockers",
        "--out",
        path("restored"),
        bundle,
      ]),
      [0, 4],
    );
    assert.ok((await readReport(path("restored"))).state === "complete");
    stage.name = "restore check";
    await check(c, dest, bundle, path("restore-check"), "load", 0);
    stage.name = "round-trip compare";
    for (const a of expected.accounts) {
      const source = await t.conn.sobject("Account").retrieve(a.id);
      const target = await dest.conn.sobject("Account").retrieve(a.id);
      assert.ok(
        target.Id === a.id && source.Id === a.id && source.Name === target.Name,
        `Account ${a.id}`,
      );
    }
    const file = expected.files.attachments[0];
    const before = await blobBytes(t, "Attachment", file, "Body");
    assert.ok(
      before.length > 0 &&
        before.equals(await blobBytes(dest, "Attachment", file, "Body")),
    );
    // The successful export's token is revoked when the command ends.
    assert.equal(await scalar(c, base, tokenSql, t.id), "0");
    passed("export-roundtrip", "import");

    stage.name = "refusals";
    // The first tenant keeps the sf CLI steps' own tokens, so the refused
    // export must leave its count unchanged rather than at zero.
    const tokens = () => scalar(c, base, tokenSql, c.tenants.first);
    const tokensBefore = await tokens();
    const refused = path("refused");
    const refusal = await runBinary(
      c,
      [
        "export",
        "--tenant",
        c.tenants.first,
        "--as",
        candidateUsers(c).restricted,
        "--out",
        refused,
      ],
      runtime,
    );
    exit(refusal, [1]);
    assert.ok(refusal.stderr.includes("View All Data"));
    const entries = await readdir(base);
    assert.ok(!entries.some((e) => e.startsWith("refused")));
    assert.equal(await tokens(), tokensBefore, "refused export token count");
    passed("export-refusals", "import");
  } finally {
    await rm(base, { recursive: true, force: true });
  }
}
