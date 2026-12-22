import test, { type TestContext } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";
import { runGoGate } from "../src/candidate-acceptance-go-lanes.ts";
import type { GoGate } from "../src/candidate-acceptance-go-shards.ts";

const pkg = "salescompel/internal/soql";

// Runs a gate that selects one small package, with a fake database helper
// that logs its actions and fails the ones named in broken.
async function gate(
  t: TestContext,
  id: GoGate,
  options: { broken?: string; exitCode?: number; interrupt?: boolean } = {},
) {
  const dir = await mkdtemp(join(tmpdir(), "go-lanes-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const listing = join(dir, "list");
  await writeFile(listing, `TestOnly\nok  \t${pkg}\t0.1s\n`);
  const processes = { interrupted: false };
  const c = {
    runId: "a".repeat(24),
    database: "postgres://first",
    processes,
  } as unknown as GateContext;
  const actions: { action: string; database: string; runId: string }[] = [];
  const envs: (NodeJS.ProcessEnv | undefined)[] = [];
  const vets: string[][] = [];
  const run = runGoGate(
    c,
    id,
    async (_, argv, __, env) => {
      if (argv[0] === "vet") vets.push(argv);
      if (argv.includes("-run")) {
        envs.push(env);
        if (options.interrupt) processes.interrupted = true;
        if (options.exitCode) throw new Error("PROCESS");
      }
      return {
        resultPath: listing,
        bindingPath: "",
        categories: [],
        complete: true,
        exitCode: 0,
      };
    },
    async () => ({
      schemaVersion: 1,
      runId: c.runId,
      suite: id,
      complete: true,
      exitCode: 0,
      tests: [{ id: "TestOnly", outcome: "passed" }],
    }),
    { goPackages: [pkg], goShards: 1 },
    async (_, action, target) => {
      actions.push({ action, ...target });
      if (action === options.broken) throw new Error("PREREQUISITE");
      if (action === "lane-create")
        return JSON.stringify({ url: "postgres://second" });
      return JSON.stringify({ records: "records", identity: "identity" });
    },
  );
  const outcome = await run.then(
    (r) => r.tests.map((x) => x.id),
    (e: Error) => e.message,
  );
  return { outcome, actions, envs, vets, runId: c.runId };
}
const names = (a: { action: string }[]) => a.map((x) => x.action);
const whole = ["lane-create", "bootstrap", "lane-drop", "roles-cleanup"];

test("the second database is made, migrated and removed again", async (t) => {
  const { outcome, actions, vets, runId } = await gate(t, "go-1");
  assert.deepEqual(outcome, ["TestOnly", "go/vet"]);
  assert.equal(vets.length, 1);
  assert.deepEqual(names(actions), whole);
  assert.equal(actions[1].database, "postgres://second");
  for (const i of [0, 2, 3])
    assert.equal(actions[i].database, "postgres://first");
  // Its own run ID keeps its roles apart from the first database's.
  assert.equal(new Set(actions.map((a) => a.runId)).size, 1);
  assert.notEqual(actions[0].runId, runId);
});

test("only the second lane is pointed at the second database", async (t) => {
  const [first, second] = await Promise.all([gate(t, "go-1"), gate(t, "go-2")]);
  const envs = [...first.envs, ...second.envs].filter(
    (e) => e && Object.keys(e).length,
  );
  for (const env of envs)
    assert.deepEqual(env, {
      DATABASE_URL: "postgres://second",
      TEST_DATABASE_URL: "postgres://second",
      MIGRATION_DATABASE_URL: "postgres://second",
      TEST_RECORDS_URL: "records",
      TEST_IDENTITY_URL: "identity",
    });
});

test("failed tests still remove the second database", async (t) => {
  const { outcome, actions } = await gate(t, "go-1", { exitCode: 1 });
  assert.equal(outcome, "PROCESS");
  assert.deepEqual(names(actions), whole);
});

test("a failed migration removes the second database and runs no test", async (t) => {
  const { outcome, actions, envs } = await gate(t, "go-1", {
    broken: "bootstrap",
  });
  assert.equal(outcome, "PREREQUISITE");
  assert.deepEqual(names(actions), whole);
  assert.equal(envs.length, 0);
});

test("a second database that can't be removed fails the gate", async (t) => {
  const { outcome } = await gate(t, "go-1", { broken: "lane-drop" });
  assert.equal(outcome, "PREREQUISITE");
});

test("an interrupted run starts no cleanup commands", async (t) => {
  const { actions } = await gate(t, "go-1", { interrupt: true, exitCode: 1 });
  assert.deepEqual(names(actions), ["lane-create", "bootstrap"]);
});
