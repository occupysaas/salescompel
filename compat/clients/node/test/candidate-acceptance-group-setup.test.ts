import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { groupGates, groupIDs } from "../src/candidate-acceptance-groups.ts";
import { newReport } from "../src/candidate-acceptance-contract.ts";
import { newProcessContext } from "../src/candidate-acceptance-process.ts";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";
import {
  provisionGroupFixtures,
  auditGroupEvidence,
} from "../src/candidate-acceptance-group-setup.ts";

test("browser group plus setup provisions journaled fixtures without schema assertions", async (t) => {
  const scratch = await mkdtemp(join(tmpdir(), "group-setup-"));
  t.after(() => rm(scratch, { recursive: true, force: true }));
  const binary = join(scratch, "owner");
  // Only fixture-writing commands are accepted: assertions/inspect/worker calls fail.
  await writeFile(
    binary,
    '#!/bin/sh\ncase "$1 $2 $3" in\n  "schema object create"|"schema field create"|"schema currency set") printf "%s\\n" "$*" >> "$CALL_LOG" ;;\n  *) exit 99 ;;\nesac\n',
    { mode: 0o700 },
  );
  const c = {
    scratch,
    binary,
    runId: "a".repeat(24),
    database: "unused",
    tenants: { first: "tenant-a", other: "tenant-b" },
    env: { CALL_LOG: join(scratch, "calls") },
    processes: newProcessContext("a".repeat(24), scratch, Date.now() + 30000),
  } as unknown as GateContext;
  await provisionGroupFixtures(
    { scope: "group", group: "browser", out: "unused" },
    c,
  );
  assert.deepEqual(groupGates("browser"), [
    "bindings",
    "connected-browser",
    "cleanup",
  ]);
  assert.equal(c.env.CANDIDATE_CUSTOM_OBJECT, "P27_aaaaaaaaaaaa__c");
  assert.equal(c.env.CANDIDATE_FIELD_TYPES_OBJECT, "P28_aaaaaaaaaaaa_Item__c");
  assert.equal(
    c.env.CANDIDATE_FIELD_TYPES_PARENT,
    "P28_aaaaaaaaaaaa_Parent__c",
  );
  const calls = (await readFile(join(scratch, "calls"), "utf8"))
    .trim()
    .split("\n");
  assert.ok(calls.some((s) => s.includes("--plural-label Projects")));
  assert.ok(calls.some((s) => s.includes("--plural-label Other projects")));
  assert.ok(
    calls.some(
      (s) => s.includes("--name Notes__c") && s.includes("--length 80"),
    ),
  );
  assert.ok(
    calls.some(
      (s) => s.includes("--name Notes__c") && s.includes("--length 40"),
    ),
  );
  assert.ok(calls.some((s) => s.includes("--name Compat_Key__c")));
  assert.ok(calls.some((s) => s.includes("--name Markup__c")));
  assert.ok(calls.some((s) => s.includes("--name Quantity__c")));
  assert.ok(
    calls.some(
      (s) =>
        s.includes("--object P28_aaaaaaaaaaaa_Parent__c") &&
        s.includes("--definition"),
    ),
  );
  const journal = (
    await readFile(join(scratch, "schema-fixtures.jsonl"), "utf8")
  )
    .trim()
    .split("\n")
    .map((s) => JSON.parse(s));
  assert.equal(journal.length, calls.length - 1); // Currency is tenant configuration, as before.
  assert.ok(
    journal.some((e) => e.Kind === "stored" && e.Name === "Score_Formula__c"),
  );
  assert.ok(
    journal.some(
      (e) =>
        e.Kind === "field" &&
        e.Object === "P28_aaaaaaaaaaaa_Parent__c" &&
        e.Name === "Children__c",
    ),
  );
  assert.equal(c.processes.children.size, 0);
  for (const scope of ["full", "candidate-only"] as const)
    await provisionGroupFixtures({ scope, out: "unused" }, c);
  for (const group of groupIDs.filter((g) => g !== "browser"))
    await provisionGroupFixtures({ scope: "group", group, out: "unused" }, c);
  assert.equal(
    (await readFile(join(scratch, "calls"), "utf8")).trim().split("\n").length,
    calls.length,
  );
});

