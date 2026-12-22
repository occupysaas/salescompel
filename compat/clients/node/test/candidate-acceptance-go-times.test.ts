import test from "node:test";
import assert from "node:assert/strict";
import {
  goTestTimes,
  mergeTimes,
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
