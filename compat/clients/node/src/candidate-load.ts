// Plan 45 acceptance: `salescompel import load` of the synthetic Data Export
// fixture into a disposable tenant, read back through JSforce by source ID,
// then loaded again (same input and a second export). Failure notes carry
// exit codes, object names, IDs of the synthetic fixture and counts only.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, rm } from "node:fs/promises";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { loadCrashFlows, loadRefusalsFlows } from "./candidate-load-crash.ts";
import { extractFlows } from "./candidate-extract.ts";
import { reconcileFlows } from "./candidate-reconcile.ts";
export { reconcileSteps } from "./candidate-reconcile.ts";
import { filesRestFlows, filesRestSteps } from "./candidate-files-rest.ts";
import {
  assertCleanReport,
  blobBytes,
  buildInputs,
  firstLine,
  instant,
  loadOnce,
  provisionLoadTenant,
  readExpected,
  readReport,
  rowCounts,
  type Expected,
  type Inputs,
  type LoadTenant,
  type Row,
} from "./candidate-load-support.ts";

export const loadSteps = [
  "import/load-clean",
  "import/load-crash",
  "import/load-rerun",
  "import/load-refusals",
  ...filesRestSteps,
];

const sha256 = (b: Buffer) => createHash("sha256").update(b).digest("hex");

async function queryAll(t: LoadTenant, soql: string) {
  return (await t.conn.query<Row>(soql)).records;
}
const quoted = (ids: string[]) => ids.map((id) => `'${id}'`).join(",");

// Records, owners and dates: each fixture account is read by its source ID.
async function checkRecords(t: LoadTenant, e: Expected) {
  for (const a of e.accounts) {
    const row = await t.conn.sobject("Account").retrieve(a.id);
    assert.equal(row.Id, a.id, "account keeps its source ID");
    assert.equal(row.Name, a.name, `account ${a.id} name`);
    assert.equal(row.OwnerId, a.owner, `account ${a.id} owner`);
    assert.equal(
      instant(row.CreatedDate as string),
      instant(a.created),
      `account ${a.id} CreatedDate`,
    );
  }
  // Owners: the inactive user and the one missing from User.csv exist, are
  // inactive, and the placeholder says what it is.
  const users = await queryAll(
    t,
    `SELECT Id, IsActive, LastName FROM User WHERE Id IN (${quoted([e.users.leaver, e.users.ghost])})`,
  );
  assert.equal(users.length, 2, "both owners exist as users");
  assert.ok(
    users.every((u) => u.IsActive === false),
    "created owners are inactive",
  );
  const ghost = users.find((u) => u.Id === e.users.ghost);
  assert.ok(
    String(ghost?.LastName).startsWith("Migrated user"),
    "placeholder user",
  );
  // Contacts name their account by the 15-character form of its ID.
  const contact = await t.conn.sobject("Contact").retrieve(e.contact.id);
  assert.equal(contact.AccountId, e.contact.account, "contact account");
  // Campaign hierarchy resolved in the references pass.
  const parents = async (id: string) =>
    (await t.conn.sobject("Campaign").retrieve(id)).ParentId ?? null;
  assert.equal(await parents(e.campaigns.leaf), e.campaigns.mid);
  assert.equal(await parents(e.campaigns.mid), e.campaigns.root);
  assert.equal(await parents(e.campaigns.root), null);
  // Statuses are the source's two, with no default Sent/Responded rows.
  const statuses = await queryAll(
    t,
    "SELECT CampaignId, Label FROM CampaignMemberStatus",
  );
  assert.equal(statuses.length, e.campaigns.leafStatuses.length, "statuses");
  assert.deepEqual(
    statuses.map((s) => s.Label).sort(),
    e.campaigns.leafStatuses,
  );
  assert.ok(statuses.every((s) => s.CampaignId === e.campaigns.leaf));
  // Opportunity amounts equal the line totals; no history was generated.
  const lines = await queryAll(
    t,
    "SELECT OpportunityId, TotalPrice FROM OpportunityLineItem",
  );
  for (const o of e.opportunities) {
    const row = await t.conn.sobject("Opportunity").retrieve(o.id);
    assert.equal(Number(row.Amount), o.amount, `opportunity ${o.id} amount`);
    const mine = lines.filter((l) => l.OpportunityId === o.id);
    assert.equal(mine.length, o.lines, `opportunity ${o.id} lines`);
    if (o.lines)
      assert.equal(
        mine.reduce((sum, l) => sum + Number(l.TotalPrice), 0),
        o.amount,
        `opportunity ${o.id} line totals`,
      );
  }
  // Custom object records keep the source prefix.
  for (const id of e.widgets) {
    assert.equal((await t.conn.sobject("Widget__c").retrieve(id)).Id, id);
    assert.ok(id.startsWith("a0X"));
  }
}