test("OAuth evidence audit runs only when an OAuth worker gate is in scope", async () => {
  let calls = 0;
  const c = {} as GateContext;
  const report = newReport("a".repeat(24), "full");
  const audit = async (context: GateContext, r: unknown) => {
    assert.equal(context, c);
    assert.equal(r, report);
    calls++;
  };
  for (const group of groupIDs) {
    const before = calls;
    await auditGroupEvidence(
      { scope: "group", group, out: "unused" },
      c,
      report,
      audit,
    );
    assert.equal(calls - before, ["api", "data"].includes(group) ? 1 : 0);
  }
  for (const scope of ["full", "candidate-only"] as const) {
    const before = calls;
    await auditGroupEvidence({ scope, out: "unused" }, c, report, audit);
    assert.equal(calls - before, 1);
  }
  await assert.rejects(
    auditGroupEvidence(
      { scope: "group", group: "api", out: "unused" },
      c,
      report,
      async () => {
        throw new Error("ASSERTION");
      },
    ),
    /ASSERTION/,
  );
});

test("group bindings never digest assets before the setup build", async (t) => {
  const { prepareGroupBindings } =
    await import("../src/candidate-acceptance-group-setup.ts");
  const { assetDigest } =
    await import("../src/candidate-acceptance-preflight.ts");
  const { mkdir } = await import("node:fs/promises");
  const scratch = await mkdtemp(join(tmpdir(), "group-assets-"));
  t.after(() => rm(scratch, { recursive: true, force: true }));
  const bin = join(scratch, "bin");
  await mkdir(bin);
  await writeFile(
    join(bin, "npm"),
    '#!/bin/sh\n[ "$*" = "--prefix web run build" ] || exit 99\nmkdir -p "$ASSET_DIR"\nprintf "built" > "$ASSET_DIR/index.html"\n',
    { mode: 0o700 },
  );
  for (const group of groupIDs) {
    const assets = join(scratch, group);
    const c = {
      scratch,
      env: { PATH: `${bin}:/usr/bin:/bin`, ASSET_DIR: assets },
      processes: newProcessContext("a".repeat(24), scratch, Date.now() + 30000),
    } as unknown as GateContext;
    await assert.rejects(assetDigest(assets), { code: "ENOENT" });
    let bindings = 0;
    await prepareGroupBindings(
      { scope: "group", group, out: "unused" },
      c,
      async () => {
        assert.match(await assetDigest(assets), /^[a-f0-9]{64}$/);
        assert.equal(
          await readFile(join(assets, "index.html"), "utf8"),
          "built",
        );
        bindings++;
      },
    );
    assert.equal(bindings, 1, group);
  }
  // A failed build must not reach bindings, even if stale assets exist.
  await writeFile(join(bin, "npm"), "#!/bin/sh\nexit 1\n", { mode: 0o700 });
  const c = {
    scratch,
    env: { PATH: bin },
    processes: newProcessContext("a".repeat(24), scratch, Date.now() + 30000),
  } as unknown as GateContext;
  await assert.rejects(
    prepareGroupBindings(
      { scope: "group", group: "api", out: "unused" },
      c,
      async () => {
        assert.fail("failed build reached asset binding");
      },
    ),
    /PROCESS/,
  );
  // Existing scopes bind without building.
  for (const scope of ["full", "candidate-only"] as const) {
    let bound = false;
    await prepareGroupBindings({ scope, out: "unused" }, c, async () => {
      bound = true;
    });
    assert.equal(bound, true);
  }
});

test("browser provisioning failure is activated as connected-browser before it throws", async (t) => {
  const scratch = await mkdtemp(join(tmpdir(), "browser-provision-failure-"));
  t.after(() => rm(scratch, { recursive: true, force: true }));
  const binary = join(scratch, "owner");
  await writeFile(binary, "#!/bin/sh\nexit 1\n", { mode: 0o700 });
  const c = {
    scratch,
    binary,
    runId: "a".repeat(24),
    database: "unused",
    env: {},
    tenants: { first: "first", other: "other" },
    processes: newProcessContext("a".repeat(24), scratch, Date.now() + 30000),
  } as unknown as GateContext;
  let active = "bindings";
  await assert.rejects(
    provisionGroupFixtures(
      { scope: "group", group: "browser", out: "unused" },
      c,
      (id) => {
        active = id;
      },
    ),
    /PROCESS/,
  );
  assert.equal(active, "connected-browser");
});
