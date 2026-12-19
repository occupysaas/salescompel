import test, { type TestContext } from "node:test";
import assert from "node:assert/strict";
import {
  listedTests,
  platformGateOf,
  platformGates,
  type PlatformGate,
} from "../src/candidate-acceptance-platform.ts";

// Runs one platform gate over a fake package that lists names and reports a
// pass for each of reported (by default, the tests its -run pattern matches).
async function platformRun(
  t: TestContext,
  gate: PlatformGate,
  names: string[],
  options: { goSkip?: string; drop?: string } = {},
) {
  const { runGoTests } =
    await import("../src/candidate-acceptance-database.ts");
  const { mkdtemp, writeFile, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const dir = await mkdtemp(join(tmpdir(), "go-list-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const list = join(dir, "list");
  await writeFile(list, [...names, "ok  \tsalescompel/x\t0.1s", ""].join("\n"));
  const calls: string[][] = [];
  let ran: string[] = [];
  const result = await runGoTests(
    gate,
    async (_, argv) => {
      calls.push(argv);
      const run = argv.indexOf("-run");
      if (run > 0) {
        const pattern = new RegExp(argv[run + 1]);
        ran = names.filter((n) => pattern.test(n));
      }
      return {
        resultPath: list,
        bindingPath: "",
        categories: [],
        complete: true,
        exitCode: 0,
      };
    },
    async () => ({
      schemaVersion: 1,
      runId: "run",
      suite: gate,
      complete: true,
      exitCode: 0,
      tests: ran
        .filter((id) => id !== options.drop)
        .map((id) => ({ id, outcome: "passed" as const })),
    }),
    { goSkip: options.goSkip, runId: "run" },
  );
  return { calls, ran: result.tests.map((x) => x.id) };
}
const sample = Array.from({ length: 80 }, (_, i) => `TestSample${i}`);

test("the platform gates run every listed test exactly once", async (t) => {
  const all: string[] = [];
  for (const gate of platformGates) {
    const { calls, ran } = await platformRun(t, gate, sample);
    assert.deepEqual(calls[0], [
      "test",
      "-race",
      "-list",
      ".",
      "./internal/platform",
    ]);
    assert.deepEqual(calls[1].slice(0, 8), [
      "test",
      "-p",
      "1",
      "-race",
      "-count=1",
      "-timeout",
      "90m",
      "-json",
    ]);
    assert.equal(calls[1].at(-1), "./internal/platform");
    assert.ok(ran.length > 0);
    all.push(...ran);
  }
  assert.deepEqual(all.sort(), [...sample].sort());
});

test("a platform gate fails when a listed test reports nothing", async (t) => {
  const mine = sample.filter((n) => platformGateOf(n) === "platform-2");
  await assert.rejects(
    platformRun(t, "platform-2", sample, { drop: mine[0] }),
    /^Error: COVERAGE$/,
  );
  // Quarantined tests are skipped by go test and report nothing.
  const { calls } = await platformRun(t, "platform-2", sample, {
    drop: mine[0],
    goSkip: `^(${mine[0]})$`,
  });
  assert.ok(calls[1].includes("-skip"));
  await assert.rejects(platformRun(t, "platform-2", []), /^Error: COVERAGE$/);
});

test("the platform split is even and lists only top-level tests", async () => {
  assert.deepEqual(
    listedTests("TestA\nExampleB\nFuzzC\nBenchmarkD\nok  \tx\t0.1s\n"),
    ["TestA", "ExampleB", "FuzzC"],
  );
  const { readdir, readFile } = await import("node:fs/promises");
  const { ROOT } = await import("../src/versions.ts");
  const dir = ROOT + "/internal/platform";
  const count = Object.fromEntries(platformGates.map((g) => [g, 0]));
  let total = 0;
  for (const file of await readdir(dir)) {
    if (!file.endsWith("_test.go")) continue;
    const text = await readFile(dir + "/" + file, "utf8");
    for (const m of text.matchAll(/^func (Test\w+)\(t \*testing\.T\)/gm)) {
      count[platformGateOf(m[1])]++;
      total++;
    }
  }
  for (const gate of platformGates)
    assert.ok(count[gate] < total * 0.35, `${gate}: ${count[gate]}/${total}`);
});

test("the slowest Go tests are named with their times", async () => {
  const { goSlowest } =
    await import("../src/candidate-acceptance-go-failures.ts");
  const line = (Test: string, Elapsed: number, Action = "pass") =>
    JSON.stringify({ Action, Package: "p", Test, Elapsed });
  assert.deepEqual(
    goSlowest(
      [line("TestA", 1), line("TestB", 9), line("TestB/sub", 8), "x"].join(
        "\n",
      ),
      1,
    ),
    ["Slow Go test: 9.0s p TestB"],
  );
});