// Files: bytes hash to the source's, the note is an SNOTE, links are kept.
async function checkFiles(t: LoadTenant, e: Expected) {
  const f = e.files;
  for (const id of f.attachments)
    assert.equal(
      sha256(await blobBytes(t, "Attachment", id, "Body")),
      f.attachmentSha256,
      `attachment ${id} bytes`,
    );
  assert.equal(
    sha256(
      await blobBytes(t, "ContentVersion", f.latestVersion, "VersionData"),
    ),
    f.latestVersionSha256,
    "latest version bytes",
  );
  assert.equal(
    sha256(await blobBytes(t, "ContentVersion", f.firstVersion, "VersionData")),
    f.firstVersionSha256,
    "first version bytes",
  );
  assert.equal(
    sha256(await blobBytes(t, "ContentVersion", f.note, "VersionData")),
    f.noteSha256,
    "note bytes",
  );
  const versions = await queryAll(
    t,
    `SELECT Id, ContentDocumentId, IsLatest, FileType FROM ContentVersion WHERE ContentDocumentId = '${f.document}' ORDER BY VersionNumber`,
  );
  assert.deepEqual(
    versions.map((v) => [v.Id, v.IsLatest]),
    [
      [f.firstVersion, false],
      [f.latestVersion, true],
    ],
    "document versions",
  );
  const note = await t.conn.sobject("ContentVersion").retrieve(f.note);
  assert.equal(note.FileType, "SNOTE", "enhanced note");
}

/** The extract steps, then the load steps: one call for the OAuth worker. */
export async function extractLoadFlows(
  c: GateContext,
  o: { passed: Passed; admin: { accessToken?: string | null } },
) {
  await extractFlows(c, o);
  await loadFlows(c, o);
  await reconcileFlows(c, o.passed);
}

export async function loadFlows(
  c: GateContext,
  o: { passed: Passed; admin: { accessToken?: string | null } },
) {
  const base = await mkdtemp(join(c.scratch, "load-"));
  try {
    const expected = await readExpected();
    const inputs = await buildInputs(base);
    const note = async <T>(step: string, run: () => Promise<T>) => {
      try {
        return await run();
      } catch (error) {
        const message = error instanceof Error ? error.message : "";
        process.stderr.write(
          `Load step ${step} failed: ${message.split("\n")[0].slice(0, 300)}\n`,
        );
        throw error;
      }
    };
    const clean = await provisionLoadTenant(c, "A");
    const cleanCounts = await note("load-clean", () =>
      loadClean(c, clean, inputs, expected, base, o.passed),
    );
    await note("load-crash", () =>
      loadCrashFlows(c, inputs, expected, base, o.passed),
    );
    await note("load-rerun", () =>
      loadRerun(c, clean, inputs, cleanCounts, base, o.passed),
    );
    await note("load-refusals", () =>
      loadRefusalsFlows(c, inputs, base, o.passed),
    );
    await note("files-rest", () =>
      filesRestFlows(c, clean, expected, o.passed),
    );
  } finally {
    await rm(base, { recursive: true, force: true });
  }
}

async function loadClean(
  c: GateContext,
  t: LoadTenant,
  i: Inputs,
  e: Expected,
  base: string,
  passed: Passed,
) {
  const out = join(base, "clean-report");
  const r = await loadOnce(c, t, i, i.clean, out);
  assert.ok(
    r.complete && r.exit === 0,
    `load exit ${r.exit}: ${firstLine(r.stderr)}`,
  );
  const report = await readReport(out);
  assertCleanReport(report, "clean load");
  assert.ok(
    report.files.deduped >= 1,
    "identical attachment bytes stored once",
  );
  const counts = await rowCounts(t);
  assert.deepEqual(counts, e.counts, "row counts equal the fixture's");
  await checkRecords(t, e);
  await checkFiles(t, e);
  passed("load-clean", "import");
  return counts;
}

async function loadRerun(
  c: GateContext,
  t: LoadTenant,
  i: Inputs,
  before: Record<string, number>,
  base: string,
  passed: Passed,
) {
  const again = join(base, "rerun-report");
  const r = await loadOnce(c, t, i, i.clean, again);
  assert.ok(
    r.complete && r.exit === 0,
    `rerun exit ${r.exit}: ${firstLine(r.stderr)}`,
  );
  const report = await readReport(again);
  assertCleanReport(report, "rerun");
  for (const o of report.objects) {
    assert.equal(o.loaded, 0, `${o.object} loaded again`);
    assert.equal(o.alreadyLoaded, o.inputRows, `${o.object} already loaded`);
  }
  assert.deepEqual(await rowCounts(t), before, "rerun changed row counts");

  // A second export of the same org: one new account, everything else known.
  const second = join(base, "second-report");
  const s = await loadOnce(c, t, i, i.second, second);
  assert.ok(
    s.complete && s.exit === 0,
    `second export exit ${s.exit}: ${firstLine(s.stderr)}`,
  );
  const next = await readReport(second);
  assertCleanReport(next, "second export");
  // The records pass inserts it. Its references pass counts it again, since
  // Account has a deferred self-reference (ParentId, Plan 57).
  const loaded = next.objects.filter(
    (o) => o.phase === "records" && o.loaded > 0,
  );
  assert.deepEqual(
    loaded.map((o) => [o.object, o.loaded]),
    [["Account", 1]],
    "only the new account loads",
  );
  assert.deepEqual(
    await rowCounts(t),
    { ...before, Account: before.Account + 1 },
    "second export adds one account",
  );
  passed("load-rerun", "import");
}
