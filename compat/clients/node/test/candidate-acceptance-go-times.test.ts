import test from "node:test";
import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  BIN_SECONDS,
  LANES,
  goTestTimes,
  mergeTimes,
  runTimes,
  timesPath,
} from "../src/candidate-acceptance-go-times.ts";

const line = (e: Record<string, unknown>) => JSON.stringify(e);

test("times cover passed top-level tests only", () => {
  const text = [
    line({ Action: "run", Package: "p", Test: "TestA" }),
    line({ Action: "pass", Package: "p", Test: "TestA/sub", Elapsed: 1 }),
    line({ Action: "pass", Package: "p", Test: "TestA", Elapsed: 2.5 }),
    line({ Action: "fail", Package: "p", Test: "TestB", Elapsed: 9 }),
    line({ Action: "pass", Package: "p", Elapsed: 11.5 }),
    "not json",
    "",
  ].join("\n");
  assert.deepEqual(goTestTimes(text), { "p TestA": 2.5 });
});

test("merged times give the shard count and rounded, sorted seconds", () => {
  const merged = mergeTimes([{ "p B": 500.04 }, { "p A": 1000 }]);
  assert.equal(BIN_SECONDS * LANES, 900);
  assert.deepEqual(merged, { shards: 2, tests: { "p A": 1000, "p B": 500 } });
  assert.deepEqual(Object.keys(merged.tests), ["p A", "p B"]);
  assert.equal(mergeTimes([{ "p A": 1 }]).shards, 1);
});

test("an empty download never empties the times file", () => {
  assert.throws(() => mergeTimes([]), /^Error: RESULT$/);
  assert.throws(() => mergeTimes([{}]), /^Error: RESULT$/);
});

test("the times file is not mistaken for a group report", () => {
  const path = timesPath("/tmp/x/acceptance-go-1.json");
  assert.equal(path, "/tmp/x/go-times-acceptance-go-1.json");
});

const tests = (from: number, seconds: number) =>
  Object.fromEntries(
    Array.from({ length: 20 }, (_, i) => [`p Test${from + i}`, seconds]),
  );

test("a slow runner's times are corrected by the times already recorded", () => {
  const recorded = { ...tests(0, 10), ...tests(20, 10) };
  // The second runner is half as fast. TestNew ran there, and Test20 has
  // really become slower.
  const merged = mergeTimes(
    [tests(0, 10), { ...tests(20, 20), "p Test20": 60, "p TestNew": 8 }],
    recorded,
  );
  assert.equal(merged.tests["p Test0"], 10);
  assert.equal(merged.tests["p Test21"], 10);
  assert.equal(merged.tests["p Test20"], 30);
  assert.equal(merged.tests["p TestNew"], 4);
});

test("a runner with too few known tests keeps its own times", () => {
  const merged = mergeTimes([{ "p Test0": 20, "p Short": 0.4 }], {
    "p Test0": 10,
    "p Short": 0.1,
  });
  assert.deepEqual(merged.tests, { "p Short": 0.4, "p Test0": 20 });
});

test("only a run with every Go group can rewrite the times", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "go-times-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  for (const n of [1, 2]) {
    await mkdir(join(dir, `acceptance-go-${n}`));
    await writeFile(
      join(dir, `acceptance-go-${n}/go-times-acceptance-go-${n}.json`),
      JSON.stringify({ [`p Test${n}`]: n }),
    );
  }
  assert.deepEqual(await runTimes(dir, 2), [
    { "p Test1": 1 },
    { "p Test2": 2 },
  ]);
  await assert.rejects(runTimes(dir, 3), /go-3/);
});

test("the pull request selector counts shards of the same size", async () => {
  const { ROOT } = await import("../src/versions.ts");
  const text = await readFile(ROOT + "/internal/ciselect/select.go", "utf8");
  const [, lanes, seconds] = text.match(/shardSeconds = (\d+) \* (\d+)/)!;
  assert.deepEqual([Number(lanes), Number(seconds)], [LANES, BIN_SECONDS]);
});
